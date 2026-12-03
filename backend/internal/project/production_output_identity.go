package project

import (
	"encoding/json"
	"infinite-canvas/backend/internal/kernel"
)

// 有制作身份的任务只能回填受理时的镜头修订；自由画布仍可由用户明确关联。
func validateProductionOutputIdentity(raw, stepID, unitID, shotID, revisionID string) error {
	var input struct {
		Metadata map[string]any `json:"metadata"`
	}
	if json.Unmarshal([]byte(raw), &input) != nil {
		return nil
	}
	meta := input.Metadata
	if original, _ := meta["shotId"].(string); original != "" {
		if original != shotID || meta["unitId"] != unitID || meta["shotRevisionId"] != revisionID || meta["workflowStepId"] != stepID {
			return kernel.BadAuthRequest("产物必须登记到原任务的集、镜头与修订")
		}
	}
	return nil
}
