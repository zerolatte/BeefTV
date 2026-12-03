package repository

import (
	"testing"
	"time"

	"infinite-canvas/backend/internal/model"
)

func seedDispatchDelivery(t *testing.T, repo *Repository) (*model.Task, *model.ProjectDelivery) {
	t.Helper()
	operation := "delivery:delivery-test"
	task := &model.Task{ID: "delivery-task", UserID: "user", ProjectID: "project-test", Type: model.TaskTypeTimelineRender,
		Status: model.TaskStatusQueued, ClientOperationID: &operation, InputJSON: `{"deliveryId":"delivery-test"}`}
	active := "user"
	delivery := &model.ProjectDelivery{ID: "delivery-test", UserID: "user", ProjectID: "project-test", UnitID: "unit-test",
		TaskID: task.ID, ActiveUser: &active, OperationID: "test", TimelineRevision: 1, TimelineJSON: `{}`}
	if err := repo.db.Create(task).Error; err != nil {
		t.Fatal(err)
	}
	if err := repo.db.Create(delivery).Error; err != nil {
		t.Fatal(err)
	}
	return task, delivery
}

func TestPlatformWorkerClaimsFreeDeliveryWithoutCredits(t *testing.T) {
	repo := creditRepository(t)
	task, _ := seedDispatchDelivery(t, repo)
	before, err := repo.CreditAccount("user")
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := repo.ClaimNextTask("delivery-worker", time.Minute)
	if err != nil || claimed == nil || claimed.ID != task.ID || claimed.Status != model.TaskStatusRunning {
		t.Fatalf("免费交付未被领取: %+v %v", claimed, err)
	}
	duplicate, err := repo.ClaimNextTask("another-worker", time.Minute)
	if err != nil || duplicate != nil {
		t.Fatalf("交付租约被重复领取: %+v %v", duplicate, err)
	}
	var reservations int64
	if err := repo.db.Model(&model.CreditReservation{}).Where("task_id = ?", task.ID).Count(&reservations).Error; err != nil {
		t.Fatal(err)
	}
	after, err := repo.CreditAccount("user")
	if err != nil || reservations != 0 || before.Available != after.Available || before.Frozen != after.Frozen {
		t.Fatalf("免费交付改变了积分: reservations=%d, after=%+v, err=%v", reservations, after, err)
	}
}

func TestPlatformWorkerRejectsUntrustedFreeTasks(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*Repository, *model.Task, *model.ProjectDelivery) error
	}{
		{"无交付记录", func(r *Repository, _ *model.Task, d *model.ProjectDelivery) error { return r.db.Delete(d).Error }},
		{"非渲染类型", func(r *Repository, v *model.Task, _ *model.ProjectDelivery) error {
			return r.db.Model(v).Update("type", "canvas_image").Error
		}},
		{"错误账号", func(r *Repository, _ *model.Task, d *model.ProjectDelivery) error {
			return r.db.Model(d).Update("user_id", "other").Error
		}},
		{"错误项目", func(r *Repository, _ *model.Task, d *model.ProjectDelivery) error {
			return r.db.Model(d).Update("project_id", "other").Error
		}},
		{"错误任务绑定", func(r *Repository, _ *model.Task, d *model.ProjectDelivery) error {
			return r.db.Model(d).Update("task_id", "other").Error
		}},
		{"交付未激活", func(r *Repository, _ *model.Task, d *model.ProjectDelivery) error {
			return r.db.Model(d).Update("active_user", nil).Error
		}},
		{"操作身份错误", func(r *Repository, v *model.Task, _ *model.ProjectDelivery) error {
			return r.db.Model(v).Update("client_operation_id", "delivery:other").Error
		}},
		{"未保存时间线", func(r *Repository, _ *model.Task, d *model.ProjectDelivery) error {
			return r.db.Model(d).Update("timeline_revision", 0).Error
		}},
		{"停用账号", func(r *Repository, _ *model.Task, _ *model.ProjectDelivery) error {
			return r.db.Model(&model.PlatformAccount{}).Where("id = ?", "user").Update("status", model.UserStatusDisabled).Error
		}},
		{"要求改密", func(r *Repository, _ *model.Task, _ *model.ProjectDelivery) error {
			return r.db.Model(&model.PlatformAccount{}).Where("id = ?", "user").Update("must_change_password", true).Error
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := creditRepository(t)
			task, delivery := seedDispatchDelivery(t, repo)
			if err := tc.mutate(repo, task, delivery); err != nil {
				t.Fatal(err)
			}
			claimed, err := repo.ClaimNextTask("worker", time.Minute)
			if err != nil || claimed != nil {
				t.Fatalf("错误领取未授权免费任务: %+v %v", claimed, err)
			}
		})
	}
}
