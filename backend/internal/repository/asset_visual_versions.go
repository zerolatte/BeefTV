package repository

import (
	"strings"
	"time"

	"infinite-canvas/backend/internal/model"

	"gorm.io/gorm"
)

// AssetVersionWrite 将新版本、图片与声音一次保存；迟到生成允许保留版本但不切换主版本。
type AssetVersionWrite struct {
	Asset                    model.Asset
	Version                  model.AssetVersion
	Representations          []model.AssetRepresentation
	Voice                    *model.CharacterVoiceBinding
	ExpectedPrimaryVersionID string
	TaskID                   string
	KeepOnConflict           bool
}

type AssetVersionWriteResult struct {
	Version model.AssetVersion
	Adopted bool
	Created bool
}

func (r *Repository) SaveProjectAssetVisualVersion(userID, projectID string, write AssetVersionWrite) (AssetVersionWriteResult, error) {
	var saved AssetVersionWriteResult
	err := r.db.Transaction(func(tx *gorm.DB) error {
		current, err := ownedProjectAssetTx(tx, userID, projectID, write.Asset.ID)
		if err != nil {
			return err
		}
		if write.TaskID != "" {
			var existing model.AssetVersion
			err := tx.Table("asset_versions").Select("asset_versions.*").
				Joins("JOIN asset_representations ON asset_representations.asset_version_id = asset_versions.id").
				Where("asset_representations.task_id = ? AND asset_representations.role = ? AND asset_versions.asset_id = ?", write.TaskID, "primary", current.ID).First(&existing).Error
			if err == nil {
				saved = AssetVersionWriteResult{Version: existing, Adopted: current.PrimaryVersionID == existing.ID}
				return nil
			}
			if err != gorm.ErrRecordNotFound {
				return err
			}
		}
		var source model.AssetVersion
		if strings.TrimSpace(write.ExpectedPrimaryVersionID) == "" {
			return ErrProjectRevisionConflict
		}
		if err := tx.First(&source, "id = ? AND asset_id = ?", write.ExpectedPrimaryVersionID, current.ID).Error; err != nil {
			return err
		}
		adopt := current.PrimaryVersionID == source.ID
		if !adopt && !write.KeepOnConflict {
			return ErrProjectRevisionConflict
		}
		var maxVersion int
		if err := tx.Model(&model.AssetVersion{}).Where("asset_id = ?", current.ID).Select("COALESCE(MAX(version), 0)").Scan(&maxVersion).Error; err != nil {
			return err
		}
		write.Version.Version = maxVersion + 1
		if err := tx.Create(&write.Version).Error; err != nil {
			return err
		}
		if len(write.Representations) > 0 {
			if err := tx.Create(&write.Representations).Error; err != nil {
				return err
			}
		}
		if write.Voice != nil {
			if err := tx.Create(write.Voice).Error; err != nil {
				return err
			}
		}
		if adopt {
			result := tx.Model(&model.Asset{}).Where("id = ? AND user_id = ? AND primary_version_id = ?", current.ID, userID, source.ID).
				Updates(map[string]any{"primary_version_id": write.Version.ID, "status": write.Version.Status, "payload_json": write.Asset.PayloadJSON, "updated_at": write.Version.UpdatedAt})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return ErrProjectRevisionConflict
			}
		}
		saved = AssetVersionWriteResult{Version: write.Version, Adopted: adopt, Created: true}
		return bumpProjectRevisionTx(tx, projectID, write.Version.UpdatedAt)
	})
	return saved, err
}

func (r *Repository) AdoptProjectAssetVersion(userID, projectID, assetID, versionID, expectedPrimary, payload string) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		asset, err := ownedProjectAssetTx(tx, userID, projectID, assetID)
		if err != nil {
			return err
		}
		if expectedPrimary == "" || asset.PrimaryVersionID != expectedPrimary {
			return ErrProjectRevisionConflict
		}
		var version model.AssetVersion
		if err := tx.First(&version, "id = ? AND asset_id = ?", versionID, assetID).Error; err != nil {
			return err
		}
		now := time.Now()
		result := tx.Model(&model.Asset{}).Where("id = ? AND user_id = ? AND primary_version_id = ?", assetID, userID, expectedPrimary).
			Updates(map[string]any{"primary_version_id": version.ID, "status": version.Status, "payload_json": payload, "updated_at": now})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrProjectRevisionConflict
		}
		return bumpProjectRevisionTx(tx, projectID, now)
	})
}

func ownedProjectAssetTx(tx *gorm.DB, userID, projectID, assetID string) (*model.Asset, error) {
	if _, err := requireActiveProjectTx(tx, userID, projectID); err != nil {
		return nil, err
	}
	var asset model.Asset
	err := tx.Table("assets").Select("assets.*").Joins("JOIN project_asset_links ON project_asset_links.asset_id = assets.id").
		Where("assets.id = ? AND assets.user_id = ? AND project_asset_links.project_id = ?", assetID, userID, projectID).First(&asset).Error
	return &asset, err
}
