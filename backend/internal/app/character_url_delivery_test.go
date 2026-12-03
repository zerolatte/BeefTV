package app

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"infinite-canvas/backend/internal/model"
	localtask "infinite-canvas/backend/internal/task"
	"infinite-canvas/backend/internal/taskruntime"
)

type characterClaimedSession struct{ task *model.Task }

func (s characterClaimedSession) Context() context.Context { return context.Background() }
func (s characterClaimedSession) Task() *model.Task        { return s.task }
func (s characterClaimedSession) Lost() bool               { return false }
func (s characterClaimedSession) LostErr() error           { return nil }

func TestCharacterURLResultPersistsBeforeBindingAndRecoversWithoutGeneration(t *testing.T) {
	t.Setenv("CANVAS_ALLOW_PRIVATE_UPSTREAMS", "true")
	for _, failBinding := range []bool{false, true} {
		name := "完成后绑定"
		if failBinding {
			name = "绑定失败恢复"
		}
		t.Run(name, func(t *testing.T) {
			svc, _, _ := newAssistantTurnService(t)
			db := svc.Database()
			project, err := svc.ProjectService().CreateProject("local", CreateProjectRequest{Name: "三视图交付回归"})
			if err != nil {
				t.Fatal(err)
			}
			character, err := svc.ProjectService().CreateProjectCharacter("local", project.ID, CreateProjectCharacterRequest{Name: "测试角色", Definition: map[string]any{"appearance": "蓝衣"}})
			if err != nil {
				t.Fatal(err)
			}
			var downloads, generations atomic.Int32
			var pixels bytes.Buffer
			if err := png.Encode(&pixels, image.NewRGBA(image.Rect(0, 0, 8, 8))); err != nil {
				t.Fatal(err)
			}
			media := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet {
					t.Errorf("资源取回不能重新生成：%s", r.Method)
				}
				downloads.Add(1)
				w.Header().Set("Content-Type", "image/png")
				_, _ = w.Write(pixels.Bytes())
			}))
			defer media.Close()
			now := time.Now()
			leaseExpires := now.Add(5 * time.Minute)
			task := model.Task{ID: "character-url-task", UserID: "local", ProjectID: project.ID, Type: "canvas_image", Status: model.TaskStatusRunning, Prompt: "测试角色三视图", LeaseOwner: "worker-test", LeaseExpiresAt: &leaseExpires, CreatedAt: now, UpdatedAt: now,
				InputJSON: `{"metadata":{"operation":"character_turnaround","characterAssetId":"` + character.Asset.ID + `"}}`}
			if err := db.Create(&task).Error; err != nil {
				t.Fatal(err)
			}
			if failBinding {
				if err := db.Exec("CREATE TRIGGER reject_character_binding BEFORE INSERT ON asset_representations WHEN NEW.role = 'turnaround_sheet' BEGIN SELECT RAISE(ABORT, '模拟角色绑定失败'); END").Error; err != nil {
					t.Fatal(err)
				}
			}
			result := map[string]any{"mode": "image", "images": []map[string]any{{"url": media.URL + "/image.png"}}}
			outcome := localtask.ExecuteClaimedTask(localtask.WorkerExecuteDeps{
				Repo: svc.repo, Terminal: svc.terminalCoordinator(), Log: svc.log,
				BeginRouteAttempt: func(*model.Task) (*model.RouteAttempt, error) { return nil, nil },
				ExecuteRoute: func(context.Context, *model.Task, *model.RouteAttempt) (localtask.RouteExecutionResult, error) {
					generations.Add(1)
					return localtask.RouteExecutionResult{Result: result, ProviderSucceeded: true}, nil
				},
				PersistGeneratedMedia: func(ctx context.Context, value model.Task, result map[string]interface{}) (map[string]interface{}, error) {
					return svc.persistTaskGeneratedMediaResult(value, result, ctx)
				},
				SaveTaskCompletion: svc.saveTaskCompletionWithinStorageQuota,
				ShouldDeferImage:   func(model.Task, error, bool) bool { return false },
			}, characterClaimedSession{task: &task})
			if outcome.Kind != taskruntime.KindCompleted {
				t.Fatalf("上游成功结果应持久化后进入交付：%+v", outcome)
			}
			stored, err := svc.repo.Task(task.ID)
			if err != nil || stored.Status != model.TaskStatusSucceeded || !json.Valid([]byte(stored.ResultJSON)) {
				t.Fatalf("任务原结果必须已保存：%+v %v", stored, err)
			}
			if downloads.Load() != 1 || generations.Load() != 1 {
				t.Fatalf("首次交付次数异常：生成%d，下载%d", generations.Load(), downloads.Load())
			}
			projection := *stored
			svc.attachTaskDelivery(&projection)
			if failBinding {
				if projection.Outcome == nil || projection.Outcome.Phase != "retrievable" || projection.Outcome.Reason != "character_binding_pending" {
					t.Fatalf("角色绑定失败不能显示成功：%+v", projection.Outcome)
				}
				if _, err := svc.resumeTaskDeliveryForUser(context.Background(), "other", task.ID); err == nil {
					t.Fatal("跨账号不得恢复角色任务")
				}
				if err := db.Exec("DROP TRIGGER reject_character_binding").Error; err != nil {
					t.Fatal(err)
				}
			}
			for range 2 {
				if _, err := svc.resumeTaskDeliveryForUser(context.Background(), "local", task.ID); err != nil {
					t.Fatalf("恢复原交付失败：%v", err)
				}
			}
			if downloads.Load() != 1 || generations.Load() != 1 {
				t.Fatalf("恢复重复生成或下载：生成%d，下载%d", generations.Load(), downloads.Load())
			}
			svc.attachTaskDelivery(&projection)
			if projection.Outcome == nil || projection.Outcome.Phase != "ready" || len(projection.Outputs) != 1 || projection.Outputs[0].ResourceID == "" {
				t.Fatalf("角色绑定后应就绪：%+v", projection)
			}
			bound, err := svc.ProjectService().CharacterTurnaroundBound(task.ID)
			if err != nil || !bound {
				t.Fatalf("未完成角色绑定：%v %v", bound, err)
			}
			var versions int64
			if err := db.Model(&model.AssetVersion{}).Where("asset_id = ?", character.Asset.ID).Count(&versions).Error; err != nil || versions != 2 {
				t.Fatalf("重复恢复不得新增角色版本：%d %v", versions, err)
			}
			if generationOutputCount(t, db, task.ID) != 1 {
				t.Fatal("权威产物不应重复登记")
			}
		})
	}
}
