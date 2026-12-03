package repository

import (
	"encoding/json"
	"gorm.io/gorm"
	"infinite-canvas/backend/internal/kernel"
	"infinite-canvas/backend/internal/model"
	"time"
)

func snapshotShotReferencesTx(tx *gorm.DB, shotID string, revision *model.ShotRevision) error {
	refs := []model.ShotAssetReference{}
	if err := tx.Where("shot_id = ?", shotID).Order("id").Find(&refs).Error; err != nil {
		return err
	}
	data, err := json.Marshal(refs)
	if err == nil {
		revision.AssetReferencesJSON = string(data)
	}
	return err
}

func reviseShotReferencesTx(tx *gorm.DB, shot *model.Shot, userID string, now time.Time) error {
	var revision model.ShotRevision
	if err := tx.First(&revision, "id = ? AND shot_id = ?", shot.CurrentRevisionID, shot.ID).Error; err != nil {
		return err
	}
	previous := revision.AssetReferencesJSON
	if err := snapshotShotReferencesTx(tx, shot.ID, &revision); err != nil {
		return err
	}
	if previous == revision.AssetReferencesJSON {
		return nil
	}
	revision.ID = kernel.NewID()
	revision.Version++
	revision.CreatedBy = userID
	revision.CreatedAt = now
	if err := tx.Create(&revision).Error; err != nil {
		return err
	}
	return tx.Model(shot).Updates(map[string]any{"current_revision_id": revision.ID, "updated_at": now}).Error
}
