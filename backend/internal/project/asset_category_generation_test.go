package project

import (
	"errors"
	"testing"
	"time"

	"infinite-canvas/backend/internal/kernel"
	"infinite-canvas/backend/internal/model"
	localtask "infinite-canvas/backend/internal/task"
)

func TestAssetCategoryGenerationReferencesAcrossProjects(t *testing.T) {
	for _, route := range []string{"update", "link"} {
		for _, state := range []string{"pending", "admitting", "queued", "recoverable", "unbound", "ready", "failed", "cancelled"} {
			t.Run(route+"/"+state, func(t *testing.T) {
				h, ids := newAssetBatchHarness(t, 1)
				assetID := ids[0]
				seedProject(t, h.db, model.Project{ID: "shared-project", UserID: "user-1", Name: "共享资产项目"})
				if route == "update" {
					if _, err := h.svc.LinkProjectAsset("user-1", "shared-project", LinkProjectAssetRequest{AssetID: assetID}); err != nil {
						t.Fatal(err)
					}
				}
				view := h.create(t, "category-protection", ids)
				prepareCategoryGenerationState(t, h, view, state)
				before, err := h.svc.repo.AssetForUser("user-1", assetID)
				if err != nil {
					t.Fatal(err)
				}
				category := string(model.AssetCategoryProp)
				if route == "update" {
					_, err = h.svc.UpdateProjectAsset("user-1", "shared-project", assetID, UpdateProjectAssetRequest{Category: &category})
				} else {
					_, err = h.svc.LinkProjectAsset("user-1", "shared-project", LinkProjectAssetRequest{AssetID: assetID, Category: category})
				}
				blocked := state != "ready" && state != "failed" && state != "cancelled"
				if blocked {
					var public *kernel.AppError
					if !errors.As(err, &public) || public.Reason != "asset_generation_in_progress" {
						t.Fatalf("跨项目生成引用未阻止分类变化：%v", err)
					}
				} else if err != nil {
					t.Fatalf("已结束任务引用未自动释放：%v", err)
				}
				current, err := h.svc.repo.AssetForUser("user-1", assetID)
				if err != nil {
					t.Fatal(err)
				}
				want := model.AssetCategoryProp
				if blocked {
					want = model.AssetCategoryEnvironment
				}
				if current.Category != want || current.PrimaryVersionID != before.PrimaryVersionID {
					t.Fatalf("分类保护错误修改资产或主版本：%+v", current)
				}
				if !blocked {
					return
				}
				// 失败关联不得落下半条关联；同类别保存或新增关联仍然允许。
				if route == "link" {
					linked, err := h.svc.repo.ProjectAssetLinked("shared-project", assetID)
					if err != nil || linked {
						t.Fatalf("拒绝分类变化仍保存了关联：%v %v", linked, err)
					}
					_, err = h.svc.LinkProjectAsset("user-1", "shared-project", LinkProjectAssetRequest{AssetID: assetID})
				} else {
					same := string(model.AssetCategoryEnvironment)
					_, err = h.svc.UpdateProjectAsset("user-1", "shared-project", assetID, UpdateProjectAssetRequest{Category: &same})
				}
				if err != nil {
					t.Fatalf("同类别操作不应被生成引用阻断：%v", err)
				}
			})
		}
	}
}

func prepareCategoryGenerationState(t *testing.T, h *assetBatchHarness, view AssetGenerationBatchView, state string) {
	t.Helper()
	if state == "pending" {
		return
	}
	if state == "cancelled" {
		if _, err := h.svc.CancelAssetGenerationBatch("user-1", "batch-project", view.ID); err != nil {
			t.Fatal(err)
		}
		return
	}
	h.confirm(t, view)
	if state == "admitting" {
		claimed, err := h.svc.repo.ClaimAssetGenerationItem(view.ID, "category-lease", time.Minute)
		if err != nil || claimed == nil {
			t.Fatalf("没有取得受理租约：%v", err)
		}
		return
	}
	h.advance(t, 1)
	items, err := h.svc.repo.AssetGenerationBatchItems(view.ID)
	if err != nil || len(items) != 1 || items[0].TaskID == nil {
		t.Fatalf("缺少受理任务：%v %+v", err, items)
	}
	if state == "queued" {
		return
	}
	status := model.TaskStatusSucceeded
	stage := ""
	if state == "failed" || state == "recoverable" {
		status = model.TaskStatusFailed
	}
	if state == "recoverable" {
		stage = "submission_unknown"
	}
	if err := h.db.Model(&model.Task{}).Where("id = ?", *items[0].TaskID).Updates(map[string]any{"status": status, "stage": stage}).Error; err != nil {
		t.Fatal(err)
	}
	if state == "unbound" {
		h.svc.assetGeneration.Summary = func(user, id string) (localtask.Summary, error) {
			row, err := h.svc.repo.TaskForUser(user, id)
			if err != nil {
				return localtask.Summary{}, err
			}
			outcome := localtask.ComputeOutcome(*row, localtask.ResultStateReady, localtask.OutcomeFacts{AssetBindingPending: true})
			return localtask.Summary{ID: row.ID, Status: row.Status, UpdatedAt: row.UpdatedAt, Outcome: &outcome}, nil
		}
	}
}
