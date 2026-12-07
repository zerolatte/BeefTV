package project

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"gorm.io/gorm"
	"infinite-canvas/backend/internal/generation"
	"infinite-canvas/backend/internal/kernel"
	"infinite-canvas/backend/internal/model"
	"infinite-canvas/backend/internal/prompts"
	"infinite-canvas/backend/internal/repository"
	localtask "infinite-canvas/backend/internal/task"
)

type assetBatchHarness struct {
	svc       *Service
	db        *gorm.DB
	price     int64
	version   int64
	quotes    int
	limit     int
	remaining int64
}

func newAssetBatchHarness(t *testing.T, count int) (*assetBatchHarness, []string) {
	t.Helper()
	svc, db := newTestService(t, nil)
	if err := prompts.New(svc.repo).EnsureDefaultPromptTemplates(); err != nil {
		t.Fatal(err)
	}
	seedProject(t, db, model.Project{ID: "batch-project", UserID: "user-1", Name: "批次测试"})
	ids := make([]string, count)
	for i := range ids {
		ids[i] = fmt.Sprintf("asset-%d", i)
		for _, row := range []any{
			&model.Asset{ID: ids[i], UserID: "user-1", Title: "场景设定", Category: model.AssetCategoryEnvironment, Kind: "text", PrimaryVersionID: ids[i] + "-v1", Status: model.AssetVersionStatusConfirmed, PayloadJSON: `{}`},
			&model.AssetVersion{ID: ids[i] + "-v1", AssetID: ids[i], Version: 1, DefinitionJSON: `{"description":"石墙和木门"}`, Status: model.AssetVersionStatusConfirmed},
			&model.ProjectAssetLink{ID: "link-" + ids[i], ProjectID: "batch-project", AssetID: ids[i]},
		} {
			if err := db.Create(row).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	h := &assetBatchHarness{svc: svc, db: db, price: 4, version: 1, limit: 5, remaining: 1000}
	h.configure(svc)
	return h, ids
}

func (h *assetBatchHarness) configure(svc *Service) {
	svc.ConfigureAssetGeneration(AssetGenerationDependencies{
		Quote: func(user string, req localtask.CreateRequest) (*model.CreditQuote, error) {
			h.quotes++
			hash, err := localtask.ClientOperationHash(req)
			return &model.CreditQuote{ID: kernel.NewID(), RequestHash: hash, PriceID: "price", PriceVersion: h.version, ModelID: "model", UnitCredits: h.price, Units: 1, TotalCredits: h.price, ExpiresAt: time.Now().Add(5 * time.Minute)}, err
		},
		AdmitSlot: func(context.Context, string) error {
			count, err := svc.repo.ActiveTaskCountForUser("user-1")
			if err != nil {
				return err
			}
			if count >= int64(h.limit) {
				return &kernel.AppError{Status: 429, Code: 429, Reason: "active_task_limit", Retryable: true}
			}
			return nil
		},
		CreateTask: func(user string, req localtask.CreateRequest) (*model.Task, error) {
			if h.remaining < h.price {
				return nil, &kernel.AppError{Status: 403, Code: 403, Reason: "insufficient_credits", Message: "余额不足"}
			}
			op, _ := localtask.ClientOperationID(req.Input)
			hash, _ := localtask.ClientOperationHash(req)
			input, _ := json.Marshal(req.Input)
			row := model.Task{ID: kernel.NewID(), UserID: user, ProjectID: req.ProjectID, Type: req.Type, Status: model.TaskStatusQueued, Prompt: req.Prompt, InputJSON: string(input), ClientOperationID: &op, ClientOperationHash: hash, AdmissionLease: req.AdmissionLease}
			if err := svc.repo.CreateTaskWithActiveLimit(&row, h.limit); err != nil {
				return nil, err
			}
			h.remaining -= h.price
			return &row, nil
		},
		Summary: func(user, id string) (localtask.Summary, error) {
			row, err := svc.repo.TaskForUser(user, id)
			if err != nil {
				return localtask.Summary{}, err
			}
			out := localtask.ComputeOutcome(*row, localtask.ResultStateReady, localtask.OutcomeFacts{})
			return localtask.Summary{ID: row.ID, Status: row.Status, UpdatedAt: row.UpdatedAt, Outcome: &out}, nil
		},
	})
}

func (h *assetBatchHarness) create(t *testing.T, operation string, ids []string) AssetGenerationBatchView {
	t.Helper()
	view, err := h.svc.CreateAssetGenerationBatch("user-1", "batch-project", CreateAssetGenerationBatchRequest{OperationID: operation, Selection: AssetSelection{Mode: "ids", IDs: ids}, Config: map[string]any{"channelId": "channel", "model": "image-model", "count": 3}, Model: "image-model"})
	if err != nil {
		t.Fatal(err)
	}
	return view
}

func (h *assetBatchHarness) confirm(t *testing.T, view AssetGenerationBatchView) {
	t.Helper()
	if _, err := h.svc.ConfirmAssetGenerationBatch("user-1", "batch-project", view.ID, ConfirmAssetGenerationBatchRequest{Revision: view.Revision}); err != nil {
		t.Fatal(err)
	}
}

func (h *assetBatchHarness) advance(t *testing.T, n int) {
	t.Helper()
	for i := 0; i < n; i++ {
		if err := h.svc.AdvanceAssetGenerationBatches(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAssetGenerationBatchContinuesAfterRestartAndCapacity(t *testing.T) {
	h, ids := newAssetBatchHarness(t, 7)
	view := h.create(t, "batch-many-assets", ids)
	if view.TotalCredits != 28 {
		t.Fatalf("整批报价: %+v", view)
	}
	h.confirm(t, view)
	h.advance(t, 5)
	quoted := h.quotes
	h.advance(t, 2)
	if h.quotes != quoted {
		t.Fatal("容量满不应持续生成新报价")
	}
	var count int64
	h.db.Model(&model.Task{}).Count(&count)
	if count != 5 {
		t.Fatalf("活动上限被绕过: %d", count)
	}
	if err := h.db.Model(&model.Task{}).Where("status = ?", model.TaskStatusQueued).Update("status", model.TaskStatusSucceeded).Error; err != nil {
		t.Fatal(err)
	}
	// 重建领域服务模拟关闭页面与服务重启，唯一真相仍在数据库。
	h.svc = New(repository.New(h.db), Dependencies{})
	h.configure(h.svc)
	h.advance(t, 3)
	h.db.Model(&model.Task{}).Count(&count)
	if count != 7 || h.remaining != 972 {
		t.Fatalf("重启重复受理或丢项: count=%d remaining=%d", count, h.remaining)
	}
	items, _ := h.svc.repo.AssetGenerationBatchItems(view.ID)
	for _, item := range items {
		if item.TaskID == nil || item.State != "admitted" {
			t.Fatalf("未受理项: %+v", item)
		}
	}
}

func TestAssetGenerationBatchPriceChangeAndInsufficientBalancePause(t *testing.T) {
	h, ids := newAssetBatchHarness(t, 3)
	view := h.create(t, "batch-price-change", ids)
	h.confirm(t, view)
	h.advance(t, 1)
	h.price, h.version = 6, 2
	h.advance(t, 1)
	paused, _ := h.svc.AssetGenerationBatch("user-1", "batch-project", view.ID)
	if paused.State != "paused" || paused.Reason != "price_changed" || h.remaining != 996 {
		t.Fatalf("价格变化未暂停: %+v", paused)
	}
	if _, err := h.svc.ConfirmAssetGenerationBatch("user-1", "batch-project", view.ID, ConfirmAssetGenerationBatchRequest{Revision: 1}); err == nil {
		t.Fatal("未经新报价确认接受涨价")
	}
	updated, err := h.svc.RequoteAssetGenerationBatch("user-1", "batch-project", view.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.TotalCredits != 16 || updated.RemainingCredits != 12 || updated.Revision != 2 {
		t.Fatalf("剩余项报价错误: %+v", updated)
	}
	h.remaining = 6
	h.confirm(t, updated)
	h.advance(t, 2)
	paused, _ = h.svc.AssetGenerationBatch("user-1", "batch-project", view.ID)
	if paused.State != "paused" || paused.Reason != "insufficient_credits" || h.remaining != 0 {
		t.Fatalf("余额不足未暂停: %+v", paused)
	}
	h.remaining = 6
	h.confirm(t, paused)
	h.advance(t, 1)
	var count int64
	h.db.Model(&model.Task{}).Count(&count)
	if count != 3 || h.remaining != 0 {
		t.Fatalf("继续重复受理: %d %d", count, h.remaining)
	}
}

func TestAssetGenerationBatchExpiredPreviewRequiresRequote(t *testing.T) {
	h, ids := newAssetBatchHarness(t, 1)
	view := h.create(t, "batch-expired-quote", ids)
	items, _ := h.svc.repo.AssetGenerationBatchItems(view.ID)
	price, _ := decodeAssetGenerationPrice(items[0].PriceJSON)
	price.ExpiresAt = time.Now().Add(-time.Minute)
	encoded, _ := json.Marshal(price)
	h.db.Model(&model.AssetGenerationBatchItem{}).Where("id = ?", items[0].ID).Update("price_json", string(encoded))
	_, err := h.svc.ConfirmAssetGenerationBatch("user-1", "batch-project", view.ID, ConfirmAssetGenerationBatchRequest{Revision: 1})
	var public *kernel.AppError
	if !errors.As(err, &public) || public.Reason != "quote_expired" {
		t.Fatalf("过期预览未要求确认: %v", err)
	}
	updated, err := h.svc.RequoteAssetGenerationBatch("user-1", "batch-project", view.ID)
	if err != nil {
		t.Fatal(err)
	}
	h.confirm(t, updated)
	h.advance(t, 1)
}

func TestAssetGenerationBatchSkipsBusyAndInvalidDefinition(t *testing.T) {
	h, ids := newAssetBatchHarness(t, 3)
	first := h.create(t, "batch-first-busy", ids[:1])
	if err := h.db.Model(&model.AssetVersion{}).Where("id = ?", ids[1]+"-v1").Update("definition_json", "{}").Error; err != nil {
		t.Fatal(err)
	}
	second := h.create(t, "batch-second-busy", ids)
	if second.TotalCredits != 4 {
		t.Fatalf("跳过项仍报价: %+v", second)
	}
	states := map[string]string{}
	for _, item := range second.Items {
		states[item.AssetID] = item.State
	}
	if states[ids[0]] != "skipped" || states[ids[1]] != "failed" || states[ids[2]] != "pending" {
		t.Fatalf("逐项状态错误: %v", states)
	}
	if err := h.svc.UnlinkProjectAsset("user-1", "batch-project", ids[0]); err == nil {
		t.Fatal("待确认批次未保护资产引用")
	}
	if _, err := h.svc.CancelAssetGenerationBatch("user-1", "batch-project", first.ID); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.UnlinkProjectAsset("user-1", "batch-project", ids[0]); err != nil {
		t.Fatal(err)
	}
}

func TestAssetGenerationBatchWithoutEligibleItemsCompletesWithoutAdmission(t *testing.T) {
	h, ids := newAssetBatchHarness(t, 1)
	if err := h.db.Model(&model.AssetVersion{}).Where("id = ?", ids[0]+"-v1").Update("definition_json", "{}").Error; err != nil {
		t.Fatal(err)
	}
	view := h.create(t, "batch-no-eligible-items", ids)
	if view.State != "completed" || view.TotalCredits != 0 || view.Items[0].State != "failed" || h.quotes != 0 {
		t.Fatalf("无可生成项仍需确认或产生报价：%+v", view)
	}
	h.advance(t, 1)
	var taskCount int64
	if err := h.db.Model(&model.Task{}).Count(&taskCount).Error; err != nil || taskCount != 0 {
		t.Fatalf("无可生成项却创建任务：%d %v", taskCount, err)
	}
}

func TestAssetGenerationBatchVersionChangeFailsOnlyOneItem(t *testing.T) {
	h, ids := newAssetBatchHarness(t, 2)
	view := h.create(t, "batch-version-changed", ids)
	h.confirm(t, view)
	if err := h.db.Model(&model.Asset{}).Where("id = ?", ids[0]).Update("primary_version_id", "newer-version").Error; err != nil {
		t.Fatal(err)
	}
	h.advance(t, 2)
	current, err := h.svc.AssetGenerationBatch("user-1", "batch-project", view.ID)
	if err != nil {
		t.Fatal(err)
	}
	states := map[string]string{}
	for _, item := range current.Items {
		states[item.AssetID] = item.State
	}
	if current.State != "running" || states[ids[0]] != "failed" || states[ids[1]] != "admitted" {
		t.Fatalf("单项版本变更阻塞整批: %+v %v", current, states)
	}
}

func TestAssetGenerationFailedTaskUsesAuthoritativeReleaseForRegeneration(t *testing.T) {
	h, ids := newAssetBatchHarness(t, 1)
	first := h.create(t, "batch-failure-retry", ids)
	h.confirm(t, first)
	h.advance(t, 1)
	items, _ := h.svc.repo.AssetGenerationBatchItems(first.ID)
	if items[0].TaskID == nil {
		t.Fatal("缺少任务")
	}
	if err := h.db.Model(&model.Task{}).Where("id = ?", *items[0].TaskID).Update("status", model.TaskStatusFailed).Error; err != nil {
		t.Fatal(err)
	}
	second := h.create(t, "batch-failure-retry-next", ids)
	if len(second.Items) != 1 || second.Items[0].State != "pending" {
		t.Fatalf("可重新生成失败仍被永久阻止: %+v", second)
	}
	if _, err := h.svc.CancelAssetGenerationBatch("user-1", "batch-project", second.ID); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.UnlinkProjectAsset("user-1", "batch-project", ids[0]); err != nil {
		t.Fatalf("可释放任务仍阻止解除关联: %v", err)
	}
}

func TestAssetGenerationListReturnsActiveAssetsAcrossPages(t *testing.T) {
	h, ids := newAssetBatchHarness(t, 2)
	h.create(t, "batch-list-first", ids[:1])
	h.create(t, "batch-list-second", ids[1:])
	page, err := h.svc.ListAssetGenerationBatches("user-1", "batch-project", 2, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Total != 2 || len(page.ActiveAssetIDs) != 2 {
		t.Fatalf("历史分页漏掉活跃资产: %+v", page)
	}
}

func TestAssetGenerationCancelStopsOnlyUnadmittedItems(t *testing.T) {
	h, ids := newAssetBatchHarness(t, 2)
	view := h.create(t, "batch-stop-pending", ids)
	h.confirm(t, view)
	h.advance(t, 1)
	stopped, err := h.svc.CancelAssetGenerationBatch("user-1", "batch-project", view.ID)
	if err != nil {
		t.Fatal(err)
	}
	h.advance(t, 3)
	var tasks []model.Task
	if err := h.db.Find(&tasks).Error; err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 1 || tasks[0].Status != model.TaskStatusQueued || h.remaining != 996 {
		t.Fatalf("取消改动已受理任务或继续扣费: %+v %d", tasks, h.remaining)
	}
	states := map[string]int{}
	for _, item := range stopped.Items {
		states[item.State]++
	}
	if states["admitted"] != 1 || states["cancelled"] != 1 {
		t.Fatalf("停止范围不正确: %v", states)
	}
}

func TestAssetGenerationSnapshotForcesOneImageAcrossProviderOptions(t *testing.T) {
	for _, mode := range []string{"auto", "layers"} {
		t.Run(mode, func(t *testing.T) {
			h, ids := newAssetBatchHarness(t, 1)
			h.price = 24
			view, err := h.svc.CreateAssetGenerationBatch("user-1", "batch-project", CreateAssetGenerationBatchRequest{
				OperationID: "single-image-" + mode, Selection: AssetSelection{Mode: "ids", IDs: ids}, Model: "image-model",
				Config:            map[string]any{"channelId": "channel", "model": "image-model", "count": "9", "seedreamMode": mode, "seedreamMaxImages": "12", "size": "4K", "quality": "high"},
				CapabilityOptions: map[string]any{"count": float64(8), " count ": float64(7), "quality": "high"},
			})
			if err != nil {
				t.Fatal(err)
			}
			items, err := h.svc.repo.AssetGenerationBatchItems(view.ID)
			if err != nil {
				t.Fatal(err)
			}
			var command localtask.CreateRequest
			if err := json.Unmarshal([]byte(items[0].RequestJSON), &command); err != nil {
				t.Fatal(err)
			}
			config := command.Input["config"].(map[string]any)
			options := command.Input["capabilityOptions"].(map[string]any)
			if config["count"] != "1" || config["seedreamMode"] != nil || config["seedreamMaxImages"] != nil || options["count"] != nil || options[" count "] != nil {
				t.Fatalf("多张选项进入批准快照: %v %v", config, options)
			}
			encoded, _ := json.Marshal(command.Input)
			var input generation.Input
			if err := json.Unmarshal(encoded, &input); err != nil {
				t.Fatal(err)
			}
			request := generation.ProtocolRequestFromInput(input)
			if request.ImageCount != 1 || request.Extra["sequential_image_generation_max"] != nil || request.Output.Options["mode"] != "" || request.Output.Options["maxImages"] != "" {
				t.Fatalf("执行协议仍请求多张: %+v", request)
			}
			if view.TotalCredits != 24 || view.Items[0].Quote.Units != 1 || config["quality"] != "high" || config["size"] != "4K" {
				t.Fatal("单张约束错误改变画质/价格")
			}
		})
	}
}
