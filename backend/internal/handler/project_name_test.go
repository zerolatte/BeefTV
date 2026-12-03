package handler

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestProjectNameConflictHTTPContract(t *testing.T) {
	h := newRetiredAgentHarness(t)
	request := map[string]any{"name": "午夜便利店", "type": "short-drama", "aspectRatio": "9:16", "sourceType": "blank"}
	if first := h.do(t, http.MethodPost, "/api/projects", request); first.Code != http.StatusOK {
		t.Fatalf("创建失败: %d %s", first.Code, first.Body.String())
	}
	duplicate := h.do(t, http.MethodPost, "/api/projects", request)
	var body struct {
		Code    int    `json:"code"`
		Reason  string `json:"reason"`
		Message string `json:"msg"`
	}
	if err := json.Unmarshal(duplicate.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if duplicate.Code != http.StatusConflict || body.Code != 409 || body.Reason != "project_name_conflict" {
		t.Fatalf("重名仍被隐藏为系统故障: %d %s", duplicate.Code, duplicate.Body.String())
	}
	if strings.Contains(body.Message, "UNIQUE") || strings.Contains(body.Message, "projects.") {
		t.Fatal("响应泄露了数据库结构")
	}
	request["name"] = "午夜便利店（2）"
	if next := h.do(t, http.MethodPost, "/api/projects", request); next.Code != http.StatusOK {
		t.Fatalf("重命名后不能继续创建: %d %s", next.Code, next.Body.String())
	}
}
