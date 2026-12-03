package repository

import (
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"infinite-canvas/backend/internal/editing"
	"infinite-canvas/backend/internal/model"
	"time"
)

func (r *Repository) ReserveProjectDelivery(value *model.ProjectDelivery) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if _, err := requireActiveProjectTx(tx, value.UserID, value.ProjectID); err != nil {
			return err
		}
		var prior model.ProjectDelivery
		err := tx.Where("user_id = ? AND operation_id = ?", value.UserID, value.OperationID).First(&prior).Error
		if err == nil {
			if prior.ProjectID != value.ProjectID || prior.UnitID != value.UnitID || prior.TimelineRevision != value.TimelineRevision {
				return ErrProjectRevisionConflict
			}
			*value = prior
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if err := requireProjectDeliverySlotTx(tx, value.UserID, value.ID); err != nil {
			return err
		}
		var timeline model.UnitTimeline
		if err := tx.First(&timeline, "project_id = ? AND unit_id = ? AND revision = ?", value.ProjectID, value.UnitID, value.TimelineRevision).Error; err != nil {
			return ErrProjectRevisionConflict
		}
		value.TimelineJSON = timeline.TimelineJSON
		var snapshot editing.Project
		if err := json.Unmarshal([]byte(timeline.TimelineJSON), &snapshot); err != nil {
			return err
		}
		for _, clip := range snapshot.Clips {
			binding := clip.ProductionSource
			if binding == nil || binding.KeepVersion {
				continue
			}
			var count int64
			if err := tx.Table("shot_approvals a").Joins("JOIN shots s ON s.id = a.shot_id").Where("a.project_id = ? AND a.unit_id = ? AND a.shot_id = ? AND a.artifact_id = ? AND a.revision = ? AND a.shot_revision_id = s.current_revision_id", value.ProjectID, value.UnitID, binding.ShotID, binding.ArtifactID, binding.ApprovalRevision).Count(&count).Error; err != nil {
				return err
			}
			if count != 1 {
				return ErrProjectRevisionConflict
			}
		}
		value.ActiveUser = &value.UserID
		value.CreatedAt = time.Now()
		if err := tx.Create(value).Error; err != nil {
			return err
		}
		var refs []model.ProductionResourceReference
		if err := tx.Where("owner_id = ? AND kind = ?", value.UnitID, "timeline").Find(&refs).Error; err != nil {
			return err
		}
		for i := range refs {
			refs[i].OwnerID = value.ID
			refs[i].Kind = "delivery"
		}
		if len(refs) > 0 {
			return tx.Create(&refs).Error
		}
		return nil
	})
}

func (r *Repository) BindProjectDeliveryTask(userID, id, taskID string) error {
	return r.db.Model(&model.ProjectDelivery{}).Where("id = ? AND user_id = ? AND (task_id = '' OR task_id = ?)", id, userID, taskID).Update("task_id", taskID).Error
}

func (r *Repository) ProjectDeliveryByOperation(userID, operationID string) (*model.ProjectDelivery, error) {
	var row model.ProjectDelivery
	err := r.db.Where("user_id = ? AND operation_id = ?", userID, operationID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &row, err
}

func (r *Repository) ProjectDeliveries(userID, projectID, unitID string) ([]model.ProjectDelivery, error) {
	rows := []model.ProjectDelivery{}
	err := r.db.Where("user_id = ? AND project_id = ? AND unit_id = ?", userID, projectID, unitID).Order("created_at desc").Limit(100).Find(&rows).Error
	return rows, err
}

func (r *Repository) ProjectDeliveryForUser(userID, id string) (model.ProjectDelivery, error) {
	var row model.ProjectDelivery
	err := r.db.First(&row, "user_id = ? AND id = ?", userID, id).Error
	return row, err
}

func (r *Repository) SaveDeliveryOutput(userID, deliveryID, field string, resource *model.Resource) error {
	if field != "video_resource_id" && field != "subtitle_resource_id" && field != "package_resource_id" {
		return gorm.ErrInvalidData
	}
	return r.db.Transaction(func(tx *gorm.DB) error {
		var row model.ProjectDelivery
		if err := tx.First(&row, "id = ? AND user_id = ?", deliveryID, userID).Error; err != nil {
			return err
		}
		if err := tx.Model(&row).Update(field, resource.ID).Error; err != nil {
			return err
		}
		ref := model.ProductionResourceReference{OwnerID: row.ID, ResourceID: resource.ID, Kind: "delivery", UserID: userID, ProjectID: row.ProjectID, UnitID: row.UnitID}
		return tx.Where("owner_id = ? AND resource_id = ? AND kind = ? AND shot_id = ''", row.ID, resource.ID, "delivery").FirstOrCreate(&ref).Error
	})
}

var ErrProjectDeliveryBusy = errors.New("已有其他交付任务正在执行")

func requireProjectDeliverySlotTx(tx *gorm.DB, userID, deliveryID string) error {
	if err := tx.Model(&model.ProjectDelivery{}).Where("user_id = ? AND task_id IN (?)", userID, tx.Model(&model.Task{}).Select("id").Where("status IN ?", []model.TaskStatus{model.TaskStatusSucceeded, model.TaskStatusFailed, model.TaskStatusCancelled})).Update("active_user", nil).Error; err != nil {
		return err
	}
	var active int64
	if err := tx.Model(&model.ProjectDelivery{}).Where("active_user = ? AND id <> ?", userID, deliveryID).Count(&active).Error; err != nil {
		return err
	}
	if active > 0 {
		return ErrProjectDeliveryBusy
	}
	return nil
}

// 活动占位与原任务重新入队共用事务，避免占位被并发创建交付的请求清理。
func resumeProjectDeliveryForTaskTx(tx *gorm.DB, userID string, stored, prepared *model.Task) error {
	input, err := readProductionTaskInput(stored.InputJSON)
	if err != nil {
		return err
	}
	if input.DeliveryID == "" {
		return nil
	}
	if stored.Type != model.TaskTypeTimelineRender || stored.ClientOperationID == nil || *stored.ClientOperationID != "delivery:"+input.DeliveryID || prepared.InputJSON != stored.InputJSON {
		return ErrProjectRevisionConflict
	}
	var row model.ProjectDelivery
	if err := tx.First(&row, "id = ? AND user_id = ? AND project_id = ? AND task_id = ? AND timeline_revision > 0", input.DeliveryID, userID, stored.ProjectID, stored.ID).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrProjectRevisionConflict
	} else if err != nil {
		return err
	}
	if err := requireProjectUnitTx(tx, row.ProjectID, row.UnitID); err != nil {
		return ErrProjectRevisionConflict
	}
	if err := requireProjectDeliverySlotTx(tx, userID, row.ID); err != nil {
		return err
	}
	return tx.Model(&row).Update("active_user", userID).Error
}
