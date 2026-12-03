package project

import (
	"errors"
	"strings"

	"infinite-canvas/backend/internal/model"
	localtask "infinite-canvas/backend/internal/task"
)

// 三视图复用通用交付登记的资源，只在完整绑定角色新版本后确认完成。
func (s *Service) FinalizeCharacterTurnaroundTask(task model.Task, inputJSON string, outputs []localtask.CanonicalOutput) (bool, error) {
	assetID, turnaround := localtask.CharacterTurnaroundAssetID(inputJSON)
	if !turnaround || task.Status != model.TaskStatusSucceeded {
		return false, nil
	}
	projectID := strings.TrimSpace(task.ProjectID)
	if projectID == "" || assetID == "" {
		return false, errors.New("三视图任务缺少项目或角色标识")
	}
	bound, err := s.CharacterTurnaroundBound(task.ID)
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
		return false, errors.New("三视图图片正在取回，请继续取回原任务")
	}
	if err := s.BindCharacterTurnaround(task.UserID, projectID, assetID, task.ID, resourceID, task.Prompt); err != nil {
		if bound, checkErr := s.CharacterTurnaroundBound(task.ID); checkErr == nil && bound {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func (s *Service) CharacterTurnaroundBound(taskID string) (bool, error) {
	representations, err := s.repo.AssetRepresentationsForTask(taskID)
	if err != nil {
		return false, err
	}
	return localtask.CharacterTurnaroundBindingComplete(representations), nil
}
