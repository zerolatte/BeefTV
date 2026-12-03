package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"infinite-canvas/backend/internal/model"
)

func TestShotDeleteFailedTaskHTTPContract(t *testing.T) {
	h := newRetiredAgentHarness(t)
	owner, err := h.svc.WorkspaceOwner("local")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name     string
		dispatch string
		want     int
	}{
		{"not-sent", "not_sent", http.StatusOK},
		{"pending", "accepted", http.StatusConflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, u, s, r, taskID := tc.name+"-project", tc.name+"-unit", tc.name+"-shot", tc.name+"-revision", tc.name+"-task"
			input := fmt.Sprintf(`{"metadata":{"domainProjectId":%q,"unitId":%q,"shotId":%q,"shotRevisionId":%q,"artifactType":"image"}}`, p, u, s, r)
			for _, row := range []any{
				&model.Project{ID: p, UserID: owner.ID, Name: p, Status: model.ProjectStatusActive, Revision: 1},
				&model.ProjectUnit{ID: u, ProjectID: p, Title: "第一集"},
				&model.Shot{ID: s, ProjectID: p, UnitID: u, CurrentRevisionID: r},
				&model.ShotRevision{ID: r, ShotID: s, Version: 1},
				&model.Task{ID: taskID, UserID: owner.ID, ProjectID: p, Type: "canvas_image", Status: model.TaskStatusFailed, InputJSON: input},
				&model.ProductionTaskLink{ID: taskID, TaskID: taskID, ProjectID: p, UnitID: u, ShotID: s, ArtifactType: "image"},
				&model.RouteAttempt{ID: taskID, TaskID: taskID, DispatchState: tc.dispatch},
			} {
				if err := h.db.Create(row).Error; err != nil {
					t.Fatal(err)
				}
			}
			response := h.do(t, http.MethodDelete, "/api/projects/"+p+"/shots/"+s, nil)
			if response.Code != tc.want {
				t.Fatalf("镜头删除响应错误: %d %s", response.Code, response.Body.String())
			}
			var body struct {
				Code   int    `json:"code"`
				Reason string `json:"reason"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if tc.want == http.StatusConflict && (body.Code != 409 || body.Reason != "production_referenced") {
				t.Fatalf("未返回可读引用冲突: %s", response.Body.String())
			}
			if tc.want == http.StatusOK && body.Code != 0 {
				t.Fatalf("未返回真实成功: %s", response.Body.String())
			}
			var stored model.Task
			if err := h.db.First(&stored, "id = ?", taskID).Error; err != nil || stored.InputJSON != input || stored.Status != model.TaskStatusFailed {
				t.Fatalf("删除改变了任务历史: err=%v", err)
			}
		})
	}
}
