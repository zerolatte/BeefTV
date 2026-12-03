package project

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"infinite-canvas/backend/internal/model"
	localtask "infinite-canvas/backend/internal/task"

	"gorm.io/gorm"
)

func TestURLProductionOutputsSyncAllHistoricalCandidatesIdempotently(t *testing.T) {
	svc, db := newTestService(t, nil)
	project, unit, step, shot := seedWorkflowOutputFixture(t, svc, db)
	step = workflowStepByKey(t, seedUnitWorkflow(t, svc, project.ID, unit.ID), "storyboard")
	now := time.Now()
	input, _ := json.Marshal(map[string]any{"metadata": map[string]any{
		"domainProjectId": project.ID, "unitId": unit.ID, "workflowStepId": step.ID,
		"shotId": shot.ID, "shotRevisionId": shot.CurrentRevisionID, "artifactType": "storyboard",
	}})
	task := model.Task{ID: "url-only-task", UserID: "user-1", ProjectID: project.ID, Type: "canvas_image", Status: model.TaskStatusSucceeded,
		InputJSON: string(input), ResultJSON: `{"images":[{"url":"https://example.invalid/first.png"},{"url":"https://example.invalid/second.png"}]}`, CreatedAt: now, UpdatedAt: now}
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.ProductionTaskLink{ID: "url-task-link", TaskID: task.ID, ProjectID: project.ID, UnitID: unit.ID, ShotID: shot.ID, WorkflowStepID: step.ID, ArtifactType: "storyboard", CreatedAt: now, UpdatedAt: now}).Error; err != nil {
		t.Fatal(err)
	}
	for index := range 2 {
		resource := model.Resource{ID: fmt.Sprintf("url-resource-%d", index), UserID: "user-1", Kind: "image", Status: model.ResourceStatusReady, MimeType: "image/png", Size: 1024, CreatedAt: now, UpdatedAt: now}
		if err := db.Create(&resource).Error; err != nil {
			t.Fatal(err)
		}
		seedCanonicalProductionOutput(t, db, task, localtask.CanonicalOutput{OutputIndex: index, MediaType: "image", ResourceID: resource.ID})
	}
	newShot, _, err := svc.CreateShotRevision("user-1", project.ID, shot.ID, ShotRevisionInput{PlotDescription: "返修后的镜头", DurationMs: 20000})
	if err != nil || newShot.CurrentRevisionID == shot.CurrentRevisionID {
		t.Fatalf("更新镜头修订失败：%+v %v", newShot, err)
	}
	for range 2 {
		if err := svc.SyncProductionOutputs("user-1", project.ID, unit.ID); err != nil {
			t.Fatalf("只同步原任务结果失败：%v", err)
		}
	}
	var artifacts []model.ShotArtifact
	if err := db.Where("task_id = ?", task.ID).Find(&artifacts).Error; err != nil || len(artifacts) != 2 {
		t.Fatalf("多输出登记不完整或重复：%+v %v", artifacts, err)
	}
	for _, artifact := range artifacts {
		if artifact.RevisionID != shot.CurrentRevisionID || artifact.Status != "stale" || artifact.Selected || artifact.UnitID != unit.ID {
			t.Fatalf("迟到结果未固定历史修订：%+v", artifact)
		}
	}
	var representations []model.AssetRepresentation
	if err := db.Where("task_id = ?", task.ID).Order("role").Find(&representations).Error; err != nil || len(representations) != 2 {
		t.Fatalf("输出槽位重复：%+v %v", representations, err)
	}
	if representations[0].Role != "output" || representations[1].Role != "output:1" {
		t.Fatalf("未保留输出索引：%+v", representations)
	}
	var tasks int64
	if err := db.Model(&model.Task{}).Count(&tasks).Error; err != nil || tasks != 1 {
		t.Fatalf("补登记不应创建新任务：%d %v", tasks, err)
	}
	if err := svc.SyncProductionOutputs("user-2", project.ID, unit.ID); err == nil {
		t.Fatal("跨账号不得同步")
	}
}

func TestURLProductionOutputsReportPendingAndPreservePartialProgress(t *testing.T) {
	svc, db := newTestService(t, nil)
	project, unit, step, shot := seedWorkflowOutputFixture(t, svc, db)
	step = workflowStepByKey(t, seedUnitWorkflow(t, svc, project.ID, unit.ID), "storyboard")
	input, _ := json.Marshal(map[string]any{"metadata": map[string]any{"domainProjectId": project.ID, "unitId": unit.ID, "workflowStepId": step.ID, "shotId": shot.ID, "shotRevisionId": shot.CurrentRevisionID, "artifactType": "storyboard"}})
	task := model.Task{ID: "partial-url-task", UserID: "user-1", ProjectID: project.ID, Type: "canvas_image", Status: model.TaskStatusSucceeded, InputJSON: string(input), ResultJSON: `{"images":[{"url":"https://example.invalid/a.png"},{"url":"https://example.invalid/b.png"}]}`}
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.RegisterTaskOutputFromTask(task, task.InputJSON); err == nil || !strings.Contains(err.Error(), "继续取回原任务") {
		t.Fatalf("零登记不能假成功：%v", err)
	}
	resource := model.Resource{ID: "partial-ready", UserID: "user-1", Kind: "image", Status: model.ResourceStatusReady}
	if err := db.Create(&resource).Error; err != nil {
		t.Fatal(err)
	}
	seedCanonicalProductionOutput(t, db, task, localtask.CanonicalOutput{OutputIndex: 1, MediaType: "image", ResourceID: resource.ID})
	for range 2 {
		if err := svc.RegisterTaskOutputFromTask(task, task.InputJSON); err == nil {
			t.Fatal("部分取回不能伪报全部登记成功")
		}
	}
	var artifacts int64
	db.Model(&model.ShotArtifact{}).Where("task_id = ?", task.ID).Count(&artifacts)
	if artifacts != 1 {
		t.Fatalf("可用输出应先保留且去重：%d", artifacts)
	}
	var representation model.AssetRepresentation
	if err := db.First(&representation, "task_id = ?", task.ID).Error; err != nil || representation.Role != "output:1" {
		t.Fatalf("缺失输出0不能让输出1重新编号：%+v %v", representation, err)
	}
	if err := db.Model(&model.Result{}).Where("task_id = ?", task.ID).Update("payload", "{").Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.RegisterTaskOutputFromTask(task, task.InputJSON); err == nil {
		t.Fatal("权威记录损坏不能按无结果处理")
	}
}

func seedCanonicalProductionOutput(t *testing.T, db *gorm.DB, task model.Task, output localtask.CanonicalOutput) {
	t.Helper()
	payload, err := localtask.EncodeOutputPayload(output)
	if err != nil {
		t.Fatal(err)
	}
	row := model.Result{ID: localtask.OutputResultID(task.ID, output.OutputIndex), UserID: task.UserID, TaskID: task.ID, Kind: localtask.ResultKindGenerationOutput, Payload: payload, CreatedAt: time.Now()}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
}
