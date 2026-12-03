package project

import (
	"strings"

	"infinite-canvas/backend/internal/kernel"
)

type ReorderProjectUnitShotsRequest struct {
	ShotIDs          []string `json:"shotIds"`
	ExpectedRevision int64    `json:"expectedRevision"`
}

type ReorderProjectUnitShotsResult struct {
	ShotIDs  []string `json:"shotIds"`
	Revision int64    `json:"revision"`
}

func (s *Service) ReorderProjectUnitShots(userID, projectID, unitID string, req ReorderProjectUnitShotsRequest) (ReorderProjectUnitShotsResult, error) {
	if _, err := s.Active(userID, projectID); err != nil {
		return ReorderProjectUnitShotsResult{}, mapShotOrderError(err)
	}
	unitID = strings.TrimSpace(unitID)
	if _, err := s.repo.ProjectUnit(projectID, unitID); err != nil {
		return ReorderProjectUnitShotsResult{}, mapShotOrderError(err)
	}
	if req.ExpectedRevision <= 0 {
		return ReorderProjectUnitShotsResult{}, kernel.BadAuthRequest("请刷新后再调整镜头顺序")
	}
	if len(req.ShotIDs) == 0 {
		return ReorderProjectUnitShotsResult{}, kernel.BadAuthRequest("镜头排序列表不能为空")
	}
	seen := make(map[string]struct{}, len(req.ShotIDs))
	ids := make([]string, 0, len(req.ShotIDs))
	for _, rawID := range req.ShotIDs {
		id := strings.TrimSpace(rawID)
		if id == "" {
			return ReorderProjectUnitShotsResult{}, kernel.BadAuthRequest("镜头排序包含空镜头编号")
		}
		if _, duplicate := seen[id]; duplicate {
			return ReorderProjectUnitShotsResult{}, kernel.BadAuthRequest("镜头排序包含重复镜头")
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	if err := s.repo.ReorderProjectUnitShotsActive(userID, projectID, unitID, ids, req.ExpectedRevision); err != nil {
		return ReorderProjectUnitShotsResult{}, mapShotOrderError(err)
	}
	return ReorderProjectUnitShotsResult{ShotIDs: ids, Revision: req.ExpectedRevision + 1}, nil
}

func mapShotOrderError(err error) error {
	if IsNotFound(err) {
		return kernel.NotFound("找不到当前项目或章节")
	}
	return mapChapterApplyWriteError(err)
}
