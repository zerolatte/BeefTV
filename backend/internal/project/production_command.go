package project

import (
	"encoding/json"
	"errors"
	"infinite-canvas/backend/internal/kernel"
	localtask "infinite-canvas/backend/internal/task"
	"strings"
)

// 只记录业务层可公开的错误，底层错误与上游凭据不进入持久回执。
func (s *Service) RecordProductionAdmission(userID, operationID string, failure error) error {
	if !strings.HasPrefix(operationID, "production:") {
		return nil
	}
	message := ""
	if failure != nil {
		message = "本项尚未受理，请查询回执后继续提交"
		var public *kernel.AppError
		if errors.As(failure, &public) && public.Status < 500 {
			message = public.Message
		}
	}
	return s.repo.RecordProductionAdmission(userID, operationID, message)
}

// 批次冻结在报价之前，重开页面始终取回同一内容；请求中不允许任何模型凭据。
func (s *Service) FreezeProductionCommand(userID, projectID, unitID string, req localtask.CreateRequest) (frozen localtask.CreateRequest, failure error) {
	if _, err := s.Active(userID, projectID); err != nil {
		return localtask.CreateRequest{}, err
	}
	defer func() {
		if failure == nil {
			return
		}
		operation, err := localtask.ClientOperationID(req.Input)
		if err == nil {
			if recordErr := s.RecordProductionAdmission(userID, operation, failure); recordErr != nil {
				failure = recordErr
			}
		}
	}()
	if req.ProjectID != projectID || (req.Type != "canvas_image" && req.Type != "canvas_video") {
		return localtask.CreateRequest{}, kernel.BadAuthRequest("批次只接受本项目图片或视频任务")
	}
	meta, _ := req.Input["metadata"].(map[string]any)
	if meta["unitId"] != unitID || meta["domainProjectId"] != projectID {
		return localtask.CreateRequest{}, kernel.BadAuthRequest("批次制作身份不一致")
	}
	operation, err := localtask.ClientOperationID(req.Input)
	if err != nil {
		return localtask.CreateRequest{}, err
	}
	if !strings.HasPrefix(operation, "production:") || containsProductionCredential(req.Input) {
		return localtask.CreateRequest{}, kernel.BadAuthRequest("批次请求包含不允许持久化的配置")
	}
	if _, err := s.PrepareProductionInput(userID, projectID, req.Input); err != nil {
		return localtask.CreateRequest{}, err
	}
	req.QuoteID = ""
	// 请求会经过 HTTP JSON 往返；快照中的结构体先统一为 JSON 值，
	// 避免字段顺序或数值类型变化导致同一冻结请求的幂等哈希不同。
	req.Input, err = localtask.NormalizeInput(req.Input)
	if err != nil {
		return localtask.CreateRequest{}, err
	}
	data, err := json.Marshal(req)
	if err != nil {
		return localtask.CreateRequest{}, err
	}
	shotID, _ := meta["shotId"].(string)
	revisionID, _ := meta["shotRevisionId"].(string)
	hash, err := localtask.ClientOperationHash(req)
	if err != nil {
		return localtask.CreateRequest{}, err
	}
	row, err := s.repo.FreezeProductionCommand(userID, projectID, unitID, operation, shotID, revisionID, string(data), hash, strings.TrimPrefix(req.Type, "canvas_"))
	if err != nil {
		return localtask.CreateRequest{}, err
	}
	if err := json.Unmarshal([]byte(row.RequestJSON), &frozen); err != nil {
		return localtask.CreateRequest{}, err
	}
	if meta["shotId"] != row.ShotID || meta["shotRevisionId"] != row.ShotRevisionID {
		return localtask.CreateRequest{}, kernel.BadAuthRequest("镜头不属于此批次项")
	}
	return frozen, nil
}

func containsProductionCredential(value any) bool {
	switch item := value.(type) {
	case map[string]any:
		for key, child := range item {
			switch strings.ToLower(key) {
			case "apikey", "secretkey", "baseurl", "headers", "authorization", "cookie", "credentialref", "token", "password":
				return true
			}
			if containsProductionCredential(child) {
				return true
			}
		}
	case []any:
		for _, child := range item {
			if containsProductionCredential(child) {
				return true
			}
		}
	}
	return false
}
