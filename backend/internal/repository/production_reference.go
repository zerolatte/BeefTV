package repository

import (
	"encoding/json"
	"gorm.io/gorm"
	"infinite-canvas/backend/internal/assets"
	"infinite-canvas/backend/internal/model"
)

// 历史镜头修订中的风格和资产引用也是制作依赖，不能随当前引用解绑而丢失。
func productionRevisionDocuments(tx *gorm.DB, userID string) ([]ResourceReferenceDocument, error) {
	var rows []struct{ ID, Title, StyleProfileJSON, AssetReferencesJSON string }
	err := tx.Table("shot_revisions r").Select("r.id, s.title, r.style_profile_json, r.asset_references_json").
		Joins("JOIN shots s ON s.id = r.shot_id").Joins("JOIN projects p ON p.id = s.project_id").
		Where("p.user_id = ?", userID).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	result := make([]ResourceReferenceDocument, 0, len(rows))
	for _, row := range rows {
		result = append(result, ResourceReferenceDocument{Kind: "镜头历史修订", ID: row.ID, Title: row.Title, PrimaryJSON: row.StyleProfileJSON, SecondaryJSON: row.AssetReferencesJSON})
	}
	return result, nil
}

func guardProductionRevisionResources(tx *gorm.DB, userID string, resourceIDs []string) error {
	documents, err := productionRevisionDocuments(tx, userID)
	if err != nil {
		return err
	}
	owned := make(map[string]struct{}, len(resourceIDs))
	for _, id := range resourceIDs {
		owned[id] = struct{}{}
	}
	for _, document := range documents {
		if len(assets.DocumentReferencedIDs(document.PrimaryJSON, owned)) > 0 {
			return ErrResourceCleanupStillReferenced
		}
	}
	return nil
}

func productionRevisionAssetReferences(tx *gorm.DB, userID, assetID string) ([]ResourceDirectReference, error) {
	var versions []string
	if err := tx.Model(&model.AssetVersion{}).Where("asset_id = ?", assetID).Pluck("id", &versions).Error; err != nil {
		return nil, err
	}
	if len(versions) == 0 {
		return nil, nil
	}
	owned := map[string]bool{}
	for _, id := range versions {
		owned[id] = true
	}
	documents, err := productionRevisionDocuments(tx, userID)
	if err != nil {
		return nil, err
	}
	result := []ResourceDirectReference{}
	for _, document := range documents {
		if document.SecondaryJSON == "" {
			continue
		}
		var refs []model.ShotAssetReference
		if err := json.Unmarshal([]byte(document.SecondaryJSON), &refs); err != nil {
			return nil, err
		}
		for _, ref := range refs {
			if owned[ref.AssetVersionID] {
				result = append(result, ResourceDirectReference{Kind: document.Kind, ID: document.ID, Title: document.Title})
				break
			}
		}
	}
	return result, nil
}
