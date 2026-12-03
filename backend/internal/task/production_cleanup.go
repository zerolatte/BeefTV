package task

import (
	"time"

	"infinite-canvas/backend/internal/model"
)

// CanDetachFailedProductionTask 只判断已结束且没有可取回结果的任务。
// 调用方仍须在同一事务内检查持久产物、制作身份和业务引用。
func CanDetachFailedProductionTask(value model.Task, facts OutcomeFacts, now time.Time) bool {
	if value.Status != model.TaskStatusFailed && value.Status != model.TaskStatusCancelled {
		return false
	}
	if facts.Unreadable || value.NextPollAt != nil || value.ProviderCancelStatus == model.ProviderCancelStatusRequested || value.ProviderCancelStatus == model.ProviderCancelStatusUncertain {
		return false
	}
	if value.LeaseOwner != "" && (value.LeaseExpiresAt == nil || value.LeaseExpiresAt.After(now)) {
		return false
	}
	if outputs, unusable := InspectResultJSON(value.ResultJSON, value.Type); len(outputs) > 0 || unusable != "" {
		return false
	}
	outcome := ComputeOutcome(value, "", facts)
	if !RegenerableFailure(outcome) {
		return false
	}
	if outcome.Regenerate == "allowed" || provablyNotSubmitted(value, facts) {
		return true
	}
	switch outcome.Reason {
	case "no_result", "result_unrecoverable", ReasonChargedResultUnrecoverable:
		return true
	default:
		return false
	}
}
