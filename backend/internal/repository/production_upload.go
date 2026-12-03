package repository

import (
	"errors"
	"gorm.io/gorm"
	"infinite-canvas/backend/internal/model"
)

func (r *Repository) RegisterUploadedCandidate(userID string, row *model.ShotArtifact) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if _, err := requireActiveProjectTx(tx, userID, row.ProjectID); err != nil {
			return err
		}
		var shot model.Shot
		if err := tx.First(&shot, "id = ? AND project_id = ? AND current_revision_id = ?", row.ShotID, row.ProjectID, row.RevisionID).Error; err != nil {
			return ErrProjectRevisionConflict
		}
		kind := "image"
		if row.Type == "video" {
			kind = "video"
		}
		if err := tx.First(&model.Resource{}, "id = ? AND user_id = ? AND kind = ? AND status = ?", row.ResourceID, userID, kind, model.ResourceStatusReady).Error; err != nil {
			return err
		}
		var existing model.ShotArtifact
		err := tx.Where("shot_id = ? AND revision_id = ? AND type = ? AND resource_id = ?", row.ShotID, row.RevisionID, row.Type, row.ResourceID).First(&existing).Error
		if err == nil {
			*row = existing
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		var version int
		if err := tx.Model(&model.ShotArtifact{}).Where("shot_id = ? AND type = ?", row.ShotID, row.Type).Select("COALESCE(MAX(version), 0)").Scan(&version).Error; err != nil {
			return err
		}
		row.Version, row.UnitID = version+1, shot.UnitID
		if err := tx.Create(row).Error; err != nil {
			return err
		}
		return bumpProjectRevisionTx(tx, row.ProjectID, row.UpdatedAt)
	})
}
