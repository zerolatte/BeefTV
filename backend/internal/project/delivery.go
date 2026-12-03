package project

import (
	"encoding/json"
	"infinite-canvas/backend/internal/editing"
	"infinite-canvas/backend/internal/kernel"
	"infinite-canvas/backend/internal/model"
	localtask "infinite-canvas/backend/internal/task"
	"strings"
)

type DeliveryTaskCreator interface {
	CreateTimelineRenderTask(string, localtask.TimelineRenderCreateRequest) (*model.Task, error)
}

type DeliveryTaskRestarter interface {
	RetryDeliveryTask(string, string, string) (*model.Task, error)
}

func (s *Service) RetryDelivery(userID, projectID, unitID, id string, tasks DeliveryTaskRestarter) (*model.Task, error) {
	if _, err := s.Active(userID, projectID); err != nil {
		return nil, err
	}
	row, err := s.repo.ProjectDeliveryForUser(userID, id)
	if err != nil {
		if IsNotFound(err) {
			return nil, kernel.NotFound("找不到当前交付")
		}
		return nil, err
	}
	if row.ProjectID != projectID || row.UnitID != unitID {
		return nil, kernel.NotFound("找不到当前交付")
	}
	if row.TaskID == "" {
		return nil, kernel.BadAuthRequest("交付尚未受理，请继续原交付操作")
	}
	return tasks.RetryDeliveryTask(userID, row.TaskID, row.ID)
}

type CreateDeliveryRequest struct {
	OperationID      string `json:"operationId"`
	TimelineRevision int64  `json:"timelineRevision"`
}
type DeliveryView struct {
	model.ProjectDelivery
	Task *model.Task `json:"task,omitempty"`
}

func (s *Service) ListDeliveries(userID, projectID, unitID string) ([]DeliveryView, error) {
	if _, err := s.Owned(userID, projectID); err != nil {
		return nil, err
	}
	rows, err := s.repo.ProjectDeliveries(userID, projectID, unitID)
	if err != nil {
		return nil, err
	}
	result := make([]DeliveryView, 0, len(rows))
	for _, row := range rows {
		result = append(result, DeliveryView{ProjectDelivery: row})
	}
	return result, nil
}

func (s *Service) CreateDelivery(userID, projectID, unitID string, req CreateDeliveryRequest, tasks DeliveryTaskCreator) (DeliveryView, error) {
	if _, err := s.Active(userID, projectID); err != nil {
		return DeliveryView{}, err
	}
	if strings.TrimSpace(req.OperationID) == "" || len(req.OperationID) > 100 || req.TimelineRevision < 1 {
		return DeliveryView{}, kernel.BadAuthRequest("请先保存剪辑，再创建交付")
	}
	prior, err := s.repo.ProjectDeliveryByOperation(userID, req.OperationID)
	if err != nil {
		return DeliveryView{}, err
	}
	if prior != nil {
		if prior.ProjectID != projectID || prior.UnitID != unitID || prior.TimelineRevision != req.TimelineRevision {
			return DeliveryView{}, productionError("delivery_operation_conflict", "交付操作已绑定其他版本")
		}
		return s.submitFrozenDelivery(userID, *prior, tasks)
	}
	saved, err := s.GetUnitTimeline(userID, projectID, unitID)
	if err != nil {
		return DeliveryView{}, err
	}
	if saved.Revision != req.TimelineRevision {
		return DeliveryView{}, productionError("timeline_revision_conflict", "剪辑版本已变化，请刷新确认后交付")
	}
	var timeline editing.Project
	if err := json.Unmarshal(saved.Timeline, &timeline); err != nil {
		return DeliveryView{}, err
	}
	plan, err := editing.Compile(timeline, nil, editing.Options{})
	if err != nil || !plan.HasMedia() {
		return DeliveryView{}, kernel.BadAuthRequest("剪辑中没有可交付媒体")
	}
	artifacts, err := s.repo.ProjectUnitShotArtifacts(projectID, unitID)
	if err != nil {
		return DeliveryView{}, err
	}
	for _, clip := range timeline.Clips {
		if clip.ProductionSource == nil {
			continue
		}
		binding := clip.ProductionSource
		if binding.KeepVersion {
			continue
		}
		valid := false
		for _, artifact := range artifacts {
			if artifact.ID == binding.ArtifactID && artifact.Selected && !artifact.NeedsReview && artifact.ApprovalRevision == binding.ApprovalRevision {
				valid = true
				break
			}
		}
		if !valid {
			return DeliveryView{}, kernel.BadAuthRequest("剪辑包含待复核或旧定稿，请同步镜头或明确确认保留版本")
		}
	}
	row := model.ProjectDelivery{ID: kernel.NewID(), UserID: userID, ProjectID: projectID, UnitID: unitID, OperationID: req.OperationID, TimelineRevision: req.TimelineRevision}
	if err := s.repo.ReserveProjectDelivery(&row); err != nil {
		return DeliveryView{}, mapProjectWriteError(err)
	}
	return s.submitFrozenDelivery(userID, row, tasks)
}

func (s *Service) submitFrozenDelivery(userID string, row model.ProjectDelivery, tasks DeliveryTaskCreator) (DeliveryView, error) {
	var timeline editing.Project
	// 原操作重放始终使用冻结快照，不采用后来保存的剪辑。
	if err := json.Unmarshal([]byte(row.TimelineJSON), &timeline); err != nil {
		return DeliveryView{}, err
	}
	task, err := tasks.CreateTimelineRenderTask(userID, localtask.TimelineRenderCreateRequest{ProjectID: row.ProjectID, Timeline: timeline, DeliveryID: row.ID, ClientOperationID: "delivery:" + row.ID})
	if err != nil {
		return DeliveryView{ProjectDelivery: row}, err
	}
	if err := s.repo.BindProjectDeliveryTask(userID, row.ID, task.ID); err != nil {
		return DeliveryView{}, err
	}
	row.TaskID = task.ID
	return DeliveryView{ProjectDelivery: row, Task: task}, nil
}
