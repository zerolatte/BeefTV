package bootstrap

import (
	"encoding/json"
	"testing"
	"time"

	"infinite-canvas/backend/internal/model"
	localtask "infinite-canvas/backend/internal/task"
)

// 三个真实 HTTP 写入口共享同一资产；不启动 worker，也不执行模型报价或受理。
func TestPlatformAssetCategoryHTTPPreservesCrossProjectGeneration(t *testing.T) {
	f := newCatalogFixture(t)
	user := f.user(t)
	now := time.Now().UTC()
	projects := []model.Project{
		{ID: "category-source", UserID: user.userID, Name: "生成来源项目", Status: model.ProjectStatusActive, Revision: 1, CreatedAt: now, UpdatedAt: now},
		{ID: "category-edit", UserID: user.userID, Name: "共享编辑项目", Status: model.ProjectStatusActive, Revision: 1, CreatedAt: now, UpdatedAt: now},
		{ID: "category-link", UserID: user.userID, Name: "新引用项目", Status: model.ProjectStatusActive, Revision: 1, CreatedAt: now, UpdatedAt: now},
		{ID: "category-same-link", UserID: user.userID, Name: "同分类引用项目", Status: model.ProjectStatusActive, Revision: 1, CreatedAt: now, UpdatedAt: now},
	}
	if err := f.runtime.db.Create(&projects).Error; err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{"pending", "retrievable"} {
		for _, entry := range []string{"patch", "link", "put"} {
			t.Run(state+"/"+entry, func(t *testing.T) {
				asset, item, task := seedAssetCategoryHTTPCase(t, f, user.userID, "category-"+state+"-"+entry, state == "retrievable")
				call := func(category model.AssetCategory, sameCategory bool, status int) map[string]any {
					switch entry {
					case "patch":
						return user.call(t, "PATCH", "/projects/category-edit/assets/"+asset.ID, map[string]any{"category": category}, status)
					case "link":
						projectID := "category-link"
						if sameCategory {
							projectID = "category-same-link"
						}
						return user.call(t, "POST", "/projects/"+projectID+"/assets", map[string]any{"assetId": asset.ID, "category": category}, status)
					default:
						return user.call(t, "PUT", "/assets/"+asset.ID, map[string]any{"asset": assetCategoryHTTPDocument(asset, category)}, status)
					}
				}

				if task != nil {
					current := catalogData[model.Task](t, user.call(t, "GET", "/tasks/"+task.ID, nil, 200))
					if current.Outcome == nil || current.Outcome.Phase != "retrievable" || current.Outcome.Regenerate != "blocked" {
						t.Fatalf("真实任务投影没有保留原任务取回：%+v", current.Outcome)
					}
				}
				blocked := call(model.AssetCategoryProp, false, 409)
				if blocked["reason"] != "asset_generation_in_progress" {
					t.Fatalf("跨项目分类修改未返回生成引用冲突：%+v", blocked)
				}
				assertAssetCategoryHTTPState(t, f, asset, model.AssetCategoryEnvironment)
				if entry == "link" {
					var linked int64
					if err := f.runtime.db.Model(&model.ProjectAssetLink{}).Where("project_id = ? AND asset_id = ?", "category-link", asset.ID).Count(&linked).Error; err != nil || linked != 0 {
						t.Fatalf("拒绝改分类仍遗留项目引用：%d %v", linked, err)
					}
				}

				// 同类别写入或引用不破坏固定生成目标，不能被一概拦截。
				call(model.AssetCategoryEnvironment, true, 200)
				assertAssetCategoryHTTPState(t, f, asset, model.AssetCategoryEnvironment)
				if task == nil {
					if err := f.runtime.db.Model(&model.AssetGenerationBatch{}).Where("id = ?", item.BatchID).Update("state", "cancelled").Error; err != nil {
						t.Fatal(err)
					}
					if err := f.runtime.db.Model(&model.AssetGenerationBatchItem{}).Where("id = ?", item.ID).Update("state", "cancelled").Error; err != nil {
						t.Fatal(err)
					}
				} else {
					// 只更新真实任务终止证据；不写释放凭证，必须由入口装配的 Summary 回调刷新。
					var before model.AssetGenerationBatchItem
					if err := f.runtime.db.First(&before, "id = ?", item.ID).Error; err != nil {
						t.Fatal(err)
					}
					if before.ReleaseTaskUpdatedAt != nil {
						t.Fatal("可取回任务不应提前释放资产引用")
					}
					if err := f.runtime.db.Model(&model.Task{}).Where("id = ?", task.ID).Updates(map[string]any{
						"recovery_outcome": localtask.RecoveryNoResult, "updated_at": task.UpdatedAt.Add(time.Second),
					}).Error; err != nil {
						t.Fatal(err)
					}
				}

				call(model.AssetCategoryProp, false, 200)
				assertAssetCategoryHTTPState(t, f, asset, model.AssetCategoryProp)
				if task != nil {
					var released model.AssetGenerationBatchItem
					var current model.Task
					if err := f.runtime.db.First(&released, "id = ?", item.ID).Error; err != nil {
						t.Fatal(err)
					}
					if err := f.runtime.db.First(&current, "id = ?", task.ID).Error; err != nil {
						t.Fatal(err)
					}
					if released.ReleaseTaskUpdatedAt == nil || !released.ReleaseTaskUpdatedAt.Equal(current.UpdatedAt) || released.ReleaseTaskStatus != current.Status {
						t.Fatalf("终态任务未通过真实摘要登记同版本释放凭证：%+v", released)
					}
				}
			})
		}
	}
	counts := catalogRows(t, f.runtime)
	if counts["tasks"] != 3 || counts["credit_reservations"] != 0 {
		t.Fatalf("分类保护测试不应创建生成任务或计费预占：%+v", counts)
	}
}

func seedAssetCategoryHTTPCase(t *testing.T, f *catalogFixture, userID, id string, retrievable bool) (model.Asset, model.AssetGenerationBatchItem, *model.Task) {
	t.Helper()
	now := time.Now().UTC()
	asset := model.Asset{ID: id, UserID: userID, Kind: "text", Category: model.AssetCategoryEnvironment, Status: model.AssetVersionStatusConfirmed,
		PrimaryVersionID: id + "-v1", Title: "共享庭院", CreatedAt: now, UpdatedAt: now}
	payload, err := json.Marshal(assetCategoryHTTPDocument(asset, asset.Category))
	if err != nil {
		t.Fatal(err)
	}
	asset.PayloadJSON = string(payload)
	version := model.AssetVersion{ID: asset.PrimaryVersionID, AssetID: asset.ID, Version: 1, Status: model.AssetVersionStatusConfirmed, DefinitionJSON: `{"description":"庭院石墙与木门"}`, CreatedAt: now, UpdatedAt: now}
	batch := model.AssetGenerationBatch{ID: id + "-batch", UserID: userID, ProjectID: "category-source", OperationID: id + "-batch", State: "awaiting_confirmation", Revision: 1, CreatedAt: now, UpdatedAt: now}
	item := model.AssetGenerationBatchItem{ID: id + "-item", BatchID: batch.ID, AssetID: asset.ID, AssetTitle: asset.Title, Category: asset.Category,
		SourceAssetVersionID: version.ID, AssetOperation: "scene_image", OperationID: id + "-item", State: "pending", CreatedAt: now, UpdatedAt: now}
	var task *model.Task
	if retrievable {
		input, err := json.Marshal(map[string]any{"mode": "image", "metadata": map[string]any{"assetId": asset.ID, "sourceAssetVersionId": version.ID, "assetOperation": "scene_image"}})
		if err != nil {
			t.Fatal(err)
		}
		task = &model.Task{ID: id + "-task", UserID: userID, ProjectID: "category-source", Type: "canvas_image", Status: model.TaskStatusFailed,
			ProviderRequestID: "original-image-job", InputJSON: string(input), ResultJSON: "{}", CreatedAt: now, UpdatedAt: now}
		batch.State, item.State, item.TaskID = "completed", "admitted", &task.ID
	}
	rows := []any{&asset, &version,
		&model.ProjectAssetLink{ID: id + "-source", ProjectID: "category-source", AssetID: asset.ID, CreatedAt: now},
		&model.ProjectAssetLink{ID: id + "-edit", ProjectID: "category-edit", AssetID: asset.ID, CreatedAt: now},
		&batch, &item}
	if task != nil {
		rows = append(rows, task)
	}
	for _, row := range rows {
		if err := f.runtime.db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	return asset, item, task
}

func assetCategoryHTTPDocument(asset model.Asset, category model.AssetCategory) map[string]any {
	return map[string]any{"id": asset.ID, "kind": "text", "title": asset.Title, "coverUrl": "", "tags": []string{}, "category": category,
		"status": asset.Status, "primaryVersionId": asset.PrimaryVersionID, "createdAt": asset.CreatedAt.Format(time.RFC3339Nano),
		"updatedAt": asset.UpdatedAt.Format(time.RFC3339Nano), "data": map[string]any{"content": "庭院石墙与木门"}}
}

func assertAssetCategoryHTTPState(t *testing.T, f *catalogFixture, original model.Asset, category model.AssetCategory) {
	t.Helper()
	var current model.Asset
	if err := f.runtime.db.First(&current, "id = ?", original.ID).Error; err != nil {
		t.Fatal(err)
	}
	if current.Category != category || current.PrimaryVersionID != original.PrimaryVersionID {
		t.Fatalf("分类或当前设定版本被错误改写：%+v", current)
	}
	var count int64
	if err := f.runtime.db.Model(&model.AssetVersion{}).Where("asset_id = ?", original.ID).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("修改分类不应额外创建或丢失设定版本：%d %v", count, err)
	}
}
