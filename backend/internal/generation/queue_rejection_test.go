package generation

import (
	"strings"
	"testing"
)

func TestQueueFullClassificationKeepsStructuredCause(t *testing.T) {
	for _, status := range []int{429, 488, 503} {
		failure := ClassifyHTTP(status, "", `{"error":{"code":"queue_full","message":"opaque provider failure"}}`)
		if failure.Category != CategoryConcurrency || failure.Uncertain || failure.HTTPStatus != status || failure.ProviderCode != QueueFullProviderCode {
			t.Fatalf("HTTP %d classification=%+v", status, failure)
		}
		if !strings.Contains(failure.UserMessage(), "上游生成队列已满") || !failure.BlocksAutomaticRetry() || failure.BlocksManualRetry() {
			t.Fatalf("queue rejection copy or retry policy=%+v", failure)
		}
	}
}

func TestQueueFullRejectionRequiresCompleteHTTPProof(t *testing.T) {
	cause := HTTPError{StatusCode: 488, Body: `{"error":{"code":"queue_full"}}`}
	for _, tc := range []struct {
		name string
		err  error
		want bool
	}{
		{"明确拒绝", cause, true},
		{"非标准服务错误", HTTPError{StatusCode: 503, Body: cause.Body}, true},
		{"成功响应", HTTPError{StatusCode: 200, Body: cause.Body}, false},
		{"回放响应", HTTPError{StatusCode: 488, Body: cause.Body, IdempotencyReplayed: true}, false},
		{"根任务编号", HTTPError{StatusCode: 488, Body: `{"task_id":"accepted-task","error":{"code":"queue_full"}}`}, false},
		{"嵌套任务编号", HTTPError{StatusCode: 488, Body: `{"data":{"id":"accepted-task"},"error":{"code":"queue_full"}}`}, false},
		{"图片任务编号", HTTPError{StatusCode: 488, Body: `{"data":{"job_id":"accepted-job"},"error":{"code":"queue_full"}}`}, false},
		{"返回产物", HTTPError{StatusCode: 488, Body: `{"data":[{"url":"result"}],"error":{"code":"queue_full"}}`}, false},
		{"仅错误文案", HTTPError{StatusCode: 488, Body: `{"error":{"message":"queue_full"}}`}, false},
		{"正文嵌套JSON", HTTPError{StatusCode: 488, Body: `{"error":{"message":"{\"error\":{\"code\":\"queue_full\"}}"}}`}, false},
		{"冲突的任务状态", HTTPError{StatusCode: 488, Body: `{"code":"queue_full","error":{"code":"image_submission_pending"}}`}, false},
		{"既有提交未知", SubmissionUnknownError{Cause: cause}, false},
		{"既有图片恢复", ImageRecoveryError{Cause: cause}, false},
		{"仍在查询", StatePendingError{Cause: cause}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := DefiniteImageQueueRejection(tc.err); got != tc.want {
				t.Fatalf("rejected=%v want=%v", got, tc.want)
			}
		})
	}
}
