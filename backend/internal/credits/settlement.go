package credits

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"strings"
	"time"

	"gorm.io/gorm"

	"infinite-canvas/backend/internal/model"
	"infinite-canvas/backend/internal/task"
)

func (s *Service) Run(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		if err := s.Reconcile(); err != nil {
			log.Print("积分对账暂未完成，将自动重试")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Service) Reconcile() error {
	var firstError error
	for after := ""; ; {
		rows, err := s.repo.PendingCreditReservations(after, 100)
		if err != nil {
			return errors.Join(firstError, err)
		}
		for _, row := range rows {
			after = row.ID
			if err := s.reconcileReservation(row); err != nil && firstError == nil {
				firstError = err
			}
		}
		if len(rows) < 100 {
			return firstError
		}
	}
}

func (s *Service) reconcileReservation(row model.CreditReservation) error {
	t, err := s.repo.TaskForUser(row.UserID, row.TaskID)
	if err != nil {
		return err
	}
	if t.Status == model.TaskStatusQueued || t.Status == model.TaskStatusRunning {
		return nil
	}
	if t.LeaseOwner != "" && t.LeaseExpiresAt != nil && t.LeaseExpiresAt.After(time.Now()) {
		return nil
	}
	units, pending, err := s.validOutputs(t)
	if err != nil {
		return err
	}
	if units > row.Units {
		units = row.Units
	}
	// 成功媒体任务的上游结果先落在任务 JSON，资源交付由独立后台流程完成。
	// 所有可交付产出处理完前保持冻结，避免分批落库时提前退款。
	if units < row.Units && pending {
		return nil
	}
	confirmed := confirmedNoOutput(t)
	reason := "按已持久化有效产出结算"
	switch {
	case confirmed && units == 0:
		reason = "确认无产出，系统自动退回"
	case units == row.Units || (units > 0 && (t.Status == model.TaskStatusSucceeded || confirmed)):
		// 已确认的有效产出按预占单价扣除。
	default:
		units = 0
		reason = "结果无法确认，系统自动退回"
	}
	return s.repo.SettleCredits(row.ID, units, "", reason, t.UpdatedAt)
}

func mediaDeliveryPending(t *model.Task, expected, stored []task.CanonicalOutput, ready map[string]bool) bool {
	if t.Status != model.TaskStatusSucceeded || t.Type == "canvas_text" || t.Stage == "delivery_paused" || t.Stage == "delivery_timed_out" {
		return false
	}
	byIndex := make(map[int]task.CanonicalOutput, len(stored))
	for _, output := range stored {
		byIndex[output.OutputIndex] = output
	}
	for _, output := range expected {
		receipt, exists := byIndex[output.OutputIndex]
		if ready[output.ResourceID] || (exists && (ready[receipt.ResourceID] || task.OutputSettled(receipt))) {
			continue
		}
		// 缺失资源引用本身不能启动下载；只等待交付器仍能落库的结果地址。
		if task.PersistableArtifactURL(output.ProviderArtifactRef) {
			return true
		}
	}
	return false
}

// 区分确认无产出与证据不足退款，结论仅使用服务端持久化执行证据。
func confirmedNoOutput(t *model.Task) bool {
	if t.Status == model.TaskStatusCancelled && t.StartedAt == nil {
		return true
	}
	if t.RecoveryOutcome != nil && *t.RecoveryOutcome == task.RecoveryNoResult {
		return true
	}
	d := t.FailureDiagnostics
	if t.Status != model.TaskStatusFailed || t.ProviderRequestID != "" || t.ImageJobID != "" || d == nil || d.ExecutionResult != "failed" || d.OmittedRequests != 0 || len(d.Requests) == 0 {
		return false
	}
	for _, request := range d.Requests {
		if request.Dispatched || request.Outcome != "not_dispatched" {
			return false
		}
	}
	return true
}

func (s *Service) validOutputs(t *model.Task) (int64, bool, error) {
	if t.Type == "canvas_text" {
		if strings.TrimSpace(t.TextDraft) != "" {
			return 1, false, nil
		}
		var result struct {
			Text string `json:"text"`
		}
		if json.Unmarshal([]byte(t.ResultJSON), &result) == nil && strings.TrimSpace(result.Text) != "" {
			return 1, false, nil
		}
		return 0, false, nil
	}
	expected := task.CanonicalOutputs(t.ResultJSON, t.Type)
	// 交付器会把已下载资源写入 generation_output 回执；回执是结果资源
	// 已持久化的第二种权威形态，兼容对账先于任务 JSON 回写 resourceId 的时序。
	results, err := s.repo.GenerationOutputResults(t.ID)
	if err != nil {
		return 0, false, err
	}
	stored, err := task.DecodeOutputResults(results)
	if err != nil {
		return 0, false, err
	}
	seen := map[string]bool{}
	ready := map[string]bool{}
	for _, output := range append(expected, stored...) {
		if output.ResourceID == "" || seen[output.ResourceID] {
			continue
		}
		seen[output.ResourceID] = true
		resource, err := s.repo.ResourceForUser(t.UserID, output.ResourceID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				continue
			}
			return 0, false, err
		}
		if resource.Status == model.ResourceStatusReady {
			ready[resource.ID] = true
		}
	}
	return int64(len(ready)), mediaDeliveryPending(t, expected, stored, ready), nil
}
