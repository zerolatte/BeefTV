package handler

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"infinite-canvas/backend/internal/model"
)

func TestProjectDeleteHTTPContract(t *testing.T) {
	h := newRetiredAgentHarness(t)
	owner, err := h.svc.WorkspaceOwner("local")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		source string
		row    func(string, string, string) any
	}{
		{"candidate", "候选产物", func(p, u, s string) any {
			return &model.ShotArtifact{ID: p, ProjectID: p, UnitID: u, ShotID: s, Type: "image", Version: 1}
		}},
		{"task", "生成任务", func(p, u, s string) any {
			return &model.ProductionTaskLink{ID: p, TaskID: p, ProjectID: p, UnitID: u, ShotID: s}
		}},
		{"approval", "人工定稿记录", func(p, u, s string) any {
			return &model.ShotApproval{ProjectID: p, UnitID: u, ShotID: s, Type: "video", ArtifactID: p, Revision: 1}
		}},
		{"resource", "剪辑或交付素材", func(p, u, s string) any {
			return &model.ProductionResourceReference{ProjectID: p, UnitID: u, ShotID: s, OwnerID: u, ResourceID: p, Kind: "timeline"}
		}},
		{"timeline", "逐集剪辑", func(p, u, _ string) any {
			return &model.UnitTimeline{ProjectID: p, UnitID: u, Revision: 1, TimelineJSON: `{}`}
		}},
		{"delivery", "交付快照", func(p, u, _ string) any {
			return &model.ProjectDelivery{ID: p, ProjectID: p, UnitID: u, OperationID: p, TimelineRevision: 1}
		}},
		{"unreferenced", "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			projectID, unitID, shotID := "delete-"+tc.name, "unit-"+tc.name, "shot-"+tc.name
			canvas := model.CanvasProject{ID: "canvas-" + tc.name, UserID: owner.ID, ProjectID: projectID, Revision: 3, PayloadJSON: `{"projectId":"` + projectID + `","nodes":[],"keep":true}`}
			rows := []any{
				&model.Project{ID: projectID, UserID: owner.ID, Name: projectID, Status: model.ProjectStatusActive, Revision: 1},
				&model.ProjectUnit{ID: unitID, ProjectID: projectID, Title: "第一集"},
				&model.Shot{ID: shotID, ProjectID: projectID, UnitID: unitID, CurrentRevisionID: "revision-" + tc.name},
				&model.ShotRevision{ID: "revision-" + tc.name, ShotID: shotID, Version: 1},
				&canvas,
				&model.CanvasUnitLink{ID: projectID, ProjectID: projectID, UnitID: unitID, CanvasID: canvas.ID},
			}
			if tc.row != nil {
				rows = append(rows, tc.row(projectID, unitID, shotID))
			}
			if tc.name == "task" {
				// 缺少可验证制作身份的历史失败任务继续受保护。
				rows = append(rows, &model.Task{ID: projectID, UserID: owner.ID, ProjectID: projectID, Type: "canvas_image", Status: model.TaskStatusFailed})
			}
			for _, row := range rows {
				if err := h.db.Create(row).Error; err != nil {
					t.Fatal(err)
				}
			}
			path := "/api/projects/" + projectID
			response := h.do(t, http.MethodDelete, path, nil)
			var body struct {
				Code    int    `json:"code"`
				Reason  string `json:"reason"`
				Message string `json:"msg"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			wantCount := int64(0)
			if tc.row != nil {
				wantCount = 1
				if response.Code != http.StatusConflict || body.Code != 409 || body.Reason != "production_referenced" || !strings.Contains(body.Message, "引用来源："+tc.source+"（1 条）") {
					t.Fatalf("引用保护未返回明确冲突: %d %s", response.Code, response.Body.String())
				}
				var count int64
				if err := h.db.Model(tc.row(projectID, unitID, shotID)).Where("project_id = ?", projectID).Count(&count).Error; err != nil || count != 1 {
					t.Fatalf("拒绝删除后引用被改变: count=%d err=%v", count, err)
				}
				archived := h.do(t, http.MethodPatch, path, map[string]any{"status": "archived"})
				if archived.Code != http.StatusOK {
					t.Fatalf("有引用的项目不能归档: %d %s", archived.Code, archived.Body.String())
				}
				// 外部账号不能通过删除接口探测引用来源。
				if err := h.db.Model(&model.Project{}).Where("id = ?", projectID).Update("user_id", "other-owner").Error; err != nil {
					t.Fatal(err)
				}
				foreign := h.do(t, http.MethodDelete, path, nil)
				if foreign.Code != http.StatusNotFound || strings.Contains(foreign.Body.String(), "引用来源") {
					t.Fatalf("越权删除泄露项目引用: %d %s", foreign.Code, foreign.Body.String())
				}
			} else if response.Code != http.StatusOK || body.Code != 0 {
				t.Fatalf("无引用项目删除失败: %d %s", response.Code, response.Body.String())
			}
			for _, table := range []any{&model.Project{}, &model.ProjectUnit{}, &model.Shot{}, &model.ShotRevision{}, &model.CanvasUnitLink{}} {
				var count int64
				key, value := "project_id", projectID
				switch table.(type) {
				case *model.Project:
					key = "id"
				case *model.ShotRevision:
					key, value = "shot_id", shotID
				}
				if err := h.db.Model(table).Where(key+" = ?", value).Count(&count).Error; err != nil || count != wantCount {
					t.Fatalf("删除事务数据不一致: %T count=%d want=%d err=%v", table, count, wantCount, err)
				}
			}
			var stored model.CanvasProject
			if err := h.db.First(&stored, "id = ?", canvas.ID).Error; err != nil {
				t.Fatal(err)
			}
			if tc.row != nil {
				if stored.ProjectID != projectID || stored.Revision != canvas.Revision || stored.PayloadJSON != canvas.PayloadJSON {
					t.Fatal("拒绝删除仍改变了画布关联")
				}
			} else if stored.ProjectID != "" || stored.Revision != canvas.Revision+1 || strings.Contains(stored.PayloadJSON, "projectId") || !strings.Contains(stored.PayloadJSON, `"keep":true`) {
				t.Fatal("删除项目未正确解绑并保留独立画布")
			}
		})
	}
}
