package model

import "time"

type ProductionBatch struct {
	OperationID string    `json:"operationId" gorm:"uniqueIndex:idx_production_batch_operation,priority:2;size:100"`
	RequestJSON string    `json:"-" gorm:"type:text"`
	ID          string    `json:"id" gorm:"primaryKey;size:36"`
	UserID      string    `json:"-" gorm:"index;uniqueIndex:idx_production_batch_operation,priority:1;size:36"`
	ProjectID   string    `json:"projectId" gorm:"index;size:36"`
	UnitID      string    `json:"unitId" gorm:"index;size:36"`
	Kind        string    `json:"kind" gorm:"size:24"`
	CreatedAt   time.Time `json:"createdAt"`
}

type ProductionBatchItem struct {
	RequestJSON    string `json:"-" gorm:"type:text"`
	RequestHash    string `json:"-" gorm:"size:64"`
	ID             string `json:"id" gorm:"primaryKey;size:36"`
	BatchID        string `json:"batchId" gorm:"index;size:36"`
	ShotID         string `json:"shotId" gorm:"size:36"`
	ShotRevisionID string `json:"shotRevisionId" gorm:"size:36"`
	OperationID    string `json:"operationId" gorm:"uniqueIndex;size:120"`
	TaskID         string `json:"taskId,omitempty" gorm:"-:migration;->"`
	Error          string `json:"error,omitempty" gorm:"type:text"`
}

// ProjectDelivery 冻结本次交付输入；任务状态仍从 Task 读取。
type ProjectDelivery struct {
	ID                 string    `json:"id" gorm:"primaryKey;size:36"`
	UserID             string    `json:"-" gorm:"index;size:36;uniqueIndex:idx_delivery_operation,priority:1"`
	OperationID        string    `json:"operationId" gorm:"size:120;uniqueIndex:idx_delivery_operation,priority:2"`
	ActiveUser         *string   `json:"-" gorm:"uniqueIndex"`
	ProjectID          string    `json:"projectId" gorm:"index;size:36"`
	UnitID             string    `json:"unitId" gorm:"index;size:36"`
	TimelineRevision   int64     `json:"timelineRevision"`
	TimelineJSON       string    `json:"-" gorm:"type:text"`
	TaskID             string    `json:"taskId" gorm:"index;size:36"`
	VideoResourceID    string    `json:"videoResourceId" gorm:"size:36"`
	SubtitleResourceID string    `json:"subtitleResourceId,omitempty" gorm:"size:36"`
	PackageResourceID  string    `json:"packageResourceId" gorm:"size:36"`
	CreatedAt          time.Time `json:"createdAt"`
}

// ShotApproval 是人工定稿的唯一来源；撤销保留修订号，防止旧页面重新覆盖。
type ShotApproval struct {
	ShotID         string    `json:"shotId" gorm:"primaryKey;size:36"`
	Type           string    `json:"type" gorm:"primaryKey;size:40"`
	ProjectID      string    `json:"projectId" gorm:"index;size:36"`
	UnitID         string    `json:"unitId" gorm:"index;size:36"`
	ArtifactID     string    `json:"artifactId" gorm:"index;size:36"`
	ShotRevisionID string    `json:"shotRevisionId" gorm:"size:36"`
	Revision       int64     `json:"revision"`
	ConfirmedBy    string    `json:"confirmedBy" gorm:"size:36"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

// UnitTimeline 保存逐集剪辑。JSON 保留完整编辑信息，修订号只由服务端递增。
type UnitTimeline struct {
	UnitID       string    `json:"unitId" gorm:"primaryKey;size:36"`
	ProjectID    string    `json:"projectId" gorm:"index;size:36"`
	Revision     int64     `json:"revision"`
	TimelineJSON string    `json:"-" gorm:"type:text"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

// ProductionResourceReference 记录剪辑和交付的资源引用，删除检查不解析大 JSON。
type ProductionResourceReference struct {
	OwnerID    string `json:"ownerId" gorm:"primaryKey;size:80"`
	ResourceID string `json:"resourceId" gorm:"primaryKey;size:36"`
	Kind       string `json:"kind" gorm:"primaryKey;size:24"`
	UserID     string `json:"-" gorm:"index;size:36"`
	ProjectID  string `json:"projectId" gorm:"index;size:36"`
	UnitID     string `json:"unitId" gorm:"index;size:36"`
	ShotID     string `json:"shotId,omitempty" gorm:"primaryKey;index;size:36"`
}
