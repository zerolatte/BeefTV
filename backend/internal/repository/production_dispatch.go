package repository

import (
	"infinite-canvas/backend/internal/model"

	"gorm.io/gorm"
)

// 免费交付必须由服务端交付记录明确绑定，不能仅凭任务类型绕过计费准入。
func platformClaimableTasks(query *gorm.DB) *gorm.DB {
	const paid = "tasks.id IN (SELECT task_id FROM credit_reservations WHERE state IN ('reserved', 'review'))"
	const active = "tasks.user_id IN (SELECT id FROM platform_accounts WHERE status = ? AND must_change_password = ?)"
	const delivery = `tasks.type = ? AND EXISTS (
		SELECT 1 FROM project_deliveries d
		WHERE d.task_id = tasks.id AND d.user_id = tasks.user_id
		AND d.project_id = tasks.project_id AND d.active_user = tasks.user_id
		AND tasks.client_operation_id = 'delivery:' || d.id
		AND d.timeline_revision > 0
	)`
	// 停用账号只允许继续查询已受理且仍有计费预留的上游任务。
	return query.Where("(("+active+") AND ("+paid+" OR ("+delivery+"))) OR (tasks.status = ? AND tasks.provider_request_id <> '' AND "+paid+")",
		model.UserStatusActive, false, model.TaskTypeTimelineRender, model.TaskStatusRunning)
}
