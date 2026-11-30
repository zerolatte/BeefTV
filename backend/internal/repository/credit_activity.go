package repository

import "time"

// CreditActivity 将一次任务的预占与最终结算投影为一条用户记录，底层账本保持完整。
type CreditActivity struct {
	ID        string     `json:"id"`
	TaskID    string     `json:"taskId,omitempty"`
	Kind      string     `json:"kind"`
	State     string     `json:"state"`
	Amount    int64      `json:"amount"`
	Reserved  int64      `json:"reserved"`
	Refunded  int64      `json:"refunded"`
	Reason    string     `json:"reason"`
	CreatedAt time.Time  `json:"createdAt"`
	SettledAt *time.Time `json:"settledAt,omitempty"`
}

func (r *Repository) CreditActivityPage(userID string, offset, limit int) ([]CreditActivity, int64, error) {
	// 合并后再统计、排序和分页，避免同一任务跨页重复或页面条数不足。
	// 使用提交时间稳定排序，后台结算只更新原记录，不改变分页位置。
	const activitySQL = `
		SELECT 'task:' || reservation.id AS id, reservation.task_id, 'generation' AS kind,
			CASE WHEN reservation.state = 'settled' THEN 'settled' ELSE 'reserved' END AS state,
			CASE WHEN reservation.state = 'settled' THEN -reservation.charged ELSE 0 END AS amount,
			reservation.reserved, reservation.refunded,
			CASE WHEN reservation.state = 'settled' THEN COALESCE(settlement.reason, '') ELSE '' END AS reason,
			reservation.created_at, settlement.created_at AS settled_at
		FROM credit_reservations AS reservation
		LEFT JOIN credit_ledgers AS settlement ON settlement.operation_id = 'charge:' || reservation.id
			AND settlement.user_id = reservation.user_id AND reservation.state = 'settled'
		WHERE reservation.user_id = ?
		UNION ALL
		SELECT 'adjust:' || id AS id, '' AS task_id, kind, 'settled' AS state,
			amount, 0 AS reserved, 0 AS refunded, reason, created_at, created_at AS settled_at
		FROM credit_ledgers WHERE user_id = ? AND kind = 'adjust'`
	query := r.db.Table("("+activitySQL+") AS activity", userID, userID)
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := []CreditActivity{}
	err := query.Order("created_at DESC, id").Offset(offset).Limit(limit).Scan(&rows).Error
	return rows, total, err
}
