package bootstrap

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"infinite-canvas/backend/internal/generation"
	"infinite-canvas/backend/internal/model"
	"infinite-canvas/backend/internal/project"
	localtask "infinite-canvas/backend/internal/task"
)

// 使用真实平台装配、迁移、模板、报价和受理事务；不启动 worker，不会调用模型上游。
func TestPlatformAssetGenerationHTTPAdmissionAndMigration(t *testing.T) {
	f := newCatalogFixture(t)
	user := f.user(t)
	var migrationCount int64
	if err := f.runtime.db.Table("local_schema_migrations").Where("version = ? AND name = ?", 32, "asset-generation-batches").Count(&migrationCount).Error; err != nil || migrationCount != 1 {
		t.Fatalf("平台未执行资产批次追加迁移：%d %v", migrationCount, err)
	}
	imageModel := catalogModel("asset-image", "image", "openai-image", catalogVariant(nil, catalogAmount(3)))
	channel := f.createChannel(t, "资产生成HTTP测试渠道", imageModel)
	item := f.models(t, channel.ID, "").Items[0]
	f.admin.call(t, "PUT", "/admin/prices", map[string]any{"modelId": item.ID, "variantId": item.Variants[0].ID, "unitCredits": 3, "published": true}, 200)
	f.admin.call(t, "POST", "/admin/accounts/"+user.userID+"/credits", map[string]any{"amount": 30, "operationId": "asset-http-credit", "reason": "资产链路集成测试"}, 200)
	created := catalogData[struct {
		Project model.Project `json:"project"`
	}](t, user.call(t, "POST", "/projects", map[string]any{"name": "资产HTTP集成项目"}, 200))
	projectID := created.Project.ID
	base := "/projects/" + projectID
	character := catalogData[project.CharacterDetail](t, user.call(t, "POST", base+"/characters", map[string]any{"name": "测试角色", "definition": map[string]any{"appearance": "灰色长衫", "role": "主角"}}, 200))
	candidates := catalogData[struct {
		Candidates []model.ProjectAssetCandidate `json:"candidates"`
	}](t, user.call(t, "POST", base+"/asset-candidates", project.CreateAssetCandidatesRequest{Candidates: []project.AssetCandidateInput{
		{Name: "旧院落", Category: "environment", Details: map[string]any{"description": "木门石墙与下午光照"}},
		{Name: "旧铜钥匙", Category: "prop", Details: map[string]any{"description": "细长铜制钥匙"}},
	}}, 200))
	candidateIDs := []string{candidates.Candidates[0].ID, candidates.Candidates[1].ID}
	confirmed := catalogData[project.ConfirmAssetBatchResult](t, user.call(t, "POST", base+"/asset-candidates/confirm-batch", project.ConfirmAssetBatchRequest{Selection: project.AssetSelection{Mode: "ids", IDs: candidateIDs}}, 200))
	if confirmed.ConfirmedCount != 2 || confirmed.FailedCount != 0 {
		t.Fatalf("批量确认未成功：%+v", confirmed)
	}
	assetIDs := []string{character.Asset.ID, confirmed.Results[0].AssetID, confirmed.Results[1].AssetID}
	// 队列已满时仍能完整准备、报价并确认；只有实际受理会等待名额。
	policy, err := f.runtime.service.RuntimePolicy()
	if err != nil || policy.Task.ActiveTaskLimit < 1 {
		t.Fatalf("有效平台策略不可用：%+v %v", policy.Task, err)
	}
	capacityRows := make([]model.Task, 0, policy.Task.ActiveTaskLimit)
	for i := range policy.Task.ActiveTaskLimit {
		capacityRows = append(capacityRows, model.Task{ID: fmt.Sprintf("capacity-%d", i), UserID: user.userID, Type: "canvas_image", Status: model.TaskStatusQueued})
	}
	if err := f.runtime.db.CreateInBatches(&capacityRows, 25).Error; err != nil {
		t.Fatal(err)
	}
	request := project.CreateAssetGenerationBatchRequest{OperationID: "asset-http-batch", Selection: project.AssetSelection{Mode: "ids", IDs: assetIDs}, Model: item.ModelKey,
		Config: map[string]any{"channelId": channel.ID, "model": item.ModelKey, "variantId": item.Variants[0].ID, "size": "1024x1024"}}
	batch := catalogData[project.AssetGenerationBatchView](t, user.call(t, "POST", base+"/asset-generation-batches", request, 200))
	if batch.State != "awaiting_confirmation" || batch.TotalCredits != 9 || len(batch.Items) != 3 {
		t.Fatalf("真实报价或预览类型不一致：%+v", batch)
	}
	replayed := catalogData[project.AssetGenerationBatchView](t, user.call(t, "POST", base+"/asset-generation-batches", request, 200))
	if replayed.ID != batch.ID {
		t.Fatal("同一HTTP操作重复创建批次")
	}
	batchPath := base + "/asset-generation-batches/" + batch.ID
	batch = catalogData[project.AssetGenerationBatchView](t, user.call(t, "POST", batchPath+"/confirm", map[string]any{"revision": batch.Revision}, 200))
	if batch.State != "running" {
		t.Fatalf("确认未激活后台批次：%+v", batch)
	}
	if err := f.runtime.service.ProjectService().AdvanceAssetGenerationBatches(context.Background()); err != nil {
		t.Fatal(err)
	}
	batch = catalogData[project.AssetGenerationBatchView](t, user.call(t, "GET", batchPath, nil, 200))
	if batch.Items[0].State != "pending" || batch.Items[0].Reason != "active_task_limit" || batch.Items[0].TaskID != nil {
		t.Fatalf("容量满没有保持待受理：%+v", batch.Items[0])
	}
	if err := f.runtime.db.Where("user_id = ? AND id LIKE ?", user.userID, "capacity-%").Delete(&model.Task{}).Error; err != nil {
		t.Fatal(err)
	}
	// 浏览器不能凭批次操作标识绕过后台租约，失败事务不得预占费用。
	var stored model.AssetGenerationBatchItem
	if err := f.runtime.db.First(&stored, "id = ?", batch.Items[0].ID).Error; err != nil {
		t.Fatal(err)
	}
	var command localtask.CreateRequest
	var price model.AssetGenerationPrice
	if json.Unmarshal([]byte(stored.RequestJSON), &command) != nil || json.Unmarshal([]byte(stored.PriceJSON), &price) != nil {
		t.Fatal("批次持久请求或报价无法读取")
	}
	command.QuoteID = price.QuoteID
	guard := user.call(t, "POST", "/tasks", command, 409)
	if guard["reason"] != "batch_lease_expired" {
		t.Fatalf("缺少真实批次租约应被拒绝：%+v", guard)
	}
	account := catalogData[model.CreditAccount](t, user.call(t, "GET", "/credits", nil, 200))
	if account.Available != 30 || account.Frozen != 0 {
		t.Fatalf("拒绝受理仍扣款：%+v", account)
	}
	for range 3 {
		if err := f.runtime.service.ProjectService().AdvanceAssetGenerationBatches(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	page := catalogData[project.AssetGenerationBatchPage](t, user.call(t, "GET", base+"/asset-generation-batches?page=1&pageSize=10", nil, 200))
	if page.Total != 1 || len(page.Items) != 1 || page.Items[0].State != "running" {
		t.Fatalf("回执列表或运行状态不真实：%+v", page)
	}
	for _, entry := range page.Items[0].Items {
		if entry.State != "admitted" || entry.TaskID == nil || entry.Task == nil || entry.Task.Outcome == nil || entry.Task.Outcome.Phase != "running" {
			t.Fatalf("真实受理结果未回填：%+v", entry)
		}
		var task model.Task
		if err := f.runtime.db.First(&task, "id = ?", *entry.TaskID).Error; err != nil {
			t.Fatal(err)
		}
		var input generation.Input
		if err := json.Unmarshal([]byte(task.InputJSON), &input); err != nil || input.Config.Count != "1" {
			t.Fatalf("准备请求无法被真实生成器类型解析：%v %+v", err, input.Config)
		}
		if input.Prompt != task.Prompt || !strings.Contains(input.Prompt, entry.AssetTitle) || input.Metadata["sourceAssetVersionId"] != entry.SourceAssetVersionID || input.Metadata["promptTemplateOperation"] != nil {
			t.Fatalf("模板或来源快照在实际准入中丢失：%+v", input)
		}
	}
	account = catalogData[model.CreditAccount](t, user.call(t, "GET", "/credits", nil, 200))
	if account.Available != 21 || account.Frozen != 9 {
		t.Fatalf("三项没有按逐项受理准确预占：%+v", account)
	}
	if err := f.runtime.service.ProjectService().AdvanceAssetGenerationBatches(context.Background()); err != nil {
		t.Fatal(err)
	}
	counts := catalogRows(t, f.runtime)
	if counts["tasks"] != 3 || counts["credit_reservations"] != 3 {
		t.Fatalf("重复扫描产生任务或计费副本：%+v", counts)
	}
	f.admin.call(t, "GET", batchPath, nil, 404)
	f.admin.call(t, "GET", base+"/asset-generation-batches", nil, 404)
	f.admin.call(t, "POST", base+"/asset-generation-batches", request, 404)
	for _, action := range []string{"confirm", "requote", "cancel"} {
		f.admin.call(t, "POST", batchPath+"/"+action, map[string]any{"revision": batch.Revision}, 404)
	}
	f.admin.call(t, "GET", base+"/assets/"+character.Asset.ID+"/versions", nil, 404)
	f.admin.call(t, "POST", base+"/assets/"+character.Asset.ID+"/versions", map[string]any{"expectedPrimaryVersionId": character.Asset.PrimaryVersionID}, 404)
	f.admin.call(t, "POST", base+"/assets/"+character.Asset.ID+"/versions/"+character.Asset.PrimaryVersionID+"/adopt", map[string]any{"expectedPrimaryVersionId": character.Asset.PrimaryVersionID}, 404)
}
