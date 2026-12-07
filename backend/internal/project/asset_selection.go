package project

import (
	"strings"

	"infinite-canvas/backend/internal/kernel"
	"infinite-canvas/backend/internal/model"
	"infinite-canvas/backend/internal/repository"
)

const maxAssetSelection = 2000

type AssetSelectionFilter struct {
	Category string  `json:"category,omitempty"`
	FolderID *string `json:"folderId,omitempty"`
	Query    string  `json:"query,omitempty"`
}

type AssetSelection struct {
	Mode        string               `json:"mode"`
	IDs         []string             `json:"ids,omitempty"`
	Filter      AssetSelectionFilter `json:"filter,omitempty"`
	ExcludedIDs []string             `json:"excludedIds,omitempty"`
}

func normalizeAssetSelection(selection AssetSelection, candidates bool) (AssetSelection, error) {
	if selection.Mode != "ids" && selection.Mode != "filter" {
		return selection, kernel.BadAuthRequest("请选择明确条目或当前筛选结果")
	}
	selection.Filter.Category = strings.TrimSpace(selection.Filter.Category)
	selection.Filter.Query = strings.TrimSpace(selection.Filter.Query)
	if selection.Filter.Category != "" && !validAssetCategory(model.AssetCategory(selection.Filter.Category)) {
		return selection, kernel.BadAuthRequest("资产分类无效")
	}
	if len(selection.Filter.Query) > 500 || len(selection.IDs) > maxAssetSelection || len(selection.ExcludedIDs) > maxAssetSelection {
		return selection, kernel.BadAuthRequest("本次选择过多，请缩小筛选范围（每批最多 2000 项）")
	}
	if candidates && selection.Filter.FolderID != nil {
		return selection, kernel.BadAuthRequest("待确认资产不支持目录筛选")
	}
	if selection.Mode == "ids" {
		if len(selection.IDs) == 0 || len(selection.ExcludedIDs) != 0 {
			return selection, kernel.BadAuthRequest("请先选择资产，明确选择不接受排除条目")
		}
		selection.Filter = AssetSelectionFilter{}
	} else if len(selection.IDs) != 0 {
		return selection, kernel.BadAuthRequest("全部筛选选择不能同时传入条目列表")
	} else {
		selection.IDs = nil
	}
	var err error
	selection.IDs, err = uniqueAssetSelectionIDs(selection.IDs)
	if err != nil {
		return selection, err
	}
	selection.ExcludedIDs, err = uniqueAssetSelectionIDs(selection.ExcludedIDs)
	return selection, err
}

func uniqueAssetSelectionIDs(ids []string) ([]string, error) {
	if ids == nil {
		return nil, nil
	}
	result := make([]string, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" || len(id) > 80 {
			return nil, kernel.BadAuthRequest("资产标识无效")
		}
		if !seen[id] {
			seen[id] = true
			result = append(result, id)
		}
	}
	return result, nil
}

// ResolveAssetSelection 在服务端一次解析并冻结目标；不存在或不属于项目的明确选择不能静默遗漏。
func (s *Service) ResolveAssetSelection(userID, projectID string, selection AssetSelection) ([]model.Asset, error) {
	if _, err := s.Active(userID, projectID); err != nil {
		return nil, err
	}
	selection, err := normalizeAssetSelection(selection, false)
	if err != nil {
		return nil, err
	}
	filter := repository.ProjectAssetSelectionFilter{Category: selection.Filter.Category, FolderID: selection.Filter.FolderID, Query: selection.Filter.Query}
	assets, err := s.repo.SelectProjectAssets(userID, projectID, filter, selection.IDs, selection.ExcludedIDs, maxAssetSelection+1)
	if err != nil {
		return nil, err
	}
	if len(assets) > maxAssetSelection {
		return nil, kernel.BadAuthRequest("本次选择超过 2000 项，请缩小筛选范围")
	}
	if selection.Mode == "ids" && len(assets) != len(selection.IDs) {
		return nil, kernel.BadAuthRequest("部分资产已不存在或不属于当前项目，请刷新后重新选择")
	}
	if len(assets) == 0 {
		return nil, kernel.BadAuthRequest("当前筛选结果没有可选择的资产")
	}
	return assets, nil
}
