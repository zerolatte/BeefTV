package project

import (
	"encoding/json"
	"strings"
	"time"

	"infinite-canvas/backend/internal/editing"
	"infinite-canvas/backend/internal/kernel"
	"infinite-canvas/backend/internal/model"
	"infinite-canvas/backend/internal/repository"
)

type ApproveShotRequest struct {
	ArtifactID       string `json:"artifactId"`
	ShotRevisionID   string `json:"shotRevisionId"`
	ExpectedRevision int64  `json:"expectedRevision"`
}

func (s *Service) ProductionAssetVersions(userID, projectID, assetID string) ([]AssetVersionView, error) {
	if _, err := s.Owned(userID, projectID); err != nil {
		return nil, err
	}
	asset, err := s.repo.AssetForUser(userID, assetID)
	if err != nil {
		return nil, err
	}
	linked, err := s.repo.ProjectAssetLinked(projectID, assetID)
	if err != nil {
		return nil, err
	}
	if !linked {
		return nil, kernel.BadAuthRequest("资产不属于当前项目")
	}
	versions, err := s.repo.AssetVersions(assetID)
	if err != nil {
		return nil, err
	}
	result := make([]AssetVersionView, 0, len(versions))
	for _, version := range versions {
		summary, err := s.assetVersionSummary(version)
		if err != nil {
			return nil, err
		}
		result = append(result, AssetVersionView{AssetVersion: version, Representations: summary.Representations, IsPrimary: asset.PrimaryVersionID == version.ID})
	}
	return result, nil
}

func (s *Service) ApplyShotProjectStyle(userID, projectID, shotID, expected string) error {
	if expected == "" {
		return kernel.BadAuthRequest("镜头修订不能为空")
	}
	return mapProjectWriteError(s.repo.ApplyShotProjectStyle(userID, projectID, shotID, expected))
}

func (s *Service) ApproveShot(userID, projectID, shotID, artifactType string, req ApproveShotRequest) (model.ShotApproval, error) {
	if _, err := s.Active(userID, projectID); err != nil {
		return model.ShotApproval{}, err
	}
	if req.ExpectedRevision < 0 || req.ShotRevisionID == "" {
		return model.ShotApproval{}, kernel.BadAuthRequest("请读取镜头版本后再定稿")
	}
	if artifactType != "storyboard" && artifactType != "action_board" && artifactType != "video" && artifactType != "start_frame" && artifactType != "end_frame" {
		return model.ShotApproval{}, kernel.BadAuthRequest("不支持的定稿类型")
	}
	value := model.ShotApproval{ShotID: shotID, Type: artifactType, ProjectID: projectID, ArtifactID: req.ArtifactID, ShotRevisionID: req.ShotRevisionID, ConfirmedBy: userID, UpdatedAt: time.Now()}
	err := s.repo.SaveShotApproval(userID, &value, req.ExpectedRevision)
	if err == repository.ErrProjectRevisionConflict {
		return value, productionError("approval_revision_conflict", "镜头或定稿版本已变化，请刷新后重新确认")
	}
	return value, mapProjectWriteError(err)
}

type TimelineView struct {
	model.UnitTimeline
	Timeline json.RawMessage `json:"timeline"`
}

type SaveTimelineRequest struct {
	ExpectedRevision int64           `json:"expectedRevision"`
	Timeline         json.RawMessage `json:"timeline"`
}

func (s *Service) GetUnitTimeline(userID, projectID, unitID string) (TimelineView, error) {
	if _, err := s.Owned(userID, projectID); err != nil {
		return TimelineView{}, err
	}
	if _, err := s.repo.ProjectUnit(projectID, unitID); err != nil {
		return TimelineView{}, err
	}
	row, err := s.repo.UnitTimeline(projectID, unitID)
	if err != nil {
		return TimelineView{}, err
	}
	var snapshot json.RawMessage
	if row.TimelineJSON != "" {
		snapshot = json.RawMessage(row.TimelineJSON)
	}
	return TimelineView{UnitTimeline: row, Timeline: snapshot}, nil
}

func (s *Service) SaveUnitTimeline(userID, projectID, unitID string, req SaveTimelineRequest) (TimelineView, error) {
	if _, err := s.Active(userID, projectID); err != nil {
		return TimelineView{}, err
	}
	if _, err := s.repo.ProjectUnit(projectID, unitID); err != nil {
		return TimelineView{}, err
	}
	if req.ExpectedRevision < 0 || len(req.Timeline) == 0 {
		return TimelineView{}, kernel.BadAuthRequest("时间线和版本不能为空")
	}
	var timeline editing.Project
	if err := json.Unmarshal(req.Timeline, &timeline); err != nil {
		return TimelineView{}, kernel.BadAuthRequest("时间线格式无效")
	}
	if timeline.Version != 2 {
		return TimelineView{}, kernel.BadAuthRequest("不支持的时间线版本")
	}
	if _, err := editing.Compile(timeline, nil, editing.Options{}); err != nil && len(timeline.Clips) > 0 {
		return TimelineView{}, kernel.BadAuthRequest(err.Error())
	}
	refs := []model.ProductionResourceReference{}
	seen := map[string]bool{}
	artifacts, err := s.repo.ProjectUnitShotArtifacts(projectID, unitID)
	if err != nil {
		return TimelineView{}, err
	}
	for _, clip := range timeline.Clips {
		if clip.Kind == "subtitle" || clip.Kind == "text" {
			continue
		}
		if clip.DirectMedia == nil || !strings.HasPrefix(clip.DirectMedia.StorageKey, "resource:") {
			return TimelineView{}, kernel.BadAuthRequest("请先将剪辑素材保存到资源库")
		}
		id := strings.TrimPrefix(clip.DirectMedia.StorageKey, "resource:")
		if id == "" {
			return TimelineView{}, kernel.BadAuthRequest("素材资源不能为空")
		}
		resource, err := s.repo.ResourceForUser(userID, id)
		if err != nil {
			return TimelineView{}, err
		}
		if resource.Status != model.ResourceStatusReady || resource.Kind != clip.Kind {
			return TimelineView{}, kernel.BadAuthRequest("素材尚未就绪或类型不匹配")
		}
		if clip.Kind != "image" && resource.DurationMs > 0 && clip.SourceStartMs+clip.DurationMs > resource.DurationMs+editing.DurationToleranceMs {
			return TimelineView{}, kernel.BadAuthRequest("素材时长不足以覆盖片段裁剪范围")
		}
		shotID := ""
		if clip.ProductionSource != nil {
			binding := clip.ProductionSource
			if binding.UnitID != unitID || binding.ResourceID != id {
				return TimelineView{}, kernel.BadAuthRequest("剪辑素材与制作来源不一致")
			}
			valid := false
			for _, artifact := range artifacts {
				if artifact.ID == binding.ArtifactID && artifact.ShotID == binding.ShotID && artifact.RevisionID == binding.ShotRevisionID && artifact.ResourceID == id {
					valid = true
					break
				}
			}
			if !valid {
				return TimelineView{}, kernel.BadAuthRequest("剪辑引用的镜头产物不存在")
			}
			shotID = binding.ShotID
		}
		refKey := id + ":" + shotID
		if !seen[refKey] {
			refs = append(refs, model.ProductionResourceReference{OwnerID: unitID, ResourceID: id, Kind: "timeline", UserID: userID, ProjectID: projectID, UnitID: unitID, ShotID: shotID})
			seen[refKey] = true
		}
	}
	row := model.UnitTimeline{ProjectID: projectID, UnitID: unitID, TimelineJSON: string(req.Timeline)}
	if err := s.repo.SaveUnitTimeline(userID, &row, req.ExpectedRevision, refs); err != nil {
		if err == repository.ErrProjectRevisionConflict {
			return TimelineView{}, productionError("timeline_revision_conflict", "服务端剪辑已更新，本地草稿已保留，请读取后合并")
		}
		return TimelineView{}, mapProjectWriteError(err)
	}
	return TimelineView{UnitTimeline: row, Timeline: req.Timeline}, nil
}
