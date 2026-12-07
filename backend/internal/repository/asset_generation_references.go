package repository

import (
	"time"

	"infinite-canvas/backend/internal/model"

	"gorm.io/gorm"
)

// 分类属于共享资产本身，所有写入口都必须保留其他项目仍在使用的生成目标。
func requireAssetCategoryChangeAllowedTx(tx *gorm.DB, current model.Asset, next model.AssetCategory) error {
	if current.Category == next {
		return nil
	}
	return requireNoAssetGenerationReferencesTx(tx, "", current.ID)
}

func (r *Repository) ActiveAssetGenerationAssetIDs(userID, projectID string) ([]string, error) {
	ids := []string{}
	err := r.db.Table("asset_generation_batch_items AS i").Distinct("i.asset_id").Joins("JOIN asset_generation_batches b ON b.id = i.batch_id").
		Where("b.user_id = ? AND b.project_id = ? AND ((i.state IN ? AND b.state IN ?) OR "+assetGenerationTaskReferenceSQL()+")", userID, projectID, []string{"pending", "admitting"}, []string{"awaiting_confirmation", "running", "paused"}).
		Order("i.asset_id").Pluck("i.asset_id", &ids).Error
	return ids, err
}

func (r *Repository) AssetGenerationTasksForAsset(userID, projectID, assetID string) ([]model.Task, error) {
	rows := []model.Task{}
	query := r.db.Table("tasks").Select("tasks.*").Joins("JOIN asset_generation_batch_items i ON i.task_id = tasks.id").
		Joins("JOIN asset_generation_batches b ON b.id = i.batch_id").Where("tasks.user_id = ? AND i.asset_id = ?", userID, assetID).
		Where("i.release_task_updated_at IS NULL OR i.release_task_updated_at <> tasks.updated_at OR i.release_task_status <> tasks.status")
	if projectID != "" {
		query = query.Where("b.project_id = ?", projectID)
	}
	err := query.Find(&rows).Error
	return rows, err
}

// 只在读取权威摘要的那个任务版本仍有效时登记凭证；任何重试或恢复更新都会使它失效。
func (r *Repository) ReleaseAssetGenerationTaskReference(userID, taskID string, updatedAt time.Time, status model.TaskStatus) error {
	return r.db.Model(&model.AssetGenerationBatchItem{}).Where("task_id = ? AND EXISTS (SELECT 1 FROM tasks WHERE id = ? AND user_id = ? AND updated_at = ? AND status = ?)", taskID, taskID, userID, updatedAt, status).
		Updates(map[string]any{"release_task_updated_at": updatedAt, "release_task_status": status}).Error
}
