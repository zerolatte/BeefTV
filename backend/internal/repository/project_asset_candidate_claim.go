package repository

import (
	"errors"

	"infinite-canvas/backend/internal/model"

	"gorm.io/gorm"
)

var ErrAssetCandidateProcessed = errors.New("asset candidate already processed")

// 候选状态先在同一事务内抢占，重复确认必须在创建资产和版本之前结束。
func claimAssetCandidateConfirmation(tx *gorm.DB, candidate *model.ProjectAssetCandidate) error {
	result := tx.Model(&model.ProjectAssetCandidate{}).
		Where("id = ? AND project_id = ? AND status = ?", candidate.ID, candidate.ProjectID, "pending_confirmation").
		Updates(map[string]any{"status": candidate.Status, "resolved_asset_id": candidate.ResolvedAssetID, "updated_at": candidate.UpdatedAt})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrAssetCandidateProcessed
	}
	return nil
}
