package repository

import (
	"encoding/json"
	"infinite-canvas/backend/internal/kernel"
	"infinite-canvas/backend/internal/model"
	"strings"
	"time"

	"gorm.io/gorm"
)

type productionTaskIdentity struct {
	ProjectID  string `json:"domainProjectId"`
	UnitID     string `json:"unitId"`
	ShotID     string `json:"shotId"`
	RevisionID string `json:"shotRevisionId"`
	StepID     string `json:"workflowStepId"`
	Type       string `json:"artifactType"`
}

type productionTaskInput struct {
	DeliveryID string                 `json:"deliveryId"`
	Metadata   productionTaskIdentity `json:"metadata"`
}

func readProductionTaskInput(raw string) (productionTaskInput, error) {
	var input productionTaskInput
	if strings.TrimSpace(raw) == "" {
		return input, nil
	}
	if err := json.Unmarshal([]byte(raw), &input); err != nil {
		return input, ErrTaskInputInvalid
	}
	return input, nil
}

func validateProductionShotIdentityTx(tx *gorm.DB, task *model.Task, identity productionTaskIdentity, currentRevision bool) error {
	if identity.ProjectID == "" || identity.ShotID == "" {
		return ErrProjectRevisionConflict
	}
	if currentRevision {
		if _, err := requireActiveProjectTx(tx, task.UserID, identity.ProjectID); err != nil {
			return err
		}
	} else if _, err := ownedProjectTx(tx, task.UserID, identity.ProjectID); err != nil {
		return err
	}
	var shot model.Shot
	if err := tx.First(&shot, "id = ? AND project_id = ? AND unit_id = ?", identity.ShotID, identity.ProjectID, identity.UnitID).Error; err != nil {
		return ErrProjectRevisionConflict
	}
	if identity.RevisionID == "" {
		return nil
	}
	if currentRevision && shot.CurrentRevisionID != identity.RevisionID {
		return ErrProjectRevisionConflict
	}
	if err := tx.First(&model.ShotRevision{}, "id = ? AND shot_id = ?", identity.RevisionID, shot.ID).Error; err != nil {
		return ErrProjectRevisionConflict
	}
	return nil
}

// 原任务重试和取回只校验身份，不重复登记关联；取回允许归档项目及历史镜头版本。
func validateProductionTaskIdentityTx(tx *gorm.DB, task *model.Task, currentRevision bool) error {
	input, err := readProductionTaskInput(task.InputJSON)
	if err != nil {
		return err
	}
	if input.Metadata.ShotID != "" {
		if input.Metadata.RevisionID == "" {
			return ErrProjectRevisionConflict
		}
		if err := validateProductionShotIdentityTx(tx, task, input.Metadata, currentRevision); err != nil {
			return err
		}
	}
	if task.ProjectID == "" {
		return nil
	}
	var links []model.ProductionTaskLink
	if err := tx.Where("task_id = ? AND shot_id <> ''", task.ID).Find(&links).Error; err != nil {
		return err
	}
	for _, link := range links {
		if input.Metadata.ShotID != "" && (link.ProjectID != input.Metadata.ProjectID || link.UnitID != input.Metadata.UnitID || link.ShotID != input.Metadata.ShotID) {
			return ErrProjectRevisionConflict
		}
		identity := productionTaskIdentity{ProjectID: link.ProjectID, UnitID: link.UnitID, ShotID: link.ShotID}
		if err := validateProductionShotIdentityTx(tx, task, identity, currentRevision); err != nil {
			return err
		}
	}
	return nil
}

// 与任务及计费同事务，防止删除或修改镜头与任务入队交错。
func registerProductionAdmissionTx(tx *gorm.DB, task *model.Task) error {
	input, err := readProductionTaskInput(task.InputJSON)
	if err != nil {
		return err
	}
	if input.DeliveryID != "" {
		var delivery model.ProjectDelivery
		if err := tx.First(&delivery, "id = ? AND user_id = ? AND project_id = ? AND active_user = ?", input.DeliveryID, task.UserID, task.ProjectID, task.UserID).Error; err != nil {
			return err
		}
		if task.Type != model.TaskTypeTimelineRender {
			return gorm.ErrInvalidData
		}
	}
	meta := input.Metadata
	if task.ClientOperationID != nil && strings.HasPrefix(*task.ClientOperationID, "production:") {
		var item model.ProductionBatchItem
		err := tx.Table("production_batch_items i").Select("i.*").Joins("JOIN production_batches b ON b.id = i.batch_id").Where("b.user_id = ? AND b.project_id = ? AND b.unit_id = ? AND i.operation_id = ?", task.UserID, meta.ProjectID, meta.UnitID, *task.ClientOperationID).First(&item).Error
		if err != nil {
			return err
		}
		if item.RequestHash == "" || item.RequestHash != task.ClientOperationHash || item.ShotID != meta.ShotID || item.ShotRevisionID != meta.RevisionID {
			return ErrProjectRevisionConflict
		}
	}
	if meta.ShotID == "" || meta.ProjectID == "" {
		return nil
	}
	if meta.RevisionID == "" {
		return ErrProjectRevisionConflict
	}
	if err := validateProductionShotIdentityTx(tx, task, meta, true); err != nil {
		return err
	}
	link := model.ProductionTaskLink{ID: kernel.NewID(), TaskID: task.ID, ProjectID: meta.ProjectID, UnitID: meta.UnitID, ShotID: meta.ShotID, ArtifactType: meta.Type, WorkflowStepID: meta.StepID, CreatedAt: time.Now(), UpdatedAt: time.Now()}
	if task.ProjectID != meta.ProjectID {
		link.CanvasID = task.ProjectID
	}
	return tx.Create(&link).Error
}
