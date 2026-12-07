package task

import (
	"strings"

	"infinite-canvas/backend/internal/generation"
	"infinite-canvas/backend/internal/model"
)

type FailureView struct {
	Stage     string
	Error     string
	ErrorCode string
}

// ReconciledFailureView 只在权威结算已确认无结果后修正过时文案，不改变重试权限或持久化证据。
func ReconciledFailureView(task model.Task, outcome Outcome) *FailureView {
	if task.Type != "canvas_image" || task.Status != model.TaskStatusFailed || outcome.Phase != "failed" || outcome.Regenerate != "allowed" || outcome.Reason != "no_result" {
		return nil
	}
	if task.Stage != "submission_unknown" && task.ErrorCode != string(generation.CategorySubmissionUncertain) {
		return nil
	}
	d := task.FailureDiagnostics
	if d == nil || d.Source != "upstream_http" || d.HTTPStatus < 400 || d.HTTPStatus > 599 || !strings.EqualFold(strings.TrimSpace(d.ProviderCode), generation.QueueFullProviderCode) {
		return nil
	}
	failure := generation.ClassifyHTTP(d.HTTPStatus, "", `{"error":{"code":"queue_full"}}`)
	return &FailureView{Stage: "生成失败", Error: failure.UserMessage(), ErrorCode: failure.ErrorCode()}
}
