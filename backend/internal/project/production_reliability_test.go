package project

import (
	"encoding/json"
	"infinite-canvas/backend/internal/model"
	"testing"
	"time"
)

func TestManualApprovalPreservesOldVersionAndRejectsStaleWrites(t *testing.T) {
	svc, db := newTestService(t, nil)
	project, unit, step, shot := seedWorkflowOutputFixture(t, svc, db)
	task, resource := createSucceededTask(t, db, "manual-task", "manual-resource", project.ID, "video")
	registerShotOutput(t, svc, project.ID, step.ID, task.ID, unit.ID, shot.ID, shot.CurrentRevisionID, "video", resource.ID)
	artifacts, err := svc.repo.ProjectUnitShotArtifacts(project.ID, unit.ID)
	if err != nil || len(artifacts) != 1 || artifacts[0].Selected {
		t.Fatalf("生成不应自动定稿: %+v %v", artifacts, err)
	}
	request := ApproveShotRequest{ArtifactID: artifacts[0].ID, ShotRevisionID: shot.CurrentRevisionID}
	approval, err := svc.ApproveShot("user-1", project.ID, shot.ID, "video", request)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ApproveShot("user-2", project.ID, shot.ID, "video", request); err == nil {
		t.Fatal("越权定稿成功")
	}
	if _, err := svc.ApproveShot("user-1", project.ID, shot.ID, "video", request); err == nil {
		t.Fatal("旧版本覆盖定稿")
	}
	next, _, err := svc.CreateShotRevision("user-1", project.ID, shot.ID, ShotRevisionInput{PlotDescription: "修改后画面", DurationMs: 3000})
	if err != nil {
		t.Fatal(err)
	}
	artifacts, err = svc.repo.ProjectUnitShotArtifacts(project.ID, unit.ID)
	if err != nil || !artifacts[0].Selected || !artifacts[0].NeedsReview {
		t.Fatalf("旧定稿应保留且待复核: %+v %v", artifacts, err)
	}
	if err := svc.DeleteProjectShot("user-1", project.ID, shot.ID); err == nil {
		t.Fatal("删除了已有产物镜头")
	}
	request.ExpectedRevision = approval.Revision
	request.ShotRevisionID = next.CurrentRevisionID
	if _, err := svc.ApproveShot("user-1", project.ID, shot.ID, "video", request); err != nil {
		t.Fatal(err)
	}
	artifacts, _ = svc.repo.ProjectUnitShotArtifacts(project.ID, unit.ID)
	if artifacts[0].NeedsReview {
		t.Fatal("明确复核后仍标为待复核")
	}
}

func TestUnitTimelineIsolationConflictAndMediaGuard(t *testing.T) {
	svc, db := newTestService(t, nil)
	project := seedProject(t, db, model.Project{ID: "timeline-project", UserID: "user-1", Name: "两集"})
	first := seedChapter(t, svc, project.ID)
	second, err := svc.CreateProjectUnit("user-1", project.ID, CreateProjectUnitRequest{Title: "第二集", Kind: "episode"})
	if err != nil {
		t.Fatal(err)
	}
	resource := model.Resource{ID: "timeline-video", UserID: "user-1", Kind: "video", Status: model.ResourceStatusReady, DurationMs: 3000, CreatedAt: time.Now()}
	if err := db.Create(&resource).Error; err != nil {
		t.Fatal(err)
	}
	raw := json.RawMessage(`{"version":2,"tracks":[{"id":"v","kind":"video"}],"clips":[{"id":"c","nodeId":"resource:timeline-video","kind":"video","trackId":"v","startMs":0,"durationMs":2000,"directMedia":{"id":"timeline-video","kind":"video","storageKey":"resource:timeline-video"}}],"durationMs":2000}`)
	saved, err := svc.SaveUnitTimeline("user-1", project.ID, first.ID, SaveTimelineRequest{Timeline: raw})
	if err != nil || saved.Revision != 1 {
		t.Fatalf("保存失败: %+v %v", saved, err)
	}
	if _, err := svc.SaveUnitTimeline("user-1", project.ID, first.ID, SaveTimelineRequest{Timeline: raw}); err == nil {
		t.Fatal("旧修订覆盖成功")
	}
	other, err := svc.GetUnitTimeline("user-1", project.ID, second.ID)
	if err != nil || other.Revision != 0 || other.Timeline != nil {
		t.Fatalf("剪辑串集: %+v %v", other, err)
	}
	if _, err := svc.GetUnitTimeline("user-2", project.ID, first.ID); err == nil {
		t.Fatal("越权读取成功")
	}
	if err := db.Model(&resource).Update("duration_ms", 1000).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveUnitTimeline("user-1", project.ID, first.ID, SaveTimelineRequest{ExpectedRevision: 1, Timeline: raw}); err == nil {
		t.Fatal("短素材覆盖原裁剪")
	}
	var refs int64
	if err := db.Model(&model.ProductionResourceReference{}).Where("resource_id = ?", resource.ID).Count(&refs).Error; err != nil || refs != 1 {
		t.Fatalf("缺少资源引用: %d %v", refs, err)
	}
}

func TestProductionStyleCopyAndHistoricalReferences(t *testing.T) {
	svc, db := newTestService(t, nil)
	project, unit, _, shot := seedWorkflowOutputFixture(t, svc, db)
	asset := model.Asset{ID: "history-role", UserID: "user-1", Title: "固定角色"}
	version := model.AssetVersion{ID: "history-role-v1", AssetID: asset.ID, Version: 1}
	link := model.ProjectAssetLink{ID: "history-link", ProjectID: project.ID, AssetID: asset.ID}
	for _, row := range []any{&asset, &version, &link} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	reference, err := svc.LinkShotAsset("user-1", project.ID, shot.ID, LinkShotAssetRequest{AssetVersionID: version.ID, Role: "reference"})
	if err != nil {
		t.Fatal(err)
	}
	current, err := svc.repo.ShotForProject(project.ID, shot.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&project).Update("style_profile_json", `{"description":"新风格"}`).Error; err != nil {
		t.Fatal(err)
	}
	previousRevision := current.CurrentRevisionID
	if err := svc.ApplyShotProjectStyle("user-1", project.ID, shot.ID, previousRevision); err != nil {
		t.Fatal(err)
	}
	if err := svc.ApplyShotProjectStyle("user-1", project.ID, shot.ID, previousRevision); err == nil {
		t.Fatal("旧页面覆盖了风格修订")
	}
	copied, err := svc.CopyProductionUnit("user-1", project.ID, unit.ID)
	if err != nil {
		t.Fatal(err)
	}
	shots, err := svc.repo.ProjectUnitShots(project.ID, copied.ID)
	if err != nil || len(shots) != 1 || shots[0].ID == shot.ID {
		t.Fatalf("复制镜头身份错误: %+v %v", shots, err)
	}
	refs, err := svc.repo.ProjectUnitShotAssetReferences(project.ID, copied.ID)
	if err != nil || len(refs) != 1 || refs[0].AssetVersionID != version.ID || refs[0].ShotID != shots[0].ID {
		t.Fatalf("固定版本复制错误: %+v %v", refs, err)
	}
	if err := svc.UnlinkShotAsset("user-1", project.ID, shot.ID, reference.ID); err != nil {
		t.Fatal(err)
	}
	// 移除所有当前业务引用后，历史修订仍阻止删除固定版本。
	if err := db.Where("asset_version_id = ?", version.ID).Delete(&model.ShotAssetReference{}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Delete(&link).Error; err != nil {
		t.Fatal(err)
	}
	history, err := svc.repo.AssetBusinessReferences("user-1", asset.ID)
	if err != nil || len(history) == 0 || history[0].Kind != "镜头历史修订" {
		t.Fatalf("历史依赖丢失: %+v %v", history, err)
	}
}
