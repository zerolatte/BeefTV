package model

import "time"

// AssetGenerationBatch 保存用户确认的固定范围；费用仍按每个任务受理时预占。
type AssetGenerationBatch struct {
	ID           string    `json:"id" gorm:"primaryKey;size:36"`
	UserID       string    `json:"-" gorm:"size:36;index;uniqueIndex:idx_asset_batch_operation,priority:1"`
	ProjectID    string    `json:"projectId" gorm:"size:36;index"`
	OperationID  string    `json:"operationId" gorm:"size:128;uniqueIndex:idx_asset_batch_operation,priority:2"`
	RequestJSON  string    `json:"-" gorm:"type:text"`
	State        string    `json:"state" gorm:"size:32;index"`
	Reason       string    `json:"reason,omitempty" gorm:"size:80"`
	Message      string    `json:"message,omitempty" gorm:"size:500"`
	Revision     int64     `json:"revision"`
	TotalCredits int64     `json:"totalCredits"`
	CreatedAt    time.Time `json:"createdAt" gorm:"index"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

type AssetGenerationBatchItem struct {
	ID                   string        `json:"id" gorm:"primaryKey;size:36"`
	BatchID              string        `json:"-" gorm:"size:36;index;uniqueIndex:idx_asset_batch_asset,priority:1"`
	AssetID              string        `json:"assetId" gorm:"size:80;index;uniqueIndex:idx_asset_batch_asset,priority:2"`
	AssetTitle           string        `json:"assetTitle" gorm:"size:255"`
	Category             AssetCategory `json:"category" gorm:"size:32"`
	SourceAssetVersionID string        `json:"sourceAssetVersionId" gorm:"size:36;index"`
	AssetOperation       string        `json:"assetOperation" gorm:"size:64"`
	OperationID          string        `json:"operationId" gorm:"size:128;uniqueIndex"`
	Position             int           `json:"-"`
	State                string        `json:"state" gorm:"size:32;index"`
	Reason               string        `json:"reason,omitempty" gorm:"size:80"`
	Message              string        `json:"message,omitempty" gorm:"size:500"`
	RequestJSON          string        `json:"-" gorm:"type:text"`
	RequestHash          string        `json:"-" gorm:"size:64"`
	PriceJSON            string        `json:"-" gorm:"type:text"`
	TaskID               *string       `json:"taskId,omitempty" gorm:"size:36;uniqueIndex"`
	LeaseOwner           string        `json:"-" gorm:"size:80"`
	LeaseExpiresAt       *time.Time    `json:"-" gorm:"index"`
	// ReleaseTaskUpdatedAt 仅是权威任务摘要的同版本引用检查凭证，不是第二份任务状态。
	ReleaseTaskUpdatedAt *time.Time `json:"-"`
	ReleaseTaskStatus    TaskStatus `json:"-" gorm:"size:24"`
	CreatedAt            time.Time  `json:"createdAt"`
	UpdatedAt            time.Time  `json:"updatedAt"`
}

// AssetGenerationPrice 是已确认报价的私有快照，不承载余额或结算状态。
type AssetGenerationPrice struct {
	QuoteID          string
	RequestHash      string
	PriceID          string
	PriceVersion     int64
	ModelID          string
	UnitCredits      int64
	Units            int64
	TotalCredits     int64
	ModelUpdatedAt   time.Time
	ChannelUpdatedAt time.Time
	ExpiresAt        time.Time
}
