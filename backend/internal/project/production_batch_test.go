package project

import (
	"encoding/json"
	"infinite-canvas/backend/internal/kernel"
	"infinite-canvas/backend/internal/model"
	localtask "infinite-canvas/backend/internal/task"
	"testing"
)

func TestProductionBatchFreezesCommandAndPersistsPartialReceipts(t *testing.T) {
	svc, db := newTestService(t, nil)
	project, unit, step, shot := seedWorkflowOutputFixture(t, svc, db)
	second, err := svc.CreateProjectShot("user-1", project.ID, CreateProjectShotRequest{UnitID: unit.ID, Title: "第二镜", Description: "第二镜画面", DurationMs: 3000})
	if err != nil {
		t.Fatal(err)
	}
	request := CreateBatchRequest{OperationID: "batch-operation", Kind: "video", ShotIDs: []string{shot.ID, second.ID}}
	batch, err := svc.CreateProductionBatch("user-1", project.ID, unit.ID, request)
	if err != nil {
		t.Fatal(err)
	}
	duplicate, err := svc.CreateProductionBatch("user-1", project.ID, unit.ID, request)
	if err != nil || duplicate.ID != batch.ID {
		t.Fatalf("批次重复创建: %+v %v", duplicate, err)
	}
	item := batch.Items[0]
	asset := model.Asset{ID: "batch-character", UserID: "user-1", Title: "固定角色"}
	version := model.AssetVersion{ID: "batch-character-v1", AssetID: asset.ID, Version: 1}
	if err := db.Create(&asset).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&version).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.ProjectAssetLink{ID: "batch-asset-link", ProjectID: project.ID, AssetID: asset.ID}).Error; err != nil {
		t.Fatal(err)
	}
	references, _ := json.Marshal([]model.ShotAssetReference{{ID: "batch-reference", ShotID: shot.ID, AssetVersionID: version.ID, Role: "reference", Status: "linked"}})
	if err := db.Model(&model.ShotRevision{}).Where("id = ?", shot.CurrentRevisionID).Update("asset_references_json", string(references)).Error; err != nil {
		t.Fatal(err)
	}
	command := localtask.CreateRequest{ProjectID: project.ID, Type: "canvas_video", Prompt: "原提示词", Input: map[string]any{"metadata": map[string]any{"clientOperationId": item.OperationID, "domainProjectId": project.ID, "unitId": unit.ID, "shotId": shot.ID, "shotRevisionId": shot.CurrentRevisionID, "workflowStepId": step.ID, "artifactType": "video"}}}
	frozen, err := svc.FreezeProductionCommand("user-1", project.ID, unit.ID, command)
	if err != nil {
		t.Fatal(err)
	}
	command.Prompt = "改动后提示词"
	replayed, err := svc.FreezeProductionCommand("user-1", project.ID, unit.ID, command)
	if err != nil || replayed.Prompt != frozen.Prompt {
		t.Fatalf("冻结请求被替换: %+v %v", replayed, err)
	}
	if _, err := svc.FreezeProductionCommand("user-2", project.ID, unit.ID, command); err == nil {
		t.Fatal("越权读取冻结请求")
	}
	// 模拟真实浏览器读取冻结命令，再通过 HTTP 提交；固定资产快照也必须保持哈希一致。
	wire, err := json.Marshal(frozen)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(wire, &frozen); err != nil {
		t.Fatal(err)
	}
	input, _ := json.Marshal(frozen.Input)
	hash, _ := localtask.ClientOperationHash(frozen)
	// 本地提交通过原任务密钥通道附带授权，批次持久快照不保存这些字段。
	frozen.Input["config"] = map[string]any{"apiKey": "test-credential", "baseUrl": "https://example.invalid"}
	withCredentials, _ := localtask.ClientOperationHash(frozen)
	if withCredentials != hash {
		t.Fatal("渠道授权改变了冻结生成请求的幂等身份")
	}
	task := model.Task{ID: "batch-task", UserID: "user-1", ProjectID: project.ID, Type: "canvas_video", Status: model.TaskStatusQueued, ClientOperationID: &item.OperationID, ClientOperationHash: hash, InputJSON: string(input)}
	if err := svc.repo.CreateTaskWithActiveLimit(&task, 5); err != nil {
		t.Fatal(err)
	}
	if err := svc.RecordProductionAdmission("user-1", batch.Items[1].OperationID, kernel.BadAuthRequest("所选模型暂不可用")); err != nil {
		t.Fatal(err)
	}
	views, err := svc.ListProductionBatches("user-1", project.ID, unit.ID)
	if err != nil || len(views) != 1 {
		t.Fatalf("回执丢失: %+v %v", views, err)
	}
	accepted, rejected := 0, 0
	for _, receipt := range views[0].Items {
		if receipt.TaskID == task.ID {
			accepted++
		}
		if receipt.Error == "所选模型暂不可用" {
			rejected++
		}
	}
	if accepted != 1 || rejected != 1 {
		t.Fatalf("部分受理回执不完整: %+v", views)
	}
	task.ID = "duplicate"
	if err := svc.repo.CreateTaskWithActiveLimit(&task, 5); err == nil {
		t.Fatal("重复创建受理任务")
	}
	var count int64
	db.Model(&model.Task{}).Where("client_operation_id = ?", item.OperationID).Count(&count)
	if count != 1 {
		t.Fatalf("任务被重复受理: %d", count)
	}
}

func TestUploadedCandidateAndForgedTaskOutput(t *testing.T) {
	svc, db := newTestService(t, nil)
	project, unit, step, shot := seedWorkflowOutputFixture(t, svc, db)
	task, _ := createSucceededTask(t, db, "canonical-task", "canonical-resource", project.ID, "video")
	resource := model.Resource{ID: "uploaded-video", UserID: "user-1", Kind: "video", Status: model.ResourceStatusReady}
	if err := db.Create(&resource).Error; err != nil {
		t.Fatal(err)
	}
	_, err := svc.RegisterTaskOutput("user-1", project.ID, step.ID, RegisterTaskOutputRequest{TaskID: task.ID, UnitID: unit.ID, ShotID: shot.ID, ShotRevisionID: shot.CurrentRevisionID, ResourceID: resource.ID, ArtifactType: "video"})
	if err == nil {
		t.Fatal("将无关资源冒充原任务输出")
	}
	request := UploadCandidateRequest{ResourceID: resource.ID, ShotRevisionID: shot.CurrentRevisionID}
	first, err := svc.RegisterUploadedCandidate("user-1", project.ID, shot.ID, "video", request)
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.RegisterUploadedCandidate("user-1", project.ID, shot.ID, "video", request)
	if err != nil || first.ID != second.ID || second.Selected {
		t.Fatalf("重复上传未去重或被自动定稿: %+v %v", second, err)
	}
}
