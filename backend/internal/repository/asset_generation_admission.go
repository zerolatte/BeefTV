package repository

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"infinite-canvas/backend/internal/model"
)

func assetGenerationOperation(task *model.Task) bool {
	return task.ClientOperationID != nil && strings.HasPrefix(*task.ClientOperationID, "assetgen:")
}

func assetGenerationItemTx(tx *gorm.DB, task *model.Task) (*model.AssetGenerationBatchItem, error) {
	var item model.AssetGenerationBatchItem
	err := tx.Table("asset_generation_batch_items AS i").Select("i.*").Joins("JOIN asset_generation_batches b ON b.id = i.batch_id").
		Where("b.user_id = ? AND b.project_id = ? AND i.operation_id = ?", task.UserID, task.ProjectID, *task.ClientOperationID).First(&item).Error
	return &item, err
}

func validateAssetGenerationSourceTx(tx *gorm.DB, userID, projectID string, item model.AssetGenerationBatchItem) error {
	var asset model.Asset
	err := tx.Table("assets").Select("assets.*").Joins("JOIN project_asset_links l ON l.asset_id = assets.id").
		Where("assets.id = ? AND assets.user_id = ? AND l.project_id = ?", item.AssetID, userID, projectID).First(&asset).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return assetBatchError("asset_version_changed", "资产已移除，本项未受理")
		}
		return err
	}
	if asset.PrimaryVersionID == "" || asset.PrimaryVersionID != item.SourceAssetVersionID || asset.Category != item.Category {
		return assetBatchError("asset_version_changed", "资产设定或当前版本已变化，请重新准备生成")
	}
	if err := tx.First(&model.AssetVersion{}, "id = ? AND asset_id = ?", item.SourceAssetVersionID, item.AssetID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return assetBatchError("asset_version_changed", "来源资产版本已不存在，本项未受理")
		}
		return err
	}
	return nil
}

// 受理与批次回执同事务；租约、用户确认和来源版本都在实际扣费写入前核对。
func registerAssetGenerationAdmissionTx(tx *gorm.DB, task *model.Task) error {
	if !assetGenerationOperation(task) {
		return nil
	}
	item, err := assetGenerationItemTx(tx, task)
	if err != nil {
		return err
	}
	var batch model.AssetGenerationBatch
	if err := tx.First(&batch, "id = ? AND state = ?", item.BatchID, "running").Error; err != nil {
		return assetBatchError("batch_not_running", "批次已暂停或取消，未新建任务")
	}
	if item.State != "admitting" || task.AdmissionLease == "" || item.LeaseOwner != task.AdmissionLease || item.LeaseExpiresAt == nil || !item.LeaseExpiresAt.After(time.Now()) {
		return assetBatchError("batch_lease_expired", "批次受理租约已失效，将查询原任务后恢复")
	}
	if item.RequestHash == "" || item.RequestHash != task.ClientOperationHash {
		return assetBatchError("batch_operation_conflict", "生成请求与已确认批次不一致")
	}
	if err := validateAssetGenerationSourceTx(tx, task.UserID, task.ProjectID, *item); err != nil {
		return err
	}
	busy, err := assetGenerationBusyTx(tx, task.ProjectID, item.AssetID, item.BatchID)
	if err != nil {
		return err
	}
	if busy {
		return assetBatchError("asset_generation_in_progress", "此资产已有其他生成任务，本项未受理")
	}
	return tx.Model(item).Updates(map[string]any{"state": "admitted", "task_id": task.ID, "reason": "", "message": "", "lease_owner": "", "lease_expires_at": nil, "updated_at": time.Now().UTC()}).Error
}

func validateAssetGenerationQuoteTx(tx *gorm.DB, task *model.Task, quote model.CreditQuote) error {
	if !assetGenerationOperation(task) {
		return nil
	}
	item, err := assetGenerationItemTx(tx, task)
	if err != nil {
		return err
	}
	var approved model.AssetGenerationPrice
	if err := json.Unmarshal([]byte(item.PriceJSON), &approved); err != nil {
		return err
	}
	if !AssetGenerationPriceMatches(approved, quote) {
		return assetBatchError("price_changed", "模型价格或配置已变化，请重新确认剩余项报价")
	}
	return nil
}

func AssetGenerationPriceMatches(approved model.AssetGenerationPrice, quote model.CreditQuote) bool {
	return approved.RequestHash == quote.RequestHash && approved.PriceID == quote.PriceID && approved.PriceVersion == quote.PriceVersion &&
		approved.ModelID == quote.ModelID && approved.UnitCredits == quote.UnitCredits && approved.Units == quote.Units && approved.TotalCredits == quote.TotalCredits &&
		approved.ModelUpdatedAt.Equal(quote.ModelUpdatedAt) && approved.ChannelUpdatedAt.Equal(quote.ChannelUpdatedAt)
}

func requireNoAssetGenerationReferencesTx(tx *gorm.DB, projectID, assetID string) error {
	var count int64
	query := tx.Table("asset_generation_batch_items AS i").Joins("JOIN asset_generation_batches b ON b.id = i.batch_id").
		Where("i.asset_id = ? AND ((i.state IN ? AND b.state IN ?) OR "+assetGenerationTaskReferenceSQL()+")", assetID, []string{"pending", "admitting"}, []string{"awaiting_confirmation", "running", "paused"})
	// 解除项目关联只检查该项目；修改共享资产分类则检查所有项目。
	if projectID != "" {
		query = query.Where("b.project_id = ?", projectID)
	}
	err := query.Count(&count).Error
	if err != nil {
		return err
	}
	if count > 0 {
		return assetBatchError("asset_generation_in_progress", "资产仍有待生成或可取回任务，请先停止未受理项并处理原任务")
	}
	return nil
}

// 读取层只按权威摘要登记同版本释放凭证；任务重试、恢复或更新后凭证自动失效。
// 没有凭证时保留目标引用，不在仓储重新推导 TaskOutcome。
func assetGenerationTaskReferenceSQL() string {
	return `EXISTS (SELECT 1 FROM tasks t WHERE t.id = i.task_id AND (i.release_task_updated_at IS NULL OR i.release_task_updated_at <> t.updated_at OR i.release_task_status <> t.status))`
}
