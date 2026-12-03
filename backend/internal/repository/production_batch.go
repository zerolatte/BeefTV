package repository

import "infinite-canvas/backend/internal/model"
import "gorm.io/gorm"
import "errors"

func (r *Repository) ProductionBatchByOperation(userID, operationID string) (*model.ProductionBatch, error) {
	var row model.ProductionBatch
	err := r.db.Where("user_id = ? AND operation_id = ?", userID, operationID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &row, err
}

func (r *Repository) RecordProductionAdmission(userID, operationID, message string) error {
	return r.db.Model(&model.ProductionBatchItem{}).
		Where("operation_id = ? AND batch_id IN (?)", operationID, r.db.Model(&model.ProductionBatch{}).Select("id").Where("user_id = ?", userID)).
		Update("error", message).Error
}

func (r *Repository) FreezeProductionCommand(userID, projectID, unitID, operationID, shotID, revisionID, command, hash, kind string) (model.ProductionBatchItem, error) {
	var row model.ProductionBatchItem
	err := r.db.Transaction(func(tx *gorm.DB) error {
		if _, err := requireActiveProjectTx(tx, userID, projectID); err != nil {
			return err
		}
		if err := tx.Table("production_batch_items i").Select("i.*").Joins("JOIN production_batches b ON b.id = i.batch_id").Where("b.user_id = ? AND b.project_id = ? AND b.unit_id = ? AND i.operation_id = ? AND b.kind = ?", userID, projectID, unitID, operationID, kind).First(&row).Error; err != nil {
			return err
		}
		if row.RequestJSON != "" {
			return nil
		}
		if row.ShotID != shotID || row.ShotRevisionID != revisionID {
			return ErrProjectRevisionConflict
		}
		result := tx.Model(&model.ProductionBatchItem{}).Where("id = ? AND (request_json IS NULL OR request_json = '')", row.ID).Updates(map[string]any{"request_json": command, "request_hash": hash})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrProjectRevisionConflict
		}
		row.RequestJSON = command
		row.RequestHash = hash
		return nil
	})
	return row, err
}

func (r *Repository) SaveProductionBatch(batch *model.ProductionBatch, items []model.ProductionBatchItem) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if _, err := requireActiveProjectTx(tx, batch.UserID, batch.ProjectID); err != nil {
			return err
		}
		if err := requireProjectUnitTx(tx, batch.ProjectID, batch.UnitID); err != nil {
			return err
		}
		if err := tx.Create(batch).Error; err != nil {
			return err
		}
		return tx.Create(&items).Error
	})
}

func (r *Repository) ProductionBatches(userID, projectID, unitID string) ([]model.ProductionBatch, error) {
	rows := []model.ProductionBatch{}
	err := r.db.Where("user_id = ? AND project_id = ? AND unit_id = ?", userID, projectID, unitID).Order("created_at desc").Limit(30).Find(&rows).Error
	return rows, err
}

func (r *Repository) ProductionBatchItems(userID, batchID string) ([]model.ProductionBatchItem, error) {
	rows := []model.ProductionBatchItem{}
	err := r.db.Table("production_batch_items i").Select("i.*, t.id AS task_id").Joins("JOIN production_batches b ON b.id = i.batch_id").Joins("LEFT JOIN tasks t ON t.user_id = b.user_id AND t.client_operation_id = i.operation_id").Where("b.user_id = ? AND b.id = ?", userID, batchID).Order("i.id").Scan(&rows).Error
	return rows, err
}

func (r *Repository) ProductionCompletedTasks(userID, projectID, unitID string) ([]model.Task, error) {
	rows := []model.Task{}
	err := r.db.Where("user_id = ? AND status = ? AND id IN (?)", userID, model.TaskStatusSucceeded,
		r.db.Model(&model.ProductionTaskLink{}).Select("task_id").Where("project_id = ? AND unit_id = ?", projectID, unitID)).Find(&rows).Error
	return rows, err
}
