package project

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"time"

	"infinite-canvas/backend/internal/kernel"
	"infinite-canvas/backend/internal/model"
	"infinite-canvas/backend/internal/repository"
	localtask "infinite-canvas/backend/internal/task"
)

func (s *Service) StartAssetGenerationScheduler(ctx context.Context) {
	deps := s.assetGeneration
	if deps.RunLoop == nil || deps.CreateTask == nil || deps.Quote == nil || !s.assetGenerationLoop.CompareAndSwap(false, true) {
		return
	}
	if !deps.RunLoop(func(workerCtx context.Context) {
		defer s.assetGenerationLoop.Store(false)
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			if err := s.AdvanceAssetGenerationBatches(workerCtx); err != nil {
				log.Print("资产批次调度暂未完成，将自动重试")
			}
			select {
			case <-ctx.Done():
				return
			case <-workerCtx.Done():
				return
			case <-ticker.C:
			}
		}
	}) {
		s.assetGenerationLoop.Store(false)
	}
}

// 每轮每批只受理一项，让其他批次及用户手动提交有机会进入现有队列。
func (s *Service) AdvanceAssetGenerationBatches(ctx context.Context) error {
	if ctx.Err() != nil || (s.assetGeneration.Draining != nil && s.assetGeneration.Draining()) {
		return nil
	}
	rows, err := s.repo.RunningAssetGenerationBatches(50)
	if err != nil {
		return err
	}
	var first error
	for _, batch := range rows {
		if ctx.Err() != nil {
			break
		}
		if err := s.advanceAssetGenerationBatch(batch); err != nil && first == nil {
			first = err
		}
	}
	return first
}

func (s *Service) advanceAssetGenerationBatch(batch model.AssetGenerationBatch) error {
	owner := kernel.NewID()
	item, err := s.repo.ClaimAssetGenerationItem(batch.ID, owner, 90*time.Second)
	if err != nil {
		return err
	}
	if item == nil {
		return s.completeAssetGenerationBatch(batch)
	}
	existing, err := s.repo.TaskByClientOperation(batch.UserID, item.OperationID)
	if err != nil {
		return err
	}
	if existing != nil {
		return s.repo.RecoverAssetGenerationReceipt(*item, *existing)
	}
	if s.assetGeneration.AdmitSlot != nil {
		if err := s.assetGeneration.AdmitSlot(context.Background(), batch.UserID); err != nil {
			return s.failAssetGenerationAdmission(batch, *item, owner, err)
		}
	}
	var command localtask.CreateRequest
	if err := json.Unmarshal([]byte(item.RequestJSON), &command); err != nil {
		return s.failAssetGenerationAdmission(batch, *item, owner, err)
	}
	quote, err := s.assetGeneration.Quote(batch.UserID, command)
	if err != nil {
		return s.failAssetGenerationAdmission(batch, *item, owner, err)
	}
	price, err := decodeAssetGenerationPrice(item.PriceJSON)
	if err != nil {
		return s.failAssetGenerationAdmission(batch, *item, owner, err)
	}
	if !repository.AssetGenerationPriceMatches(price, *quote) {
		return s.failAssetGenerationAdmission(batch, *item, owner, assetGenerationError("price_changed", "模型价格或配置已变化，请重新确认剩余项报价"))
	}
	command.QuoteID, command.AdmissionLease = quote.ID, owner
	_, err = s.assetGeneration.CreateTask(batch.UserID, command)
	if err != nil {
		// 写入成功但响应投影失败时先查原操作，不能凭报错再建任务。
		prior, lookupErr := s.repo.TaskByClientOperation(batch.UserID, item.OperationID)
		if lookupErr == nil && prior != nil {
			return s.repo.RecoverAssetGenerationReceipt(*item, *prior)
		}
		return s.failAssetGenerationAdmission(batch, *item, owner, err)
	}
	created, err := s.repo.TaskByClientOperation(batch.UserID, item.OperationID)
	if err != nil {
		return err
	}
	if created == nil {
		return errors.New("批次受理后未找到原任务")
	}
	return s.repo.RecoverAssetGenerationReceipt(*item, *created)
}

func (s *Service) failAssetGenerationAdmission(batch model.AssetGenerationBatch, item model.AssetGenerationBatchItem, owner string, cause error) error {
	reason, message := "admission_temporarily_unavailable", "暂时无法受理，后台将查询原任务后重试"
	var public *kernel.AppError
	if errors.As(cause, &public) {
		reason = string(public.Reason)
		if public.Status < 500 {
			message = public.Message
		}
	}
	if reason == "asset_version_changed" || reason == "asset_generation_in_progress" || (public != nil && public.Status == 404) {
		return s.repo.ReleaseAssetGenerationItem(item.ID, owner, "failed", reason, message)
	}
	if reason == "active_task_limit" || reason == "quote_expired" || reason == "batch_lease_expired" || reason == "batch_not_running" || (public != nil && (public.Status >= 500 || public.Retryable)) || public == nil {
		return s.repo.ReleaseAssetGenerationItem(item.ID, owner, "pending", reason, message)
	}
	if err := s.repo.ReleaseAssetGenerationItem(item.ID, owner, "pending", reason, message); err != nil {
		return err
	}
	return s.repo.PauseAssetGenerationBatch(batch.ID, reason, message)
}

func (s *Service) AssetGenerationActiveTaskCount(userID string) (int64, error) {
	return s.repo.ActiveTaskCountForUser(userID)
}

func (s *Service) completeAssetGenerationBatch(batch model.AssetGenerationBatch) error {
	view, err := s.assetGenerationView(batch)
	if err != nil {
		return err
	}
	for _, item := range view.Items {
		if item.State == "pending" || item.State == "admitting" {
			return nil
		}
		if item.TaskID == nil {
			continue
		}
		if item.Task == nil || item.Task.Outcome == nil {
			return nil
		}
		if phase := item.Task.Outcome.Phase; phase != "ready" && phase != "failed" {
			return nil
		}
	}
	return s.repo.MutateAssetGenerationBatch(batch.UserID, batch.ProjectID, batch.ID, func(row *model.AssetGenerationBatch, _ []model.AssetGenerationBatchItem, _ *repository.Repository) error {
		if row.State == "running" {
			row.State, row.Reason, row.Message = "completed", "", ""
		}
		return nil
	})
}
