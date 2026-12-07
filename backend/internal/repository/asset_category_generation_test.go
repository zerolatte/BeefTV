package repository

import (
	"errors"
	"testing"
	"time"

	"infinite-canvas/backend/internal/kernel"
	"infinite-canvas/backend/internal/model"
)

func TestAssetCategoryWritesRejectTaskRecoveryAfterReferenceRelease(t *testing.T) {
	for _, route := range []string{"update", "link", "upsert"} {
		t.Run(route, func(t *testing.T) {
			repo, batch, item, quote := assetGenerationFixture(t)
			if _, err := repo.ClaimAssetGenerationItem(batch.ID, "category-lease", time.Minute); err != nil {
				t.Fatal(err)
			}
			task := assetGenerationTask(*item, "category-lease")
			if err := repo.AdmitCreditTask(task, 5, quote.ID, quote.RequestHash); err != nil {
				t.Fatal(err)
			}
			if err := repo.db.Model(task).Update("status", model.TaskStatusFailed).Error; err != nil {
				t.Fatal(err)
			}
			finished, err := repo.TaskForUser("user", task.ID)
			if err != nil {
				t.Fatal(err)
			}
			if err := repo.ReleaseAssetGenerationTaskReference("user", task.ID, finished.UpdatedAt, finished.Status); err != nil {
				t.Fatal(err)
			}
			// 模拟刷新摘要后、分类写入事务前原任务被恢复，旧释放凭证必须失效。
			if err := repo.db.Model(task).Updates(map[string]any{"status": model.TaskStatusRunning, "updated_at": finished.UpdatedAt.Add(time.Second)}).Error; err != nil {
				t.Fatal(err)
			}
			if err := repo.db.Create(&model.Project{ID: "shared", UserID: "user", Name: "共享项目", Status: model.ProjectStatusActive, Revision: 1}).Error; err != nil {
				t.Fatal(err)
			}
			if route == "update" {
				if err := repo.db.Create(&model.ProjectAssetLink{ID: "shared-link", ProjectID: "shared", AssetID: item.AssetID}).Error; err != nil {
					t.Fatal(err)
				}
			}
			asset, err := repo.AssetForUser("user", item.AssetID)
			if err != nil {
				t.Fatal(err)
			}
			asset.Category = model.AssetCategoryProp
			write := func() error {
				switch route {
				case "update":
					return repo.UpdateProjectAssetCategoryAndBump("user", "shared", 1, asset)
				case "link":
					_, err := repo.LinkProjectAsset(asset, nil, &model.ProjectAssetLink{ID: "shared-link", ProjectID: "shared", AssetID: asset.ID})
					return err
				default:
					return repo.UpsertAsset(asset)
				}
			}
			var public *kernel.AppError
			if err := write(); !errors.As(err, &public) || public.Reason != "asset_generation_in_progress" {
				t.Fatalf("写入事务接受过期释放凭证：%v", err)
			}
			current, err := repo.AssetForUser("user", item.AssetID)
			if err != nil || current.Category != model.AssetCategoryEnvironment || current.PrimaryVersionID != "version" {
				t.Fatalf("拒绝操作后资产被修改：%+v %v", current, err)
			}
			asset.Category = model.AssetCategoryEnvironment
			if err := write(); err != nil {
				t.Fatalf("事务内同分类操作被误阻断：%v", err)
			}
			account, err := repo.CreditAccount("user")
			if err != nil || account.Available != 6 || account.Frozen != 4 {
				t.Fatalf("分类操作改变费用：%+v %v", account, err)
			}
		})
	}
}
