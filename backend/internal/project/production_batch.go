package project

import (
	"encoding/json"
	"infinite-canvas/backend/internal/kernel"
	"infinite-canvas/backend/internal/model"
	"strings"
	"time"
)

type CreateBatchRequest struct {
	OperationID string   `json:"operationId"`
	Kind        string   `json:"kind"`
	ShotIDs     []string `json:"shotIds"`
}
type BatchView struct {
	model.ProductionBatch
	Items []model.ProductionBatchItem `json:"items"`
}

func (s *Service) CreateProductionBatch(userID, projectID, unitID string, req CreateBatchRequest) (BatchView, error) {
	if _, err := s.Active(userID, projectID); err != nil {
		return BatchView{}, err
	}
	if (req.Kind != "image" && req.Kind != "video") || len(req.ShotIDs) == 0 || len(req.ShotIDs) > 200 {
		return BatchView{}, kernel.BadAuthRequest("请选择本集 1 到 200 个镜头及一种生成类型")
	}
	if strings.TrimSpace(req.OperationID) == "" || len(req.OperationID) > 100 {
		return BatchView{}, kernel.BadAuthRequest("批次操作标识不能为空")
	}
	identity, _ := json.Marshal(req)
	prior, err := s.repo.ProductionBatchByOperation(userID, req.OperationID)
	if err != nil {
		return BatchView{}, err
	}
	if prior != nil {
		if prior.ProjectID != projectID || prior.UnitID != unitID || prior.RequestJSON != string(identity) {
			return BatchView{}, productionError("batch_operation_conflict", "批次操作标识已用于其他请求")
		}
		items, err := s.repo.ProductionBatchItems(userID, prior.ID)
		return BatchView{ProductionBatch: *prior, Items: items}, err
	}
	batch := model.ProductionBatch{ID: kernel.NewID(), OperationID: req.OperationID, RequestJSON: string(identity), UserID: userID, ProjectID: projectID, UnitID: unitID, Kind: req.Kind, CreatedAt: time.Now()}
	items := []model.ProductionBatchItem{}
	seen := map[string]bool{}
	for _, id := range req.ShotIDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		shot, err := s.repo.ShotForProject(projectID, id)
		if err != nil {
			return BatchView{}, err
		}
		if shot.UnitID != unitID {
			return BatchView{}, kernel.BadAuthRequest("不能跨集批量生成")
		}
		itemID := kernel.NewID()
		items = append(items, model.ProductionBatchItem{ID: itemID, BatchID: batch.ID, ShotID: id, ShotRevisionID: shot.CurrentRevisionID, OperationID: "production:" + itemID})
	}
	if err := s.repo.SaveProductionBatch(&batch, items); err != nil {
		return BatchView{}, err
	}
	return BatchView{ProductionBatch: batch, Items: items}, nil
}

func (s *Service) ListProductionBatches(userID, projectID, unitID string) ([]BatchView, error) {
	if _, err := s.Owned(userID, projectID); err != nil {
		return nil, err
	}
	rows, err := s.repo.ProductionBatches(userID, projectID, unitID)
	if err != nil {
		return nil, err
	}
	result := []BatchView{}
	for _, row := range rows {
		items, err := s.repo.ProductionBatchItems(userID, row.ID)
		if err != nil {
			return nil, err
		}
		result = append(result, BatchView{ProductionBatch: row, Items: items})
	}
	return result, nil
}

func (s *Service) SyncProductionOutputs(userID, projectID, unitID string) error {
	if _, err := s.Active(userID, projectID); err != nil {
		return err
	}
	if _, err := s.repo.ProjectUnit(projectID, unitID); err != nil {
		return err
	}
	tasks, err := s.repo.ProductionCompletedTasks(userID, projectID, unitID)
	if err != nil {
		return err
	}
	for _, task := range tasks {
		var input map[string]any
		if err := json.Unmarshal([]byte(task.InputJSON), &input); err != nil {
			return err
		}
		meta, _ := input["metadata"].(map[string]any)
		if meta["workflowStepId"] == nil {
			continue
		}
		if err := s.RegisterTaskOutputFromTask(task, task.InputJSON); err != nil {
			return err
		}
	}
	return nil
}
