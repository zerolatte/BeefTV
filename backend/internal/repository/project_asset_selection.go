package repository

import (
	"strings"

	"infinite-canvas/backend/internal/model"

	"gorm.io/gorm"
)

// ProjectAssetSelectionFilter 与分页查询共用筛选条件，整批选择不依赖浏览器逐页读取。
type ProjectAssetSelectionFilter struct {
	Category string
	FolderID *string
	Query    string
}

func projectAssetCandidateQuery(db *gorm.DB, projectID, unitID, status, category, queryText string) *gorm.DB {
	query := db.Model(&model.ProjectAssetCandidate{}).Where("project_id = ?", projectID)
	if value := strings.TrimSpace(unitID); value != "" {
		query = query.Where("unit_id = ?", value)
	}
	if value := strings.TrimSpace(status); value != "" {
		query = query.Where("status = ?", value)
	}
	if value := strings.TrimSpace(category); value != "" {
		query = query.Where("category = ?", value)
	}
	if value := strings.TrimSpace(queryText); value != "" {
		query = query.Where("LOWER(name) LIKE ?", "%"+strings.ToLower(value)+"%")
	}
	return query
}

func projectAssetQuery(db *gorm.DB, userID, projectID, category, mediaType, status string, folderID *string, queryText string) *gorm.DB {
	query := db.Table("assets").Joins("JOIN project_asset_links ON project_asset_links.asset_id = assets.id").
		Where("assets.user_id = ? AND project_asset_links.project_id = ?", userID, projectID)
	if value := strings.TrimSpace(category); value != "" {
		query = query.Where("assets.category = ?", value)
	}
	if value := strings.TrimSpace(mediaType); value != "" {
		query = query.Where("assets.kind = ?", value)
	}
	if value := strings.TrimSpace(status); value != "" {
		query = query.Where("assets.status = ?", value)
	}
	if folderID != nil {
		query = query.Where("project_asset_links.folder_id = ?", strings.TrimSpace(*folderID))
	}
	if value := strings.TrimSpace(queryText); value != "" {
		query = query.Where("LOWER(assets.title) LIKE ?", "%"+strings.ToLower(value)+"%")
	}
	return query
}

func (r *Repository) SelectProjectAssets(userID, projectID string, filter ProjectAssetSelectionFilter, ids, excludedIDs []string, limit int) ([]model.Asset, error) {
	query := projectAssetQuery(r.db, userID, projectID, filter.Category, "", "", filter.FolderID, filter.Query)
	query = query.Where("assets.category IN ?", []model.AssetCategory{model.AssetCategoryCharacter, model.AssetCategoryEnvironment, model.AssetCategoryProp})
	if ids != nil {
		query = query.Where("assets.id IN ?", ids)
	}
	if len(excludedIDs) > 0 {
		query = query.Where("assets.id NOT IN ?", excludedIDs)
	}
	var assets []model.Asset
	err := query.Select("assets.*").Order("assets.updated_at desc, assets.id asc").Limit(limit).Scan(&assets).Error
	return assets, err
}

func (r *Repository) GeneratableProjectAssetCount(userID, projectID, category, mediaType, status string, folderID *string, queryText string) (int64, error) {
	var count int64
	err := projectAssetQuery(r.db, userID, projectID, category, mediaType, status, folderID, queryText).
		Where("assets.category IN ?", []model.AssetCategory{model.AssetCategoryCharacter, model.AssetCategoryEnvironment, model.AssetCategoryProp}).Count(&count).Error
	return count, err
}

func (r *Repository) SelectPendingProjectAssetCandidateIDs(projectID string, filter ProjectAssetSelectionFilter, excludedIDs []string, limit int) ([]string, error) {
	query := projectAssetCandidateQuery(r.db, projectID, "", "pending_confirmation", filter.Category, filter.Query)
	if len(excludedIDs) > 0 {
		query = query.Where("id NOT IN ?", excludedIDs)
	}
	var ids []string
	err := query.Order("created_at desc, id asc").Limit(limit).Pluck("id", &ids).Error
	return ids, err
}

func (r *Repository) ProjectAssetCandidateFacets(projectID, unitID, status, queryText string) (map[string]int64, error) {
	var rows []ProjectAssetCountRow
	err := projectAssetCandidateQuery(r.db, projectID, unitID, status, "", queryText).
		Select("category AS key, COUNT(*) AS count").Group("category").Scan(&rows).Error
	counts := make(map[string]int64, len(rows))
	for _, row := range rows {
		counts[row.Key] = row.Count
	}
	return counts, err
}
