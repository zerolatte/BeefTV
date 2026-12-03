package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"infinite-canvas/backend/internal/editing"
	"infinite-canvas/backend/internal/model"
	localproject "infinite-canvas/backend/internal/project"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// 可选长样片验收只使用本地合成媒体，不提交付费模型。
func TestProductionTwoEpisodeAcceptance(t *testing.T) {
	if os.Getenv("PRODUCTION_MEDIA_ACCEPTANCE") != "1" {
		t.Skip("通过 PRODUCTION_MEDIA_ACCEPTANCE=1 执行两集全高清样片")
	}
	svc, db := newTimelineTaskTestService(t)
	svc.dataDir = t.TempDir()
	owner := "two-episode-owner"
	if err := db.AutoMigrate(&model.CreditLedger{}); err != nil {
		t.Fatal(err)
	}
	project := model.Project{ID: "two-episode-project", UserID: owner, Name: "双集流程验收", Status: model.ProjectStatusActive, AspectRatio: "16:9", Revision: 1}
	if err := db.Create(&project).Error; err != nil {
		t.Fatal(err)
	}
	domain := svc.projectDomain()
	path := filepath.Join(t.TempDir(), "source.mp4")
	if out, err := exec.Command("ffmpeg", "-y", "-f", "lavfi", "-i", "testsrc2=s=320x180:r=24:d=60", "-f", "lavfi", "-i", "sine=frequency=440:duration=60", "-c:v", "libx264", "-preset", "ultrafast", "-c:a", "aac", "-shortest", path).CombinedOutput(); err != nil {
		t.Fatalf("合成失败: %v %s", err, out)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	resource, err := svc.resourceDomain().StoreGenerated(owner, "video", "source.mp4", "video/mp4", int64(len(data)), 320, 180, 60000, bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	asset := model.Asset{ID: "shared-character", UserID: owner, Kind: "character", Category: model.AssetCategoryCharacter, Title: "共享角色", PrimaryVersionID: "character-v2"}
	for _, row := range []any{&asset, &model.AssetVersion{ID: "character-v1", AssetID: asset.ID, Version: 1, DefinitionJSON: `{"name":"共享角色第一版"}`}, &model.AssetVersion{ID: "character-v2", AssetID: asset.ID, Version: 2, DefinitionJSON: `{"name":"共享角色第二版"}`}, &model.ProjectAssetLink{ID: "character-link", ProjectID: project.ID, AssetID: asset.ID}} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	outputs := map[string]string{}
	for episode := 1; episode <= 2; episode++ {
		unit, err := domain.CreateProjectUnit(owner, project.ID, localproject.CreateProjectUnitRequest{Kind: "episode", Title: fmt.Sprintf("第%d集", episode), SourceText: "共享角色走入场景，完成一段独立剧情。", Position: episode - 1})
		if err != nil {
			t.Fatal(err)
		}
		shot, err := domain.CreateProjectShot(owner, project.ID, localproject.CreateProjectShotRequest{UnitID: unit.ID, Title: "第一镜", Description: "共享角色走入场景", DurationMs: 60000})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := domain.LinkShotAsset(owner, project.ID, shot.ID, localproject.LinkShotAssetRequest{AssetVersionID: fmt.Sprintf("character-v%d", episode), Role: "reference"}); err != nil {
			t.Fatal(err)
		}
		current, err := svc.repo.ShotForProject(project.ID, shot.ID)
		if err != nil {
			t.Fatal(err)
		}
		shot = *current
		workflow, err := domain.CreateUnitWorkflow(owner, project.ID, unit.ID)
		if err != nil {
			t.Fatal(err)
		}
		stepID := ""
		for _, step := range workflow.Steps {
			if step.StepKey == "video" {
				stepID = step.ID
			}
		}
		input, _ := json.Marshal(map[string]any{"metadata": map[string]any{"domainProjectId": project.ID, "unitId": unit.ID, "shotId": shot.ID, "shotRevisionId": shot.CurrentRevisionID, "workflowStepId": stepID, "artifactType": "video"}})
		result, _ := json.Marshal(map[string]any{"video": map[string]any{"resourceId": resource.ID}})
		generated := model.Task{ID: fmt.Sprintf("mock-generation-%d", episode), UserID: owner, ProjectID: project.ID, Type: "canvas_video", Status: model.TaskStatusSucceeded, InputJSON: string(input), ResultJSON: string(result)}
		if err := db.Create(&generated).Error; err != nil {
			t.Fatal(err)
		}
		if err := domain.RegisterTaskOutputFromTask(generated, generated.InputJSON); err != nil {
			t.Fatal(err)
		}
		artifacts, err := svc.repo.ProjectUnitShotArtifacts(project.ID, unit.ID)
		if err != nil || len(artifacts) != 1 {
			t.Fatalf("候选不完整: %+v %v", artifacts, err)
		}
		artifact := artifacts[0]
		approval, err := domain.ApproveShot(owner, project.ID, shot.ID, "video", localproject.ApproveShotRequest{ArtifactID: artifact.ID, ShotRevisionID: shot.CurrentRevisionID})
		if err != nil {
			t.Fatal(err)
		}
		timeline := renderTestProject("resource:" + resource.ID)
		timeline.DurationMs, timeline.Clips[0].DurationMs = 60000, 60000
		timeline.Clips[0].ProductionSource = &editing.ProductionSource{UnitID: unit.ID, ShotID: shot.ID, ShotRevisionID: shot.CurrentRevisionID, ArtifactID: artifact.ID, ResourceID: resource.ID, ApprovalRevision: approval.Revision}
		timeline.Output = &editing.Options{Width: 1920, Height: 1080, FPS: 24}
		timeline.Tracks = append(timeline.Tracks, editing.Track{ID: "subtitle", Kind: "subtitle"})
		timeline.Clips = append(timeline.Clips, editing.Clip{ID: "subtitle", NodeID: "subtitle", Kind: "subtitle", TrackID: "subtitle", DurationMs: 60000, Text: fmt.Sprintf("第%d集：中文字幕与原视频声音验收", episode)})
		raw, _ := json.Marshal(timeline)
		saved, err := domain.SaveUnitTimeline(owner, project.ID, unit.ID, localproject.SaveTimelineRequest{Timeline: raw})
		if err != nil {
			t.Fatal(err)
		}
		delivery, err := domain.CreateDelivery(owner, project.ID, unit.ID, localproject.CreateDeliveryRequest{OperationID: fmt.Sprintf("delivery-%d", episode), TimelineRevision: saved.Revision}, svc.TaskService())
		if err != nil {
			t.Fatal(err)
		}
		task, err := svc.repo.TaskForUser(owner, delivery.TaskID)
		if err != nil {
			t.Fatal(err)
		}
		task.Status, task.UpdatedAt = model.TaskStatusRunning, time.Now()
		if err := db.Save(task).Error; err != nil {
			t.Fatal(err)
		}
		if err := newTaskWorkerCoordinator(svc).processTimelineRender(task, context.Background()); err != nil {
			t.Fatal(err)
		}
		if err := db.First(task, "id = ?", task.ID).Error; err != nil {
			t.Fatal(err)
		}
		if task.Status != model.TaskStatusSucceeded {
			t.Fatalf("交付失败: %s", task.Error)
		}
		rows, err := domain.ListDeliveries(owner, project.ID, unit.ID)
		if err != nil || len(rows) != 1 || rows[0].PackageResourceID == "" {
			t.Fatalf("交付回执不完整: %+v %v", rows, err)
		}
		output, err := svc.repo.ResourceForUser(owner, rows[0].VideoResourceID)
		if err != nil || output.Width != 1920 || output.Height != 1080 || output.DurationMs < 59900 {
			t.Fatalf("视频规格不符合: %+v %v", output, err)
		}
		outputs[unit.ID] = output.ID
		if dir := os.Getenv("PRODUCTION_EVIDENCE_DIR"); dir != "" {
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			for ext, id := range map[string]string{"mp4": output.ID, "srt": rows[0].SubtitleResourceID, "zip": rows[0].PackageResourceID} {
				_, body, err := svc.resourceDomain().Open(owner, id)
				if err != nil {
					t.Fatal(err)
				}
				file, err := os.Create(filepath.Join(dir, fmt.Sprintf("episode-%d.%s", episode, ext)))
				if err != nil {
					t.Fatal(err)
				}
				_, copyErr := io.Copy(file, body)
				body.Close()
				file.Close()
				if copyErr != nil {
					t.Fatal(copyErr)
				}
			}
		}
	}
	if len(outputs) != 2 {
		t.Fatal("两集数据串联")
	}
	var credits int64
	if err := db.Model(&model.CreditLedger{}).Count(&credits).Error; err != nil || credits != 0 {
		t.Fatalf("交付账务异常: %d %v", credits, err)
	}
}
