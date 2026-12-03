package repository

import (
	"time"

	"infinite-canvas/backend/internal/model"

	"gorm.io/gorm"
)

func (r *Repository) ReorderProjectUnitShotsActive(userID, projectID, unitID string, shotIDs []string, expectedRevision int64) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		project, err := requireActiveProjectTx(tx, userID, projectID)
		if err != nil {
			return err
		}
		if err := requireProjectUnitTx(tx, projectID, unitID); err != nil {
			return err
		}
		if expectedRevision <= 0 {
			return ErrExpectedRevisionRequired
		}
		if project.Revision != expectedRevision {
			return ErrProjectRevisionConflict
		}
		if shotIDs == nil {
			return ErrProjectUnitShotsChanged
		}
		if err := assertShotExpectationsTx(tx, projectID, unitID, shotIDs, nil); err != nil {
			return err
		}
		for position, shotID := range shotIDs {
			// 排序不改变制作内容、镜头修订或定稿，也不重建现有时间线。
			result := tx.Model(&model.Shot{}).Where("id = ? AND project_id = ? AND unit_id = ?", shotID, projectID, unitID).UpdateColumn("position", position)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return ErrProjectUnitShotsChanged
			}
		}
		return bumpProjectRevisionCASTx(tx, projectID, expectedRevision, time.Now())
	})
}
