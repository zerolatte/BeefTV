package app

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"infinite-canvas/backend/internal/generation"
	"infinite-canvas/backend/internal/mediaattempt"
	"infinite-canvas/backend/internal/model"
	localtask "infinite-canvas/backend/internal/task"
	"infinite-canvas/backend/internal/taskdelivery"
)

func TestImageQueueRejectionStopsAfterOneSubmission(t *testing.T) {
	for _, status := range []int{488, 503} {
		s, _, task, row, _ := imageSubmissionFixture(t, false)
		attempt, err := s.repo.LatestRouteAttempt(task.ID)
		if err != nil {
			t.Fatal(err)
		}
		executor := newTaskRouteExecutor(s)
		adapter := executor.port.(taskRouteServiceAdapter)
		calls := 0
		adapter.process = func(ctx context.Context, current model.Task) (map[string]interface{}, []map[string]interface{}, error) {
			_, _, err := s.sendImageSubmissionWith(ctx, current, row, func(_ *http.Request, admit func() error) ([]byte, string, error) {
				if err := admit(); err != nil {
					return nil, "", err
				}
				calls++
				return nil, "", providerHTTPError{StatusCode: status, Body: `{"error":{"code":"queue_full","message":"opaque queue failure"}}`}
			}, noImageWait)
			return nil, nil, err
		}
		executor.port = adapter
		result, err := executor.execute(context.Background(), &task, attempt)
		if err != nil || calls != 1 || attempt.DispatchState != "rejected_no_job" || isImageRecoveryError(result.err) {
			t.Fatalf("HTTP %d calls=%d attempt=%+v err=%v execution=%v", status, calls, attempt, err, result.err)
		}
		if mediaattempt.RetrySameImageSubmission(result.err) || s.shouldDeferImageRecovery(task, result.err, false) || !mediaattempt.ImageTaskEnded(result.err) {
			t.Fatal("明确队列拒绝不应再次发送或继续恢复")
		}
		_ = s.terminalCoordinator().HandleExecutionFailure(&task, result.err, false, false)
		stored, err := s.repo.Task(task.ID)
		if err != nil {
			t.Fatal(err)
		}
		if stored.ErrorCode != "concurrency" || strings.Contains(stored.Error, "尚未确认") || !strings.Contains(stored.Error, "队列已满") {
			t.Fatalf("terminal=%+v", stored)
		}
		if d := stored.FailureDiagnostics; d == nil || d.ProviderCode != "queue_full" || d.HTTPStatus != status {
			t.Fatalf("diagnostics=%+v", d)
		}
		if err := s.validateImageTaskRetry(stored); err != nil {
			t.Fatalf("manual retry blocked: %v", err)
		}
	}
}

func TestImageQueueRejectionCannotEraseEarlierSubmission(t *testing.T) {
	for _, accepted := range []bool{false, true} {
		s, _, task, row, _ := imageSubmissionFixture(t, false)
		if accepted {
			if err := s.repo.MarkImageSubmissionAccepted(row); err != nil {
				t.Fatal(err)
			}
		}
		calls := 0
		_, _, err := s.sendImageSubmissionWith(context.Background(), task, row, func(_ *http.Request, admit func() error) ([]byte, string, error) {
			if err := admit(); err != nil {
				return nil, "", err
			}
			calls++
			if !accepted && calls == 1 {
				return nil, "", io.ErrUnexpectedEOF
			}
			return nil, "", providerHTTPError{StatusCode: 488, Body: `{"error":{"code":"queue_full"}}`}
		}, noImageWait)
		if !isImageRecoveryError(err) || !generation.ClassifyTaskFailure(err).Uncertain || mediaattempt.ImageTaskEnded(err) {
			t.Fatalf("accepted=%v calls=%d err=%v", accepted, calls, err)
		}
		attempt, _ := s.repo.LatestRouteAttempt(task.ID)
		s.finishTaskRouteAttempt(attempt, &task, err)
		if attempt.DispatchState == "rejected_no_job" {
			t.Fatal("本次队列满覆盖了早先提交证据")
		}
	}
}

func TestHistoricalQueueRejectionUsesAuthoritativeOutcomeForListAndDetail(t *testing.T) {
	s, _, task, _, _ := imageSubmissionFixture(t, false)
	task.Status, task.Stage = model.TaskStatusFailed, "submission_unknown"
	task.Error, task.ErrorCode = "图片结果尚未确认，自动恢复已停止", "submission_uncertain"
	task.FailureDiagnostics = &model.TaskFailureDiagnostics{Source: "upstream_http", HTTPStatus: 488, ProviderCode: "queue_full", Summary: "opaque queue failure"}
	for _, tc := range []struct {
		name      string
		facts     localtask.OutcomeFacts
		corrected bool
	}{
		{"退款结算已完成", localtask.OutcomeFacts{CreditFinalized: true}, true},
		{"尚未确认", localtask.OutcomeFacts{DispatchState: "submission_unknown"}, false},
		{"证据读取失败", localtask.OutcomeFacts{Unreadable: true, CreditFinalized: true}, false},
		{"仍有扣费", localtask.OutcomeFacts{CreditFinalized: true, CreditCharged: true}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			facts := func([]model.Task) map[string]localtask.OutcomeFacts {
				return map[string]localtask.OutcomeFacts{task.ID: tc.facts}
			}
			detail := taskForOutput(task)
			taskdelivery.AttachTaskDelivery(s.generationDeliverer(), detail, nil, facts, true, nil)
			summaries := []localtask.Summary{taskSummaryForOutput(task)}
			taskdelivery.AttachTaskSummaryDeliveries(s.generationDeliverer(), []model.Task{task}, summaries, facts, func(string, string, string) bool { return true }, nil, nil)
			summary := summaries[0]
			if detail.Error != summary.Error || detail.ErrorCode != summary.ErrorCode || detail.Stage != summary.Stage || *detail.Outcome != *summary.Outcome {
				t.Fatalf("detail/list differ: detail=%+v summary=%+v", detail, summary)
			}
			if (detail.ErrorCode == "concurrency") != tc.corrected || strings.Contains(detail.Error, "队列已满") != tc.corrected {
				t.Fatalf("corrected=%v detail=%+v", tc.corrected, detail)
			}
			if detail.FailureDiagnostics.HTTPStatus != 488 || detail.FailureDiagnostics.ProviderCode != "queue_full" {
				t.Fatal("原始结构化排查证据丢失")
			}
		})
	}
	if task.Stage != "submission_unknown" || task.ErrorCode != "submission_uncertain" || task.FailureDiagnostics.Summary != "opaque queue failure" {
		t.Fatal("只读投影改变了原始记录")
	}
}
