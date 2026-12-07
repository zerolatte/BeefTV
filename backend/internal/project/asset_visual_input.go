package project

import (
	"encoding/json"
	"strings"

	"infinite-canvas/backend/internal/kernel"
	"infinite-canvas/backend/internal/model"
	"infinite-canvas/backend/internal/prompts"
)

func assetVisualOperation(category model.AssetCategory) string {
	switch category {
	case model.AssetCategoryCharacter:
		return prompts.OperationCharacterTurnaround
	case model.AssetCategoryEnvironment:
		return prompts.OperationSceneImage
	case model.AssetCategoryProp:
		return prompts.OperationPropImage
	default:
		return ""
	}
}

// PrepareAssetVisualInput 在预览时编译模板并冻结设定和画风，执行阶段不再次套用可变模板。
func (s *Service) PrepareAssetVisualInput(userID, projectID string, input map[string]any) (map[string]any, error) {
	metadata, _ := input["metadata"].(map[string]any)
	assetID, _ := metadata["assetId"].(string)
	sourceID, _ := metadata["sourceAssetVersionId"].(string)
	operation, _ := metadata["assetOperation"].(string)
	asset, version, err := s.ownedAssetVersion(userID, projectID, assetID, sourceID)
	if err != nil {
		return nil, err
	}
	if operation == "" || operation != assetVisualOperation(asset.Category) {
		return nil, kernel.BadAuthRequest("资产类型与生成用途不一致")
	}
	var definition map[string]any
	if json.Unmarshal([]byte(version.DefinitionJSON), &definition) != nil {
		return nil, kernel.BadAuthRequest("资产设定格式无效，请先编辑设定")
	}
	description := assetDefinitionText(definition)
	if strings.TrimSpace(version.Prompt) != "" {
		description += "\n补充生成要求：" + strings.TrimSpace(version.Prompt)
	}
	if strings.TrimSpace(description) == "" {
		return nil, kernel.BadAuthRequest("请先填写资产设定或生成提示词")
	}
	project, err := s.Active(userID, projectID)
	if err != nil {
		return nil, err
	}
	style := "项目尚未指定画风，保持资产视觉媒介中性。"
	if strings.TrimSpace(project.StyleProfileJSON) != "" {
		var profile prompts.StyleProfileDocument
		if json.Unmarshal([]byte(project.StyleProfileJSON), &profile) != nil {
			return nil, kernel.BadAuthRequest("项目画风格式无效，请在项目设置中重新保存")
		}
		style = profile.Title + "\n" + profile.Prompt
		metadata["styleProfileJson"] = project.StyleProfileJSON
	}
	values := map[string]string{"资产名称": asset.Title, "角色名称": asset.Title, "项目画风": style, "资产设定": description, "角色设定": description}
	compiled, err := prompts.New(s.repo).CompilePrompt(userID, operation, values)
	if err != nil {
		return nil, err
	}
	metadata["domainProjectId"], metadata["operation"] = projectID, operation
	metadata["assetPromptTemplateId"], metadata["assetPromptTemplateVersion"] = compiled.TemplateID, compiled.TemplateVersion
	// 已编译内容是批准快照，不设置会在执行时重新编译的 promptTemplateOperation。
	delete(metadata, "promptTemplateOperation")
	delete(metadata, "promptTemplateVariables")
	if asset.Category == model.AssetCategoryCharacter {
		metadata["characterAssetId"] = asset.ID
		metadata["resolvedCharacterVersions"] = []map[string]string{{"assetId": asset.ID, "versionId": version.ID}}
	}
	input["prompt"], input["metadata"] = compiled.Content, metadata
	return input, nil
}

func (s *Service) HasPrimaryAssetVisual(asset model.Asset) (bool, error) {
	if asset.PrimaryVersionID != "" {
		items, err := s.repo.AssetRepresentations(asset.PrimaryVersionID)
		if err != nil {
			return false, err
		}
		for _, item := range items {
			if item.Role == "primary" && item.MediaType == "image" && item.ResourceID != "" {
				return true, nil
			}
		}
	}
	storageKey, _, _, _ := projectAssetPreview(asset.PayloadJSON)
	return asset.Kind == "image" && storageKey != "", nil
}
