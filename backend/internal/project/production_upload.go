package project

import (
	"infinite-canvas/backend/internal/kernel"
	"infinite-canvas/backend/internal/model"
	"time"
)

type UploadCandidateRequest struct {
	ResourceID     string `json:"resourceId"`
	ShotRevisionID string `json:"shotRevisionId"`
}

// 上传只登记候选，必须经过独立人工确认才能定稿。
func (s *Service) RegisterUploadedCandidate(userID, projectID, shotID, kind string, req UploadCandidateRequest) (model.ShotArtifact, error) {
	if _, err := s.Active(userID, projectID); err != nil {
		return model.ShotArtifact{}, err
	}
	if kind != "storyboard" && kind != "action_board" && kind != "video" && kind != "start_frame" && kind != "end_frame" {
		return model.ShotArtifact{}, kernel.BadAuthRequest("不支持的候选类型")
	}
	if req.ResourceID == "" || req.ShotRevisionID == "" {
		return model.ShotArtifact{}, kernel.BadAuthRequest("资源与镜头修订不能为空")
	}
	row := model.ShotArtifact{ID: kernel.NewID(), ProjectID: projectID, ShotID: shotID, RevisionID: req.ShotRevisionID, Type: kind, ResourceID: req.ResourceID, Status: "ready", MetadataJSON: `{"source":"upload"}`, CreatedAt: time.Now(), UpdatedAt: time.Now()}
	err := s.repo.RegisterUploadedCandidate(userID, &row)
	return row, mapProjectWriteError(err)
}
