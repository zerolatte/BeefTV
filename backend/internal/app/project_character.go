package app

import (
	"log"

	"infinite-canvas/backend/internal/model"
	localproject "infinite-canvas/backend/internal/project"
)

type CreateProjectCharacterRequest = localproject.CreateProjectCharacterRequest
type UpdateProjectCharacterRequest = localproject.UpdateProjectCharacterRequest
type CharacterRepresentationInput = localproject.CharacterRepresentationInput
type ReplaceCharacterRepresentationsRequest = localproject.ReplaceCharacterRepresentationsRequest
type BindCharacterVoiceRequest = localproject.BindCharacterVoiceRequest
type CharacterRepresentationSummary = localproject.CharacterRepresentationSummary
type VoiceProfileSummary = localproject.VoiceProfileSummary
type CharacterVoiceSummary = localproject.CharacterVoiceSummary
type CharacterCardSummary = localproject.CharacterCardSummary
type ProjectCharacterDetail = localproject.CharacterDetail

func (s *Service) finalizeCharacterTurnaroundTask(task model.Task) (bool, error) {
	decrypted, err := s.decryptTaskInputJSON(task.InputJSON)
	if err != nil {
		return false, err
	}
	s.characterTaskMu.Lock()
	defer s.characterTaskMu.Unlock()
	outputs, err := s.generationDeliverer().LoadedOutputs(task.ID)
	if err != nil {
		return false, err
	}
	return s.projectDomain().FinalizeCharacterTurnaroundTask(task, decrypted, outputs)
}

// reconcileCharacterTurnaroundTasks restores unbound turnaround cards for an
// explicit lifecycle or background scan. GET project/task must not call it.
func (s *Service) reconcileCharacterTurnaroundTasks(userID string, projectID string) bool {
	tasks, err := s.repo.UnboundCharacterTurnaroundTasks(userID, projectID)
	if err != nil {
		log.Printf("reconcile character turnaround tasks failed: user=%s project=%s error=%v", userID, projectID, err)
		return false
	}
	recovered := false
	for _, task := range tasks {
		applied, err := s.finalizeCharacterTurnaroundTask(task)
		if err != nil {
			log.Printf("restore character turnaround task failed: user=%s project=%s task=%s error=%v", userID, projectID, task.ID, err)
			continue
		}
		if applied {
			recovered = true
			_ = s.log(userID, task.ID, "info", "已将历史三视图任务恢复到角色卡", "")
		}
	}
	return recovered
}

func isSupportedVoiceSampleMimeType(value string) bool {
	return localproject.SupportedVoiceSampleMimeType(value)
}
