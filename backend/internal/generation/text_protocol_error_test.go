package generation

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestTextProtocolMismatchReportsConfigurationInsteadOfPermission(t *testing.T) {
	for _, tc := range []struct {
		message string
		want    string
	}{
		{"This gateway only supports /v1/responses; /v1/chat/completions is disabled", "OpenAI Responses"},
		{"This endpoint only accepts /chat/completions", "Chat Completions"},
		{"This server requires /v1/messages", "Anthropic Messages"},
		{"/v1/chat/completions is disabled", "上游支持的端点"},
	} {
		for _, status := range []int{400, 403, 404, 405, 422} {
			body, err := json.Marshal(map[string]any{"error": map[string]any{"message": tc.message, "type": "api_error"}})
			if err != nil {
				t.Fatal(err)
			}
			failure := ClassifyHTTP(status, "", string(body))
			if failure.Category != CategoryInvalidParams || failure.Retryable || !failure.BlocksAutomaticRetry() || !strings.Contains(failure.UserMessage(), tc.want) || strings.Contains(failure.UserMessage(), "权限") {
				t.Fatalf("接口不匹配仍被泛化: status=%d failure=%+v", status, failure)
			}
			persisted := ClassifyText(failure.UserMessage())
			if persisted.Category != failure.Category || persisted.Reason != failure.Reason || persisted.Action != failure.Action {
				t.Fatalf("持久错误丢失具体原因: %+v", persisted)
			}
		}
	}
}

func TestTextProtocolMismatchDoesNotTrustUnrelatedEvidence(t *testing.T) {
	message := "This gateway only supports /v1/responses; /v1/chat/completions is disabled"
	for _, tc := range []struct {
		status int
		body   string
		want   FailureCategory
	}{
		{401, message, CategoryAuth},
		{503, message, CategoryProviderUnavailable},
		{429, message, CategoryThrottled},
		{403, `{"error":{"code":"permission_denied","message":"` + message + `"}}`, CategoryPermission},
		{401, `{"error":{"code":"invalid_api_key","message":"` + message + `"}}`, CategoryAuth},
		{403, `{"error":{"message":"forbidden"},"prompt":"` + message + `"}`, CategoryPermission},
		{403, "See the /v1/responses and /v1/chat/completions documentation", CategoryPermission},
		{403, "<html>" + message + "</html>", CategoryPermission},
	} {
		if got := ClassifyHTTP(tc.status, "", tc.body); got.Category != tc.want {
			t.Fatalf("覆盖了权威错误或信任了无关文本: got=%+v want=%s", got, tc.want)
		}
	}
	failure := ClassifyHTTP(403, "", "This gateway only supports https://private.example/v1/responses; api_key=private-secret")
	if failure.Category != CategoryInvalidParams || strings.Contains(failure.UserMessage(), "private") {
		t.Fatalf("协议提示包含上游地址或凭据: %+v", failure)
	}
}

func TestTextProtocolMismatchNeverSwitchesEndpointOrRetries(t *testing.T) {
	t.Setenv("CANVAS_ALLOW_PRIVATE_UPSTREAMS", "true")
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("请求擅自切换端点: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"error":{"message":"This gateway only supports /v1/responses; /v1/chat/completions is disabled"}}`)
	}))
	t.Cleanup(server.Close)
	_, err := RunTextTask(context.Background(), Input{Mode: "text", Prompt: "测试", Config: Config{BaseURL: server.URL, Model: "synthetic-model", InterfaceType: "chat-completion", APIFormat: "openai"}})
	if err == nil || requests.Load() != 1 {
		t.Fatalf("协议不匹配后发生自动重试: requests=%d err=%v", requests.Load(), err)
	}
	if failure := ClassifyError(err); failure.Category != CategoryInvalidParams || !strings.Contains(failure.UserMessage(), "OpenAI Responses") {
		t.Fatalf("真实请求未保留协议诊断: %+v", failure)
	}
}
