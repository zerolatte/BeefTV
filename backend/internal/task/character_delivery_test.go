package task

import (
	"testing"

	"infinite-canvas/backend/internal/model"
)

func TestCharacterTurnaroundBindingRequiresSameVersionAndIgnoresGenericOutput(t *testing.T) {
	rows := []model.AssetRepresentation{{TaskID: "task", AssetVersionID: "generic-version", ResourceID: "image", Role: "output"}}
	if CharacterTurnaroundBindingComplete(rows) {
		t.Fatal("普通产物不能代表角色绑定")
	}
	rows = append(rows, model.AssetRepresentation{AssetVersionID: "v1", ResourceID: "image", Role: "primary"}, model.AssetRepresentation{AssetVersionID: "v2", ResourceID: "image", Role: "turnaround_sheet"})
	if CharacterTurnaroundBindingComplete(rows) {
		t.Fatal("不同角色版本的表现不能拼成完整绑定")
	}
	rows[2].AssetVersionID = "v1"
	if !CharacterTurnaroundBindingComplete(rows) {
		t.Fatal("同版本的主视图和三视图应视为完整")
	}
}

func TestCharacterTurnaroundOutcomeWaitsForBinding(t *testing.T) {
	task := model.Task{Status: model.TaskStatusSucceeded, Type: "canvas_image"}
	got := ComputeOutcome(task, ResultStateReady, OutcomeFacts{CharacterBindingPending: true})
	if got.Phase != "retrievable" || got.Regenerate != "blocked" || got.Reason != "character_binding_pending" {
		t.Fatalf("绑定未完成应保留免费取回：%+v", got)
	}
	if got := ComputeOutcome(task, ResultStateReady, OutcomeFacts{}); got.Phase != "ready" {
		t.Fatalf("绑定完成应就绪：%+v", got)
	}
}

func TestAssetVisualIdentityAndBinding(t *testing.T) {
	for _, operation := range []string{"scene_image", "prop_image", "character_turnaround"} {
		identity, ok := AssetVisualTarget(`{"metadata":{"assetId":"asset","sourceAssetVersionId":"v1","assetOperation":"` + operation + `"}}`)
		if !ok || identity.AssetID != "asset" || identity.SourceVersionID != "v1" || identity.Operation != operation {
			t.Fatalf("资产冻结身份解析失败：%+v %v", identity, ok)
		}
		rows := []model.AssetRepresentation{{AssetVersionID: "generated", ResourceID: "image", MediaType: "image", Role: "output"}}
		if AssetVisualBindingComplete(identity, rows) {
			t.Fatal("通用输出不应误判资产绑定完成")
		}
		rows = append(rows, model.AssetRepresentation{AssetVersionID: "v2", ResourceID: "image", MediaType: "image", Role: "primary"})
		if got := AssetVisualBindingComplete(identity, rows); got != (operation != "character_turnaround") {
			t.Fatalf("主图绑定判断错误：%s %v", operation, got)
		}
	}
	legacy, ok := AssetVisualTarget(`{"metadata":{"operation":"character_turnaround","characterAssetId":"a","resolvedCharacterVersions":[{"assetId":"a","versionId":"old"}]}}`)
	if !ok || legacy.SourceVersionID != "old" {
		t.Fatalf("旧角色任务应使用已有冻结版本：%+v", legacy)
	}
	got := ComputeOutcome(model.Task{Status: model.TaskStatusSucceeded, Type: "canvas_image"}, ResultStateReady, OutcomeFacts{AssetBindingPending: true})
	if got.Phase != "retrievable" || got.Regenerate != "blocked" || got.Reason != "asset_binding_pending" {
		t.Fatalf("场景和道具登记未完成必须免费取回：%+v", got)
	}
}
