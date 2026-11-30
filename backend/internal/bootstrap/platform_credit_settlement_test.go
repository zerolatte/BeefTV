package bootstrap

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"gorm.io/gorm"
	"infinite-canvas/backend/internal/model"
	"infinite-canvas/backend/internal/repository"
)

func TestPlatformAutomaticSettlement(t *testing.T) {
	f := newCatalogFixture(t)
	user := f.user(t)
	db := f.runtime.db
	uid := user.userID
	for _, resource := range []model.Resource{{ID: "ready", UserID: uid, Status: model.ResourceStatusReady}, {ID: "foreign", UserID: f.admin.userID, Status: model.ResourceStatusReady}} {
		if err := db.Create(&resource).Error; err != nil {
			t.Fatal(err)
		}
	}
	const outputs = `{"images":[{"resourceId":"ready"},{"resourceId":"ready"},{"resourceId":"foreign"},{"resourceId":"missing"}]}`
	const unknown = "结果无法确认，系统自动退回"
	const delivered = "按已持久化有效产出结算"
	cases := []struct {
		id                    string
		status                model.TaskStatus
		result                string
		units, price, charged int64
		reason                string
	}{
		{"partial", model.TaskStatusSucceeded, outputs, 3, 2, 2, delivered},
		{"legacy", model.TaskStatusFailed, outputs, 3, 2, 0, unknown},
		{"complete", model.TaskStatusFailed, outputs, 1, 2, 2, delivered},
		{"timeout", model.TaskStatusFailed, "", 1, 2, 0, unknown},
		{"cancel", model.TaskStatusCancelled, "", 1, 2, 0, "确认无产出，系统自动退回"},
		{"free", model.TaskStatusSucceeded, outputs, 1, 0, 0, delivered},
	}
	var frozen, charged int64
	for _, tc := range cases {
		state := "reserved"
		if tc.id == "legacy" {
			state = "review"
		}
		frozen += tc.units * tc.price
		charged += tc.charged
		for _, row := range []any{
			&model.Task{ID: tc.id, UserID: uid, Type: "canvas_image", Status: tc.status, ResultJSON: tc.result, Prompt: "不应公开的创作内容"},
			&model.CreditReservation{ID: tc.id, TaskID: tc.id, UserID: uid, QuoteID: tc.id, State: state, Units: tc.units, UnitCredits: tc.price, Reserved: tc.units * tc.price},
		} {
			if err := db.Create(row).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := db.Model(&model.CreditAccount{}).Where("user_id = ?", uid).Update("frozen", frozen).Error; err != nil {
		t.Fatal(err)
	}
	user.call(t, "GET", "/admin/usage", nil, 403)
	f.admin.call(t, "POST", "/admin/usage/legacy/resolve", map[string]any{"units": 1}, 404)
	if total := data(f.admin.call(t, "GET", "/admin/usage?state=reserved", nil, 200))["total"]; total != float64(len(cases)) {
		t.Fatalf("待结算筛选遗漏历史记录: %v", total)
	}
	for range 2 {
		if err := f.runtime.platformCredits.Reconcile(); err != nil {
			t.Fatal(err)
		}
	}
	response := f.admin.call(t, "GET", "/admin/usage?state=settled&userId="+uid, nil, 200)
	encoded, err := json.Marshal(response)
	if err != nil || bytes.Contains(encoded, []byte("不应公开的创作内容")) {
		t.Fatal("用量响应应只包含账务信息")
	}
	page := catalogData[struct {
		Items []repository.CreditUsage
		Total int
	}](t, response)
	if page.Total != len(cases) {
		t.Fatalf("已结算数量 %d", page.Total)
	}
	rows := map[string]repository.CreditUsage{}
	for _, row := range page.Items {
		rows[row.ID] = row
	}
	for _, tc := range cases {
		row := rows[tc.id]
		if row.SettledAt == nil || row.SettlementReason != tc.reason || row.Charged != tc.charged || row.Refunded != tc.units*tc.price-tc.charged {
			t.Errorf("%s 结算不符: %+v", tc.id, row)
		}
	}
	historyResponse := user.call(t, "GET", "/credits/ledger?page=1&pageSize=30", nil, 200)
	history := catalogData[struct {
		Items []repository.CreditActivity
		Total int
	}](t, historyResponse)
	if history.Total != len(cases) || len(history.Items) != len(cases) {
		t.Fatalf("用户流水应按任务合并: %+v", history)
	}
	encoded, err = json.Marshal(historyResponse)
	if err != nil || bytes.Contains(encoded, []byte("不应公开的创作内容")) {
		t.Fatal("积分流水泄露创作内容")
	}
	for _, item := range history.Items {
		usage := rows[item.TaskID]
		if item.State != "settled" || item.Kind != "generation" || item.Amount != -usage.Charged || item.Refunded != usage.Refunded || item.Reason != usage.SettlementReason {
			t.Fatalf("用户流水未返回最终结算: %+v", item)
		}
	}
	if total := data(f.admin.call(t, "GET", "/credits/ledger?userId="+uid, nil, 200))["total"]; total != float64(0) {
		t.Fatalf("用户参数不能读取他人流水: %v", total)
	}
	repo := repository.NewPlatform(db)
	balance, err := repo.CreditAccount(uid)
	if err != nil || balance.Frozen != 0 || balance.Available != frozen-charged {
		t.Fatalf("余额错误: %+v %v", balance, err)
	}
	if err := repo.ClaimFailedTaskProviderRecovery("legacy", uid, "manual-recovery:test", time.Minute); err == nil {
		t.Fatal("自动退款后仍允许恢复")
	}
	// 旧人工结算已落账；即使重启且迟到的产出发生变化，也不能覆盖依据或补扣。
	if err := db.Model(&model.CreditLedger{}).Where("operation_id = ?", "charge:complete").Updates(map[string]any{"actor_id": f.admin.userID, "reason": "历史人工结算依据"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.Task{}).Where("id = ?", "legacy").Updates(map[string]any{"status": model.TaskStatusSucceeded, "result_json": outputs}).Error; err != nil {
		t.Fatal(err)
	}
	cfg := f.runtime.cfg
	if err := f.runtime.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	restarted, err := Open(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := restarted.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	if err := restarted.platformCredits.Reconcile(); err != nil {
		t.Fatal(err)
	}
	repo = repository.NewPlatform(restarted.db)
	ledger, total, err := repo.CreditLedgerPage(uid, 0, 100)
	if err != nil || total != int64(2*len(cases)) {
		t.Fatalf("重启后结算流水重复: %v %v", total, err)
	}
	for _, entry := range ledger {
		if entry.OperationID == "charge:complete" && entry.Reason != "历史人工结算依据" {
			t.Fatal("覆盖了历史人工依据")
		}
	}
	if after, err := repo.CreditAccount(uid); err != nil || after.Available != balance.Available || after.Frozen != balance.Frozen {
		t.Fatalf("重启后余额变化: %+v %v", after, err)
	}
}

func TestPlatformSettlementErrorDoesNotBlockLaterPages(t *testing.T) {
	f := newCatalogFixture(t)
	db := f.runtime.db
	uid := f.admin.userID
	// 第一页包括读取故障、流水写入故障和持有结果取回租约的任务。
	future := time.Now().Add(time.Hour)
	for i := range 101 {
		id := fmt.Sprintf("r%03d", i)
		row := model.Task{ID: id, UserID: uid, Type: "canvas_image", Status: model.TaskStatusFailed}
		if i == 0 {
			row.ResultJSON = `{"image":{"resourceId":"ready"}}`
		}
		if i >= 2 && i < 100 {
			row.LeaseOwner, row.LeaseExpiresAt = "manual-recovery:test", &future
		}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&model.CreditReservation{ID: id, TaskID: id, UserID: uid, QuoteID: id, State: "reserved", Units: 1, UnitCredits: 2, Reserved: 2}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Model(&model.CreditAccount{}).Where("user_id = ?", uid).Update("frozen", 202).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Query().Before("gorm:query").Register("test:resource-read", func(tx *gorm.DB) {
		if tx.Statement.Table == "resources" {
			tx.AddError(errors.New("模拟读取失败"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`CREATE TRIGGER fail_refund BEFORE INSERT ON credit_ledgers WHEN NEW.operation_id = 'refund:r001' BEGIN SELECT RAISE(ABORT,'test'); END`).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.runtime.platformCredits.Reconcile(); err == nil {
		t.Fatal("账务故障未上报")
	}
	repo := repository.NewPlatform(db)
	balance, err := repo.CreditAccount(uid)
	if err != nil || balance.Available != 2 || balance.Frozen != 200 {
		t.Fatalf("回滚或跨批次结算错误: %+v %v", balance, err)
	}
	rows, total, err := repo.CreditUsagePage(uid, "settled", 0, 10)
	if err != nil || total != 1 || rows[0].ID != "r100" {
		t.Fatalf("结算了错误的记录: %+v %v", rows, err)
	}
	if err := db.Callback().Query().Remove("test:resource-read"); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`DROP TRIGGER fail_refund`).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.runtime.platformCredits.Reconcile(); err != nil {
		t.Fatal(err)
	}
	balance, err = repo.CreditAccount(uid)
	if err != nil || balance.Available != 6 || balance.Frozen != 196 {
		t.Fatalf("下一轮未正确补结算: %+v %v", balance, err)
	}
}
