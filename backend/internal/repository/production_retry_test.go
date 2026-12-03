package repository

import (
	"errors"
	"sync"
	"testing"
	"time"

	"infinite-canvas/backend/internal/model"
)

func productionRetryFixture(t *testing.T) (*Repository, *model.Task, *model.ProjectDelivery) {
	t.Helper()
	repo := creditRepository(t)
	task, delivery := seedDispatchDelivery(t, repo)
	for _, row := range []any{
		&model.Project{ID: delivery.ProjectID, UserID: delivery.UserID, Name: "交付恢复", Status: model.ProjectStatusActive, Revision: 1},
		&model.ProjectUnit{ID: delivery.UnitID, ProjectID: delivery.ProjectID, Title: "第一集"},
		&model.UnitTimeline{UnitID: delivery.UnitID, ProjectID: delivery.ProjectID, Revision: 1, TimelineJSON: `{"version":2,"clips":[]}`},
	} {
		if err := repo.db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := repo.db.Model(task).Updates(map[string]any{"status": model.TaskStatusFailed, "error": "打包失败"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := repo.db.Model(delivery).Updates(map[string]any{"active_user": nil, "video_resource_id": "saved-video"}).Error; err != nil {
		t.Fatal(err)
	}
	return repo, task, delivery
}

func TestRetryDeliveryAtomicallyActivatesAndRequeuesOriginalTask(t *testing.T) {
	repo, task, delivery := productionRetryFixture(t)
	retried, err := repo.RetryTask(task.UserID, task, 100)
	if err != nil || retried.Status != model.TaskStatusQueued || retried.ID != task.ID || retried.InputJSON != task.InputJSON {
		t.Fatalf("原交付重试失败: %+v %v", retried, err)
	}
	stored, err := repo.ProjectDeliveryForUser(task.UserID, delivery.ID)
	if err != nil || stored.ActiveUser == nil || *stored.ActiveUser != task.UserID || stored.VideoResourceID != "saved-video" || stored.TimelineJSON != delivery.TimelineJSON {
		t.Fatalf("交付激活或阶段产物被改变: %+v %v", stored, err)
	}
	next := nextRetryDelivery(delivery)
	if err := repo.ReserveProjectDelivery(next); !errors.Is(err, ErrProjectDeliveryBusy) {
		t.Fatalf("重试已入队后仍能创建第二个交付: %v", err)
	}
	claimed, err := repo.ClaimNextTask("retry-worker", time.Minute)
	if err != nil || claimed == nil || claimed.ID != task.ID {
		t.Fatalf("重试交付没有可领取的活动占位: %+v %v", claimed, err)
	}
	var reservations int64
	if err := repo.db.Model(&model.CreditReservation{}).Where("task_id = ?", task.ID).Count(&reservations).Error; err != nil || reservations != 0 {
		t.Fatalf("免费恢复产生计费预留: %d %v", reservations, err)
	}
}

func TestRetryDeliveryRejectsCompetingDeliveryWithoutOrphanQueue(t *testing.T) {
	repo, task, delivery := productionRetryFixture(t)
	next := nextRetryDelivery(delivery)
	if err := repo.ReserveProjectDelivery(next); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.RetryTask(task.UserID, task, 100); !errors.Is(err, ErrProjectDeliveryBusy) {
		t.Fatalf("已有新交付时没有拒绝旧交付恢复: %v", err)
	}
	storedTask, err := repo.Task(task.ID)
	if err != nil || storedTask.Status != model.TaskStatusFailed {
		t.Fatalf("拒绝恢复却生成排队任务: %+v %v", storedTask, err)
	}
	storedDelivery, err := repo.ProjectDeliveryForUser(task.UserID, delivery.ID)
	if err != nil || storedDelivery.ActiveUser != nil {
		t.Fatalf("拒绝恢复残留活动占位: %+v %v", storedDelivery, err)
	}
}

func TestRetryDeliveryRollsBackReservationWhenTaskWriteFails(t *testing.T) {
	repo, task, delivery := productionRetryFixture(t)
	if err := repo.db.Exec("CREATE TRIGGER fail_delivery_retry BEFORE UPDATE OF status ON tasks WHEN NEW.status = 'queued' BEGIN SELECT RAISE(ABORT, 'fixture retry failure'); END;").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := repo.RetryTask(task.UserID, task, 100); err == nil {
		t.Fatal("故障重试未失败")
	}
	stored, err := repo.ProjectDeliveryForUser(task.UserID, delivery.ID)
	if err != nil || stored.ActiveUser != nil {
		t.Fatalf("入队失败没有回滚活动占位: %+v %v", stored, err)
	}
	if err := repo.ReserveProjectDelivery(nextRetryDelivery(delivery)); err != nil {
		t.Fatalf("失败重试阻塞后续交付: %v", err)
	}
}

func TestRetryDeliveryAndCreateKeepSingleActiveQueue(t *testing.T) {
	repo, task, delivery := productionRetryFixture(t)
	next := nextRetryDelivery(delivery)
	start := make(chan struct{})
	var retryErr, createErr error
	var group sync.WaitGroup
	group.Add(2)
	go func() { defer group.Done(); <-start; _, retryErr = repo.RetryTask(task.UserID, task, 100) }()
	go func() { defer group.Done(); <-start; createErr = repo.ReserveProjectDelivery(next) }()
	close(start)
	group.Wait()
	if retryErr == nil && createErr == nil {
		t.Fatal("同账号同时接受了恢复和新交付")
	}
	stored, err := repo.Task(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	row, err := repo.ProjectDeliveryForUser(task.UserID, delivery.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Status == model.TaskStatusQueued && (row.ActiveUser == nil || *row.ActiveUser != task.UserID) {
		t.Fatal("并发创建交付导致已恢复任务失去活动占位")
	}
}

func TestRetryDeliveryRechecksPersistedBindingAndFrozenInput(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*Repository, *model.Task, *model.ProjectDelivery) error
	}{
		{"缺少交付", func(r *Repository, _ *model.Task, d *model.ProjectDelivery) error { return r.db.Delete(d).Error }},
		{"错绑任务", func(r *Repository, _ *model.Task, d *model.ProjectDelivery) error {
			return r.db.Model(d).Update("task_id", "other-task").Error
		}},
		{"跨账号", func(r *Repository, _ *model.Task, d *model.ProjectDelivery) error {
			return r.db.Model(d).Update("user_id", "other-user").Error
		}},
		{"错误操作", func(r *Repository, task *model.Task, _ *model.ProjectDelivery) error {
			return r.db.Model(task).Update("client_operation_id", "delivery:other").Error
		}},
		{"变化输入", func(_ *Repository, task *model.Task, _ *model.ProjectDelivery) error {
			task.InputJSON = `{"deliveryId":"delivery-test","timeline":{"clips":[]}}`
			return nil
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, task, delivery := productionRetryFixture(t)
			if err := tc.mutate(repo, task, delivery); err != nil {
				t.Fatal(err)
			}
			if _, err := repo.RetryTask(task.UserID, task, 100); !errors.Is(err, ErrProjectRevisionConflict) {
				t.Fatalf("错误绑定或冻结输入仍可恢复: %v", err)
			}
			stored, err := repo.Task(task.ID)
			if err != nil || stored.Status != model.TaskStatusFailed {
				t.Fatalf("拒绝恢复却入队: %+v %v", stored, err)
			}
		})
	}
}

func nextRetryDelivery(previous *model.ProjectDelivery) *model.ProjectDelivery {
	return &model.ProjectDelivery{ID: "next-delivery", UserID: previous.UserID, ProjectID: previous.ProjectID, UnitID: previous.UnitID, OperationID: "next-op", TimelineRevision: previous.TimelineRevision}
}
