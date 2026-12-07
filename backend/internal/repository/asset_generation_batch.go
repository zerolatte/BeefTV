package repository

import (
	"encoding/json"
	"errors"
	"time"

	"gorm.io/gorm"
	"infinite-canvas/backend/internal/kernel"
	"infinite-canvas/backend/internal/model"
)

func assetBatchError(reason, message string) error {
	return &kernel.AppError{Status: 409, Code: 409, Reason: kernel.ErrorReason(reason), Message: message}
}

func (r *Repository) AssetGenerationBatchByOperation(userID, operation string) (*model.AssetGenerationBatch, error) {
	var row model.AssetGenerationBatch
	err := r.db.Where("user_id = ? AND operation_id = ?", userID, operation).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &row, err
}

func (r *Repository) AssetGenerationBatch(userID, projectID, id string) (*model.AssetGenerationBatch, error) {
	var row model.AssetGenerationBatch
	err := r.db.Where("id = ? AND user_id = ? AND project_id = ?", id, userID, projectID).First(&row).Error
	return &row, err
}

func (r *Repository) AssetGenerationBatchItems(batchID string) ([]model.AssetGenerationBatchItem, error) {
	rows := []model.AssetGenerationBatchItem{}
	err := r.db.Where("batch_id = ?", batchID).Order("position, id").Find(&rows).Error
	return rows, err
}

func (r *Repository) AssetGenerationBatches(userID, projectID string, page, size int) ([]model.AssetGenerationBatch, int64, error) {
	query := r.db.Model(&model.AssetGenerationBatch{}).Where("user_id = ? AND project_id = ?", userID, projectID)
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := []model.AssetGenerationBatch{}
	err := query.Order("created_at DESC, id DESC").Offset((page - 1) * size).Limit(size).Find(&rows).Error
	return rows, total, err
}

func (r *Repository) SaveAssetGenerationBatch(batch *model.AssetGenerationBatch, items []model.AssetGenerationBatchItem) error {
	return withImmediateTransaction(r.db, func(db *gorm.DB) error {
		tx := r.WithTx(db)
		if _, err := requireActiveProjectTx(tx.db, batch.UserID, batch.ProjectID); err != nil {
			return err
		}
		for index := range items {
			item := &items[index]
			if item.State != "pending" {
				continue
			}
			if err := validateAssetGenerationSourceTx(tx.db, batch.UserID, batch.ProjectID, *item); err != nil {
				return err
			}
			busy, err := assetGenerationBusyTx(tx.db, batch.ProjectID, item.AssetID, batch.ID)
			if err != nil {
				return err
			}
			if busy {
				var price model.AssetGenerationPrice
				if err := json.Unmarshal([]byte(item.PriceJSON), &price); err != nil {
					return err
				}
				batch.TotalCredits -= price.TotalCredits
				item.State, item.Reason, item.Message, item.PriceJSON = "skipped", "asset_generation_in_progress", "已有生成批次或任务，本次跳过", ""
			}
		}
		if err := tx.db.Create(batch).Error; err != nil {
			return err
		}
		if len(items) > 0 {
			return tx.db.Create(&items).Error
		}
		return nil
	})
}

func (r *Repository) AssetGenerationBusy(projectID, assetID string) (bool, error) {
	return assetGenerationBusyTx(r.db, projectID, assetID, "")
}

func assetGenerationBusyTx(tx *gorm.DB, projectID, assetID, exceptBatch string) (bool, error) {
	var count int64
	err := tx.Table("asset_generation_batch_items AS i").Joins("JOIN asset_generation_batches b ON b.id = i.batch_id").
		Where("b.project_id = ? AND i.asset_id = ? AND b.id <> ? AND ((i.state IN ? AND b.state IN ?) OR "+assetGenerationTaskReferenceSQL()+")", projectID, assetID, exceptBatch,
			[]string{"pending", "admitting"}, []string{"awaiting_confirmation", "running", "paused"}).Count(&count).Error
	return count > 0, err
}

// 批次状态与未受理项一起变更，暂停和取消可以阻止尚未提交的租约。
func (r *Repository) MutateAssetGenerationBatch(userID, projectID, id string, fn func(*model.AssetGenerationBatch, []model.AssetGenerationBatchItem, *Repository) error) error {
	return withImmediateTransaction(r.db, func(db *gorm.DB) error {
		tx := r.WithTx(db)
		row, err := tx.AssetGenerationBatch(userID, projectID, id)
		if err != nil {
			return err
		}
		items, err := tx.AssetGenerationBatchItems(id)
		if err != nil {
			return err
		}
		if err := fn(row, items, tx); err != nil {
			return err
		}
		return db.Save(row).Error
	})
}

func (r *Repository) UpdateAssetGenerationItem(item *model.AssetGenerationBatchItem) error {
	return r.db.Save(item).Error
}

func (r *Repository) RunningAssetGenerationBatches(limit int) ([]model.AssetGenerationBatch, error) {
	rows := []model.AssetGenerationBatch{}
	err := r.db.Where("state = ?", "running").Order("updated_at, created_at, id").Limit(limit).Find(&rows).Error
	return rows, err
}

func (r *Repository) ClaimAssetGenerationItem(batchID, owner string, ttl time.Duration) (*model.AssetGenerationBatchItem, error) {
	var item model.AssetGenerationBatchItem
	err := withImmediateTransaction(r.db, func(tx *gorm.DB) error {
		now := time.Now().UTC()
		var batch model.AssetGenerationBatch
		if err := tx.First(&batch, "id = ? AND state = ?", batchID, "running").Error; err != nil {
			return err
		}
		if err := tx.Model(&batch).Update("updated_at", now).Error; err != nil {
			return err
		}
		var leased int64
		if err := tx.Model(&model.AssetGenerationBatchItem{}).Where("batch_id = ? AND state = ? AND lease_expires_at > ?", batchID, "admitting", now).Count(&leased).Error; err != nil {
			return err
		}
		if leased > 0 {
			return nil
		}
		query := tx.Where("batch_id = ? AND (state = ? OR (state = ? AND (lease_expires_at IS NULL OR lease_expires_at <= ?)))", batchID, "pending", "admitting", now)
		result := query.Order("position, id").Limit(1).Find(&item)
		if result.Error != nil || result.RowsAffected == 0 {
			return result.Error
		}
		expires := now.Add(ttl)
		item.State, item.LeaseOwner, item.LeaseExpiresAt = "admitting", owner, &expires
		item.Reason, item.Message = "", ""
		return tx.Save(&item).Error
	})
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && item.ID == "") {
		return nil, nil
	}
	return &item, err
}

func (r *Repository) ReleaseAssetGenerationItem(id, owner, state, reason, message string) error {
	return r.db.Model(&model.AssetGenerationBatchItem{}).Where("id = ? AND state = ? AND lease_owner = ?", id, "admitting", owner).
		Updates(map[string]any{"state": state, "reason": reason, "message": message, "lease_owner": "", "lease_expires_at": nil, "updated_at": time.Now().UTC()}).Error
}

func (r *Repository) RecoverAssetGenerationReceipt(item model.AssetGenerationBatchItem, task model.Task) error {
	if task.ClientOperationID == nil || *task.ClientOperationID != item.OperationID || task.ClientOperationHash != item.RequestHash {
		return assetBatchError("batch_operation_conflict", "原任务与批次快照不一致")
	}
	return r.db.Model(&model.AssetGenerationBatchItem{}).Where("id = ? AND task_id IS NULL", item.ID).
		Updates(map[string]any{"state": "admitted", "task_id": task.ID, "reason": "", "message": "", "lease_owner": "", "lease_expires_at": nil, "updated_at": time.Now().UTC()}).Error
}

func (r *Repository) PauseAssetGenerationBatch(id, reason, message string) error {
	return r.db.Model(&model.AssetGenerationBatch{}).Where("id = ? AND state = ?", id, "running").
		Updates(map[string]any{"state": "paused", "reason": reason, "message": message, "updated_at": time.Now().UTC()}).Error
}
