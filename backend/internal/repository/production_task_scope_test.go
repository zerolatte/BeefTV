package repository

import (
	"errors"
	"testing"
	"time"

	"infinite-canvas/backend/internal/model"

	"gorm.io/gorm"
)

func seedProductionScopeTask(t *testing.T, repo *Repository, db *gorm.DB) model.Task {
	t.Helper()
	seedScopeProject(t, db, model.Project{ID: "production-project", UserID: "owner", Name: "制作项目"})
	for _, row := range []any{
		&model.ProjectUnit{ID: "production-unit", ProjectID: "production-project", Title: "第一集"},
		&model.Shot{ID: "production-shot", ProjectID: "production-project", UnitID: "production-unit", CurrentRevisionID: "production-revision"},
		&model.ShotRevision{ID: "production-revision", ShotID: "production-shot", Version: 1},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	task := model.Task{
		ID: "production-task", UserID: "owner", ProjectID: "production-project", Type: "canvas_image", Status: model.TaskStatusQueued,
		InputJSON: `{"metadata":{"domainProjectId":"production-project","unitId":"production-unit","shotId":"production-shot","shotRevisionId":"production-revision","artifactType":"image"}}`,
	}
	if err := repo.CreateTaskWithActiveLimit(&task, 4); err != nil {
		t.Fatal(err)
	}
	task.Status = model.TaskStatusFailed
	if err := db.Model(&model.Task{}).Where("id = ?", task.ID).Update("status", task.Status).Error; err != nil {
		t.Fatal(err)
	}
	return task
}

func TestProductionTaskCannotRetryOrRecoverAfterShotDeletion(t *testing.T) {
	for _, missing := range []string{"shot", "revision", "foreign-owner"} {
		t.Run(missing, func(t *testing.T) {
			repo, db := newTaskScopeRepo(t)
			task := seedProductionScopeTask(t, repo, db)
			switch missing {
			case "shot":
				if err := db.Delete(&model.Shot{}, "id = ?", "production-shot").Error; err != nil {
					t.Fatal(err)
				}
				// 删除仅清理领域关联，任务正文和账务历史必须继续保护原身份。
				if err := db.Delete(&model.ProductionTaskLink{}, "task_id = ?", task.ID).Error; err != nil {
					t.Fatal(err)
				}
			case "revision":
				if err := db.Delete(&model.ShotRevision{}, "id = ?", "production-revision").Error; err != nil {
					t.Fatal(err)
				}
			case "foreign-owner":
				if err := db.Model(&model.Project{}).Where("id = ?", task.ProjectID).Update("user_id", "other-owner").Error; err != nil {
					t.Fatal(err)
				}
			}
			prepared := task
			prepared.InputJSON = `{}`
			if _, err := repo.RetryTask(task.UserID, &prepared, 4); err == nil {
				t.Fatal("替换待重试输入绕过已删除或越权的制作身份")
			}
			if err := repo.ClaimFailedTaskProviderRecovery(task.ID, task.UserID, "manual-recovery:test", time.Minute); err == nil {
				t.Fatal("已删除或越权的制作身份仍能取得恢复租约")
			}
			var stored model.Task
			if err := db.First(&stored, "id = ?", task.ID).Error; err != nil {
				t.Fatal(err)
			}
			if stored.Status != model.TaskStatusFailed || stored.LeaseOwner != "" || stored.RouteRun != task.RouteRun || stored.InputJSON != task.InputJSON {
				t.Fatalf("拒绝后任务历史被改写: %+v", stored)
			}
		})
	}
}

func TestProductionTaskRetryPreservesSingleLink(t *testing.T) {
	repo, db := newTaskScopeRepo(t)
	task := seedProductionScopeTask(t, repo, db)
	retried, err := repo.RetryTask(task.UserID, &task, 4)
	if err != nil || retried.Status != model.TaskStatusQueued || retried.RouteRun != task.RouteRun+1 {
		t.Fatalf("有效制作任务无法重试: task=%+v err=%v", retried, err)
	}
	var count int64
	if err := db.Model(&model.ProductionTaskLink{}).Where("task_id = ?", task.ID).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("重试重复登记关联: count=%d err=%v", count, err)
	}
}

func TestProductionTaskRecoveryAllowsHistoricalRevision(t *testing.T) {
	repo, db := newTaskScopeRepo(t)
	task := seedProductionScopeTask(t, repo, db)
	if err := db.Create(&model.ShotRevision{ID: "next-revision", ShotID: "production-shot", Version: 2}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.Shot{}).Where("id = ?", "production-shot").Update("current_revision_id", "next-revision").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := repo.RetryTask(task.UserID, &task, 4); !errors.Is(err, ErrProjectRevisionConflict) {
		t.Fatalf("旧镜头修订重新生成未被拒绝: %v", err)
	}
	if err := db.Model(&model.Project{}).Where("id = ?", task.ProjectID).Update("status", model.ProjectStatusArchived).Error; err != nil {
		t.Fatal(err)
	}
	if err := repo.ClaimFailedTaskProviderRecovery(task.ID, task.UserID, "manual-recovery:history", time.Minute); err != nil {
		t.Fatalf("历史版本结果取回被误拦: %v", err)
	}
}

func TestProductionTaskExistingLinkGuardsLegacyInput(t *testing.T) {
	repo, db := newTaskScopeRepo(t)
	task := seedProductionScopeTask(t, repo, db)
	task.InputJSON = `{}`
	if err := db.Model(&model.Task{}).Where("id = ?", task.ID).Update("input_json", task.InputJSON).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Delete(&model.Shot{}, "id = ?", "production-shot").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := repo.RetryTask(task.UserID, &task, 4); !errors.Is(err, ErrProjectRevisionConflict) {
		t.Fatalf("旧关联丢失镜头后仍能重试: %v", err)
	}
	if err := repo.ClaimFailedTaskProviderRecovery(task.ID, task.UserID, "manual-recovery:legacy", time.Minute); !errors.Is(err, ErrProjectRevisionConflict) {
		t.Fatalf("旧关联丢失镜头后仍能恢复: %v", err)
	}
}

func TestOrdinaryTaskRecoveryDoesNotRequireProductionTables(t *testing.T) {
	repo, db := newAdmissionRepo(t)
	task := model.Task{ID: "ordinary-recovery", UserID: "owner", Type: "canvas_image", Status: model.TaskStatusFailed, InputJSON: `{"prompt":"测试"}`}
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	if err := repo.ClaimFailedTaskProviderRecovery(task.ID, task.UserID, "manual-recovery:ordinary", time.Minute); err != nil {
		t.Fatalf("普通任务被制作身份误拦: %v", err)
	}
}
