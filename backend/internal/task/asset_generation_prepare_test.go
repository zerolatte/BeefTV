package task

import (
	"errors"
	"testing"

	"infinite-canvas/backend/internal/kernel"
	"infinite-canvas/backend/internal/model"
)

func TestAssetGenerationQuoteIgnoresCapacityButAdmissionDoesNot(t *testing.T) {
	store := newMemStore()
	store.tasks["active"] = model.Task{ID: "active", UserID: "user", Status: model.TaskStatusQueued}
	svc := domainService(store, func(deps *Dependencies) { deps.Policy = staticPolicy{limit: 1} })
	req := imageReq("固定资产设定", "assetgen:quote-test")
	req.PrepareOnly = true
	if _, err := svc.CreateTask("user", req); err != nil {
		t.Fatalf("队列满仍应允许报价: %v", err)
	}
	req.PrepareOnly = false
	_, err := svc.CreateTask("user", req)
	var public *kernel.AppError
	if !errors.As(err, &public) || public.Reason != "active_task_limit" {
		t.Fatalf("真正受理必须返回容量原因: %v", err)
	}
	if len(store.tasks) != 1 {
		t.Fatal("报价或容量拒绝创建了任务")
	}
}
