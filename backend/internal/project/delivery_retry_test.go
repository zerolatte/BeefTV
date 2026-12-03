package project

import (
	"errors"
	"testing"

	"infinite-canvas/backend/internal/model"
)

type rejectedDeliveryRestarter struct{ calls int }

func (r *rejectedDeliveryRestarter) RetryDeliveryTask(string, string, string) (*model.Task, error) {
	r.calls++
	return nil, errors.New("任务当前不可恢复")
}

func TestRetryDeliveryDoesNotReserveBeforeTaskAdmission(t *testing.T) {
	svc, db := newTestService(t, nil)
	project := seedProject(t, db, model.Project{ID: "retry-project", UserID: "user-1", Name: "恢复"})
	unit := seedChapter(t, svc, project.ID)
	row := model.ProjectDelivery{ID: "retry-delivery", UserID: "user-1", ProjectID: project.ID, UnitID: unit.ID, TaskID: "retry-task", OperationID: "retry-op", TimelineRevision: 1}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	restarter := &rejectedDeliveryRestarter{}
	if _, err := svc.RetryDelivery("user-1", project.ID, unit.ID, row.ID, restarter); err == nil {
		t.Fatal("任务恢复错误未上抛")
	}
	stored, err := svc.repo.ProjectDeliveryForUser("user-1", row.ID)
	if err != nil || stored.ActiveUser != nil || restarter.calls != 1 {
		t.Fatalf("任务校验失败之前抢占了交付名额: %+v calls=%d err=%v", stored, restarter.calls, err)
	}
	if _, err := svc.RetryDelivery("user-1", project.ID, "other-unit", row.ID, restarter); err == nil || restarter.calls != 1 {
		t.Fatal("跨集交付调用了任务恢复")
	}
}
