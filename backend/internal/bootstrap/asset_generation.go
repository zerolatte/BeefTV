package bootstrap

import (
	"context"
	"time"

	"infinite-canvas/backend/internal/app"
	"infinite-canvas/backend/internal/credits"
	"infinite-canvas/backend/internal/kernel"
	"infinite-canvas/backend/internal/project"
	localtask "infinite-canvas/backend/internal/task"
)

func configurePlatformAssetGeneration(svc *app.Service, billing *credits.Service, tasks *localtask.Service) {
	svc.ProjectService().ConfigureAssetGeneration(project.AssetGenerationDependencies{
		Quote: billing.Quote, CreateTask: tasks.CreateTask, Draining: svc.IsDraining,
		Summary: tasks.Summary,
		RunLoop: func(fn func(context.Context)) bool { return svc.RunDomainWorkerLoop(fn) },
		AdmitSlot: func(ctx context.Context, userID string) error {
			policy, err := svc.RuntimePolicy()
			if err != nil {
				return err
			}
			count, err := svc.ProjectService().AssetGenerationActiveTaskCount(userID)
			if err != nil {
				return err
			}
			if count >= int64(policy.Task.ActiveTaskLimit) {
				return &kernel.AppError{Status: 429, Code: 429, Reason: "active_task_limit", Message: "已有任务正在排队或运行，等待可用名额", Retryable: true}
			}
			allowed, err := svc.AllowRequest(ctx, "tasks:"+userID, policy.Request.TaskCreatePerMinute, time.Minute)
			if err != nil {
				return err
			}
			if !allowed {
				return kernel.RateLimited("提交较频繁，后台将等待后继续")
			}
			return nil
		},
	})
	svc.AssetLibraryService().ConfigureAssetGenerationReferences(svc.ProjectService().RefreshAssetGenerationReferences)
}
