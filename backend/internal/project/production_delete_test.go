package project

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"infinite-canvas/backend/internal/model"
	"infinite-canvas/backend/internal/repository"

	"gorm.io/gorm"
)

func failedProductionDeletionFixture(t *testing.T) (*Service, *gorm.DB, model.Shot, model.Task) {
	t.Helper()
	_, db := newTestService(t, nil)
	if err := db.AutoMigrate(&model.Result{}, &model.RouteAttempt{}, &model.ImageSubmission{}, &model.ApiCallLog{}, &model.CreditReservation{}); err != nil {
		t.Fatal(err)
	}
	svc := New(repository.NewPlatform(db), Dependencies{})
	project := seedProject(t, db, model.Project{ID: "delete-project", UserID: "user-1", Name: "失败任务项目"})
	unit := seedChapter(t, svc, project.ID)
	shot, err := svc.CreateProjectShot("user-1", project.ID, CreateProjectShotRequest{UnitID: unit.ID, Title: "失败镜头", Description: "原脚本", DurationMs: 3000})
	if err != nil {
		t.Fatal(err)
	}
	value := model.Task{
		ID: "failed-task", UserID: "user-1", ProjectID: project.ID, Type: "canvas_image", Status: model.TaskStatusFailed, ErrorCode: "invalid_params",
		InputJSON: fmt.Sprintf(`{"metadata":{"domainProjectId":%q,"unitId":%q,"shotId":%q,"shotRevisionId":%q,"artifactType":"image"}}`, project.ID, unit.ID, shot.ID, shot.CurrentRevisionID),
	}
	for _, row := range []any{
		&value,
		&model.ProductionTaskLink{ID: "failed-link", TaskID: value.ID, ProjectID: project.ID, UnitID: unit.ID, ShotID: shot.ID, ArtifactType: "image"},
		&model.CreditReservation{ID: "reservation", UserID: value.UserID, TaskID: value.ID, QuoteID: "quote", State: "settled", Charged: 0},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	return svc, db, shot, value
}

func TestFailedProductionTaskAllowsDeletionWithoutLosingHistory(t *testing.T) {
	for _, scope := range []string{"shot", "unit", "project", "replace"} {
		t.Run(scope, func(t *testing.T) {
			svc, db, shot, original := failedProductionDeletionFixture(t)
			var err error
			switch scope {
			case "shot":
				err = svc.DeleteProjectShot(original.UserID, shot.ProjectID, shot.ID)
			case "unit":
				err = svc.DeleteProjectUnit(original.UserID, shot.ProjectID, shot.UnitID)
			case "project":
				err = svc.DeleteProject(original.UserID, shot.ProjectID)
			case "replace":
				_, err = svc.ReplaceProjectUnitShots(original.UserID, shot.ProjectID, shot.UnitID, ReplaceProjectUnitShotsRequest{
					ExpectedRevision: ownedRevision(t, svc, shot.ProjectID),
					ExpectedShotIDs:  []string{shot.ID},
					Shots:            []ReplaceProjectUnitShotInput{{CreateProjectShotRequest: CreateProjectShotRequest{Title: "新镜头", Description: "新画面", DurationMs: 3000}}},
				})
			}
			if err != nil {
				t.Fatal(err)
			}
			for _, row := range []any{&model.Shot{}, &model.ShotRevision{}, &model.ProductionTaskLink{}} {
				key := "shot_id"
				if _, ok := row.(*model.Shot); ok {
					key = "id"
				}
				var count int64
				if err := db.Model(row).Where(key+" = ?", shot.ID).Count(&count).Error; err != nil || count != 0 {
					t.Fatalf("失效镜头未完整清理: %T count=%d err=%v", row, count, err)
				}
			}
			var stored model.Task
			if err := db.First(&stored, "id = ?", original.ID).Error; err != nil || stored.InputJSON != original.InputJSON || stored.Status != original.Status {
				t.Fatalf("任务历史被删除或改写: err=%v", err)
			}
			var reservation model.CreditReservation
			if err := db.First(&reservation, "task_id = ?", original.ID).Error; err != nil || reservation.State != "settled" || reservation.Charged != 0 {
				t.Fatalf("账务历史被改变: err=%v", err)
			}
			if _, err := svc.repo.RetryTask(original.UserID, &original, 8); err == nil {
				t.Fatal("删除后原任务仍能重新入队")
			}
		})
	}
}

func TestProductionDeletionRetainsProtectedReferencesAndRollsBack(t *testing.T) {
	for _, condition := range []string{"artifact", "approval", "timeline-reference", "stored-result", "recoverable", "logged-provider-receipt", "running", "unknown", "lease", "missing-identity", "unreadable-evidence", "foreign-owner"} {
		t.Run(condition, func(t *testing.T) {
			svc, db, shot, original := failedProductionDeletionFixture(t)
			var row any
			var mutationErr error
			switch condition {
			case "artifact":
				row = &model.ShotArtifact{ID: "artifact", ProjectID: shot.ProjectID, UnitID: shot.UnitID, ShotID: shot.ID, Type: "image", Version: 1}
			case "approval":
				row = &model.ShotApproval{ShotID: shot.ID, ProjectID: shot.ProjectID, UnitID: shot.UnitID, Type: "image", ArtifactID: "old-artifact", Revision: 1}
			case "timeline-reference":
				row = &model.ProductionResourceReference{OwnerID: shot.UnitID, ResourceID: "resource", Kind: "timeline", ProjectID: shot.ProjectID, UnitID: shot.UnitID, ShotID: shot.ID}
			case "stored-result":
				row = &model.Result{ID: "result", TaskID: original.ID, UserID: original.UserID, Kind: "generation_output", Payload: `{}`}
			case "recoverable", "unknown":
				mutationErr = db.Model(&model.CreditReservation{}).Where("task_id = ?", original.ID).Update("state", "review").Error
				if condition == "recoverable" {
					row = &model.RouteAttempt{ID: "attempt", TaskID: original.ID, DispatchState: "accepted"}
				}
			case "logged-provider-receipt":
				if err := db.Model(&model.CreditReservation{}).Where("task_id = ?", original.ID).Update("state", "review").Error; err != nil {
					t.Fatal(err)
				}
				mutationErr = db.Model(&model.Task{}).Where("id = ?", original.ID).Updates(map[string]any{"type": "canvas_video", "stage": "请求尚未提交"}).Error
				row = &model.ApiCallLog{ID: "receipt", TaskID: original.ID, UserID: original.UserID, Capability: "video", RequestKind: "poll", ProviderRequestID: "provider-job", Status: model.ApiCallStatusSucceeded}
			case "running":
				mutationErr = db.Model(&model.Task{}).Where("id = ?", original.ID).Update("status", model.TaskStatusRunning).Error
			case "lease":
				mutationErr = db.Model(&model.Task{}).Where("id = ?", original.ID).Updates(map[string]any{"lease_owner": "worker", "lease_expires_at": time.Now().Add(time.Minute)}).Error
			case "missing-identity":
				mutationErr = db.Model(&model.Task{}).Where("id = ?", original.ID).Update("input_json", `{}`).Error
			case "unreadable-evidence":
				mutationErr = db.Migrator().DropTable(&model.ApiCallLog{})
			case "foreign-owner":
				mutationErr = db.Model(&model.Project{}).Where("id = ?", shot.ProjectID).Update("user_id", "other-owner").Error
			}
			if mutationErr != nil {
				t.Fatal(mutationErr)
			}
			if row != nil {
				if err := db.Create(row).Error; err != nil {
					t.Fatal(err)
				}
			}
			err := svc.DeleteProjectShot(original.UserID, shot.ProjectID, shot.ID)
			if condition == "foreign-owner" {
				if !errors.Is(err, gorm.ErrRecordNotFound) {
					t.Fatalf("越权删除未拒绝: %v", err)
				}
			} else if !IsConflict(err) || !strings.Contains(err.Error(), "引用来源") {
				t.Fatalf("受保护镜头未返回引用冲突: %v", err)
			}
			var count int64
			if err := db.Model(&model.ProductionTaskLink{}).Where("task_id = ?", original.ID).Count(&count).Error; err != nil || count != 1 {
				t.Fatalf("拒绝删除仍丢失任务关联: count=%d err=%v", count, err)
			}
			if err := db.First(&model.Shot{}, "id = ?", shot.ID).Error; err != nil {
				t.Fatal("受保护镜头丢失")
			}
		})
	}
}

func TestProductionDeletionCannotRaceTaskRetry(t *testing.T) {
	svc, db, shot, original := failedProductionDeletionFixture(t)
	start := make(chan struct{})
	var deleteErr, retryErr error
	var group sync.WaitGroup
	group.Add(2)
	go func() {
		defer group.Done()
		<-start
		deleteErr = svc.DeleteProjectShot(original.UserID, shot.ProjectID, shot.ID)
	}()
	go func() {
		defer group.Done()
		<-start
		_, retryErr = svc.repo.RetryTask(original.UserID, &original, 8)
	}()
	close(start)
	group.Wait()
	var stored model.Task
	if err := db.First(&stored, "id = ?", original.ID).Error; err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := db.Model(&model.Shot{}).Where("id = ?", shot.ID).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if deleteErr == nil && retryErr == nil || count == 0 && stored.Status == model.TaskStatusQueued {
		t.Fatal("删除与重试交错产生了没有镜头的排队任务")
	}
	if count != 0 {
		var links int64
		if err := db.Model(&model.ProductionTaskLink{}).Where("task_id = ?", original.ID).Count(&links).Error; err != nil || links != 1 {
			t.Fatalf("删除失败后任务关联没有回滚: links=%d err=%v", links, err)
		}
	}
}
