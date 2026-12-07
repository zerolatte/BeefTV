package generation

import (
	"encoding/json"
	"errors"
	"strings"
)

const QueueFullProviderCode = "queue_full"

// DefiniteImageQueueRejection 只接受本次 HTTP 响应中的明确拒绝；历史回放或已受理证据不能被队列满覆盖。
func DefiniteImageQueueRejection(err error) bool {
	var unknown SubmissionUnknownError
	var pending StatePendingError
	if isImageRecoveryError(err) || errors.As(err, &unknown) || errors.As(err, &pending) {
		return false
	}
	var upstream HTTPError
	if !errors.As(err, &upstream) || upstream.IdempotencyReplayed || upstream.StatusCode < 400 || upstream.StatusCode > 599 {
		return false
	}
	var body map[string]any
	if json.Unmarshal([]byte(upstream.Body), &body) != nil || imageRejectionHasJob(body, 0) {
		return false
	}
	failure := ClassifyHTTP(upstream.StatusCode, upstream.Status, upstream.Body)
	if failure.Uncertain || failure.Category != CategoryConcurrency || !strings.EqualFold(failure.ProviderCode, QueueFullProviderCode) {
		return false
	}
	// 拒绝证明只读结构化 code，不解析 message 中可能包含的错误正文。
	for _, current := range []map[string]any{body, mapValue(body["error"]), mapValue(body["data"])} {
		if code, ok := current["code"].(string); ok && strings.EqualFold(strings.TrimSpace(code), QueueFullProviderCode) {
			return true
		}
	}
	return false
}

// DefiniteImageRejection 汇总图片明确拒绝，供发送记录和路由回执共同使用。
func DefiniteImageRejection(err error) bool {
	return definiteImageInputRejection(err) || DefiniteImageQueueRejection(err)
}
