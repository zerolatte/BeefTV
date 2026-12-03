package handler

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"infinite-canvas/backend/internal/app"
	"infinite-canvas/backend/internal/model"
)

func TestCanvasProductionHTTPReadsWithoutMutationAndRegistersOnlyExactReadyOutput(t *testing.T) {
	for _, platformMode := range []bool{false, true} {
		mode := "local"
		if platformMode {
			mode = "platform"
		}
		t.Run(mode, func(t *testing.T) {
			t.Run("raw-video", func(t *testing.T) { verifyCanvasProductionHTTP(t, platformMode, false) })
			t.Run("materialized-image", func(t *testing.T) { verifyCanvasProductionHTTP(t, platformMode, true) })
		})
	}
}

func verifyCanvasProductionHTTP(t *testing.T, platformMode, materialized bool) {
	t.Helper()
	env := newAssistantTestEnv(t, nil)
	owner, err := env.service.LocalWorkspaceOwner()
	if err != nil {
		t.Fatal(err)
	}
	if platformMode {
		env.router = gin.New()
		api := env.router.Group("/api", func(c *gin.Context) { c.Set("platform.account", &model.PlatformAccount{User: *owner}); c.Next() })
		RegisterPlatformCreative(api, env.service)
	} else {
		registerShortDramaRoutes(env.router.Group("/api"), env.service)
	}
	project, err := env.service.ProjectService().CreateProject(owner.ID, app.CreateProjectRequest{Name: "画布制作"})
	if err != nil {
		t.Fatal(err)
	}
	unit, err := env.service.ProjectService().CreateProjectUnit(owner.ID, project.ID, app.CreateProjectUnitRequest{Title: "第一章", SourceText: "两人对谈"})
	if err != nil {
		t.Fatal(err)
	}
	shot, err := env.service.ProjectService().CreateProjectShot(owner.ID, project.ID, app.CreateProjectShotRequest{UnitID: unit.ID, Title: "对谈镜头", Description: "人物全景"})
	if err != nil {
		t.Fatal(err)
	}
	mediaType, stepKey, mimeType := "video", "video", "video/mp4"
	if materialized {
		mediaType, stepKey, mimeType = "image", "storyboard", "image/png"
	}
	path := "/projects/" + project.ID + "/canvases/" + env.canvasID + "/production-context"
	read := env.call(t, http.MethodGet, path+"?unitId="+unit.ID+"&shotId="+shot.ID+"&stepKey="+stepKey, "")
	data := decodeEnvelope(t, read)
	context := data["context"].(map[string]any)
	if context["linked"] != false || context["workflowAvailable"] != false || context["shotRevisionId"] != shot.CurrentRevisionID {
		t.Fatalf("read mutated records: %s", read.Body)
	}
	now := time.Now()
	resource := model.Resource{ID: "http-ready-output", UserID: owner.ID, Kind: mediaType, Status: model.ResourceStatusReady, MimeType: mimeType, CreatedAt: now, UpdatedAt: now}
	resultJSON, _ := json.Marshal(map[string]any{mediaType: map[string]string{"storageKey": "resource:" + resource.ID}})
	task := model.Task{ID: "http-existing-task", UserID: owner.ID, ProjectID: env.canvasID, Type: "canvas_" + mediaType, Status: model.TaskStatusSucceeded, ResultJSON: string(resultJSON), CreatedAt: now, UpdatedAt: now}
	for _, row := range []any{&resource, &task} {
		if err := env.service.Database().Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	if materialized {
		// 普通画布完成生成时已持久化资产版本，但尚未关联领域项目。
		asset := model.Asset{ID: "canvas-generated-asset", UserID: owner.ID, Kind: mediaType, Category: model.AssetCategoryMaterial, Status: model.AssetVersionStatusConfirmed, PrimaryVersionID: "canvas-generated-version", Title: "画布生成图片", PayloadJSON: `{"data":{"storageKey":"resource:http-ready-output"}}`, CreatedAt: now, UpdatedAt: now}
		version := model.AssetVersion{ID: asset.PrimaryVersionID, AssetID: asset.ID, Version: 1, Status: model.AssetVersionStatusConfirmed, DefinitionJSON: "{}", CreatedAt: now, UpdatedAt: now}
		representation := model.AssetRepresentation{ID: "canvas-generated-representation", TaskID: task.ID, AssetVersionID: version.ID, ResourceID: resource.ID, MediaType: mediaType, Role: "output", MetadataJSON: "{}", CreatedAt: now}
		for _, row := range []any{&asset, &version, &representation} {
			if err := env.service.Database().Create(row).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	request := app.CanvasProductionTaskRequest{TaskID: task.ID, ResourceID: resource.ID, UnitID: unit.ID, ShotID: shot.ID, ShotRevisionID: shot.CurrentRevisionID, StepKey: stepKey}
	body, _ := json.Marshal(request)
	for _, invalid := range []string{string(body) + `{}`, string(body[:len(body)-1]) + `,"userId":"foreign"}`} {
		response := env.call(t, http.MethodPost, path, invalid)
		if response.Code != http.StatusBadRequest {
			t.Fatalf("invalid JSON accepted: %d %s", response.Code, response.Body)
		}
	}
	for range 2 {
		response := env.call(t, http.MethodPost, path, string(body))
		result := decodeEnvelope(t, response)
		if result["taskId"] != task.ID || result["resourceId"] != resource.ID || result["context"].(map[string]any)["linked"] != true {
			t.Fatalf("wrong source identity: %s", response.Body)
		}
	}
	var artifacts int64
	env.service.Database().Model(&model.ShotArtifact{}).Where("task_id = ?", task.ID).Count(&artifacts)
	if artifacts != 1 {
		t.Fatalf("retry duplicated records: %d", artifacts)
	}
	var selected int64
	env.service.Database().Model(&model.ShotArtifact{}).Where("task_id = ? AND selected = ?", task.ID, true).Count(&selected)
	if selected != 0 {
		t.Fatal("回传候选不应自动定稿")
	}
	if materialized {
		var links, versions, representations int64
		env.service.Database().Model(&model.ProjectAssetLink{}).Where("project_id = ? AND asset_id = ?", project.ID, "canvas-generated-asset").Count(&links)
		env.service.Database().Model(&model.AssetVersion{}).Where("asset_id = ?", "canvas-generated-asset").Count(&versions)
		env.service.Database().Model(&model.AssetRepresentation{}).Where("task_id = ?", task.ID).Count(&representations)
		if links != 1 || versions != 1 || representations != 1 {
			t.Fatalf("应复用原画布资产版本并幂等补齐项目关联：links=%d versions=%d representations=%d", links, versions, representations)
		}
	}
	request.ShotRevisionID = "outdated"
	body, _ = json.Marshal(request)
	response := env.call(t, http.MethodPost, path, string(body))
	if response.Code != http.StatusConflict || envelopeReason(t, response.Body.String()) != "production_revision_conflict" {
		t.Fatalf("stale confirmation accepted: %d %s", response.Code, response.Body)
	}
}
