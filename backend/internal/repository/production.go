package repository

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"infinite-canvas/backend/internal/model"
)

var ErrProductionReferenced = errors.New("镜头存在生成任务、产物或剪辑引用，请保留原镜头并复制为新集处理")

func (r *Repository) ShotApprovals(projectID, unitID string) ([]model.ShotApproval, error) {
	rows := []model.ShotApproval{}
	err := r.db.Where("project_id = ? AND unit_id = ?", projectID, unitID).Find(&rows).Error
	return rows, err
}

func (r *Repository) SaveShotApproval(userID string, value *model.ShotApproval, expected int64) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if _, err := requireActiveProjectTx(tx, userID, value.ProjectID); err != nil {
			return err
		}
		var shot model.Shot
		if err := tx.First(&shot, "id = ? AND project_id = ? AND current_revision_id = ?", value.ShotID, value.ProjectID, value.ShotRevisionID).Error; err != nil {
			return ErrProjectRevisionConflict
		}
		value.UnitID = shot.UnitID
		if value.ArtifactID != "" {
			var artifact model.ShotArtifact
			if err := tx.First(&artifact, "id = ? AND shot_id = ? AND type = ?", value.ArtifactID, value.ShotID, value.Type).Error; err != nil {
				return err
			}
			if err := tx.First(&model.Resource{}, "id = ? AND user_id = ? AND status = ?", artifact.ResourceID, userID, model.ResourceStatusReady).Error; err != nil {
				return err
			}
		}
		value.Revision = expected + 1
		if expected == 0 {
			var count int64
			if err := tx.Model(&model.ShotApproval{}).Where("shot_id = ? AND type = ?", value.ShotID, value.Type).Count(&count).Error; err != nil {
				return err
			}
			if count != 0 {
				return ErrProjectRevisionConflict
			}
			if err := tx.Create(value).Error; err != nil {
				return err
			}
		} else {
			result := tx.Model(&model.ShotApproval{}).Where("shot_id = ? AND type = ? AND revision = ?", value.ShotID, value.Type, expected).Updates(map[string]any{"artifact_id": value.ArtifactID, "shot_revision_id": value.ShotRevisionID, "revision": value.Revision, "confirmed_by": value.ConfirmedBy, "updated_at": value.UpdatedAt})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return ErrProjectRevisionConflict
			}
		}
		return bumpProjectRevisionTx(tx, value.ProjectID, value.UpdatedAt)
	})
}

// Selected 仅作为 API 的人工定稿投影；历史自动选择字段不再参与业务判定。
func (r *Repository) hydrateShotApprovals(artifacts []model.ShotArtifact) error {
	if len(artifacts) == 0 {
		return nil
	}
	ids := make([]string, 0, len(artifacts))
	for _, artifact := range artifacts {
		ids = append(ids, artifact.ShotID)
	}
	var approvals []model.ShotApproval
	if err := r.db.Where("shot_id IN ?", ids).Find(&approvals).Error; err != nil {
		return err
	}
	var shots []model.Shot
	if err := r.db.Where("id IN ?", ids).Find(&shots).Error; err != nil {
		return err
	}
	current := map[string]string{}
	for _, shot := range shots {
		current[shot.ID] = shot.CurrentRevisionID
	}
	byKey := map[string]model.ShotApproval{}
	for _, approval := range approvals {
		byKey[approval.ShotID+":"+approval.Type] = approval
	}
	for i := range artifacts {
		artifact := &artifacts[i]
		approval := byKey[artifact.ShotID+":"+artifact.Type]
		artifact.Selected = approval.ArtifactID != "" && approval.ArtifactID == artifact.ID
		artifact.ApprovalRevision = approval.Revision
		artifact.ConfirmedRevisionID = approval.ShotRevisionID
		artifact.NeedsReview = artifact.Selected && approval.ShotRevisionID != current[artifact.ShotID]
	}
	return nil
}

func (r *Repository) UnitTimeline(projectID, unitID string) (model.UnitTimeline, error) {
	var row model.UnitTimeline
	err := r.db.First(&row, "project_id = ? AND unit_id = ?", projectID, unitID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.UnitTimeline{ProjectID: projectID, UnitID: unitID}, nil
	}
	return row, err
}

func (r *Repository) SaveUnitTimeline(userID string, row *model.UnitTimeline, expected int64, references []model.ProductionResourceReference) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if _, err := requireActiveProjectTx(tx, userID, row.ProjectID); err != nil {
			return err
		}
		if err := requireProjectUnitTx(tx, row.ProjectID, row.UnitID); err != nil {
			return err
		}
		for _, ref := range references {
			if err := tx.First(&model.Resource{}, "id = ? AND user_id = ? AND status = ?", ref.ResourceID, userID, model.ResourceStatusReady).Error; err != nil {
				return err
			}
			if ref.ShotID != "" {
				if err := tx.First(&model.Shot{}, "id = ? AND project_id = ? AND unit_id = ?", ref.ShotID, row.ProjectID, row.UnitID).Error; err != nil {
					return err
				}
			}
		}
		row.Revision = expected + 1
		row.UpdatedAt = time.Now()
		if expected == 0 {
			var count int64
			if err := tx.Model(&model.UnitTimeline{}).Where("unit_id = ?", row.UnitID).Count(&count).Error; err != nil {
				return err
			}
			if count != 0 {
				return ErrProjectRevisionConflict
			}
			if err := tx.Create(row).Error; err != nil {
				return err
			}
		} else {
			result := tx.Model(&model.UnitTimeline{}).Where("unit_id = ? AND project_id = ? AND revision = ?", row.UnitID, row.ProjectID, expected).Updates(map[string]any{"revision": row.Revision, "timeline_json": row.TimelineJSON, "updated_at": row.UpdatedAt})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return ErrProjectRevisionConflict
			}
		}
		if err := tx.Where("owner_id = ? AND kind = ?", row.UnitID, "timeline").Delete(&model.ProductionResourceReference{}).Error; err != nil {
			return err
		}
		if len(references) > 0 {
			return tx.Create(&references).Error
		}
		return nil
	})
}

func guardProductionShotsTx(tx *gorm.DB, projectID, unitID, shotID string) error {
	query := tx.Model(&model.Shot{}).Select("id").Where("project_id = ?", projectID)
	if unitID != "" {
		query = query.Where("unit_id = ?", unitID)
	}
	if shotID != "" {
		query = query.Where("id = ?", shotID)
	}
	for _, source := range []struct {
		table any
		label string
	}{
		{&model.ShotArtifact{}, "候选产物"},
		{&model.ProductionTaskLink{}, "生成任务"},
		{&model.ShotApproval{}, "人工定稿记录"},
		{&model.ProductionResourceReference{}, "剪辑或交付素材"},
	} {
		var count int64
		if err := tx.Model(source.table).Where("shot_id IN (?)", query).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return fmt.Errorf("%w；引用来源：%s（%d 条）", ErrProductionReferenced, source.label, count)
		}
	}
	if shotID == "" {
		for _, source := range []struct {
			table any
			label string
		}{{&model.UnitTimeline{}, "逐集剪辑"}, {&model.ProjectDelivery{}, "交付快照"}} {
			q := tx.Model(source.table).Where("project_id = ?", projectID)
			if unitID != "" {
				q = q.Where("unit_id = ?", unitID)
			}
			var count int64
			if err := q.Count(&count).Error; err != nil {
				return err
			}
			if count > 0 {
				return fmt.Errorf("%w；引用来源：%s（%d 条）", ErrProductionReferenced, source.label, count)
			}
		}
	}
	return nil
}
