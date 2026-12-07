package project

import (
	"context"
	"time"

	"infinite-canvas/backend/internal/model"
	localtask "infinite-canvas/backend/internal/task"
)

// AssetGenerationDependencies 只接入现有报价和任务边界，不复制计费或执行器。
type AssetGenerationDependencies struct {
	Quote      func(string, localtask.CreateRequest) (*model.CreditQuote, error)
	CreateTask func(string, localtask.CreateRequest) (*model.Task, error)
	Summary    func(string, string) (localtask.Summary, error)
	RunLoop    func(func(context.Context)) bool
	Draining   func() bool
	AdmitSlot  func(context.Context, string) error
}

func (s *Service) ConfigureAssetGeneration(deps AssetGenerationDependencies) {
	s.assetGeneration = deps
}

type CreateAssetGenerationBatchRequest struct {
	OperationID        string         `json:"operationId"`
	Selection          AssetSelection `json:"selection"`
	Config             map[string]any `json:"config"`
	CapabilityOptions  map[string]any `json:"capabilityOptions,omitempty"`
	Model              string         `json:"model"`
	LogicalModelID     string         `json:"logicalModelId,omitempty"`
	RegenerateExisting bool           `json:"regenerateExisting,omitempty"`
}

type ConfirmAssetGenerationBatchRequest struct {
	Revision int64 `json:"revision"`
}

type AssetGenerationQuote struct {
	UnitCredits  int64     `json:"unitCredits"`
	Units        int64     `json:"units"`
	TotalCredits int64     `json:"totalCredits"`
	PriceVersion int64     `json:"priceVersion"`
	ExpiresAt    time.Time `json:"expiresAt"`
}

type AssetGenerationItemView struct {
	model.AssetGenerationBatchItem
	Quote    *AssetGenerationQuote       `json:"quote,omitempty"`
	Task     *localtask.Summary          `json:"task,omitempty"`
	Delivery *AssetVisualDeliverySummary `json:"delivery,omitempty"`
}

type AssetGenerationBatchView struct {
	model.AssetGenerationBatch
	RemainingCredits int64                     `json:"remainingCredits"`
	Items            []AssetGenerationItemView `json:"items"`
}

type AssetGenerationBatchPage struct {
	Items          []AssetGenerationBatchView `json:"items"`
	ActiveAssetIDs []string                   `json:"activeAssetIds"`
	Total          int64                      `json:"total"`
	Page           int                        `json:"page"`
	PageSize       int                        `json:"pageSize"`
}
