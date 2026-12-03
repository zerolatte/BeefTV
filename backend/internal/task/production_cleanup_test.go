package task

import (
	"testing"
	"time"

	"infinite-canvas/backend/internal/model"
)

func TestCanDetachFailedProductionTask(t *testing.T) {
	now := time.Now()
	noResult, unrecoverable := RecoveryNoResult, RecoveryUnrecoverable
	for _, tc := range []struct {
		name   string
		change func(*model.Task)
		facts  OutcomeFacts
		allow  bool
	}{
		{"平台已结算且无结果", nil, OutcomeFacts{CreditFinalized: true}, true},
		{"已确认扣费且结果无法取回", nil, OutcomeFacts{CreditFinalized: true, CreditCharged: true}, true},
		{"请求未提交", nil, OutcomeFacts{DispatchState: "not_sent"}, true},
		{"明确拒绝未创建任务", nil, OutcomeFacts{DispatchState: "rejected_no_job"}, true},
		{"已确认无结果", func(v *model.Task) { v.RecoveryOutcome = &noResult }, OutcomeFacts{DispatchState: "accepted"}, true},
		{"已确认不可恢复", func(v *model.Task) { v.RecoveryOutcome = &unrecoverable }, OutcomeFacts{}, true},
		{"未知失败", nil, OutcomeFacts{}, false},
		{"上游已受理", nil, OutcomeFacts{DispatchState: "accepted"}, false},
		{"请求结果不确定", nil, OutcomeFacts{DispatchState: "submission_unknown"}, false},
		{"证据读取失败", nil, OutcomeFacts{Unreadable: true, CreditFinalized: true}, false},
		{"待取消", func(v *model.Task) { v.ProviderCancelStatus = model.ProviderCancelStatusRequested }, OutcomeFacts{CreditFinalized: true}, false},
		{"待轮询", func(v *model.Task) { v.NextPollAt = &now }, OutcomeFacts{CreditFinalized: true}, false},
		{"恢复租约", func(v *model.Task) {
			expiry := now.Add(time.Minute)
			v.LeaseOwner = "worker"
			v.LeaseExpiresAt = &expiry
		}, OutcomeFacts{CreditFinalized: true}, false},
		{"进行中", func(v *model.Task) { v.Status = model.TaskStatusRunning }, OutcomeFacts{CreditFinalized: true}, false},
		{"成功尚未登记", func(v *model.Task) { v.Status = model.TaskStatusSucceeded }, OutcomeFacts{CreditFinalized: true}, false},
		{"存在结果正文", func(v *model.Task) { v.ResultJSON = `{"images":[{"url":"https://example.com/image.png"}]}` }, OutcomeFacts{CreditFinalized: true}, false},
		{"结果正文损坏", func(v *model.Task) { v.ResultJSON = `{` }, OutcomeFacts{CreditFinalized: true}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			value := model.Task{Type: "canvas_image", Status: model.TaskStatusFailed}
			if tc.change != nil {
				tc.change(&value)
			}
			if got := CanDetachFailedProductionTask(value, tc.facts, now); got != tc.allow {
				t.Fatalf("允许清理=%v，预期=%v", got, tc.allow)
			}
		})
	}
}
