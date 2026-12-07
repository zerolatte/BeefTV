package project

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"infinite-canvas/backend/internal/kernel"
	"infinite-canvas/backend/internal/model"
	"infinite-canvas/backend/internal/repository"

	"gorm.io/gorm"
)

type AssetVersionSummary struct {
	ID              string                           `json:"id"`
	Version         int                              `json:"version"`
	Status          model.AssetVersionStatus         `json:"status"`
	Definition      map[string]any                   `json:"definition"`
	Prompt          string                           `json:"prompt"`
	Note            string                           `json:"note"`
	Representations []CharacterRepresentationSummary `json:"representations"`
}

type AssetVersionView struct {
	model.AssetVersion
	Representations []CharacterRepresentationSummary `json:"representations"`
	IsPrimary       bool                             `json:"isPrimary"`
}

type AdoptAssetVersionRequest struct {
	ExpectedPrimaryVersionID string `json:"expectedPrimaryVersionId"`
}

func (s *Service) ProjectAssetDetail(userID, projectID, assetID string) (AssetSummary, error) {
	if _, err := s.Owned(userID, projectID); err != nil {
		return AssetSummary{}, err
	}
	asset, err := s.repo.AssetForUser(userID, assetID)
	if err != nil {
		return AssetSummary{}, err
	}
	return s.assetSummary(userID, projectID, asset)
}

func (s *Service) assetVersionSummary(version model.AssetVersion) (AssetVersionSummary, error) {
	definition := map[string]any{}
	if err := json.Unmarshal([]byte(version.DefinitionJSON), &definition); err != nil {
		return AssetVersionSummary{}, kernel.BadAuthRequest("资产设定格式无效，请编辑后重新保存")
	}
	stored, err := s.repo.AssetRepresentations(version.ID)
	if err != nil {
		return AssetVersionSummary{}, err
	}
	items := make([]CharacterRepresentationSummary, 0, len(stored))
	for _, item := range stored {
		items = append(items, CharacterRepresentationSummary{ID: item.ID, ResourceID: item.ResourceID, MediaType: item.MediaType, Role: item.Role})
	}
	return AssetVersionSummary{ID: version.ID, Version: version.Version, Status: version.Status, Definition: definition, Prompt: version.Prompt, Note: version.Note, Representations: items}, nil
}

func (s *Service) addCurrentAssetVersion(summary *AssetSummary, asset *model.Asset) error {
	if asset.PrimaryVersionID == "" || !visualAssetCategory(asset.Category) {
		return nil
	}
	version, err := s.repo.AssetVersion(asset.PrimaryVersionID)
	if err != nil {
		return err
	}
	current, err := s.assetVersionSummary(*version)
	if err != nil {
		return err
	}
	summary.CurrentVersion = &current
	if text := assetDefinitionText(current.Definition); text != "" {
		summary.PreviewText = text
	}
	for _, item := range current.Representations {
		if item.Role == "primary" && item.MediaType == "image" && item.ResourceID != "" {
			summary.StorageKey = "resource:" + item.ResourceID
			if asset.Category != model.AssetCategoryCharacter {
				summary.MediaType = "image"
			}
			break
		}
	}
	return nil
}

func (s *Service) ownedAssetVersion(userID, projectID, assetID, versionID string) (*model.Asset, *model.AssetVersion, error) {
	if _, err := s.Active(userID, projectID); err != nil {
		return nil, nil, err
	}
	asset, err := s.repo.AssetForUser(userID, assetID)
	if err != nil {
		return nil, nil, err
	}
	version, err := s.repo.AssetVersionForProject(projectID, versionID)
	if err != nil || version.AssetID != assetID {
		return nil, nil, kernel.BadAuthRequest("资产版本不属于当前项目素材")
	}
	return asset, version, nil
}

func (s *Service) editAssetVersion(userID, projectID, assetID string, req CreateAssetVersionRequest) (model.AssetVersion, error) {
	if strings.TrimSpace(req.ExpectedPrimaryVersionID) == "" {
		return model.AssetVersion{}, productionError("asset_version_conflict", "请读取当前资产版本后再保存设定")
	}
	asset, source, err := s.ownedAssetVersion(userID, projectID, assetID, req.ExpectedPrimaryVersionID)
	if err != nil {
		return model.AssetVersion{}, err
	}
	if asset.PrimaryVersionID != source.ID {
		return model.AssetVersion{}, productionError("asset_version_conflict", "资产设定已更新，请刷新后再保存")
	}
	definition, prompt, note := source.DefinitionJSON, source.Prompt, source.Note
	if req.DefinitionJSON != nil {
		definition = strings.TrimSpace(*req.DefinitionJSON)
		var value map[string]any
		if json.Unmarshal([]byte(definition), &value) != nil || value == nil {
			return model.AssetVersion{}, kernel.BadAuthRequest("资产版本设定必须是有效的 JSON 对象")
		}
	}
	if req.Prompt != nil {
		prompt = strings.TrimSpace(*req.Prompt)
	}
	if req.Note != nil {
		note = strings.TrimSpace(*req.Note)
	}
	write, err := s.nextAssetVisualVersion(*asset, *source, "", definition, prompt, note, nil)
	if err != nil {
		return model.AssetVersion{}, err
	}
	write.Version.Status = model.AssetVersionStatusDraft
	saved, err := s.repo.SaveProjectAssetVisualVersion(userID, projectID, write)
	return saved.Version, mapAssetVersionWriteError(err)
}

func (s *Service) AdoptAssetVersion(userID, projectID, assetID, versionID string, req AdoptAssetVersionRequest) (AssetSummary, error) {
	asset, version, err := s.ownedAssetVersion(userID, projectID, assetID, versionID)
	if err != nil {
		return AssetSummary{}, err
	}
	payload, err := assetVersionPayload(*asset, *version)
	if err != nil {
		return AssetSummary{}, err
	}
	if err := s.repo.AdoptProjectAssetVersion(userID, projectID, assetID, versionID, req.ExpectedPrimaryVersionID, payload); err != nil {
		return AssetSummary{}, mapAssetVersionWriteError(err)
	}
	asset.PrimaryVersionID, asset.Status, asset.PayloadJSON = version.ID, version.Status, payload
	return s.assetSummary(userID, projectID, asset)
}

// 只读取冻结来源；编辑与生成共用继承规则，避免丢失原图和角色声音。
func (s *Service) nextAssetVisualVersion(asset model.Asset, source model.AssetVersion, taskID, definition, prompt, note string, replacement []model.AssetRepresentation) (repository.AssetVersionWrite, error) {
	now := time.Now()
	version := model.AssetVersion{ID: kernel.NewID(), AssetID: asset.ID, Status: model.AssetVersionStatusConfirmed, DefinitionJSON: definition, Prompt: prompt, Note: note, CreatedAt: now, UpdatedAt: now}
	representations, err := s.repo.AssetRepresentations(source.ID)
	if err != nil {
		return repository.AssetVersionWrite{}, err
	}
	replaced := map[string]bool{}
	for _, item := range replacement {
		replaced[item.Role] = true
	}
	inheritedOperation := kernel.NewID()
	items := make([]model.AssetRepresentation, 0, len(representations)+len(replacement))
	for _, item := range representations {
		if replaced[item.Role] {
			continue
		}
		item.ID, item.TaskID, item.AssetVersionID, item.CreatedAt = kernel.NewID(), inheritedOperation, version.ID, now
		items = append(items, item)
	}
	for _, item := range replacement {
		item.ID, item.TaskID, item.AssetVersionID, item.CreatedAt = kernel.NewID(), taskID, version.ID, now
		items = append(items, item)
	}
	var voice *model.CharacterVoiceBinding
	if asset.Category == model.AssetCategoryCharacter {
		stored, err := s.repo.CharacterVoiceBinding(source.ID)
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return repository.AssetVersionWrite{}, err
		}
		if stored != nil && err == nil {
			voice = &model.CharacterVoiceBinding{ID: kernel.NewID(), AssetVersionID: version.ID, VoiceProfileID: stored.VoiceProfileID, Instructions: stored.Instructions, CreatedAt: now, UpdatedAt: now}
		}
	}
	asset.PayloadJSON, err = assetVersionPayload(asset, version)
	if err != nil {
		return repository.AssetVersionWrite{}, err
	}
	return repository.AssetVersionWrite{Asset: asset, Version: version, Representations: items, Voice: voice, ExpectedPrimaryVersionID: source.ID, TaskID: taskID, KeepOnConflict: taskID != ""}, nil
}

func assetVersionPayload(asset model.Asset, version model.AssetVersion) (string, error) {
	if asset.Category == model.AssetCategoryCharacter {
		return characterAssetPayload(asset.ID, version.ID, asset.Title, json.RawMessage(version.DefinitionJSON), asset.CreatedAt, version.UpdatedAt)
	}
	return asset.PayloadJSON, nil
}

func mapAssetVersionWriteError(err error) error {
	if errors.Is(err, repository.ErrProjectRevisionConflict) {
		return productionError("asset_version_conflict", "资产当前版本已变化，请刷新后重新确认")
	}
	return mapProjectWriteError(err)
}

func visualAssetCategory(category model.AssetCategory) bool {
	return category == model.AssetCategoryCharacter || category == model.AssetCategoryEnvironment || category == model.AssetCategoryProp
}

func assetDefinitionText(definition map[string]any) string {
	keys := make([]string, 0, len(definition))
	for key := range definition {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	values := make([]string, 0, len(keys))
	labels := map[string]string{"description": "描述", "role": "剧情定位", "aliases": "别名", "appearance": "外貌", "physique": "体态", "clothing": "服装", "personality": "性格", "props": "固定道具", "consistencyPrompt": "一致性", "multiViewPrompt": "三视图要求", "voiceLanguage": "语言", "voiceAge": "声音年龄", "voiceTimbre": "音色", "layout": "空间布局", "environment": "环境", "lighting": "光照", "material": "材质", "shape": "形状", "purpose": "用途", "details": "细节", "visualPrompt": "视觉要求", "name": "名称", "timeOfDay": "时段", "location": "位置"}
	for _, key := range keys {
		if value := assetDefinitionValue(definition[key], 0); value != "" {
			if label := labels[key]; label != "" {
				value = label + "：" + value
			}
			values = append(values, value)
		}
	}
	return strings.Join(values, "；")
}

func assetDefinitionValue(value any, depth int) string {
	if depth > 3 {
		return ""
	}
	switch item := value.(type) {
	case string:
		return strings.TrimSpace(item)
	case []string:
		return strings.Join(item, "、")
	case []any:
		parts := []string{}
		for _, child := range item {
			if text := assetDefinitionValue(child, depth+1); text != "" {
				parts = append(parts, text)
			}
		}
		return strings.Join(parts, "、")
	case map[string]any:
		keys := make([]string, 0, len(item))
		for key := range item {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		parts := []string{}
		for _, key := range keys {
			if text := assetDefinitionValue(item[key], depth+1); text != "" {
				parts = append(parts, text)
			}
		}
		return strings.Join(parts, "、")
	case float64, int, bool:
		return fmt.Sprint(item)
	default:
		return ""
	}
}
