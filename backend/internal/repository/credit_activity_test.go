package repository

import (
	"fmt"
	"testing"
	"time"

	"infinite-canvas/backend/internal/model"
)

func TestCreditActivityUpdatesOneRowAfterSettlement(t *testing.T) {
	for _, units := range []int64{0, 1} {
		t.Run(fmt.Sprint(units), func(t *testing.T) {
			repo := creditRepository(t)
			if err := admitCredit(repo, "task", "operation"); err != nil {
				t.Fatal(err)
			}
			rows, total, err := repo.CreditActivityPage("user", 0, 30)
			if err != nil || total != 1 || len(rows) != 1 {
				t.Fatalf("预占应显示一条记录: %+v %d %v", rows, total, err)
			}
			before := rows[0]
			if before.Kind != "generation" || before.State != "reserved" || before.Reserved != 4 || before.Amount != 0 || before.SettledAt != nil {
				t.Fatalf("预占不应伪装成最终扣除: %+v", before)
			}
			reservations, _, err := repo.CreditUsagePage("user", "", 0, 30)
			if err != nil {
				t.Fatal(err)
			}
			if err := repo.db.Model(&model.Task{}).Where("id = ?", "task").Update("status", model.TaskStatusSucceeded).Error; err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if err := repo.SettleCredits(reservations[0].ID, units, "", "原始结算依据"); err != nil {
					t.Fatal(err)
				}
			}
			rows, total, err = repo.CreditActivityPage("user", 0, 30)
			if err != nil || total != 1 || len(rows) != 1 {
				t.Fatalf("结算后仍应只有一条记录: %+v %d %v", rows, total, err)
			}
			after := rows[0]
			if after.ID != before.ID || !after.CreatedAt.Equal(before.CreatedAt) || after.State != "settled" || after.SettledAt == nil || after.Amount != -units*4 || after.Refunded != 4-units*4 || after.Reason != "原始结算依据" {
				t.Fatalf("原记录未更新最终结论: %+v", after)
			}
			_, count, err := repo.CreditLedgerPage("user", 0, 30)
			if err != nil || count != 3 {
				t.Fatalf("底层记账步骤应保留: %d %v", count, err)
			}
		})
	}
}

func TestCreditActivityPaginationAndOwnership(t *testing.T) {
	repo := creditRepository(t)
	now := time.Now().UTC().Truncate(time.Second)
	for i := range 4 {
		state, userID := "settled", "user"
		if i == 2 {
			state = "review"
		}
		if i == 3 {
			userID = "other"
		}
		id := fmt.Sprintf("r%d", i)
		for _, row := range []any{
			&model.CreditReservation{ID: id, UserID: userID, TaskID: id, QuoteID: id, State: state, Reserved: 6, Charged: 2, Refunded: 4, CreatedAt: now},
			&model.CreditLedger{ID: id, UserID: userID, OperationID: "charge:" + id, ReservationID: id, Kind: "charge", Amount: -2, Reason: "历史人工结算依据", CreatedAt: now},
		} {
			if err := repo.db.Create(row).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	for i, amount := range []int64{10, -1} {
		if err := repo.AdjustCredits("admin", "user", fmt.Sprintf("adjust-%d", i), "管理员调整", amount); err != nil {
			t.Fatal(err)
		}
	}
	seen := map[string]bool{}
	for offset := 0; offset < 5; offset += 2 {
		rows, total, err := repo.CreditActivityPage("user", offset, 2)
		if err != nil || total != 5 || len(rows) != min(2, 5-offset) {
			t.Fatalf("合并后分页错误: %+v %d %v", rows, total, err)
		}
		for _, row := range rows {
			if seen[row.ID] || row.TaskID == "r3" {
				t.Fatalf("重复或跨用户记录: %+v", row)
			}
			seen[row.ID] = true
			if row.TaskID == "r2" && (row.State != "reserved" || row.SettledAt != nil || row.Reason != "") {
				t.Fatalf("存量待结算记录显示错误: %+v", row)
			}
			if row.Kind == "generation" && row.State == "settled" && (row.Amount != -2 || row.Refunded != 4 || row.Reason != "历史人工结算依据") {
				t.Fatalf("部分退回或历史依据错误: %+v", row)
			}
		}
	}
	rows, total, err := repo.CreditActivityPage("unknown", 0, 30)
	if err != nil || total != 0 || len(rows) != 0 {
		t.Fatalf("空用户不应看到他人记录: %+v %d %v", rows, total, err)
	}
}
