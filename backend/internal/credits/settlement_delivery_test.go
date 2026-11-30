package credits

import (
	"errors"
	"path/filepath"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"infinite-canvas/backend/internal/model"
	"infinite-canvas/backend/internal/repository"
	"infinite-canvas/backend/internal/task"
)

func deliveryCreditFixture(t *testing.T, raw string, units int64) (*Service, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "credits.db")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&model.Task{}, &model.Result{}, &model.Resource{}, &model.CreditReservation{}, &model.CreditAccount{}, &model.CreditLedger{}); err != nil {
		t.Fatal(err)
	}
	for _, row := range []any{
		&model.Task{ID: "task", UserID: "user", Type: "canvas_image", Status: model.TaskStatusSucceeded, ResultJSON: raw},
		&model.CreditAccount{UserID: "user", Frozen: units * 2},
		&model.CreditReservation{ID: "reservation", TaskID: "task", UserID: "user", State: "reserved", Units: units, UnitCredits: 2, Reserved: units * 2},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	return &Service{repo: repository.NewPlatform(db)}, db
}

func assertDeliveryCredits(t *testing.T, s *Service, state string, charged, refunded, frozen int64) {
	t.Helper()
	rows, _, err := s.repo.CreditUsagePage("user", "", 0, 10)
	if err != nil || len(rows) != 1 {
		t.Fatalf("读取结算失败: %+v %v", rows, err)
	}
	row := rows[0]
	if row.State != state || row.Charged != charged || row.Refunded != refunded {
		t.Fatalf("结算不符: %+v", row)
	}
	account, err := s.repo.CreditAccount("user")
	if err != nil || account.Frozen != frozen || account.Available != refunded {
		t.Fatalf("账户不符: %+v %v", account, err)
	}
	_, count, err := s.repo.CreditLedgerPage("user", 0, 100)
	wantCount := int64(0)
	if state == "settled" {
		wantCount = 2
		if charged+refunded != row.Reserved || row.SettledAt == nil {
			t.Fatalf("完成结算不守恒: %+v", row)
		}
	}
	if err != nil || count != wantCount {
		t.Fatalf("流水数量错误: %d %v", count, err)
	}
}

func saveDeliveryReceipt(t *testing.T, db *gorm.DB, index int, resourceID, code string) {
	t.Helper()
	payload, err := task.EncodeOutputPayload(task.CanonicalOutput{OutputIndex: index, MediaType: "image", ResourceID: resourceID, MaterializationErrorCode: code})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Save(&model.Result{ID: task.OutputResultID("task", index), UserID: "user", TaskID: "task", Kind: task.ResultKindGenerationOutput, Payload: payload}).Error; err != nil {
		t.Fatal(err)
	}
}

func TestCreditSettlementWaitsForMediaDelivery(t *testing.T) {
	s, db := deliveryCreditFixture(t, `{"images":[{"url":"https://provider.example/one.png"},{"url":"https://provider.example/two.png"}]}`, 3)
	for i := range 3 {
		if err := s.Reconcile(); err != nil {
			t.Fatal(err)
		}
		assertDeliveryCredits(t, s, "reserved", 0, 0, 6)
		if i == 0 {
			if err := db.Create(&model.Resource{ID: "ready-one", UserID: "user", Status: model.ResourceStatusReady}).Error; err != nil {
				t.Fatal(err)
			}
			saveDeliveryReceipt(t, db, 0, "ready-one", "")
		} else if i == 1 {
			// 可重试错误仍等待后台交付，不把已经就绪的第一张提前结算。
			saveDeliveryReceipt(t, db, 1, "", task.MaterializeErrorPersistFailed)
		}
	}
	if err := db.Create(&model.Resource{ID: "ready-two", UserID: "user", Status: model.ResourceStatusReady}).Error; err != nil {
		t.Fatal(err)
	}
	saveDeliveryReceipt(t, db, 1, "ready-two", "")
	for range 2 {
		if err := s.Reconcile(); err != nil {
			t.Fatal(err)
		}
		assertDeliveryCredits(t, s, "settled", 4, 2, 0)
	}
	rows, _, err := s.repo.CreditUsagePage("user", "", 0, 10)
	if err != nil || rows[0].SettlementReason != "按已持久化有效产出结算" {
		t.Fatalf("成功结果未按产出结算: %+v %v", rows, err)
	}
}

func TestCreditSettlementDeliveryStops(t *testing.T) {
	for _, tc := range []struct{ name, stage, code string }{
		{"暂停", "delivery_paused", ""},
		{"超时", "delivery_timed_out", ""},
		{"永久失败", "", task.MaterializeErrorUnsupportedShape},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, db := deliveryCreditFixture(t, `{"image":{"url":"https://provider.example/result.png"}}`, 1)
			if err := db.Model(&model.Task{}).Where("id = ?", "task").Update("stage", tc.stage).Error; err != nil {
				t.Fatal(err)
			}
			if tc.code != "" {
				saveDeliveryReceipt(t, db, 0, "", tc.code)
			}
			if err := s.Reconcile(); err != nil {
				t.Fatal(err)
			}
			assertDeliveryCredits(t, s, "settled", 0, 2, 0)
			// 迟到的资源不能使已退回的任务补扣积分。
			if err := db.Create(&model.Resource{ID: "late", UserID: "user", Status: model.ResourceStatusReady}).Error; err != nil {
				t.Fatal(err)
			}
			saveDeliveryReceipt(t, db, 0, "late", "")
			if err := s.Reconcile(); err != nil {
				t.Fatal(err)
			}
			assertDeliveryCredits(t, s, "settled", 0, 2, 0)
		})
	}
}

func TestCreditSettlementDeliveryReadFailureRetries(t *testing.T) {
	s, db := deliveryCreditFixture(t, `{"image":{"url":"https://provider.example/result.png"}}`, 1)
	if err := db.Callback().Query().Before("gorm:query").Register("test:delivery-read", func(tx *gorm.DB) {
		if tx.Statement.Table == "results" {
			tx.AddError(errors.New("模拟回执读取失败"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.Reconcile(); err == nil {
		t.Fatal("读取故障应返回错误并保留冻结")
	}
	assertDeliveryCredits(t, s, "reserved", 0, 0, 2)
	if err := db.Callback().Query().Remove("test:delivery-read"); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Result{ID: task.OutputResultID("task", 0), UserID: "user", TaskID: "task", Kind: task.ResultKindGenerationOutput, Payload: "{"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.Reconcile(); err == nil {
		t.Fatal("损坏回执不能当作没有产出")
	}
	assertDeliveryCredits(t, s, "reserved", 0, 0, 2)
	for _, payload := range []string{"", "{}", "null"} {
		if err := db.Model(&model.Result{}).Where("id = ?", task.OutputResultID("task", 0)).Update("payload", payload).Error; err != nil {
			t.Fatal(err)
		}
		if err := s.Reconcile(); err != nil {
			t.Fatal(err)
		}
		assertDeliveryCredits(t, s, "reserved", 0, 0, 2)
	}
	if err := db.Create(&model.Resource{ID: "ready", UserID: "user", Status: model.ResourceStatusReady}).Error; err != nil {
		t.Fatal(err)
	}
	saveDeliveryReceipt(t, db, 0, "ready", "")
	if err := s.Reconcile(); err != nil {
		t.Fatal(err)
	}
	assertDeliveryCredits(t, s, "settled", 2, 0, 0)
}

func TestCreditSettlementMediaKindsAndText(t *testing.T) {
	for _, kind := range []string{"video", "audio", "text"} {
		t.Run(kind, func(t *testing.T) {
			raw := `{"` + kind + `":{"url":"https://provider.example/result"}}`
			if kind == "text" {
				raw = `{"text":"已持久化的正文"}`
			}
			s, db := deliveryCreditFixture(t, raw, 1)
			if err := db.Model(&model.Task{}).Where("id = ?", "task").Update("type", "canvas_"+kind).Error; err != nil {
				t.Fatal(err)
			}
			if err := s.Reconcile(); err != nil {
				t.Fatal(err)
			}
			if kind != "text" {
				assertDeliveryCredits(t, s, "reserved", 0, 0, 2)
				if err := db.Create(&model.Resource{ID: "ready", UserID: "user", Status: model.ResourceStatusReady}).Error; err != nil {
					t.Fatal(err)
				}
				saveDeliveryReceipt(t, db, 0, "ready", "")
				if err := s.Reconcile(); err != nil {
					t.Fatal(err)
				}
			}
			assertDeliveryCredits(t, s, "settled", 2, 0, 0)
		})
	}
}

func TestCreditSettlementMissingResourceDoesNotWaitForever(t *testing.T) {
	s, db := deliveryCreditFixture(t, `{"image":{"resourceId":"missing"}}`, 1)
	saveDeliveryReceipt(t, db, 0, "missing", task.MaterializeErrorResourceMissing)
	if err := s.Reconcile(); err != nil {
		t.Fatal(err)
	}
	assertDeliveryCredits(t, s, "settled", 0, 2, 0)
}
