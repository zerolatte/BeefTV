package project

import (
	"time"

	"infinite-canvas/backend/internal/kernel"
	"infinite-canvas/backend/internal/model"
	"infinite-canvas/backend/internal/repository"
)

func (s *Service) AssetGenerationBatch(userID, projectID, id string) (AssetGenerationBatchView, error) {
	if _, err := s.Owned(userID, projectID); err != nil {
		return AssetGenerationBatchView{}, err
	}
	batch, err := s.repo.AssetGenerationBatch(userID, projectID, id)
	if err != nil {
		return AssetGenerationBatchView{}, err
	}
	return s.assetGenerationView(*batch)
}

func (s *Service) ListAssetGenerationBatches(userID, projectID string, page, size int) (AssetGenerationBatchPage, error) {
	result := AssetGenerationBatchPage{Items: []AssetGenerationBatchView{}, Page: page, PageSize: size}
	if page < 1 || size < 1 || size > 50 {
		return result, kernel.BadAuthRequest("批次分页参数无效")
	}
	if _, err := s.Owned(userID, projectID); err != nil {
		return result, err
	}
	rows, total, err := s.repo.AssetGenerationBatches(userID, projectID, page, size)
	if err != nil {
		return result, err
	}
	result.Total = total
	for _, row := range rows {
		view, err := s.assetGenerationView(row)
		if err != nil {
			return result, err
		}
		result.Items = append(result.Items, view)
	}
	result.ActiveAssetIDs, err = s.repo.ActiveAssetGenerationAssetIDs(userID, projectID)
	if err != nil {
		return result, err
	}
	for _, assetID := range result.ActiveAssetIDs {
		if err := s.refreshAssetGenerationReferences(userID, projectID, assetID); err != nil {
			return result, err
		}
	}
	result.ActiveAssetIDs, err = s.repo.ActiveAssetGenerationAssetIDs(userID, projectID)
	if err != nil {
		return result, err
	}
	return result, nil
}

func (s *Service) assetGenerationView(batch model.AssetGenerationBatch) (AssetGenerationBatchView, error) {
	view := AssetGenerationBatchView{AssetGenerationBatch: batch, Items: []AssetGenerationItemView{}}
	items, err := s.repo.AssetGenerationBatchItems(batch.ID)
	if err != nil {
		return view, err
	}
	for _, item := range items {
		entry := AssetGenerationItemView{AssetGenerationBatchItem: item}
		if item.PriceJSON != "" {
			price, err := decodeAssetGenerationPrice(item.PriceJSON)
			if err != nil {
				return view, err
			}
			entry.Quote = &AssetGenerationQuote{UnitCredits: price.UnitCredits, Units: price.Units, TotalCredits: price.TotalCredits, PriceVersion: price.PriceVersion, ExpiresAt: price.ExpiresAt}
			if item.State == "pending" || item.State == "admitting" {
				view.RemainingCredits += price.TotalCredits
			}
		}
		if item.TaskID != nil && s.assetGeneration.Summary != nil {
			summary, err := s.assetGeneration.Summary(batch.UserID, *item.TaskID)
			if err != nil {
				return view, err
			}
			entry.Task = &summary
			entry.Delivery, err = s.AssetVisualDelivery(batch.UserID, batch.ProjectID, item.AssetID, *item.TaskID)
			if err != nil {
				return view, err
			}
		}
		view.Items = append(view.Items, entry)
	}
	return view, nil
}

func (s *Service) ConfirmAssetGenerationBatch(userID, projectID, id string, req ConfirmAssetGenerationBatchRequest) (AssetGenerationBatchView, error) {
	if _, err := s.Active(userID, projectID); err != nil {
		return AssetGenerationBatchView{}, err
	}
	batch, err := s.repo.AssetGenerationBatch(userID, projectID, id)
	if err != nil {
		return AssetGenerationBatchView{}, err
	}
	if batch.Revision != req.Revision {
		return AssetGenerationBatchView{}, assetGenerationError("batch_revision_changed", "批次报价已更新，请重新确认")
	}
	if batch.State == "running" || batch.State == "completed" {
		return s.assetGenerationView(*batch)
	}
	if batch.State != "awaiting_confirmation" && batch.State != "paused" {
		return AssetGenerationBatchView{}, assetGenerationError("batch_not_confirmable", "该批次已停止，不能继续提交")
	}
	items, err := s.repo.AssetGenerationBatchItems(id)
	if err != nil {
		return AssetGenerationBatchView{}, err
	}
	for _, item := range items {
		if item.State != "pending" && item.State != "admitting" {
			continue
		}
		price, err := decodeAssetGenerationPrice(item.PriceJSON)
		if err != nil {
			return AssetGenerationBatchView{}, err
		}
		if !price.ExpiresAt.After(time.Now()) {
			return AssetGenerationBatchView{}, assetGenerationError("quote_expired", "批次报价已过期，请重新报价并确认")
		}
	}
	quotes, err := s.freshAssetGenerationQuotes(userID, items, true)
	if err != nil {
		return AssetGenerationBatchView{}, err
	}
	err = s.repo.MutateAssetGenerationBatch(userID, projectID, id, func(row *model.AssetGenerationBatch, current []model.AssetGenerationBatchItem, tx *repository.Repository) error {
		if row.Revision != req.Revision {
			return assetGenerationError("batch_revision_changed", "批次报价已更新，请重新确认")
		}
		if row.State == "running" || row.State == "completed" {
			return nil
		}
		if row.State != "awaiting_confirmation" && row.State != "paused" {
			return assetGenerationError("batch_not_confirmable", "批次已停止")
		}
		for i := range current {
			item := &current[i]
			if item.State != "pending" && item.State != "admitting" {
				continue
			}
			quote, exists := quotes[item.ID]
			if !exists {
				return assetGenerationError("batch_revision_changed", "批次条目已变化，请重新确认")
			}
			item.PriceJSON, item.State, item.LeaseOwner, item.LeaseExpiresAt = quote, "pending", "", nil
			item.Reason, item.Message = "", ""
			if err := tx.UpdateAssetGenerationItem(item); err != nil {
				return err
			}
		}
		row.State, row.Reason, row.Message = "running", "", ""
		return nil
	})
	if err != nil {
		return AssetGenerationBatchView{}, err
	}
	return s.AssetGenerationBatch(userID, projectID, id)
}

func (s *Service) RequoteAssetGenerationBatch(userID, projectID, id string) (AssetGenerationBatchView, error) {
	if _, err := s.Active(userID, projectID); err != nil {
		return AssetGenerationBatchView{}, err
	}
	batch, err := s.repo.AssetGenerationBatch(userID, projectID, id)
	if err != nil {
		return AssetGenerationBatchView{}, err
	}
	if batch.State != "paused" && batch.State != "awaiting_confirmation" {
		return AssetGenerationBatchView{}, assetGenerationError("batch_not_requotable", "只有待确认或暂停的批次可以重新报价")
	}
	items, err := s.repo.AssetGenerationBatchItems(id)
	if err != nil {
		return AssetGenerationBatchView{}, err
	}
	quotes, err := s.freshAssetGenerationQuotes(userID, items, false)
	if err != nil {
		return AssetGenerationBatchView{}, err
	}
	err = s.repo.MutateAssetGenerationBatch(userID, projectID, id, func(row *model.AssetGenerationBatch, current []model.AssetGenerationBatchItem, tx *repository.Repository) error {
		if row.Revision != batch.Revision || (row.State != "paused" && row.State != "awaiting_confirmation") {
			return assetGenerationError("batch_revision_changed", "批次状态已变化，请重新加载")
		}
		var total int64
		for i := range current {
			item := &current[i]
			if quote, exists := quotes[item.ID]; exists {
				item.PriceJSON, item.State, item.LeaseOwner, item.LeaseExpiresAt = quote, "pending", "", nil
				item.Reason, item.Message = "", ""
				if err := tx.UpdateAssetGenerationItem(item); err != nil {
					return err
				}
			}
			if item.PriceJSON != "" && item.State != "cancelled" {
				price, err := decodeAssetGenerationPrice(item.PriceJSON)
				if err != nil {
					return err
				}
				if price.TotalCredits < 0 || price.TotalCredits > 1_000_000_000_000-total {
					return kernel.BadAuthRequest("批次报价超出支持范围")
				}
				total += price.TotalCredits
			}
		}
		row.State, row.Reason, row.Message = "awaiting_confirmation", "", ""
		row.Revision++
		row.TotalCredits = total
		return nil
	})
	if err != nil {
		return AssetGenerationBatchView{}, err
	}
	return s.AssetGenerationBatch(userID, projectID, id)
}

func (s *Service) CancelAssetGenerationBatch(userID, projectID, id string) (AssetGenerationBatchView, error) {
	if _, err := s.Owned(userID, projectID); err != nil {
		return AssetGenerationBatchView{}, err
	}
	err := s.repo.MutateAssetGenerationBatch(userID, projectID, id, func(row *model.AssetGenerationBatch, items []model.AssetGenerationBatchItem, tx *repository.Repository) error {
		if row.State == "completed" || row.State == "cancelled" {
			return nil
		}
		for i := range items {
			item := &items[i]
			if item.TaskID != nil || (item.State != "pending" && item.State != "admitting") {
				continue
			}
			item.State, item.LeaseOwner, item.LeaseExpiresAt = "cancelled", "", nil
			item.Reason, item.Message = "batch_cancelled", "已停止未受理项"
			if err := tx.UpdateAssetGenerationItem(item); err != nil {
				return err
			}
		}
		row.State, row.Reason, row.Message = "cancelled", "batch_cancelled", "已停止未受理项，已受理任务继续执行"
		row.UpdatedAt = time.Now().UTC()
		return nil
	})
	if err != nil {
		return AssetGenerationBatchView{}, err
	}
	return s.AssetGenerationBatch(userID, projectID, id)
}
