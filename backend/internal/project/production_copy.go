package project

import (
	"encoding/json"
	"gorm.io/gorm"
	"infinite-canvas/backend/internal/kernel"
	"infinite-canvas/backend/internal/model"
	"infinite-canvas/backend/internal/repository"
	"time"
)

// 重新组织一集时建立独立身份，复制正文和固定资产引用，保留原集产物、定稿与交付。
func (s *Service) CopyProductionUnit(userID, projectID, unitID string) (model.ProjectUnit, error) {
	var copied model.ProjectUnit
	err := s.repo.DB().Transaction(func(tx *gorm.DB) error {
		bound := New(repository.New(tx), Dependencies{})
		if _, err := bound.Active(userID, projectID); err != nil {
			return err
		}
		unit, err := bound.repo.ProjectUnit(projectID, unitID)
		if err != nil {
			return err
		}
		units, err := bound.repo.ProjectUnits(projectID)
		if err != nil {
			return err
		}
		copied, err = bound.CreateProjectUnit(userID, projectID, CreateProjectUnitRequest{Title: unit.Title + " · 副本", Kind: string(unit.Kind), SourceText: unit.SourceText, Position: len(units)})
		if err != nil {
			return err
		}
		shots, err := bound.repo.ProjectUnitShots(projectID, unitID)
		if err != nil {
			return err
		}
		refs, err := bound.repo.ProjectUnitShotAssetReferences(projectID, unitID)
		if err != nil {
			return err
		}
		for _, shot := range shots {
			revision, err := bound.repo.ShotRevisionForShot(shot.ID, shot.CurrentRevisionID)
			if err != nil {
				return err
			}
			oldID := shot.ID
			shot.ID, shot.UnitID = kernel.NewID(), copied.ID
			revision.ID, revision.ShotID, revision.Version = kernel.NewID(), shot.ID, 1
			shot.CurrentRevisionID = revision.ID
			shot.CreatedAt, shot.UpdatedAt, revision.CreatedAt = time.Now(), time.Now(), time.Now()
			if err := tx.Create(&shot).Error; err != nil {
				return err
			}
			var copiedRefs []model.ShotAssetReference
			for _, reference := range refs {
				if reference.ShotID != oldID {
					continue
				}
				reference.ID, reference.ShotID = kernel.NewID(), shot.ID
				copiedRefs = append(copiedRefs, reference)
			}
			if len(copiedRefs) > 0 {
				if err := tx.Create(&copiedRefs).Error; err != nil {
					return err
				}
			}
			data, err := json.Marshal(copiedRefs)
			if err != nil {
				return err
			}
			revision.AssetReferencesJSON = string(data)
			if err := tx.Create(revision).Error; err != nil {
				return err
			}
		}
		return nil
	})
	return copied, mapProjectWriteError(err)
}
