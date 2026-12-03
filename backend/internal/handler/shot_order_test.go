package handler

import (
	"encoding/json"
	"net/http"
	"testing"

	"infinite-canvas/backend/internal/model"
)

func TestProjectShotReorderHTTPContract(t *testing.T) {
	h := newRetiredAgentHarness(t)
	owner, err := h.svc.WorkspaceOwner("local")
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range []any{
		&model.Project{ID: "reorder-project", UserID: owner.ID, Name: "镜头排序", Status: model.ProjectStatusActive, Revision: 3},
		&model.ProjectUnit{ID: "reorder-unit", ProjectID: "reorder-project", Title: "第一集"},
		&model.ProjectUnit{ID: "other-unit", ProjectID: "reorder-project", Title: "第二集"},
		&model.Shot{ID: "shot-1", ProjectID: "reorder-project", UnitID: "reorder-unit", Position: 0, CurrentRevisionID: "revision-1"},
		&model.Shot{ID: "shot-2", ProjectID: "reorder-project", UnitID: "reorder-unit", Position: 1, CurrentRevisionID: "revision-2"},
		&model.Shot{ID: "other-shot", ProjectID: "reorder-project", UnitID: "other-unit", Position: 0},
		&model.Project{ID: "foreign-project", UserID: "foreign-user", Name: "别人的项目", Status: model.ProjectStatusActive, Revision: 1},
		&model.ProjectUnit{ID: "foreign-unit", ProjectID: "foreign-project", Title: "其他集"},
	} {
		if err := h.db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	path := "/api/projects/reorder-project/units/reorder-unit/shots/reorder"
	response := h.do(t, http.MethodPatch, path, map[string]any{"shotIds": []string{"shot-2", "shot-1"}, "expectedRevision": 3})
	var body struct {
		Code int `json:"code"`
		Data struct {
			ShotIDs  []string `json:"shotIds"`
			Revision int64    `json:"revision"`
		} `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil || response.Code != http.StatusOK || body.Code != 0 || body.Data.Revision != 4 || len(body.Data.ShotIDs) != 2 || body.Data.ShotIDs[0] != "shot-2" {
		t.Fatalf("排序成功合同错误: %d %s %v", response.Code, response.Body.String(), err)
	}
	for _, tc := range []struct {
		name, path, reason string
		input              map[string]any
		status             int
	}{
		{"旧修订", path, "project_revision_conflict", map[string]any{"shotIds": []string{"shot-1", "shot-2"}, "expectedRevision": 3}, 409},
		{"跨集镜头", path, "project_unit_shots_changed", map[string]any{"shotIds": []string{"other-shot", "shot-1"}, "expectedRevision": 4}, 409},
		{"重复编号", path, "", map[string]any{"shotIds": []string{"shot-1", "shot-1"}, "expectedRevision": 4}, 400},
		{"缺少修订", path, "", map[string]any{"shotIds": []string{"shot-1", "shot-2"}}, 400},
		{"越权项目", "/api/projects/foreign-project/units/foreign-unit/shots/reorder", "not_found", map[string]any{"shotIds": []string{"shot-1"}, "expectedRevision": 1}, 404},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := h.do(t, http.MethodPatch, tc.path, tc.input)
			var failure struct {
				Code   int    `json:"code"`
				Reason string `json:"reason"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &failure); err != nil || response.Code != tc.status || failure.Code != tc.status || (tc.reason != "" && failure.Reason != tc.reason) {
				t.Fatalf("失败合同错误: %d %s %v", response.Code, response.Body.String(), err)
			}
		})
	}
	for _, tc := range []struct {
		id       string
		position int
	}{{"shot-1", 1}, {"shot-2", 0}, {"other-shot", 0}} {
		var shot model.Shot
		if err := h.db.First(&shot, "id = ?", tc.id).Error; err != nil || shot.Position != tc.position {
			t.Fatalf("拒绝请求改变了镜头位置: %+v %v", shot, err)
		}
	}
}
