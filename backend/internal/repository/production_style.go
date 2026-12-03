package repository

import (
	"gorm.io/gorm"
	"infinite-canvas/backend/internal/kernel"
	"infinite-canvas/backend/internal/model"
	"time"
)

func (r *Repository) ApplyShotProjectStyle(userID, projectID, shotID, expected string) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		project, err := requireActiveProjectTx(tx, userID, projectID)
		if err != nil {
			return err
		}
		var shot model.Shot
		if err := tx.First(&shot, "id = ? AND project_id = ? AND current_revision_id = ?", shotID, projectID, expected).Error; err != nil {
			return ErrProjectRevisionConflict
		}
		var revision model.ShotRevision
		if err := tx.First(&revision, "id = ? AND shot_id = ?", expected, shotID).Error; err != nil {
			return err
		}
		if revision.StyleProfileJSON == project.StyleProfileJSON {
			return nil
		}
		revision.ID, revision.Version = kernel.NewID(), revision.Version+1
		revision.StyleProfileJSON, revision.CreatedBy, revision.CreatedAt = project.StyleProfileJSON, userID, time.Now()
		if err := tx.Create(&revision).Error; err != nil {
			return err
		}
		if err := tx.Model(&shot).Updates(map[string]any{"current_revision_id": revision.ID, "updated_at": revision.CreatedAt}).Error; err != nil {
			return err
		}
		if err := invalidateUnitWorkflowTx(tx, projectID, shot.UnitID, "storyboard", revision.CreatedAt); err != nil {
			return err
		}
		return bumpProjectRevisionTx(tx, projectID, revision.CreatedAt)
	})
}
