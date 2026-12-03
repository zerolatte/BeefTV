package project

import (
	"time"

	"infinite-canvas/backend/internal/repository"
	localtask "infinite-canvas/backend/internal/task"
	"infinite-canvas/backend/internal/taskruntime"
)

// 清理无结果的终态任务关联与删除共享事务；任一保护失败会恢复原关联。
// 原任务、冻结输入、批次回执和账务记录保留，旧任务不能重新指向别的镜头。
func (s *Service) withProductionDeletion(userID, projectID, unitID, shotID string, apply func(*repository.Repository) error) error {
	return s.repo.Transaction(func(repo *repository.Repository) error {
		if err := detachFinishedProductionTasks(repo, userID, projectID, unitID, shotID); err != nil {
			return err
		}
		return apply(repo)
	})
}

func detachFinishedProductionTasks(repo *repository.Repository, userID, projectID, unitID, shotID string) error {
	tasks, err := repo.ProductionDeletionTasks(userID, projectID, unitID, shotID)
	if err != nil {
		return err
	}
	facts := localtask.OutcomeFactsForTasks(repo, tasks, taskruntime.StageRequestNotSent)
	ids := make([]string, 0, len(tasks))
	now := time.Now()
	for _, value := range tasks {
		if localtask.CanDetachFailedProductionTask(value, facts[value.ID], now) {
			ids = append(ids, value.ID)
		}
	}
	return repo.RemoveProductionTaskLinks(projectID, unitID, shotID, ids)
}
