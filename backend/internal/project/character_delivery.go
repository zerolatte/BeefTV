package project

import (
	"errors"
	"strings"

	"infinite-canvas/backend/internal/model"
	localtask "infinite-canvas/backend/internal/task"
)

// 三视图复用通用交付登记的资源，只在完整绑定角色新版本后确认完成。
func (s *Service) FinalizeCharacterTurnaroundTask(task model.Task, inputJSON string, outputs []localtask.CanonicalOutput) (bool, error) {
	identity, turnaround := localtask.AssetVisualTarget(inputJSON)
	if !turnaround || task.Status != model.TaskStatusSucceeded {
		return false, nil
	}
	projectID := strings.TrimSpace(task.ProjectID)
	if projectID == "" || identity.AssetID == "" {
		return false, errors.New("资产生成任务缺少项目或资产标识")
	}
	representations, err := s.repo.AssetRepresentationsForTask(task.ID)
	bound := localtask.AssetVisualBindingComplete(identity, representations)
	if err != nil || bound {
		return false, err
	}
	// 老任务可直接包含已持久化 resourceId；远端 URL 必须等待通用交付写出权威资源。
	if len(outputs) == 0 {
		outputs = localtask.CanonicalOutputs(task.ResultJSON, task.Type)
	}
	resourceID := ""
	for _, output := range outputs {
		if output.OutputIndex == 0 && output.MediaType == "image" && output.MaterializationErrorCode == "" {
			resourceID = strings.TrimSpace(output.ResourceID)
			break
		}
	}
	if resourceID == "" {
		return false, errors.New("资产图片正在取回，请继续取回原任务")
	}
	if identity.SourceVersionID == "" && identity.Operation == "character_turnaround" {
		// 旧任务没有冻结版本字段，只对历史三视图保留原取回入口。
		if err := s.BindCharacterTurnaround(task.UserID, projectID, identity.AssetID, task.ID, resourceID, task.Prompt); err != nil {
			return false, err
		}
		return true, nil
	}
	return s.finalizeAssetVisual(task, identity, resourceID)
}

func (s *Service) CharacterTurnaroundBound(taskID string) (bool, error) {
	representations, err := s.repo.AssetRepresentationsForTask(taskID)
	if err != nil {
		return false, err
	}
	return localtask.CharacterTurnaroundBindingComplete(representations), nil
}
