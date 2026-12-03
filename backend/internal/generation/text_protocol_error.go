package generation

import (
	"net/http"
	"regexp"
	"strings"
)

const textProtocolMismatchReason = "当前渠道的文本接口协议与上游不一致"

var (
	textEndpointRequiredPattern = regexp.MustCompile(`(?i)\b(?:only\s+(?:supports?|accepts?)|requires?)\s+(?:the\s+)?(?:https?://[^/\s]+)?(/(?:v1/)?(?:responses|chat/completions|messages))\b`)
	textEndpointDisabledPattern = regexp.MustCompile(`(?i)(/(?:v1/)?(?:responses|chat/completions|messages))\s+(?:endpoint\s+)?(?:is\s+)?(?:disabled|not\s+supported|unsupported)\b`)
)

// 只读取已知文本端点与明确限制，不按模型名猜协议，也不回显上游地址。
func textProtocolMismatchCopy(fields extractedFields, raw string) (categoryCopy, bool) {
	if hasAuthoritativeProviderCode(fields) {
		if category, ok := categoryFromProviderCode(fields.Code, fields.Type, fields.Status); !ok || category != CategoryInvalidParams {
			return categoryCopy{}, false
		}
	}
	message := raw
	if fields.hasStructured() || strings.HasPrefix(strings.TrimSpace(raw), "{") || strings.HasPrefix(strings.TrimSpace(raw), "[") {
		message = fields.Message
	}
	message = promptEchoPattern.ReplaceAllString(message, "")
	if strings.HasPrefix(message, textProtocolMismatchReason+"。") {
		for _, protocol := range []string{"OpenAI Responses", "Chat Completions", "Anthropic Messages"} {
			action := "请联系管理员将该模型的接口协议改为 " + protocol + " 后重新生成"
			if strings.Contains(message, action) {
				return categoryCopy{Reason: textProtocolMismatchReason, Action: action}, true
			}
		}
		if strings.Contains(message, "请联系管理员检查该模型的接口协议及上游支持的端点") {
			return categoryCopy{Reason: textProtocolMismatchReason, Action: "请联系管理员检查该模型的接口协议及上游支持的端点"}, true
		}
	}
	if match := textEndpointRequiredPattern.FindStringSubmatch(message); len(match) == 2 {
		protocol := ""
		switch strings.TrimPrefix(strings.ToLower(match[1]), "/v1") {
		case "/responses":
			protocol = "OpenAI Responses"
		case "/chat/completions":
			protocol = "Chat Completions"
		case "/messages":
			protocol = "Anthropic Messages"
		}
		return categoryCopy{Reason: textProtocolMismatchReason, Action: "请联系管理员将该模型的接口协议改为 " + protocol + " 后重新生成"}, true
	}
	if textEndpointDisabledPattern.MatchString(message) {
		return categoryCopy{Reason: textProtocolMismatchReason, Action: "请联系管理员检查该模型的接口协议及上游支持的端点"}, true
	}
	return categoryCopy{}, false
}

// 端点限制可通过 403/404/405 返回，但不能覆盖鉴权、限流或服务故障状态。
func permitsTextProtocolMismatch(status int) bool {
	switch status {
	case 0, http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusUnprocessableEntity:
		return true
	default:
		return status >= 200 && status < 300
	}
}
