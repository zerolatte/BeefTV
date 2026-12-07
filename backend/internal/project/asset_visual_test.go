package project

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"infinite-canvas/backend/internal/model"
	"infinite-canvas/backend/internal/prompts"
	localtask "infinite-canvas/backend/internal/task"

	"gorm.io/gorm"
)

func seedVisualAsset(t *testing.T, svc *Service, db *gorm.DB, category model.AssetCategory) (model.Project, model.Asset) {
	t.Helper()
	project := seedProject(t, db, model.Project{ID: "visual-project", UserID: "user-1", Name: "资产视觉测试"})
	now := time.Now()
	asset := model.Asset{ID: "visual-asset", UserID: "user-1", Title: "旧设定", Kind: "text", Category: category, Status: model.AssetVersionStatusConfirmed, PrimaryVersionID: "visual-v1", PayloadJSON: `{"data":{"content":""}}`, CreatedAt: now, UpdatedAt: now}
	if category == model.AssetCategoryCharacter {
		asset.Kind = "entity"
	}
	for _, row := range []any{&asset, &model.AssetVersion{ID: asset.PrimaryVersionID, AssetID: asset.ID, Version: 1, Status: model.AssetVersionStatusConfirmed, DefinitionJSON: `{"description":"石墙与木门","appearance":"灰色长衫"}`, Prompt: "保留细节", Note: "来源设定", CreatedAt: now, UpdatedAt: now}, &model.ProjectAssetLink{ID: "visual-link", ProjectID: project.ID, AssetID: asset.ID, CreatedAt: now}} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	return project, asset
}

func visualTask(t *testing.T, asset model.Asset, operation string) model.Task {
	t.Helper()
	input, err := json.Marshal(map[string]any{"metadata": map[string]string{"assetId": asset.ID, "sourceAssetVersionId": asset.PrimaryVersionID, "assetOperation": operation}})
	if err != nil {
		t.Fatal(err)
	}
	return model.Task{ID: "visual-task", UserID: asset.UserID, ProjectID: "visual-project", Type: "canvas_image", Status: model.TaskStatusSucceeded, InputJSON: string(input), Prompt: "冻结生成提示词"}
}

func readyVisualResource(t *testing.T, db *gorm.DB, id string) localtask.CanonicalOutput {
	t.Helper()
	if err := db.Create(&model.Resource{ID: id, UserID: "user-1", Kind: "image", Status: model.ResourceStatusReady}).Error; err != nil {
		t.Fatal(err)
	}
	return localtask.CanonicalOutput{OutputIndex: 0, MediaType: "image", ResourceID: id}
}

func TestAssetVisualDeliveryThreeCategoriesAndIdempotency(t *testing.T) {
	for category, operation := range map[model.AssetCategory]string{model.AssetCategoryCharacter: "character_turnaround", model.AssetCategoryEnvironment: "scene_image", model.AssetCategoryProp: "prop_image"} {
		t.Run(string(category), func(t *testing.T) {
			svc, db := newTestService(t, nil)
			project, asset := seedVisualAsset(t, svc, db, category)
			task := visualTask(t, asset, operation)
			if err := db.Create(&task).Error; err != nil {
				t.Fatal(err)
			}
			output := readyVisualResource(t, db, "visual-image")
			changed, err := svc.FinalizeCharacterTurnaroundTask(task, task.InputJSON, []localtask.CanonicalOutput{output})
			if err != nil || !changed {
				t.Fatalf("首次登记失败：%v %v", changed, err)
			}
			if changed, err := svc.FinalizeCharacterTurnaroundTask(task, task.InputJSON, []localtask.CanonicalOutput{output}); err != nil || changed {
				t.Fatalf("重复取回必须幂等：%v %v", changed, err)
			}
			stored, _ := svc.repo.AssetForUser(asset.UserID, asset.ID)
			if stored.PrimaryVersionID == asset.PrimaryVersionID || stored.Category != category {
				t.Fatalf("新版本未采用或分类丢失：%+v", stored)
			}
			versions, _ := svc.repo.AssetVersions(asset.ID)
			if len(versions) != 2 || versions[0].DefinitionJSON != `{"description":"石墙与木门","appearance":"灰色长衫"}` {
				t.Fatalf("版本重复或来源设定未继承：%+v", versions)
			}
			summary, err := svc.assetSummary(asset.UserID, project.ID, stored)
			if err != nil || summary.StorageKey != "resource:visual-image" || summary.CurrentVersion == nil || !strings.Contains(summary.PreviewText, "石墙") {
				t.Fatalf("卡片摘要与权威主图不同源：%+v %v", summary, err)
			}
			if ready, err := svc.HasPrimaryAssetVisual(*stored); err != nil || !ready {
				t.Fatalf("已有图判定失败：%v %v", ready, err)
			}
		})
	}
}

func TestAssetVisualLateResultKeepsSourceAndExplicitAdoption(t *testing.T) {
	svc, db := newTestService(t, nil)
	project, asset := seedVisualAsset(t, svc, db, model.AssetCategoryCharacter)
	if err := db.Create(&model.CharacterVoiceBinding{ID: "voice-old", AssetVersionID: asset.PrimaryVersionID, VoiceProfileID: "profile-old", Instructions: "低沉"}).Error; err != nil {
		t.Fatal(err)
	}
	task := visualTask(t, asset, "character_turnaround")
	newDefinition := `{"appearance":"新的红色外套"}`
	edited, err := svc.CreateProjectAssetVersion(asset.UserID, project.ID, asset.ID, CreateAssetVersionRequest{ExpectedPrimaryVersionID: asset.PrimaryVersionID, DefinitionJSON: &newDefinition})
	if err != nil {
		t.Fatal(err)
	}
	output := readyVisualResource(t, db, "late-image")
	if _, err := svc.FinalizeCharacterTurnaroundTask(task, task.InputJSON, []localtask.CanonicalOutput{output}); err != nil {
		t.Fatal(err)
	}
	stored, _ := svc.repo.AssetForUser(asset.UserID, asset.ID)
	if stored.PrimaryVersionID != edited.ID {
		t.Fatal("迟到结果覆盖了用户新设定")
	}
	delivery, err := svc.AssetVisualDelivery(asset.UserID, project.ID, asset.ID, task.ID)
	if err != nil || delivery == nil || delivery.Adopted {
		t.Fatalf("迟到结果回执应明确未采用：%+v %v", delivery, err)
	}
	versions, err := svc.ProductionAssetVersions(asset.UserID, project.ID, asset.ID)
	if err != nil || len(versions) != 3 || versions[0].IsPrimary || strings.Contains(versions[0].DefinitionJSON, "红色") {
		t.Fatalf("迟到结果未保存为来源派生版本：%+v %v", versions, err)
	}
	voice, err := svc.repo.CharacterVoiceBinding(versions[0].ID)
	if err != nil || voice.VoiceProfileID != "profile-old" || voice.Instructions != "低沉" {
		t.Fatalf("冻结来源的角色声音丢失：%+v %v", voice, err)
	}
	if _, err := svc.AdoptAssetVersion(asset.UserID, project.ID, asset.ID, versions[0].ID, AdoptAssetVersionRequest{ExpectedPrimaryVersionID: asset.PrimaryVersionID}); err == nil {
		t.Fatal("采用版本必须检查当前主版本")
	}
	if _, err := svc.AdoptAssetVersion(asset.UserID, project.ID, asset.ID, versions[0].ID, AdoptAssetVersionRequest{ExpectedPrimaryVersionID: edited.ID}); err != nil {
		t.Fatal(err)
	}
	delivery, err = svc.AssetVisualDelivery(asset.UserID, project.ID, asset.ID, task.ID)
	if err != nil || delivery == nil || !delivery.Adopted || delivery.VersionID != versions[0].ID {
		t.Fatalf("显式采用后回执应同源更新：%+v %v", delivery, err)
	}
	if _, err := svc.repo.AssetVersion(asset.PrimaryVersionID); err != nil {
		t.Fatal("采用新版本不得删除旧版本")
	}
}

func TestAssetVersionEditInheritsAndRejectsStaleOrForeign(t *testing.T) {
	svc, db := newTestService(t, nil)
	project, asset := seedVisualAsset(t, svc, db, model.AssetCategoryProp)
	output := readyVisualResource(t, db, "existing-image")
	if err := db.Create(&model.AssetRepresentation{ID: "existing-primary", TaskID: "previous-operation", AssetVersionID: asset.PrimaryVersionID, Role: "primary", MediaType: "image", ResourceID: output.ResourceID}).Error; err != nil {
		t.Fatal(err)
	}
	for _, req := range []CreateAssetVersionRequest{{}, {ExpectedPrimaryVersionID: "foreign-version"}} {
		if _, err := svc.CreateProjectAssetVersion(asset.UserID, project.ID, asset.ID, req); err == nil {
			t.Fatal("不允许没有或无效的当前版本身份")
		}
	}
	prompt := "保留旧图并修改提示词"
	edited, err := svc.CreateProjectAssetVersion(asset.UserID, project.ID, asset.ID, CreateAssetVersionRequest{ExpectedPrimaryVersionID: asset.PrimaryVersionID, Prompt: &prompt})
	if err != nil || edited.DefinitionJSON == "{}" || edited.Note != "来源设定" || edited.Prompt != prompt {
		t.Fatalf("编辑丢失未修改字段：%+v %v", edited, err)
	}
	items, _ := svc.repo.AssetRepresentations(edited.ID)
	if len(items) != 1 || items[0].ResourceID != output.ResourceID {
		t.Fatal("修改设定丢失已有图片")
	}
	if _, err := svc.CreateProjectAssetVersion(asset.UserID, project.ID, asset.ID, CreateAssetVersionRequest{ExpectedPrimaryVersionID: asset.PrimaryVersionID}); err == nil {
		t.Fatal("过期版本编辑不应覆盖")
	}
	if _, err := svc.CreateProjectAssetVersion("other-user", project.ID, asset.ID, CreateAssetVersionRequest{ExpectedPrimaryVersionID: edited.ID}); err == nil {
		t.Fatal("跨账号不能编辑")
	}
}

func TestAssetVisualPreparationFreezesTemplateAndChecksIdentity(t *testing.T) {
	for category, operation := range map[model.AssetCategory]string{model.AssetCategoryCharacter: "character_turnaround", model.AssetCategoryEnvironment: "scene_image", model.AssetCategoryProp: "prop_image"} {
		t.Run(string(category), func(t *testing.T) {
			svc, db := newTestService(t, nil)
			if err := db.AutoMigrate(&model.PromptTemplate{}, &model.UserPromptCustomization{}); err != nil {
				t.Fatal(err)
			}
			project, asset := seedVisualAsset(t, svc, db, category)
			style, _ := json.Marshal(prompts.StyleProfileDocument{SchemaVersion: 1, PresetID: "style", Title: "水墨", Prompt: "淡彩水墨", Revision: 1, ExecutionPolicy: "compatible-fallback"})
			if err := db.Model(&project).Update("style_profile_json", string(style)).Error; err != nil {
				t.Fatal(err)
			}
			input := map[string]any{"metadata": map[string]any{"assetId": asset.ID, "sourceAssetVersionId": asset.PrimaryVersionID, "assetOperation": operation}}
			prepared, err := svc.PrepareAssetVisualInput(asset.UserID, project.ID, input)
			if err != nil {
				t.Fatal(err)
			}
			prompt, _ := prepared["prompt"].(string)
			meta := prepared["metadata"].(map[string]any)
			if !strings.Contains(prompt, "淡彩水墨") || !strings.Contains(prompt, "石墙") || meta["promptTemplateOperation"] != nil || meta["styleProfileJson"] != string(style) {
				t.Fatalf("提示词未完整冻结：%s %+v", prompt, meta)
			}
			meta["assetOperation"] = "invalid"
			if _, err := svc.PrepareAssetVisualInput(asset.UserID, project.ID, input); err == nil {
				t.Fatal("类型不匹配不能准备生成")
			}
		})
	}
}

func TestAssetVisualRequiresMaterializedResource(t *testing.T) {
	svc, db := newTestService(t, nil)
	_, asset := seedVisualAsset(t, svc, db, model.AssetCategoryEnvironment)
	task := visualTask(t, asset, "scene_image")
	task.ResultJSON = `{"images":[{"url":"https://example.invalid/image.png"}]}`
	if changed, err := svc.FinalizeCharacterTurnaroundTask(task, task.InputJSON, nil); err == nil || changed {
		t.Fatal("远程图片未物化不得假报完成")
	}
	versions, _ := svc.repo.AssetVersions(asset.ID)
	if len(versions) != 1 {
		t.Fatal("等待取回不得创建空生成版本")
	}
}

func TestAssetDefinitionTextPreservesStructuredDetails(t *testing.T) {
	text := assetDefinitionText(map[string]any{"aliases": []any{"小林", "林姑娘"}, "material": "木质", "details": map[string]any{"colors": []any{"红", "金"}}})
	for _, wanted := range []string{"别名：小林、林姑娘", "材质：木质", "细节：红、金"} {
		if !strings.Contains(text, wanted) {
			t.Fatalf("设定摘要丢失结构化字段：%s，缺%s", text, wanted)
		}
	}
}
