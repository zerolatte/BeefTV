package project

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"infinite-canvas/backend/internal/kernel"
	"infinite-canvas/backend/internal/model"
	"infinite-canvas/backend/internal/repository"

	"gorm.io/gorm"
)

func TestReorderProjectUnitShotsPreservesProductionAndOtherUnit(t *testing.T) {
	svc, db := newTestService(t, nil)
	project, unit, step, first := seedWorkflowOutputFixture(t, svc, db)
	second := createOrderedShot(t, svc, project.ID, unit.ID, 1)
	other := seedChapter(t, svc, project.ID)
	_ = createOrderedShot(t, svc, project.ID, other.ID, 7)
	task, resource := createSucceededTask(t, db, "order-task", "order-resource", project.ID, "video")
	registerShotOutput(t, svc, project.ID, step.ID, task.ID, unit.ID, first.ID, first.CurrentRevisionID, "video", resource.ID)
	artifacts, err := svc.repo.ProjectUnitShotArtifacts(project.ID, unit.ID)
	if err != nil || len(artifacts) != 1 {
		t.Fatalf("产物夹具失败: %+v %v", artifacts, err)
	}
	approval, err := svc.ApproveShot("user-1", project.ID, first.ID, "video", ApproveShotRequest{ArtifactID: artifacts[0].ID, ShotRevisionID: first.CurrentRevisionID})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.First(&approval, "shot_id = ? AND type = ?", first.ID, "video").Error; err != nil {
		t.Fatal(err)
	}
	timeline := model.UnitTimeline{ProjectID: project.ID, UnitID: unit.ID, Revision: 4, TimelineJSON: `{"version":2,"clips":[{"id":"clip-1","startMs":1000}]}`, UpdatedAt: time.Now()}
	delivery := model.ProjectDelivery{ID: "order-delivery", UserID: "user-1", ProjectID: project.ID, UnitID: unit.ID, OperationID: "order-delivery-op", TimelineRevision: 4, TimelineJSON: timeline.TimelineJSON}
	for _, row := range []any{&timeline, &delivery} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	beforeShots := loadOrderShots(t, db, project.ID)
	var beforeRevisions []model.ShotRevision
	if err := db.Order("id").Find(&beforeRevisions).Error; err != nil {
		t.Fatal(err)
	}
	expected := ownedRevision(t, svc, project.ID)
	result, err := svc.ReorderProjectUnitShots("user-1", project.ID, unit.ID, ReorderProjectUnitShotsRequest{ShotIDs: []string{second.ID, first.ID}, ExpectedRevision: expected})
	if err != nil || result.Revision != expected+1 || !reflect.DeepEqual(result.ShotIDs, []string{second.ID, first.ID}) {
		t.Fatalf("排序回执错误: %+v %v", result, err)
	}
	afterShots := loadOrderShots(t, db, project.ID)
	for index, before := range beforeShots {
		after := afterShots[index]
		wantPosition := before.Position
		if before.ID == first.ID {
			wantPosition = 1
		} else if before.ID == second.ID {
			wantPosition = 0
		}
		if after.Position != wantPosition {
			t.Fatalf("镜头位置错误: %+v", after)
		}
		after.Position = before.Position
		if !reflect.DeepEqual(after, before) {
			t.Fatalf("排序改变镜头制作内容或修订: %s", before.ID)
		}
	}
	var afterRevisions []model.ShotRevision
	if err := db.Order("id").Find(&afterRevisions).Error; err != nil || !reflect.DeepEqual(beforeRevisions, afterRevisions) {
		t.Fatalf("排序改变历史修订: %v", err)
	}
	var storedApproval model.ShotApproval
	if err := db.First(&storedApproval, "shot_id = ? AND type = ?", first.ID, "video").Error; err != nil || !reflect.DeepEqual(storedApproval, approval) {
		t.Fatalf("排序改变人工定稿: %+v %v", storedApproval, err)
	}
	currentArtifacts, err := svc.repo.ProjectUnitShotArtifacts(project.ID, unit.ID)
	if err != nil || !currentArtifacts[0].Selected || currentArtifacts[0].NeedsReview {
		t.Fatalf("排序使定稿失效: %+v %v", currentArtifacts, err)
	}
	var storedTimeline model.UnitTimeline
	var storedDelivery model.ProjectDelivery
	if err := db.First(&storedTimeline, "unit_id = ?", unit.ID).Error; err != nil || storedTimeline.Revision != timeline.Revision || storedTimeline.TimelineJSON != timeline.TimelineJSON {
		t.Fatalf("排序改变剪辑: %+v %v", storedTimeline, err)
	}
	if err := db.First(&storedDelivery, "id = ?", delivery.ID).Error; err != nil || storedDelivery.TimelineJSON != delivery.TimelineJSON || storedDelivery.TimelineRevision != delivery.TimelineRevision {
		t.Fatalf("排序改变交付快照: %+v %v", storedDelivery, err)
	}
	if ownedRevision(t, svc, project.ID) != result.Revision {
		t.Fatal("项目修订错误")
	}
}

func TestReorderProjectUnitShotsRejectsInvalidScopeAndStaleRevision(t *testing.T) {
	svc, db := newTestService(t, nil)
	project := seedProject(t, db, model.Project{ID: "order-project", UserID: "user-1", Name: "排序"})
	unit, other := seedChapter(t, svc, project.ID), seedChapter(t, svc, project.ID)
	first, second := createOrderedShot(t, svc, project.ID, unit.ID, 0), createOrderedShot(t, svc, project.ID, unit.ID, 1)
	foreignShot := createOrderedShot(t, svc, project.ID, other.ID, 0)
	revision := ownedRevision(t, svc, project.ID)
	before := loadOrderShots(t, db, project.ID)
	for _, tc := range []struct {
		name, user, unit string
		ids              []string
		expected         int64
		status           int
		reason           string
	}{
		{"越权账号", "user-2", unit.ID, []string{second.ID, first.ID}, revision, 404, "not_found"},
		{"缺少章节", "user-1", "missing", []string{second.ID, first.ID}, revision, 404, "not_found"},
		{"缺少修订", "user-1", unit.ID, []string{second.ID, first.ID}, 0, 400, ""},
		{"空列表", "user-1", unit.ID, nil, revision, 400, ""},
		{"空编号", "user-1", unit.ID, []string{"", first.ID}, revision, 400, ""},
		{"重复编号", "user-1", unit.ID, []string{first.ID, first.ID}, revision, 400, ""},
		{"缺少镜头", "user-1", unit.ID, []string{first.ID}, revision, 409, "project_unit_shots_changed"},
		{"跨集镜头", "user-1", unit.ID, []string{foreignShot.ID, first.ID}, revision, 409, "project_unit_shots_changed"},
		{"旧修订", "user-1", unit.ID, []string{second.ID, first.ID}, revision - 1, 409, "project_revision_conflict"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.ReorderProjectUnitShots(tc.user, project.ID, tc.unit, ReorderProjectUnitShotsRequest{ShotIDs: tc.ids, ExpectedRevision: tc.expected})
			var failure *kernel.AppError
			if !errors.As(err, &failure) || failure.Status != tc.status || (tc.reason != "" && string(failure.Reason) != tc.reason) {
				t.Fatalf("错误合同不符: %v", err)
			}
			if !reflect.DeepEqual(before, loadOrderShots(t, db, project.ID)) || ownedRevision(t, svc, project.ID) != revision {
				t.Fatal("拒绝排序仍修改了镜头或项目修订")
			}
		})
	}
	if _, err := svc.UpdateProject("user-1", project.ID, UpdateProjectRequest{Status: "archived"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ReorderProjectUnitShots("user-1", project.ID, unit.ID, ReorderProjectUnitShotsRequest{ShotIDs: []string{second.ID, first.ID}, ExpectedRevision: ownedRevision(t, svc, project.ID)}); err == nil {
		t.Fatal("归档项目仍可排序")
	}
}

func TestReorderProjectUnitShotsRollsBackPartialUpdates(t *testing.T) {
	svc, db := newTestService(t, nil)
	project := seedProject(t, db, model.Project{ID: "order-rollback", UserID: "user-1", Name: "回滚"})
	unit := seedChapter(t, svc, project.ID)
	first, second := createOrderedShot(t, svc, project.ID, unit.ID, 0), createOrderedShot(t, svc, project.ID, unit.ID, 1)
	revision := ownedRevision(t, svc, project.ID)
	before := loadOrderShots(t, db, project.ID)
	if err := db.Exec("CREATE TRIGGER reject_second_order_update BEFORE UPDATE OF position ON shots WHEN NEW.position = 1 BEGIN SELECT RAISE(ABORT, 'fixture update failure'); END;").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ReorderProjectUnitShots("user-1", project.ID, unit.ID, ReorderProjectUnitShotsRequest{ShotIDs: []string{second.ID, first.ID}, ExpectedRevision: revision}); err == nil {
		t.Fatal("中途失败未上抛")
	}
	if !reflect.DeepEqual(before, loadOrderShots(t, db, project.ID)) || ownedRevision(t, svc, project.ID) != revision {
		t.Fatal("中途失败未回滚全部位置和项目修订")
	}
}

func TestReorderProjectUnitShotsTransactionRechecksOwnershipAndMembership(t *testing.T) {
	svc, db := newTestService(t, nil)
	project := seedProject(t, db, model.Project{ID: "order-race", UserID: "user-1", Name: "并发"})
	unit := seedChapter(t, svc, project.ID)
	first := createOrderedShot(t, svc, project.ID, unit.ID, 0)
	ids, revision := []string{first.ID}, ownedRevision(t, svc, project.ID)
	_ = createOrderedShot(t, svc, project.ID, unit.ID, 1)
	if err := svc.repo.ReorderProjectUnitShotsActive("user-1", project.ID, unit.ID, ids, revision); !errors.Is(err, repository.ErrProjectRevisionConflict) {
		t.Fatalf("事务未拒绝过期修订: %v", err)
	}
	if err := svc.repo.ReorderProjectUnitShotsActive("user-1", project.ID, unit.ID, ids, ownedRevision(t, svc, project.ID)); !errors.Is(err, repository.ErrProjectUnitShotsChanged) {
		t.Fatalf("事务未校验完整镜头集合: %v", err)
	}
	if err := db.Model(&model.Project{}).Where("id = ?", project.ID).Update("user_id", "user-2").Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.repo.ReorderProjectUnitShotsActive("user-1", project.ID, unit.ID, ids, revision); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("事务未重新核对账号归属: %v", err)
	}
}

func createOrderedShot(t *testing.T, svc *Service, projectID, unitID string, position int) model.Shot {
	t.Helper()
	shot, err := svc.CreateProjectShot("user-1", projectID, CreateProjectShotRequest{UnitID: unitID, Title: "排序镜头", Description: "人物推门", DurationMs: 3000, Position: position})
	if err != nil {
		t.Fatal(err)
	}
	return shot
}

func loadOrderShots(t *testing.T, db *gorm.DB, projectID string) []model.Shot {
	t.Helper()
	var shots []model.Shot
	if err := db.Where("project_id = ?", projectID).Order("id").Find(&shots).Error; err != nil {
		t.Fatal(err)
	}
	return shots
}
