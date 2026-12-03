package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"medcare/internal/clock"
	"medcare/internal/model"
)

// PrescriptionStore 处方存取。
//
// 处方只有「新增」和「作废」：没有 Update 方法，也没有 Delete 方法 ——
// 这是刻意的，要改内容就作废后重新开一张。
type PrescriptionStore struct{ db *sql.DB }

func NewPrescriptionStore(db *sql.DB) *PrescriptionStore { return &PrescriptionStore{db: db} }

const prescriptionCols = `id, title, hospital, department, doctor, diagnosis,
	start_date, end_date, status, voided_at, notified_at, note, created_at, updated_at`

func scanPrescription(row interface{ Scan(...any) error }) (*model.Prescription, error) {
	var p model.Prescription
	var voidedAt, notifiedAt sql.NullString
	var created, updated string
	err := row.Scan(&p.ID, &p.Title, &p.Hospital, &p.Department, &p.Doctor, &p.Diagnosis,
		&p.StartDate, &p.EndDate, &p.Status, &voidedAt, &notifiedAt, &p.Note, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("读取处方失败: %w", err)
	}
	p.VoidedAt = optTime(voidedAt)
	p.NotifiedAt = optTime(notifiedAt)
	p.CreatedAt = parseTS(created)
	p.UpdatedAt = parseTS(updated)
	return &p, nil
}

// Create 插入处方主记录（不含处方项）。
func (s *PrescriptionStore) Create(ctx context.Context, ex Execer, p *model.Prescription) error {
	now := clock.FormatTS(clock.NowUTC())
	if p.Status == "" {
		p.Status = model.PrescriptionActive
	}
	res, err := pick(s.db, ex).ExecContext(ctx,
		`INSERT INTO prescription(title, hospital, department, doctor, diagnosis,
		   start_date, end_date, status, note, created_at, updated_at)
		 VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		p.Title, p.Hospital, p.Department, p.Doctor, p.Diagnosis,
		p.StartDate, p.EndDate, p.Status, p.Note, now, now)
	if err != nil {
		return fmt.Errorf("创建处方失败: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return fmt.Errorf("获取处方 ID 失败: %w", err)
	}
	p.ID = id
	p.CreatedAt = parseTS(now)
	p.UpdatedAt = p.CreatedAt
	return nil
}

// CreateItem 插入一条处方项。
func (s *PrescriptionStore) CreateItem(ctx context.Context, ex Execer, it *model.PrescriptionItem) error {
	now := clock.FormatTS(clock.NowUTC())
	res, err := pick(s.db, ex).ExecContext(ctx,
		`INSERT INTO prescription_item(prescription_id, medicine_id, dose_amount, dose_unit, type,
		   frequency_type, interval_days, interval_hours, weekdays, times, note, created_at)
		 VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
		it.PrescriptionID, it.MedicineID, it.DoseAmount, it.DoseUnit, it.Type,
		it.FrequencyType, it.IntervalDays, it.IntervalHours,
		encodeInts(it.Weekdays), encodeStrings(it.Times), it.Note, now)
	if err != nil {
		return fmt.Errorf("创建处方项失败: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return fmt.Errorf("获取处方项 ID 失败: %w", err)
	}
	it.ID = id
	it.CreatedAt = parseTS(now)
	return nil
}

// Get 读取处方及其处方项。
func (s *PrescriptionStore) Get(ctx context.Context, ex Execer, id int64) (*model.Prescription, error) {
	row := pick(s.db, ex).QueryRowContext(ctx,
		`SELECT `+prescriptionCols+` FROM prescription WHERE id = ?`, id)
	p, err := scanPrescription(row)
	if err != nil {
		return nil, err
	}
	items, err := s.itemsOf(ctx, ex, []int64{id})
	if err != nil {
		return nil, err
	}
	p.Items = items[id]
	return p, nil
}

// List 按状态列出处方（空字符串 = 全部），带处方项。
func (s *PrescriptionStore) List(ctx context.Context, ex Execer, status string, limit int) ([]model.Prescription, error) {
	q := `SELECT ` + prescriptionCols + ` FROM prescription`
	var args []any
	if status != "" {
		q += " WHERE status = ?"
		args = append(args, status)
	}
	q += " ORDER BY id DESC LIMIT ?"
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	args = append(args, limit)

	rows, err := pick(s.db, ex).QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("查询处方失败: %w", err)
	}
	defer rows.Close()

	out := make([]model.Prescription, 0, 8)
	ids := make([]int64, 0, 8)
	for rows.Next() {
		p, err := scanPrescription(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
		ids = append(ids, p.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return out, nil
	}

	// 批量取处方项，避免 N+1
	items, err := s.itemsOf(ctx, ex, ids)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Items = items[out[i].ID]
	}
	return out, nil
}

// itemsOf 批量取处方项，返回 prescription_id → items。
func (s *PrescriptionStore) itemsOf(ctx context.Context, ex Execer, ids []int64) (map[int64][]model.PrescriptionItem, error) {
	out := make(map[int64][]model.PrescriptionItem, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := pick(s.db, ex).QueryContext(ctx,
		`SELECT id, prescription_id, medicine_id, dose_amount, dose_unit, type,
		        frequency_type, interval_days, interval_hours, weekdays, times, note, created_at
		   FROM prescription_item WHERE prescription_id IN (`+placeholders+`)
		  ORDER BY id`, args...)
	if err != nil {
		return nil, fmt.Errorf("查询处方项失败: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var it model.PrescriptionItem
		var weekdays, times, created string
		if err := rows.Scan(&it.ID, &it.PrescriptionID, &it.MedicineID, &it.DoseAmount, &it.DoseUnit,
			&it.Type, &it.FrequencyType, &it.IntervalDays, &it.IntervalHours,
			&weekdays, &times, &it.Note, &created); err != nil {
			return nil, fmt.Errorf("扫描处方项失败: %w", err)
		}
		it.Weekdays = decodeInts(weekdays)
		it.Times = decodeStrings(times)
		it.CreatedAt = parseTS(created)
		out[it.PrescriptionID] = append(out[it.PrescriptionID], it)
	}
	return out, rows.Err()
}

// SetStatus 改处方状态（作废 / 到期）。
func (s *PrescriptionStore) SetStatus(ctx context.Context, ex Execer, id int64, status string, voided bool) error {
	var voidedAt any
	if voided {
		voidedAt = clock.FormatTS(clock.NowUTC())
	}
	res, err := pick(s.db, ex).ExecContext(ctx,
		`UPDATE prescription SET status = ?, voided_at = COALESCE(?, voided_at), updated_at = ?
		  WHERE id = ?`,
		status, voidedAt, ts(clock.NowUTC()), id)
	if err != nil {
		return fmt.Errorf("更新处方状态失败: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// MarkNotified 标记到期通知已推送（避免每天重复发）。
func (s *PrescriptionStore) MarkNotified(ctx context.Context, ex Execer, id int64) error {
	_, err := pick(s.db, ex).ExecContext(ctx,
		`UPDATE prescription SET notified_at = ?, updated_at = ? WHERE id = ?`,
		ts(clock.NowUTC()), ts(clock.NowUTC()), id)
	if err != nil {
		return fmt.Errorf("标记处方已通知失败: %w", err)
	}
	return nil
}

// ListExpiredDue 返回「疗程已结束但还没收尾」的处方：
// 状态 active、有结束日期、结束日期早于今天。
func (s *PrescriptionStore) ListExpiredDue(ctx context.Context, ex Execer, today string) ([]model.Prescription, error) {
	rows, err := pick(s.db, ex).QueryContext(ctx,
		`SELECT `+prescriptionCols+` FROM prescription
		  WHERE status = ? AND end_date != '' AND end_date < ?
		  ORDER BY id`, model.PrescriptionActive, today)
	if err != nil {
		return nil, fmt.Errorf("查询到期处方失败: %w", err)
	}
	defer rows.Close()

	out := make([]model.Prescription, 0, 4)
	for rows.Next() {
		p, err := scanPrescription(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

// ListByPrescription 取某处方生成的全部计划。
func (s *PlanStore) ListByPrescription(ctx context.Context, ex Execer, prescriptionID int64) ([]model.Plan, error) {
	rows, err := pick(s.db, ex).QueryContext(ctx,
		`SELECT `+planCols+` FROM plan WHERE prescription_id = ? ORDER BY id`, prescriptionID)
	if err != nil {
		return nil, fmt.Errorf("查询处方计划失败: %w", err)
	}
	defer rows.Close()

	out := make([]model.Plan, 0, 4)
	for rows.Next() {
		p, err := scanPlan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

// CancelFutureJobsByPlan 取消某计划未来事件的所有未发送通知。
//
// 作废处方 / 疗程结束时调用：事件要被删掉，对应的提醒任务也必须一起取消，
// 否则 worker 会照着 payload 快照继续发已经作废的提醒。
func (s *JobStore) CancelFutureJobsByPlan(ctx context.Context, ex Execer, planID int64, fromDate string) (int64, error) {
	res, err := pick(s.db, ex).ExecContext(ctx,
		`UPDATE notification_job SET status = ?, updated_at = ?
		  WHERE status = ? AND event_id IN (
		      SELECT id FROM dose_event WHERE plan_id = ? AND local_date >= ?
		  )`,
		model.JobCanceled, ts(clock.NowUTC()), model.JobPending, planID, fromDate)
	if err != nil {
		return 0, fmt.Errorf("取消计划通知失败: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}
