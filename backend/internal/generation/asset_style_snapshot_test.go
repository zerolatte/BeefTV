package generation

import (
	"encoding/json"
	"strings"
	"testing"

	"infinite-canvas/backend/internal/kernel"
	"infinite-canvas/backend/internal/model"
	"infinite-canvas/backend/internal/prompts"
	"infinite-canvas/backend/internal/repository"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestAssetGenerationKeepsApprovedStyleSnapshot(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+kernel.NewID()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&model.Project{}, &model.CanvasProject{}, &model.ProjectAssetLink{}, &model.AssetVersion{}); err != nil {
		t.Fatal(err)
	}
	styleJSON := func(prompt string) string {
		value, _ := json.Marshal(prompts.StyleProfileDocument{SchemaVersion: 1, PresetID: "style", Title: "固定画风", Prompt: prompt, Revision: 1, ExecutionPolicy: "compatible-fallback", Source: "external", Assets: []prompts.StyleProfileAsset{}})
		return string(value)
	}
	for _, row := range []any{
		&model.Project{ID: "project", UserID: "user", Name: "画风冻结", StyleProfileJSON: styleJSON("最新油画规范"), StylePresetID: "style"},
		&model.ProjectAssetLink{ID: "link", ProjectID: "project", AssetID: "asset"},
		&model.AssetVersion{ID: "v1", AssetID: "asset", Version: 1, DefinitionJSON: "{}"},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	input := Input{Mode: "image", Prompt: "生成场景", Metadata: map[string]any{"assetId": "asset", "sourceAssetVersionId": "v1", "assetOperation": "scene_image", "styleProfileJson": styleJSON("批准的水墨规范")}}
	if err := ApplyGenerationStyleProfile(repository.New(db), "user", "project", &input); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(input.Prompt, "批准的水墨规范") || strings.Contains(input.Prompt, "最新油画规范") {
		t.Fatalf("资产任务在执行时改用了项目最新画风：%s", input.Prompt)
	}
	input.Metadata["sourceAssetVersionId"] = "foreign"
	if err := ApplyGenerationStyleProfile(repository.New(db), "user", "project", &input); err == nil {
		t.Fatal("冻结画风不能绕过资产归属校验")
	}
}
