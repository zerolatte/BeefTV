package repository

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"infinite-canvas/backend/internal/kernel"
	"infinite-canvas/backend/internal/model"
)

func assetGenerationFixture(t *testing.T) (*Repository, *model.AssetGenerationBatch, *model.AssetGenerationBatchItem, *model.CreditQuote) {
	t.Helper()
	repo := creditRepository(t)
	project := model.Project{ID: "project", UserID: "user", Name: "项目", Status: model.ProjectStatusActive, Revision: 1}
	asset := model.Asset{ID: "asset", UserID: "user", Category: model.AssetCategoryEnvironment, PrimaryVersionID: "version"}
	for _, row := range []any{&project, &asset, &model.AssetVersion{ID: "version", AssetID: "asset", Version: 1}, &model.ProjectAssetLink{ID: "link", ProjectID: "project", AssetID: "asset"}} {
		if err := repo.db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	m, _ := repo.ChannelModel("model")
	ch, _ := repo.SystemChannel("channel")
	q := &model.CreditQuote{ID: "quote-asset", UserID: "user", RequestHash: "fixed-hash", PriceID: "price", PriceVersion: 1, ModelID: "model", UnitCredits: 4, Units: 1, TotalCredits: 4, ModelUpdatedAt: m.UpdatedAt, ChannelUpdatedAt: ch.UpdatedAt, ExpiresAt: time.Now().Add(time.Minute)}
	if err := repo.CreateCreditQuote(q); err != nil {
		t.Fatal(err)
	}
	price, _ := json.Marshal(model.AssetGenerationPrice{QuoteID: q.ID, RequestHash: q.RequestHash, PriceID: q.PriceID, PriceVersion: q.PriceVersion, ModelID: q.ModelID, UnitCredits: q.UnitCredits, Units: q.Units, TotalCredits: q.TotalCredits, ModelUpdatedAt: q.ModelUpdatedAt, ChannelUpdatedAt: q.ChannelUpdatedAt, ExpiresAt: q.ExpiresAt})
	batch := &model.AssetGenerationBatch{ID: "batch", UserID: "user", ProjectID: "project", OperationID: "batch-operation", State: "running", Revision: 1, TotalCredits: 4}
	item := &model.AssetGenerationBatchItem{ID: "item", BatchID: batch.ID, AssetID: asset.ID, SourceAssetVersionID: "version", Category: asset.Category, AssetOperation: "scene_image", OperationID: "assetgen:item", State: "pending", RequestHash: q.RequestHash, PriceJSON: string(price)}
	if err := repo.SaveAssetGenerationBatch(batch, []model.AssetGenerationBatchItem{*item}); err != nil {
		t.Fatal(err)
	}
	return repo, batch, item, q
}

func assetGenerationTask(item model.AssetGenerationBatchItem, lease string) *model.Task {
	return &model.Task{ID: kernel.NewID(), UserID: "user", ProjectID: "project", Type: "canvas_image", Status: model.TaskStatusQueued, ClientOperationID: &item.OperationID, ClientOperationHash: item.RequestHash, InputJSON: `{}`, AdmissionLease: lease}
}

func TestAssetGenerationAdmissionCreditsLeaseAndReceiptAtomic(t *testing.T) {
	repo, batch, item, q := assetGenerationFixture(t)
	claimed, err := repo.ClaimAssetGenerationItem(batch.ID, "lease-a", time.Minute)
	if err != nil || claimed == nil {
		t.Fatalf("领取失败: %v", err)
	}
	wrong := assetGenerationTask(*item, "wrong-lease")
	if err := repo.AdmitCreditTask(wrong, 5, q.ID, q.RequestHash); err == nil {
		t.Fatal("接受错误租约")
	}
	account, _ := repo.CreditAccount("user")
	if account.Available != 10 || account.Frozen != 0 {
		t.Fatalf("租约拒绝仍扣费: %+v", account)
	}
	valid := assetGenerationTask(*item, "lease-a")
	if err := repo.AdmitCreditTask(valid, 5, q.ID, q.RequestHash); err != nil {
		t.Fatal(err)
	}
	rows, _ := repo.AssetGenerationBatchItems(batch.ID)
	if rows[0].TaskID == nil || *rows[0].TaskID != valid.ID || rows[0].State != "admitted" {
		t.Fatalf("任务未原子登记: %+v", rows)
	}
	account, _ = repo.CreditAccount("user")
	if account.Available != 6 || account.Frozen != 4 {
		t.Fatalf("预占错误: %+v", account)
	}
	duplicate := assetGenerationTask(*item, "new-lease")
	err = repo.AdmitCreditTask(duplicate, 5, q.ID, q.RequestHash)
	var replay *ClientOperationReplay
	if !errors.As(err, &replay) || replay.Task.ID != valid.ID {
		t.Fatalf("重复未回读: %v", err)
	}
	account, _ = repo.CreditAccount("user")
	if account.Frozen != 4 {
		t.Fatal("重复预占")
	}
}

func TestAssetGenerationAdmissionRejectsChangedApprovedPriceAndCancellation(t *testing.T) {
	for _, kind := range []string{"price", "cancel", "source"} {
		t.Run(kind, func(t *testing.T) {
			repo, batch, item, q := assetGenerationFixture(t)
			if _, err := repo.ClaimAssetGenerationItem(batch.ID, "lease", time.Minute); err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "price":
				q.UnitCredits, q.TotalCredits = 5, 5
				if err := repo.db.Save(q).Error; err != nil {
					t.Fatal(err)
				}
			case "cancel":
				if err := repo.db.Model(batch).Update("state", "cancelled").Error; err != nil {
					t.Fatal(err)
				}
			case "source":
				if err := repo.db.Model(&model.Asset{}).Where("id = ?", "asset").Update("primary_version_id", "new-version").Error; err != nil {
					t.Fatal(err)
				}
			}
			if err := repo.AdmitCreditTask(assetGenerationTask(*item, "lease"), 5, q.ID, q.RequestHash); err == nil {
				t.Fatal("接受过时批准")
			}
			account, _ := repo.CreditAccount("user")
			var count int64
			repo.db.Model(&model.Task{}).Count(&count)
			if account.Available != 10 || account.Frozen != 0 || count != 0 {
				t.Fatalf("拒绝未回滚: %+v %d", account, count)
			}
		})
	}
}

func TestAssetGenerationLeaseRecoveryAndCrossBatchGuard(t *testing.T) {
	repo, batch, item, _ := assetGenerationFixture(t)
	if _, err := repo.ClaimAssetGenerationItem(batch.ID, "lost", -time.Second); err != nil {
		t.Fatal(err)
	}
	recovered, err := repo.ClaimAssetGenerationItem(batch.ID, "new", time.Minute)
	if err != nil || recovered == nil || recovered.LeaseOwner != "new" {
		t.Fatalf("过期租约未恢复: %+v %v", recovered, err)
	}
	other := model.AssetGenerationBatch{ID: "other", UserID: "user", ProjectID: "project", OperationID: "other-operation", State: "awaiting_confirmation", Revision: 1, TotalCredits: 4}
	copy := *item
	copy.ID = "other-item"
	copy.BatchID = other.ID
	copy.OperationID = "assetgen:other-item"
	if err := repo.SaveAssetGenerationBatch(&other, []model.AssetGenerationBatchItem{copy}); err != nil {
		t.Fatal(err)
	}
	rows, _ := repo.AssetGenerationBatchItems(other.ID)
	if other.TotalCredits != 0 || rows[0].State != "skipped" || rows[0].Reason != "asset_generation_in_progress" {
		t.Fatalf("跨批次重复未跳过: %+v %+v", other, rows)
	}
	if err := repo.UnlinkProjectAssetAndBump("user", "project", "asset"); err == nil {
		t.Fatal("未保护批次目标")
	}
}

func TestAssetGenerationReferencesKeepUnboundAndUnknownResults(t *testing.T) {
	for _, status := range []model.TaskStatus{model.TaskStatusSucceeded, model.TaskStatusFailed, model.TaskStatusCancelled} {
		t.Run(string(status), func(t *testing.T) {
			repo, batch, item, q := assetGenerationFixture(t)
			if _, err := repo.ClaimAssetGenerationItem(batch.ID, "lease", time.Minute); err != nil {
				t.Fatal(err)
			}
			task := assetGenerationTask(*item, "lease")
			if err := repo.AdmitCreditTask(task, 5, q.ID, q.RequestHash); err != nil {
				t.Fatal(err)
			}
			if err := repo.db.Model(task).Updates(map[string]any{"status": status, "stage": "submission_unknown"}).Error; err != nil {
				t.Fatal(err)
			}
			if err := repo.UnlinkProjectAssetAndBump("user", "project", "asset"); err == nil {
				t.Fatal("释放了尚无明确结论的资产目标")
			}
		})
	}
}

func TestAssetGenerationReferenceReleaseIsFencedByTaskVersion(t *testing.T) {
	repo, batch, item, q := assetGenerationFixture(t)
	if _, err := repo.ClaimAssetGenerationItem(batch.ID, "lease", time.Minute); err != nil {
		t.Fatal(err)
	}
	task := assetGenerationTask(*item, "lease")
	if err := repo.AdmitCreditTask(task, 5, q.ID, q.RequestHash); err != nil {
		t.Fatal(err)
	}
	if err := repo.db.Model(task).Update("status", model.TaskStatusFailed).Error; err != nil {
		t.Fatal(err)
	}
	current, err := repo.TaskForUser("user", task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.ReleaseAssetGenerationTaskReference("user", task.ID, current.UpdatedAt, current.Status); err != nil {
		t.Fatal(err)
	}
	busy, err := repo.AssetGenerationBusy("project", "asset")
	if err != nil || busy {
		t.Fatalf("同版本摘要凭证未释放: %v %v", busy, err)
	}
	if err := repo.db.Model(task).Updates(map[string]any{"status": model.TaskStatusRunning, "updated_at": current.UpdatedAt.Add(time.Second)}).Error; err != nil {
		t.Fatal(err)
	}
	if err := repo.ReleaseAssetGenerationTaskReference("user", task.ID, current.UpdatedAt, current.Status); err != nil {
		t.Fatal(err)
	}
	busy, err = repo.AssetGenerationBusy("project", "asset")
	if err != nil || !busy {
		t.Fatalf("过时摘要释放了恢复中的任务: %v %v", busy, err)
	}
}
