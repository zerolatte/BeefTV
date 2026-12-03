package handler

import (
	"encoding/json"
	"infinite-canvas/backend/internal/model"
	"net/http"
	"testing"
)

func TestProductionTimelineAPIConflictAndOwnership(t *testing.T) {
	h := newRetiredAgentHarness(t)
	owner, err := h.svc.WorkspaceOwner("local")
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range []any{&model.Project{ID: "production-api", UserID: owner.ID, Name: "制作项目", Status: model.ProjectStatusActive, Revision: 1}, &model.ProjectUnit{ID: "episode-api", ProjectID: "production-api", Title: "第一集"}, &model.Project{ID: "foreign-production", UserID: "foreign-owner", Name: "其他项目", Status: model.ProjectStatusActive}} {
		if err := h.db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	path := "/api/projects/production-api/units/episode-api/timeline"
	request := map[string]any{"expectedRevision": 0, "timeline": map[string]any{"version": 2, "tracks": []any{}, "clips": []any{}, "durationMs": 0}}
	first := h.do(t, http.MethodPut, path, request)
	if first.Code != 200 {
		t.Fatalf("保存失败: %d %s", first.Code, first.Body.String())
	}
	conflict := h.do(t, http.MethodPut, path, request)
	var result struct {
		Reason string `json:"reason"`
	}
	json.Unmarshal(conflict.Body.Bytes(), &result)
	if conflict.Code != 409 || result.Reason != "timeline_revision_conflict" {
		t.Fatalf("冲突合同错误: %d %s", conflict.Code, conflict.Body.String())
	}
	read := h.do(t, http.MethodGet, path, nil)
	if read.Code != 200 {
		t.Fatalf("读取失败: %s", read.Body.String())
	}
	foreign := h.do(t, http.MethodGet, "/api/projects/foreign-production/units/episode-api/timeline", nil)
	if foreign.Code == 200 {
		t.Fatal("越权读取成功")
	}
}
