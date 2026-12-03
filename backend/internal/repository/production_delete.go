package repository

import (
	"fmt"

	"infinite-canvas/backend/internal/model"
)

// ProductionDeletionTasks 在删除事务内锁定所属项目，读取可追溯的制作任务。
// 没有完整持久身份的历史任务继续保留关联，避免删除后无法阻止重试。
func (r *Repository) ProductionDeletionTasks(userID, projectID, unitID, shotID string) ([]model.Task, error) {
	if err := lockOwnedRowTx(r.db, &model.Project{}, userID, projectID); err != nil {
		return nil, err
	}
	if _, err := ownedProjectTx(r.db, userID, projectID); err != nil {
		return nil, err
	}
	query := r.db.Where("project_id = ?", projectID)
	if unitID != "" {
		query = query.Where("unit_id = ?", unitID)
	}
	if shotID != "" {
		query = query.Where("shot_id = ?", shotID)
	}
	var links []model.ProductionTaskLink
	if err := query.Find(&links).Error; err != nil {
		return nil, err
	}
	if len(links) == 0 {
		return nil, nil
	}
	ids := make([]string, 0, len(links))
	byTask := map[string][]model.ProductionTaskLink{}
	for _, link := range links {
		ids = append(ids, link.TaskID)
		byTask[link.TaskID] = append(byTask[link.TaskID], link)
	}
	var tasks []model.Task
	if err := r.db.Where("user_id = ? AND id IN ? AND status IN ?", userID, ids, []model.TaskStatus{model.TaskStatusFailed, model.TaskStatusCancelled}).Find(&tasks).Error; err != nil {
		return nil, err
	}
	if len(tasks) == 0 {
		return nil, nil
	}
	eligible := make([]model.Task, 0, len(tasks))
	ids = nil
	for _, task := range tasks {
		input, err := readProductionTaskInput(task.InputJSON)
		if err != nil || input.Metadata.RevisionID == "" {
			continue
		}
		matches := true
		for _, link := range byTask[task.ID] {
			meta := input.Metadata
			matches = matches && meta.ProjectID == link.ProjectID && meta.UnitID == link.UnitID && meta.ShotID == link.ShotID
		}
		if matches {
			eligible = append(eligible, task)
			ids = append(ids, task.ID)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	providerIDs, err := r.LatestProviderRequestIDsForTasks(ids)
	if err != nil {
		return nil, fmt.Errorf("%w；引用来源：生成任务的上游回执暂时无法核实，请稍后重试", ErrProductionReferenced)
	}
	var resultTaskIDs []string
	if err := r.db.Model(&model.Result{}).Where("task_id IN ?", ids).Distinct("task_id").Pluck("task_id", &resultTaskIDs).Error; err != nil {
		return nil, err
	}
	hasResult := map[string]bool{}
	for _, id := range resultTaskIDs {
		hasResult[id] = true
	}
	withoutResults := make([]model.Task, 0, len(eligible))
	for _, value := range eligible {
		if !hasResult[value.ID] {
			if value.ProviderRequestID == "" {
				value.ProviderRequestID = providerIDs[value.ID]
			}
			withoutResults = append(withoutResults, value)
		}
	}
	return withoutResults, nil
}

func (r *Repository) RemoveProductionTaskLinks(projectID, unitID, shotID string, taskIDs []string) error {
	if len(taskIDs) == 0 {
		return nil
	}
	query := r.db.Where("project_id = ? AND task_id IN ?", projectID, taskIDs)
	if unitID != "" {
		query = query.Where("unit_id = ?", unitID)
	}
	if shotID != "" {
		query = query.Where("shot_id = ?", shotID)
	}
	return query.Delete(&model.ProductionTaskLink{}).Error
}
