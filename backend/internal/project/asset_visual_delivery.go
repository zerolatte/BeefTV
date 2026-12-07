package project

import (
	"encoding/json"

	"infinite-canvas/backend/internal/kernel"
	"infinite-canvas/backend/internal/model"
	localtask "infinite-canvas/backend/internal/task"
)

type AssetVisualDeliverySummary struct {
	VersionID string `json:"versionId"`
	Adopted   bool   `json:"adopted"`
}

func (s *Service) AssetVisualDelivery(userID, projectID, assetID, taskID string) (*AssetVisualDeliverySummary, error) {
	if _, err := s.Owned(userID, projectID); err != nil {
		return nil, err
	}
	asset, err := s.repo.AssetForUser(userID, assetID)
	if err != nil {
		return nil, err
	}
	items, err := s.repo.AssetRepresentationsForTask(taskID)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		if item.Role != "primary" || item.ResourceID == "" {
			continue
		}
		version, err := s.repo.AssetVersionForProject(projectID, item.AssetVersionID)
		if err != nil || version.AssetID != assetID {
			return nil, kernel.BadAuthRequest("任务图片的资产版本归属无效")
		}
		return &AssetVisualDeliverySummary{VersionID: version.ID, Adopted: version.ID == asset.PrimaryVersionID}, nil
	}
	return nil, nil
}

func (s *Service) finalizeAssetVisual(task model.Task, identity localtask.AssetVisualIdentity, resourceID string) (bool, error) {
	asset, source, err := s.ownedAssetVersion(task.UserID, task.ProjectID, identity.AssetID, identity.SourceVersionID)
	if err != nil {
		return false, err
	}
	if identity.Operation != assetVisualOperation(asset.Category) {
		return false, kernel.BadAuthRequest("生成任务与资产类型不一致，无法登记图片")
	}
	resource, err := s.repo.ResourceForUser(task.UserID, resourceID)
	if err != nil || resource == nil || resource.Kind != "image" || resource.Status != model.ResourceStatusReady {
		return false, kernel.BadAuthRequest("资产生成的图片资源尚未就绪，请继续取回原任务")
	}
	metadata, err := json.Marshal(map[string]string{"source": identity.Operation, "sourceAssetVersionId": source.ID, "prompt": task.Prompt})
	if err != nil {
		return false, err
	}
	items := []model.AssetRepresentation{{ResourceID: resourceID, MediaType: "image", Role: "primary", MetadataJSON: string(metadata)}}
	if identity.Operation == "character_turnaround" {
		items = append(items, model.AssetRepresentation{ResourceID: resourceID, MediaType: "image", Role: "turnaround_sheet", MetadataJSON: string(metadata)})
	}
	write, err := s.nextAssetVisualVersion(*asset, *source, task.ID, source.DefinitionJSON, source.Prompt, source.Note, items)
	if err != nil {
		return false, err
	}
	saved, err := s.repo.SaveProjectAssetVisualVersion(task.UserID, task.ProjectID, write)
	return saved.Created, mapAssetVersionWriteError(err)
}
