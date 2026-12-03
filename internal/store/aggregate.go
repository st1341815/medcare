package store

import (
	"context"
	"fmt"
	"strings"

	"medcare/internal/clock"
	"medcare/internal/model"
)

// ListByIDs 批量读取药品，返回 id → 药品。用于看板聚合时避免 N+1 查询。
func (s *MedicineStore) ListByIDs(ctx context.Context, ex Execer, ids []int64) (map[int64]model.Medicine, error) {
	out := make(map[int64]model.Medicine, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	q := `SELECT ` + medicineCols + ` FROM medicine WHERE id IN (` + placeholders + `)`
	rows, err := pick(s.db, ex).QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("批量查询药品失败: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		m, err := scanMedicine(rows)
		if err != nil {
			return nil, err
		}
		out[m.ID] = *m
	}
	return out, rows.Err()
}

// CountByDateRange 按日期聚合各状态的事件数，供日历使用。
// 返回 map[local_date]map[status]count。
func (s *EventStore) CountByDateRange(ctx context.Context, ex Execer, from, to string) (map[string]map[string]int, error) {
	rows, err := pick(s.db, ex).QueryContext(ctx,
		`SELECT local_date, status, COUNT(*) FROM dose_event
		  WHERE local_date BETWEEN ? AND ?
		  GROUP BY local_date, status`, from, to)
	if err != nil {
		return nil, fmt.Errorf("统计日历数据失败: %w", err)
	}
	defer rows.Close()

	out := make(map[string]map[string]int)
	for rows.Next() {
		var date, status string
		var n int
		if err := rows.Scan(&date, &status, &n); err != nil {
			return nil, fmt.Errorf("扫描日历数据失败: %w", err)
		}
		if out[date] == nil {
			out[date] = make(map[string]int)
		}
		out[date][status] = n
	}
	return out, rows.Err()
}

// ListRange 取 [from, to] 区间内的全部事件，按计划时间升序。
// 统计在 Go 里做：单人场景一年也就千把条，一次取回来比多条聚合 SQL 更好维护。
func (s *EventStore) ListRange(ctx context.Context, ex Execer, from, to string) ([]model.DoseEvent, error) {
	rows, err := pick(s.db, ex).QueryContext(ctx,
		`SELECT `+eventCols+` FROM dose_event
		  WHERE local_date BETWEEN ? AND ?
		  ORDER BY local_date, scheduled_at`, from, to)
	if err != nil {
		return nil, fmt.Errorf("查询区间事件失败: %w", err)
	}
	defer rows.Close()

	out := make([]model.DoseEvent, 0, 64)
	for rows.Next() {
		e, err := scanEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *e)
	}
	return out, rows.Err()
}

// DeleteFuturePending 删除某计划「从某天起」的待办事件。
//
// 改计划时必须先清掉未来待办再重建，否则新旧时刻会并存：
// 把 09:00 改成 10:00 后，用户会同时看到两条待办。
// 只删 pending —— done / missed / skipped 是历史事实，不能动。
func (s *EventStore) DeleteFuturePending(ctx context.Context, ex Execer, planID int64, fromDate string) (int64, error) {
	res, err := pick(s.db, ex).ExecContext(ctx,
		`DELETE FROM dose_event
		  WHERE plan_id = ? AND local_date >= ? AND status = ?`,
		planID, fromDate, model.EventPending)
	if err != nil {
		return 0, fmt.Errorf("清理未来待办失败: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	return n, nil
}

// SettleMissed 把「某天之前」仍未完成的待办标记为漏服。
//
// 在 00:10 执行，处理的是昨天及更早 —— 今天的还没过完，不能结算。
// 返回处理条数。
func (s *EventStore) SettleMissed(ctx context.Context, ex Execer, beforeDate string) (int64, error) {
	res, err := pick(s.db, ex).ExecContext(ctx,
		`UPDATE dose_event
		    SET status = ?, was_missed = 1, version = version + 1, updated_at = ?
		  WHERE local_date < ? AND status = ?`,
		model.EventMissed, clock.FormatTS(clock.NowUTC()), beforeDate, model.EventPending)
	if err != nil {
		return 0, fmt.Errorf("日终漏服结算失败: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	return n, nil
}

// CountPendingBefore 统计某天之前仍未完成的数量（结算前展示用）。
func (s *EventStore) CountPendingBefore(ctx context.Context, ex Execer, beforeDate string) (int, error) {
	var n int
	err := pick(s.db, ex).QueryRowContext(ctx,
		`SELECT COUNT(*) FROM dose_event WHERE local_date < ? AND status = ?`,
		beforeDate, model.EventPending).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("统计未完成事件失败: %w", err)
	}
	return n, nil
}

// CountFuturePending 统计某计划从某天起的待办数（改计划前给用户看影响面）。
func (s *EventStore) CountFuturePending(ctx context.Context, ex Execer, planID int64, fromDate string) (int, error) {
	var n int
	err := pick(s.db, ex).QueryRowContext(ctx,
		`SELECT COUNT(*) FROM dose_event WHERE plan_id = ? AND local_date >= ? AND status = ?`,
		planID, fromDate, model.EventPending).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("统计计划待办失败: %w", err)
	}
	return n, nil
}

// LogAdjustment 记录计划调整的改前改后，历史不覆盖。
func LogAdjustment(ctx context.Context, ex Execer, planID int64, before, after, reason string) error {
	_, err := ex.ExecContext(ctx,
		`INSERT INTO plan_adjustment(plan_id, scope, before_json, after_json, reason, created_at)
		 VALUES(?, 'plan', ?, ?, ?, ?)`,
		planID, before, after, reason, clock.FormatTS(clock.NowUTC()))
	if err != nil {
		return fmt.Errorf("记录计划调整失败: %w", err)
	}
	return nil
}

// Update 更新计划全字段（不改 status 与创建时间）。
func (s *PlanStore) Update(ctx context.Context, ex Execer, p *model.Plan) error {
	res, err := pick(s.db, ex).ExecContext(ctx,
		`UPDATE plan SET medicine_id=?, title=?, dose_amount=?, dose_unit=?, type=?,
		   frequency_type=?, interval_days=?, interval_hours=?, weekdays=?, times=?,
		   custom_schedule=?, anchor_date=?, start_date=?, end_date=?, start_at=?,
		   location_id=?, notifications_enabled=?, note=?, updated_at=?
		 WHERE id = ?`,
		p.MedicineID, p.Title, p.DoseAmount, p.DoseUnit, p.Type,
		p.FrequencyType, p.IntervalDays, p.IntervalHours, encodeInts(p.Weekdays), encodeStrings(p.Times),
		encodeSchedule(p.CustomSchedule), p.AnchorDate, p.StartDate, p.EndDate, p.StartAt,
		p.LocationID, boolToInt(p.NotificationsEnabled), p.Note, ts(clock.NowUTC()), p.ID)
	if err != nil {
		return fmt.Errorf("更新计划失败: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
