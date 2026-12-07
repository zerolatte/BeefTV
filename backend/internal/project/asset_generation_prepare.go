package project

import (
	"encoding/json"
	"errors"
	"strings"

	"infinite-canvas/backend/internal/kernel"
	"infinite-canvas/backend/internal/model"
	"infinite-canvas/backend/internal/repository"
	localtask "infinite-canvas/backend/internal/task"
)

func assetGenerationError(reason, message string) error {
	return &kernel.AppError{Status: 409, Code: 409, Reason: kernel.ErrorReason(reason), Message: message}
}

func assetGenerationPrice(quote *model.CreditQuote) model.AssetGenerationPrice {
	return model.AssetGenerationPrice{QuoteID: quote.ID, RequestHash: quote.RequestHash, PriceID: quote.PriceID, PriceVersion: quote.PriceVersion,
		ModelID: quote.ModelID, UnitCredits: quote.UnitCredits, Units: quote.Units, TotalCredits: quote.TotalCredits,
		ModelUpdatedAt: quote.ModelUpdatedAt, ChannelUpdatedAt: quote.ChannelUpdatedAt, ExpiresAt: quote.ExpiresAt}
}

func decodeAssetGenerationPrice(raw string) (model.AssetGenerationPrice, error) {
	var price model.AssetGenerationPrice
	err := json.Unmarshal([]byte(raw), &price)
	return price, err
}

func (s *Service) CreateAssetGenerationBatch(userID, projectID string, req CreateAssetGenerationBatchRequest) (AssetGenerationBatchView, error) {
	if _, err := s.Active(userID, projectID); err != nil {
		return AssetGenerationBatchView{}, err
	}
	if s.assetGeneration.Quote == nil {
		return AssetGenerationBatchView{}, kernel.NewAppError(503, "资产生成服务尚未启用")
	}
	operation, err := localtask.ClientOperationID(map[string]any{"metadata": map[string]any{"clientOperationId": req.OperationID}})
	if err != nil || operation == "" {
		return AssetGenerationBatchView{}, kernel.BadAuthRequest("批次操作标识无效")
	}
	if len(req.Config) == 0 || containsProductionCredential(req.Config) || containsProductionCredential(req.CapabilityOptions) {
		return AssetGenerationBatchView{}, kernel.BadAuthRequest("请选择已配置的图片模型；批次不接受模型密钥或地址")
	}
	identity, err := json.Marshal(req)
	if err != nil {
		return AssetGenerationBatchView{}, err
	}
	prior, err := s.repo.AssetGenerationBatchByOperation(userID, operation)
	if err != nil {
		return AssetGenerationBatchView{}, err
	}
	if prior != nil {
		if prior.ProjectID != projectID || prior.RequestJSON != string(identity) {
			return AssetGenerationBatchView{}, assetGenerationError("batch_operation_conflict", "批次标识已用于其他生成内容")
		}
		return s.AssetGenerationBatch(userID, projectID, prior.ID)
	}
	assets, err := s.ResolveAssetSelection(userID, projectID, req.Selection)
	if err != nil {
		return AssetGenerationBatchView{}, err
	}
	if len(assets) == 0 {
		return AssetGenerationBatchView{}, kernel.BadAuthRequest("请选择要生成的角色、场景或道具")
	}
	batch := model.AssetGenerationBatch{ID: kernel.NewID(), UserID: userID, ProjectID: projectID, OperationID: operation, RequestJSON: string(identity), State: "awaiting_confirmation", Revision: 1}
	items := make([]model.AssetGenerationBatchItem, 0, len(assets))
	eligibleCount := 0
	for index, asset := range assets {
		item, prepareErr := s.prepareAssetGenerationItem(userID, batch, asset, req, index)
		if prepareErr != nil {
			return AssetGenerationBatchView{}, prepareErr
		}
		if item.State == "pending" {
			eligibleCount++
			price, err := decodeAssetGenerationPrice(item.PriceJSON)
			if err != nil {
				return AssetGenerationBatchView{}, err
			}
			if price.TotalCredits < 0 || price.TotalCredits > 1_000_000_000_000-batch.TotalCredits {
				return AssetGenerationBatchView{}, kernel.BadAuthRequest("批次报价超出支持范围")
			}
			batch.TotalCredits += price.TotalCredits
		}
		items = append(items, item)
	}
	if eligibleCount == 0 {
		batch.State = "completed"
	}
	if err := s.repo.SaveAssetGenerationBatch(&batch, items); err != nil {
		// 并发重复创建只有相同固定请求才可以回读原批次。
		prior, lookupErr := s.repo.AssetGenerationBatchByOperation(userID, operation)
		if lookupErr == nil && prior != nil && prior.ProjectID == projectID && prior.RequestJSON == string(identity) {
			return s.AssetGenerationBatch(userID, projectID, prior.ID)
		}
		return AssetGenerationBatchView{}, err
	}
	return s.AssetGenerationBatch(userID, projectID, batch.ID)
}

func (s *Service) prepareAssetGenerationItem(userID string, batch model.AssetGenerationBatch, asset model.Asset, req CreateAssetGenerationBatchRequest, position int) (model.AssetGenerationBatchItem, error) {
	op := assetVisualOperation(asset.Category)
	ok := op != ""
	item := model.AssetGenerationBatchItem{ID: kernel.NewID(), BatchID: batch.ID, AssetID: asset.ID, AssetTitle: asset.Title, Category: asset.Category, SourceAssetVersionID: asset.PrimaryVersionID, AssetOperation: op, Position: position, State: "pending"}
	item.OperationID = "assetgen:" + item.ID
	if !ok {
		item.State, item.Reason, item.Message = "skipped", "unsupported_category", "该类别不支持设定图生成"
		return item, nil
	}
	if err := s.refreshAssetGenerationReferences(userID, batch.ProjectID, asset.ID); err != nil {
		return item, err
	}
	busy, err := s.repo.AssetGenerationBusy(batch.ProjectID, asset.ID)
	if err != nil {
		return item, err
	}
	if busy {
		item.State, item.Reason, item.Message = "skipped", "asset_generation_in_progress", "已有生成批次或任务，本次跳过"
		return item, nil
	}
	hasImage, err := s.HasPrimaryAssetVisual(asset)
	if err != nil {
		return item, err
	}
	if hasImage && !req.RegenerateExisting {
		item.State, item.Reason, item.Message = "skipped", "already_has_image", "已有图片，本次跳过"
		return item, nil
	}
	input, err := localtask.NormalizeInput(map[string]any{"mode": "image", "config": req.Config, "capabilityOptions": req.CapabilityOptions,
		"metadata": map[string]any{"clientOperationId": item.OperationID, "domainProjectId": batch.ProjectID, "assetId": item.AssetID,
			"sourceAssetVersionId": item.SourceAssetVersionID, "assetOperation": op, "assetGenerationBatchId": batch.ID, "assetGenerationItemId": item.ID}})
	if err != nil {
		return item, err
	}
	config := input["config"].(map[string]any)
	config["count"] = "1"
	// 每项固定一张；清除继承的组图/拆层选项，避免模型能力重建后覆盖固定数量。
	delete(config, "seedreamMode")
	delete(config, "seedreamMaxImages")
	if options, ok := input["capabilityOptions"].(map[string]any); ok {
		for key := range options {
			if strings.TrimSpace(key) == "count" {
				delete(options, key)
			}
		}
	}
	input, err = s.PrepareAssetVisualInput(userID, batch.ProjectID, input)
	if err != nil {
		var public *kernel.AppError
		if errors.As(err, &public) && public.Status < 500 {
			item.State, item.Reason, item.Message = "failed", "asset_definition_invalid", public.Message
			return item, nil
		}
		return item, err
	}
	prompt, _ := input["prompt"].(string)
	command := localtask.CreateRequest{ProjectID: batch.ProjectID, Type: "canvas_image", Operation: op, Prompt: strings.TrimSpace(prompt), Model: req.Model, LogicalModelID: req.LogicalModelID, Input: input}
	command.Input, err = localtask.NormalizeInput(command.Input)
	if err != nil {
		return item, err
	}
	quote, err := s.assetGeneration.Quote(userID, command)
	if err != nil {
		return item, err
	}
	item.RequestHash, err = localtask.ClientOperationHash(command)
	if err != nil {
		return item, err
	}
	if quote.RequestHash != item.RequestHash {
		return item, errors.New("资产报价与冻结请求不一致")
	}
	if quote.Units != 1 {
		return item, assetGenerationError("asset_image_count_invalid", "资产图片每项只生成一张，请重新选择生成参数")
	}
	encoded, err := json.Marshal(command)
	if err != nil {
		return item, err
	}
	item.RequestJSON = string(encoded)
	price, err := json.Marshal(assetGenerationPrice(quote))
	item.PriceJSON = string(price)
	return item, err
}

func (s *Service) freshAssetGenerationQuotes(userID string, items []model.AssetGenerationBatchItem, approved bool) (map[string]string, error) {
	quotes := make(map[string]string)
	for _, item := range items {
		if item.State != "pending" && item.State != "admitting" {
			continue
		}
		var command localtask.CreateRequest
		if err := json.Unmarshal([]byte(item.RequestJSON), &command); err != nil {
			return nil, err
		}
		quote, err := s.assetGeneration.Quote(userID, command)
		if err != nil {
			return nil, err
		}
		if approved {
			price, err := decodeAssetGenerationPrice(item.PriceJSON)
			if err != nil {
				return nil, err
			}
			if !repository.AssetGenerationPriceMatches(price, *quote) {
				return nil, assetGenerationError("price_changed", "剩余项的模型价格或配置已变化，请重新报价并确认")
			}
		}
		encoded, err := json.Marshal(assetGenerationPrice(quote))
		if err != nil {
			return nil, err
		}
		quotes[item.ID] = string(encoded)
	}
	return quotes, nil
}
