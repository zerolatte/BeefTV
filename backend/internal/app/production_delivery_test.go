package app

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"infinite-canvas/backend/internal/editing"
	"infinite-canvas/backend/internal/model"
	localtask "infinite-canvas/backend/internal/task"
)

func TestProductionDeliveryRealMediaAndPackageResume(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("需要 FFmpeg")
	}
	svc, db := newTimelineTaskTestService(t)
	svc.dataDir = t.TempDir()
	path := filepath.Join(t.TempDir(), "source.mp4")
	cmd := exec.Command(ffmpeg, "-y", "-f", "lavfi", "-i", "color=c=blue:s=320x180:d=2", "-f", "lavfi", "-i", "sine=frequency=440:duration=2", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac", "-shortest", path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("源视频生成失败: %v %s", err, out)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	resource, err := svc.resourceDomain().StoreGenerated("usr-render-test", "video", "source.mp4", "video/mp4", int64(len(data)), 320, 180, 2000, bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	timeline := renderTestProject("resource:" + resource.ID)
	timeline.Tracks = append(timeline.Tracks, editing.Track{ID: "sub", Kind: "subtitle"})
	timeline.Clips = append(timeline.Clips, editing.Clip{ID: "s", NodeID: "subtitle", TrackID: "sub", Kind: "subtitle", StartMs: 0, DurationMs: 1500, Text: "第一集字幕验证"})
	timeline.Output = &editing.Options{Width: 320, Height: 180, FPS: 25}
	raw, _ := json.Marshal(localtask.TimelineRenderInput{DeliveryID: "delivery-media-test", Timeline: timeline})
	task := seedRunningRenderTask(t, db, string(raw))
	delivery := model.ProjectDelivery{ID: "delivery-media-test", UserID: task.UserID, OperationID: "media-test", ProjectID: "project-test", UnitID: "unit-test", TaskID: task.ID, TimelineRevision: 1}
	if err := db.Create(&delivery).Error; err != nil {
		t.Fatal(err)
	}
	// 注入素材包登记故障：已完成的视频与字幕必须保留，恢复时不能重渲染。
	if err := db.Exec(`CREATE TRIGGER fail_production_zip BEFORE UPDATE OF package_resource_id ON project_deliveries BEGIN SELECT RAISE(FAIL, '模拟素材包登记失败'); END`).Error; err != nil {
		t.Fatal(err)
	}
	worker := newTaskWorkerCoordinator(svc)
	if err := worker.processTimelineRender(task, context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := db.First(task, "id = ?", task.ID).Error; err != nil {
		t.Fatal(err)
	}
	if task.Status != model.TaskStatusFailed {
		t.Fatalf("登记失败却显示交付成功: %s", task.Status)
	}
	if err := db.First(&delivery, "id = ?", delivery.ID).Error; err != nil {
		t.Fatal(err)
	}
	if delivery.VideoResourceID == "" || delivery.SubtitleResourceID == "" || delivery.PackageResourceID != "" {
		t.Fatalf("阶段产物未保留: %+v", delivery)
	}
	completedVideo := delivery.VideoResourceID
	if err := db.Exec("DROP TRIGGER fail_production_zip").Error; err != nil {
		t.Fatal(err)
	}
	t.Setenv(editing.FFmpegPathEnv, "/missing/ffmpeg")
	if err := db.Model(task).Updates(map[string]any{"status": model.TaskStatusRunning, "error": ""}).Error; err != nil {
		t.Fatal(err)
	}
	task.Status = model.TaskStatusRunning
	if err := worker.processTimelineRender(task, context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := db.First(task, "id = ?", task.ID).Error; err != nil {
		t.Fatal(err)
	}
	if task.Status != model.TaskStatusSucceeded {
		t.Fatalf("交付失败: %s %s", task.Stage, task.Error)
	}
	if err := db.First(&delivery, "id = ?", delivery.ID).Error; err != nil {
		t.Fatal(err)
	}
	if delivery.VideoResourceID == "" || delivery.SubtitleResourceID == "" || delivery.PackageResourceID == "" {
		t.Fatalf("交付输出不完整: %+v", delivery)
	}
	if delivery.VideoResourceID != completedVideo {
		t.Fatal("打包失败恢复时重新渲染了视频")
	}
	_, body, err := svc.resourceDomain().Open(task.UserID, delivery.PackageResourceID)
	if err != nil {
		t.Fatal(err)
	}
	archiveData, err := io.ReadAll(body)
	body.Close()
	if err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(archiveData), int64(len(archiveData)))
	if err != nil {
		t.Fatal(err)
	}
	entries := map[string]bool{}
	for _, entry := range archive.File {
		reader, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		_, err = io.Copy(io.Discard, reader)
		reader.Close()
		if err != nil {
			t.Fatal(err)
		}
		entries[entry.Name] = true
		if entry.Name == "制作版本清单.json" {
			reader, err := entry.Open()
			if err != nil {
				t.Fatal(err)
			}
			var manifest struct {
				UnitID           string `json:"unitId"`
				TimelineRevision int64  `json:"timelineRevision"`
				Files            []struct {
					Path       string `json:"path"`
					ResourceID string `json:"resourceId"`
				} `json:"files"`
			}
			err = json.NewDecoder(reader).Decode(&manifest)
			reader.Close()
			if err != nil || manifest.UnitID != delivery.UnitID || manifest.TimelineRevision != 1 || len(manifest.Files) != 1 || manifest.Files[0].ResourceID != resource.ID {
				t.Fatalf("清单未固定交付版本: %+v %v", manifest, err)
			}
		}
	}
	for _, name := range []string{"成片.mp4", "字幕.srt", "制作版本清单.json"} {
		if !entries[name] {
			t.Fatalf("缺少 ZIP 条目 %s", name)
		}
	}
	// 恢复相同交付时即使 FFmpeg 不可用也复用原渲染和素材包。
	t.Setenv(editing.FFmpegPathEnv, "/missing/ffmpeg")
	if err := db.Model(task).Updates(map[string]any{"status": model.TaskStatusRunning, "result_json": ""}).Error; err != nil {
		t.Fatal(err)
	}
	task.Status = model.TaskStatusRunning
	if err := worker.processTimelineRender(task, context.Background()); err != nil {
		t.Fatal(err)
	}
	var restored model.ProjectDelivery
	db.First(&restored, "id = ?", delivery.ID)
	if restored.VideoResourceID != delivery.VideoResourceID || restored.PackageResourceID != delivery.PackageResourceID {
		t.Fatal("恢复交付创建了重复产物")
	}
}
