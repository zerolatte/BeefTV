package task

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"infinite-canvas/backend/internal/kernel"
	"infinite-canvas/backend/internal/model"
	"infinite-canvas/backend/internal/repository"
)

func requireProductionContextConflict(t *testing.T, task *model.Task, err error) {
	t.Helper()
	var failure *kernel.AppError
	if task != nil || !errors.As(err, &failure) || failure.Status != 409 || failure.Code != 409 || failure.Reason != "production_context_changed" || failure.Message != ProductionContextChangedMessage {
		t.Fatalf("镜头上下文冲突未透传: task=%+v error=%v", task, err)
	}
}

func TestProductionContextConflictMapsAdmissionAndRetry(t *testing.T) {
	conflict := fmt.Errorf("制作身份校验失败: %w", repository.ErrProjectRevisionConflict)
	task, err := mapPersistError(conflict, CreateRequest{}, identityPresent{}, 4)
	requireProductionContextConflict(t, task, err)
	store := newMemStore()
	store.tasks["failed"] = model.Task{ID: "failed", UserID: "user", Type: "canvas_image", Status: model.TaskStatusFailed, InputJSON: `{}`}
	svc := NewService(retryErrorStore{Store: store, err: conflict}, domainService(store, nil).deps)
	task, err = svc.Retry("user", "failed")
	requireProductionContextConflict(t, task, err)
	stored, _ := store.TaskForUser("user", "failed")
	if stored.Status != model.TaskStatusFailed || stored.RouteRun != 0 {
		t.Fatal("拒绝后仍重新排队或改变生成世代")
	}
}

type productionConflictRecovery struct {
	spyRecoveryPort
}

func (productionConflictRecovery) ResumeDelivery(context.Context, string, string) (*model.Task, error) {
	return nil, repository.ErrProjectRevisionConflict
}

func (productionConflictRecovery) RecoverImage(context.Context, string, string) (*model.Task, error) {
	return nil, repository.ErrProjectRevisionConflict
}

func (productionConflictRecovery) RecoverVideoOrUpscale(context.Context, string, string) (*model.Task, error) {
	return nil, repository.ErrProjectRevisionConflict
}

func TestProductionContextConflictDoesNotBecomeRecoverySuccess(t *testing.T) {
	for _, item := range []struct {
		kind   string
		status model.TaskStatus
	}{
		{"canvas_image", model.TaskStatusFailed},
		{"canvas_video", model.TaskStatusFailed},
		{"canvas_audio", model.TaskStatusFailed},
		{"canvas_image", model.TaskStatusSucceeded},
	} {
		t.Run(item.kind+string(item.status), func(t *testing.T) {
			store := &forbidMutationStore{tasks: map[string]*model.Task{"task": {ID: "task", UserID: "user", Type: item.kind, Status: item.status}}}
			recovery := &productionConflictRecovery{spyRecoveryPort{tasks: store.tasks}}
			svc := NewService(store, Dependencies{Runtime: noopRuntime{}, Recovery: recovery, Present: identityPresenter{}})
			task, err := svc.RecoverTask(context.Background(), "user", "task")
			requireProductionContextConflict(t, task, err)
			if store.retryRun != 0 || store.createRun != 0 || store.tasks["task"].Status != item.status {
				t.Fatal("制作身份失效后创建或改变了任务")
			}
		})
	}
}
