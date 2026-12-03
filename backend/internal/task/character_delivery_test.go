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
