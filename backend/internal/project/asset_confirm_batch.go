package project

import (
	"errors"
	"strings"

	"infinite-canvas/backend/internal/kernel"
	"infinite-canvas/backend/internal/model"
	"infinite-canvas/backend/internal/repository"
)

type ConfirmAssetBatchRequest struct {
	Selection AssetSelection `json:"selection"`
}

type ConfirmAssetBatchItem struct {
	CandidateID string `json:"candidateId"`
	Status      string `json:"status"`
	AssetID     string `json:"assetId,omitempty"`
	Error       string `json:"error,omitempty"`
	Reason      string `json:"reason,omitempty"`
}

type ConfirmAssetBatchResult struct {
	Results               []ConfirmAssetBatchItem `json:"results"`
	ConfirmedCount        int                     `json:"confirmedCount"`
	AlreadyConfirmedCount int                     `json:"alreadyConfirmedCount"`
	FailedCount           int                     `json:"failedCount"`
}

func (s *Service) ConfirmProjectAssetBatch(userID, projectID string, req ConfirmAssetBatchRequest) (ConfirmAssetBatchResult, error) {
	result := ConfirmAssetBatchResult{Results: []ConfirmAssetBatchItem{}}
	ids, err := s.ResolveAssetCandidateSelection(userID, projectID, req.Selection)
	if err != nil {
		return result, err
	}
	return s.confirmProjectAssetCandidateIDs(userID, projectID, ids), nil
}

// ResolveAssetCandidateSelection 只返回冻结标识；客户端重试写入时沿用此清单，避免把后来新增的候选加入原操作。
func (s *Service) ResolveAssetCandidateSelection(userID, projectID string, selection AssetSelection) ([]string, error) {
	if _, err := s.Active(userID, projectID); err != nil {
		return nil, err
	}
	selection, err := normalizeAssetSelection(selection, true)
	if err != nil {
		return nil, err
	}
	ids := selection.IDs
	if selection.Mode == "filter" {
		ids, err = s.repo.SelectPendingProjectAssetCandidateIDs(projectID, repository.ProjectAssetSelectionFilter{
			Category: selection.Filter.Category, Query: selection.Filter.Query,
		}, selection.ExcludedIDs, maxAssetSelection+1)
		if err != nil {
			return nil, err
		}
		if len(ids) > maxAssetSelection {
			return nil, kernel.BadAuthRequest("本次选择超过 2000 项，请缩小筛选范围")
		}
	}
	if ids == nil {
		ids = []string{}
	}
	return ids, nil
}

func (s *Service) confirmProjectAssetCandidateIDs(userID, projectID string, ids []string) ConfirmAssetBatchResult {
	result := ConfirmAssetBatchResult{Results: []ConfirmAssetBatchItem{}}
	// 先固定本次清单，再逐项提交；一项失败不能回滚其他已经成功的确认。
	for _, candidateID := range ids {
		item := ConfirmAssetBatchItem{CandidateID: candidateID, Status: "failed"}
		candidate, readErr := s.repo.ProjectAssetCandidate(projectID, candidateID)
		alreadyConfirmed := readErr == nil && candidate.Status == "confirmed"
		asset, confirmErr := s.ConfirmProjectAssetCandidate(userID, projectID, candidateID, ConfirmProjectAssetCandidateRequest{})
		if confirmErr == nil {
			item.AssetID = asset.ID
			item.Status = "confirmed"
			if alreadyConfirmed {
				item.Status = "already_confirmed"
				result.AlreadyConfirmedCount++
			} else {
				result.ConfirmedCount++
			}
		} else {
			result.FailedCount++
			item.Error, item.Reason = "确认失败，请刷新后重试", "asset_confirmation_failed"
			var appErr *kernel.AppError
			if errors.As(confirmErr, &appErr) {
				item.Error, item.Reason = appErr.Message, string(appErr.Reason)
			} else if IsNotFound(confirmErr) {
				item.Error, item.Reason = "候选已不存在或不属于当前项目", "asset_candidate_not_found"
			}
		}
		result.Results = append(result.Results, item)
	}
	return result
}

func (s *Service) replayConfirmedAssetCandidate(userID, projectID string, candidate *model.ProjectAssetCandidate, targetID string) (AssetSummary, error) {
	if candidate.Status != "confirmed" || candidate.ResolvedAssetID == "" {
		return AssetSummary{}, kernel.BadAuthRequest("资产候选已处理，无法再次确认")
	}
	if targetID = strings.TrimSpace(targetID); targetID != "" && targetID != candidate.ResolvedAssetID {
		return AssetSummary{}, productionError("asset_candidate_target_changed", "此候选已确认到其他资产，请刷新后查看")
	}
	asset, err := s.repo.AssetForUser(userID, candidate.ResolvedAssetID)
	if err != nil {
		return AssetSummary{}, err
	}
	return s.assetSummary(userID, projectID, asset)
}

func (s *Service) recoverAssetCandidateConfirmation(userID, projectID, candidateID, targetID string, originalErr error) (AssetSummary, error) {
	if errors.Is(originalErr, repository.ErrAssetCandidateProcessed) || errors.Is(originalErr, repository.ErrProjectRevisionConflict) {
		candidate, err := s.repo.ProjectAssetCandidate(projectID, candidateID)
		if err == nil && candidate.Status == "confirmed" {
			return s.replayConfirmedAssetCandidate(userID, projectID, candidate, targetID)
		}
	}
	return AssetSummary{}, mapProjectWriteError(originalErr)
}
