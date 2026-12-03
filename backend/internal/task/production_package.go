package task

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"os"
	"strings"

	localasset "infinite-canvas/backend/internal/asset"
	"infinite-canvas/backend/internal/editing"
	"infinite-canvas/backend/internal/model"
	"infinite-canvas/backend/internal/repository"
)

type deliveryManifestFile struct {
	Path       string                    `json:"path"`
	ClipID     string                    `json:"clipId"`
	ResourceID string                    `json:"resourceId"`
	Source     *editing.ProductionSource `json:"productionSource,omitempty"`
}

// 打包只读冻结的时间线；RecoverOwnedContext 让打包重试复用已写入的各阶段产物。
func completeProductionPackage(ctx context.Context, repo *repository.Repository, resources *localasset.Service, task *model.Task, input TimelineRenderInput, video *model.Resource, srt string) error {
	delivery, err := repo.ProjectDeliveryForUser(task.UserID, input.DeliveryID)
	if err != nil {
		return err
	}
	if err := repo.SaveDeliveryOutput(task.UserID, input.DeliveryID, "video_resource_id", video); err != nil {
		return err
	}
	if err := UpdateTimelineTaskProgress(repo, task, "正在整理字幕和定稿素材", 90); err != nil {
		return err
	}
	if srt != "" {
		subtitle, err := resources.RecoverOwnedContext(ctx, task.UserID, input.DeliveryID+":srt", func() (localasset.RecoveredArtifact, error) {
			return localasset.RecoveredArtifact{Kind: "file", FileName: "subtitles.srt", MimeType: "application/x-subrip", Size: int64(len([]byte(srt))), Body: strings.NewReader(srt)}, nil
		})
		if err != nil {
			return err
		}
		if err := repo.SaveDeliveryOutput(task.UserID, input.DeliveryID, "subtitle_resource_id", subtitle); err != nil {
			return err
		}
	}
	var archiveFile *os.File
	defer func() {
		if archiveFile != nil {
			name := archiveFile.Name()
			_ = archiveFile.Close()
			_ = os.Remove(name)
		}
	}()
	archive, err := resources.RecoverOwnedContext(ctx, task.UserID, input.DeliveryID+":zip", func() (localasset.RecoveredArtifact, error) {
		file, err := os.CreateTemp("", "beeftv-delivery-*.zip")
		if err != nil {
			return localasset.RecoveredArtifact{}, err
		}
		archiveFile = file
		writer := zip.NewWriter(file)
		addResource := func(id, name string) error {
			stream, err := resources.OpenRangeContext(ctx, task.UserID, id, "")
			if err != nil {
				return err
			}
			defer stream.Body.Close()
			entry, err := writer.Create(name)
			if err != nil {
				return err
			}
			_, err = io.Copy(entry, stream.Body)
			return err
		}
		if err := addResource(video.ID, "成片.mp4"); err != nil {
			_ = writer.Close()
			return localasset.RecoveredArtifact{}, err
		}
		files := []deliveryManifestFile{}
		shotNumbers := map[string]int{}
		for i, clip := range input.Timeline.Clips {
			if clip.DirectMedia == nil || !strings.HasPrefix(clip.DirectMedia.StorageKey, "resource:") {
				continue
			}
			id := strings.TrimPrefix(clip.DirectMedia.StorageKey, "resource:")
			resource, err := repo.ResourceForUser(task.UserID, id)
			if err != nil {
				return localasset.RecoveredArtifact{}, err
			}
			ext := ".bin"
			if extensions, _ := mime.ExtensionsByType(resource.MimeType); len(extensions) > 0 {
				ext = extensions[0]
			}
			name := fmt.Sprintf("本集/配音与其他素材/片段-%03d%s", i+1, ext)
			if clip.ProductionSource != nil {
				shotID := clip.ProductionSource.ShotID
				if shotNumbers[shotID] == 0 {
					shotNumbers[shotID] = len(shotNumbers) + 1
				}
				name = fmt.Sprintf("本集/镜头-%03d/片段-%03d%s", shotNumbers[shotID], i+1, ext)
			}
			if err := addResource(id, name); err != nil {
				_ = writer.Close()
				return localasset.RecoveredArtifact{}, err
			}
			files = append(files, deliveryManifestFile{Path: name, ClipID: clip.ID, ResourceID: id, Source: clip.ProductionSource})
		}
		manifest, err := json.MarshalIndent(struct {
			ProjectID        string                 `json:"projectId"`
			UnitID           string                 `json:"unitId"`
			DeliveryID       string                 `json:"deliveryId"`
			TimelineRevision int64                  `json:"timelineRevision"`
			Files            []deliveryManifestFile `json:"files"`
			Timeline         editing.Project        `json:"timeline"`
		}{delivery.ProjectID, delivery.UnitID, delivery.ID, delivery.TimelineRevision, files, input.Timeline}, "", "  ")
		if err != nil {
			return localasset.RecoveredArtifact{}, err
		}
		entry, err := writer.Create("制作版本清单.json")
		if err != nil {
			return localasset.RecoveredArtifact{}, err
		}
		if _, err := entry.Write(manifest); err != nil {
			return localasset.RecoveredArtifact{}, err
		}
		if srt != "" {
			entry, err := writer.Create("字幕.srt")
			if err != nil {
				return localasset.RecoveredArtifact{}, err
			}
			if _, err := io.WriteString(entry, srt); err != nil {
				return localasset.RecoveredArtifact{}, err
			}
		}
		if err := writer.Close(); err != nil {
			return localasset.RecoveredArtifact{}, err
		}
		info, err := file.Stat()
		if err != nil {
			return localasset.RecoveredArtifact{}, err
		}
		// 重新打开 ZIP 目录检查，防止写入不完整的包被标记成功。
		if _, err := zip.NewReader(file, info.Size()); err != nil {
			return localasset.RecoveredArtifact{}, err
		}
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			return localasset.RecoveredArtifact{}, err
		}
		return localasset.RecoveredArtifact{Kind: "file", FileName: "production.zip", MimeType: "application/zip", Size: info.Size(), Body: file}, nil
	})
	if err != nil {
		return err
	}
	return repo.SaveDeliveryOutput(task.UserID, input.DeliveryID, "package_resource_id", archive)
}
