package project

// RefreshAssetGenerationReferences 供共享素材写入口刷新已结束任务的权威释放凭证。
func (s *Service) RefreshAssetGenerationReferences(userID, assetID string) error {
	return s.refreshAssetGenerationReferences(userID, "", assetID)
}

func (s *Service) refreshAssetGenerationReferences(userID, projectID, assetID string) error {
	if s.assetGeneration.Summary == nil {
		return nil
	}
	rows, err := s.repo.AssetGenerationTasksForAsset(userID, projectID, assetID)
	if err != nil {
		return err
	}
	for _, row := range rows {
		summary, err := s.assetGeneration.Summary(userID, row.ID)
		if err != nil {
			return err
		}
		if summary.Outcome == nil {
			continue
		}
		outcome := summary.Outcome
		if outcome.Phase != "ready" && !(outcome.Phase == "failed" && outcome.Regenerate != "blocked") {
			continue
		}
		if err := s.repo.ReleaseAssetGenerationTaskReference(userID, row.ID, summary.UpdatedAt, summary.Status); err != nil {
			return err
		}
	}
	return nil
}
