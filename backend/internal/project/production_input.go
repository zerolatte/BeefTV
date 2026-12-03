package project

import (
	"encoding/json"
	"infinite-canvas/backend/internal/kernel"
	"infinite-canvas/backend/internal/model"
	"infinite-canvas/backend/internal/prompts"
	"strings"
)

func (s *Service) PrepareProductionInput(userID, scopeID string, input map[string]any) (map[string]any, error) {
	meta, _ := input["metadata"].(map[string]any)
	projectID, _ := meta["domainProjectId"].(string)
	if strings.TrimSpace(projectID) == "" {
		return input, nil
	}
	project, err := s.Active(userID, projectID)
	if err != nil {
		return nil, err
	}
	if projectID != scopeID {
		canvas, err := s.repo.CanvasProjectForUser(userID, scopeID)
		if err != nil || canvas.ProjectID != projectID {
			return nil, kernel.BadAuthRequest("制作任务与项目归属不一致")
		}
	}
	unitID, _ := meta["unitId"].(string)
	chapterID, _ := meta["chapterId"].(string)
	if chapterID != "" {
		unitID = chapterID
	}
	shotID, _ := meta["shotId"].(string)
	if shotID != "" {
		shot, err := s.repo.ShotForProject(projectID, shotID)
		if err != nil {
			return nil, err
		}
		revision, _ := meta["shotRevisionId"].(string)
		if unitID == "" || shot.UnitID != unitID || revision == "" || revision != shot.CurrentRevisionID {
			return nil, productionError("production_revision_conflict", "镜头或资产版本已改变，请重新读取后生成")
		}
		storedRevision, err := s.repo.ShotRevisionForShot(shot.ID, revision)
		if err != nil {
			return nil, err
		}
		var references []model.ShotAssetReference
		if storedRevision.AssetReferencesJSON != "" {
			if err := json.Unmarshal([]byte(storedRevision.AssetReferencesJSON), &references); err != nil {
				return nil, err
			}
		}
		for _, reference := range references {
			if reference.ShotID != shot.ID || reference.AssetVersionID == "" {
				return nil, kernel.BadAuthRequest("镜头资产版本快照无效")
			}
			if _, err := s.repo.AssetVersionForProject(projectID, reference.AssetVersionID); err != nil {
				return nil, err
			}
		}
		meta["fixedAssetReferences"] = references
		meta["fixedStyleProfile"] = storedRevision.StyleProfileJSON
		stepID, _ := meta["workflowStepId"].(string)
		step, err := s.repo.WorkflowStepForProject(projectID, stepID)
		if err != nil {
			return nil, err
		}
		instances, err := s.repo.ProjectWorkflowInstancesForUnit(projectID, unitID)
		if err != nil {
			return nil, err
		}
		valid := false
		for _, instance := range instances {
			if instance.ID == step.WorkflowInstanceID {
				valid = true
				break
			}
		}
		if !valid {
			return nil, kernel.BadAuthRequest("生成步骤不属于当前集")
		}
	}
	if chapterID != "" {
		unit, err := s.repo.ProjectUnit(projectID, chapterID)
		if err != nil {
			return nil, err
		}
		operation, _ := meta["promptTemplateOperation"].(string)
		if operation == prompts.OperationStoryboardPlan || operation == prompts.OperationChapterAssetsExtract {
			assets, err := s.repo.ProjectUnitAssets(userID, projectID, chapterID)
			if err != nil {
				return nil, err
			}
			assetJSON, err := json.Marshal(assets)
			if err != nil {
				return nil, err
			}
			meta["promptTemplateVariables"] = map[string]string{"项目名称": project.Name, "章节名称": unit.Title, "章节正文": unit.SourceText, "剧情": unit.SourceText, "项目画风": project.StyleProfileJSON, "画布资产": string(assetJSON), "角色版本": string(assetJSON), "用户要求": "保持剧情因果、动作和台词完整，输出可执行分镜", "单镜头时长规则": "按镜头内容合理分配时长", "镜头数量规则": "按剧情完整性合理拆镜"}
		}
	}
	return input, nil
}
