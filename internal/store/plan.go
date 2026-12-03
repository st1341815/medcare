package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"medcare/internal/clock"
	"medcare/internal/model"
)

// --- 编码 helper -------------------------------------------------------
// SQLite 没有数组类型，多值字段用逗号串 / JSON 存。
// 编解码集中在这里，避免各处手拼字符串。

func encodeInts(v []int) string {
	parts := make([]string, len(v))
	for i, n := range v {
		parts[i] = strconv.Itoa(n)
	}
	return strings.Join(parts, ",")
}

func decodeInts(s string) []int {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	var out []int
	for _, p := range strings.Split(s, ",") {
		if n, err := strconv.Atoi(strings.TrimSpace(p)); err == nil {
			out = append(out, n)
		}
	}
	return out
}

func encodeStrings(v []string) string { return strings.Join(v, ",") }

func decodeStrings(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func encodeSchedule(v []model.ScheduleDay) string {
	if len(v) == 0 {
		return ""
	}
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}

func decodeSchedule(s string) []model.ScheduleDay {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	var out []model.ScheduleDay
	if err := json.Unmarshal([]byte(s), &out); err != nil {
		return nil
	}
	return out
}

// --- PlanStore ---------------------------------------------------------

// PlanStore 用药计划存取。
type PlanStore struct{ db *sql.DB }

func NewPlanStore(db *sql.DB) *PlanStore { return &PlanStore{db: db} }

const planCols = `id, medicine_id, prescription_id, title, dose_amount, dose_unit, type, frequency_type,
	interval_days, interval_hours, weekdays, times, custom_schedule, anchor_date,
	start_date, end_date, start_at, location_id, status, notifications_enabled, note,
	created_at, updated_at`

func scanPlan(row interface{ Scan(...any) error }) (*model.Plan, error) {
	var p model.Plan
	var weekdays, times, schedule string
	var prescriptionID sql.NullInt64
	var startAt sql.NullString
	var locationID sql.NullInt64
	var created, updated string
	err := row.Scan(&p.ID, &p.MedicineID, &prescriptionID, &p.Title, &p.DoseAmount, &p.DoseUnit, &p.Type,
		&p.FrequencyType, &p.IntervalDays, &p.IntervalHours, &weekdays, &times, &schedule,
		&p.AnchorDate, &p.StartDate, &p.EndDate, &startAt, &locationID, &p.Status,
		&p.NotificationsEnabled, &p.Note, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("读取计划失败: %w", err)
	}
	p.PrescriptionID = optInt64(prescriptionID)
	p.Weekdays = decodeInts(weekdays)
	p.Times = decodeStrings(times)
	p.CustomSchedule = decodeSchedule(schedule)
	p.StartAt = optTime(startAt)
	p.LocationID = optInt64(locationID)
	p.CreatedAt = parseTS(created)
	p.UpdatedAt = parseTS(updated)
	return &p, nil
}

func (s *PlanStore) Create(ctx context.Context, ex Execer, p *model.Plan) error {
	now := clock.FormatTS(clock.NowUTC())
	if p.Status == "" {
		p.Status = model.PlanActive
	}
	res, err := pick(s.db, ex).ExecContext(ctx,
		`INSERT INTO plan(medicine_id, prescription_id, title, dose_amount, dose_unit, type, frequency_type,
		   interval_days, interval_hours, weekdays, times, custom_schedule, anchor_date,
		   start_date, end_date, start_at, location_id, status, notifications_enabled, note,
		   created_at, updated_at)
		 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		p.MedicineID, p.PrescriptionID, p.Title, p.DoseAmount, p.DoseUnit, p.Type, p.FrequencyType,
		p.IntervalDays, p.IntervalHours, encodeInts(p.Weekdays), encodeStrings(p.Times),
		encodeSchedule(p.CustomSchedule), p.AnchorDate, p.StartDate, p.EndDate,
		p.StartAt, p.LocationID, p.Status, boolToInt(p.NotificationsEnabled), p.Note, now, now)
	if err != nil {
		return fmt.Errorf("创建计划失败: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return fmt.Errorf("获取计划 ID 失败: %w", err)
	}
	p.ID = id
	p.CreatedAt = parseTS(now)
	p.UpdatedAt = p.CreatedAt
	return nil
}

func (s *PlanStore) Get(ctx context.Context, ex Execer, id int64) (*model.Plan, error) {
	row := pick(s.db, ex).QueryRowContext(ctx, `SELECT `+planCols+` FROM plan WHERE id = ?`, id)
	return scanPlan(row)
}

// ListActive 返回进行中的计划（排程展开只关心这些）。
func (s *PlanStore) ListActive(ctx context.Context, ex Execer) ([]model.Plan, error) {
	rows, err := pick(s.db, ex).QueryContext(ctx,
		`SELECT `+planCols+` FROM plan WHERE status = ? ORDER BY id`, model.PlanActive)
	if err != nil {
		return nil, fmt.Errorf("查询计划失败: %w", err)
	}
	defer rows.Close()

	out := make([]model.Plan, 0, 8)
	for rows.Next() {
		p, err := scanPlan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

// SetStatus 改计划状态（暂停/恢复/结束）。
func (s *PlanStore) SetStatus(ctx context.Context, ex Execer, id int64, status string) error {
	res, err := pick(s.db, ex).ExecContext(ctx,
		`UPDATE plan SET status = ?, updated_at = ? WHERE id = ?`, status, ts(clock.NowUTC()), id)
	if err != nil {
		return fmt.Errorf("更新计划状态失败: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// --- EventStore --------------------------------------------------------

// EventStore 用药事件存取。
type EventStore struct{ db *sql.DB }

func NewEventStore(db *sql.DB) *EventStore { return &EventStore{db: db} }

const eventCols = `id, plan_id, medicine_id, dose_amount, local_date, scheduled_at, status, was_missed,
	completed_at, actual_amount, actual_unit, location_id, note, version, created_at, updated_at`

func scanEvent(row interface{ Scan(...any) error }) (*model.DoseEvent, error) {
	var e model.DoseEvent
	var wasMissed int
	var completedAt sql.NullString
	var actualAmount sql.NullFloat64
	var locationID sql.NullInt64
	var created, updated, scheduled string
	err := row.Scan(&e.ID, &e.PlanID, &e.MedicineID, &e.DoseAmount, &e.LocalDate, &scheduled, &e.Status,
		&wasMissed, &completedAt, &actualAmount, &e.ActualUnit, &locationID, &e.Note,
		&e.Version, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("读取用药事件失败: %w", err)
	}
	e.ScheduledAt = parseTS(scheduled)
	e.WasMissed = wasMissed != 0
	e.CompletedAt = optTime(completedAt)
	e.ActualAmount = optFloat(actualAmount)
	e.LocationID = optInt64(locationID)
	e.CreatedAt = parseTS(created)
	e.UpdatedAt = parseTS(updated)
	return &e, nil
}

// CreatePending 插入待办事件。已存在同 (plan_id, scheduled_at) 时静默跳过，
// 让「重复生成今日待办」变成幂等操作。
func (s *EventStore) CreatePending(ctx context.Context, ex Execer, e *model.DoseEvent) (bool, error) {
	now := clock.FormatTS(clock.NowUTC())
	res, err := pick(s.db, ex).ExecContext(ctx,
		`INSERT OR IGNORE INTO dose_event(plan_id, medicine_id, dose_amount, local_date, scheduled_at, status, version, created_at, updated_at)
		 VALUES(?,?,?,?,?,?,1,?,?)`,
		e.PlanID, e.MedicineID, e.DoseAmount, e.LocalDate, clock.FormatTS(e.ScheduledAt), model.EventPending, now, now)
	if err != nil {
		return false, fmt.Errorf("创建用药事件失败: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

func (s *EventStore) Get(ctx context.Context, ex Execer, id int64) (*model.DoseEvent, error) {
	row := pick(s.db, ex).QueryRowContext(ctx, `SELECT `+eventCols+` FROM dose_event WHERE id = ?`, id)
	return scanEvent(row)
}

func (s *EventStore) ListByDate(ctx context.Context, ex Execer, localDate string) ([]model.DoseEvent, error) {
	rows, err := pick(s.db, ex).QueryContext(ctx,
		`SELECT `+eventCols+` FROM dose_event WHERE local_date = ? ORDER BY scheduled_at`, localDate)
	if err != nil {
		return nil, fmt.Errorf("查询今日事件失败: %w", err)
	}
	defer rows.Close()

	out := make([]model.DoseEvent, 0, 16)
	for rows.Next() {
		e, err := scanEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *e)
	}
	return out, rows.Err()
}

// Update 写回事件全字段。版本校验已在 domain 层完成，这里只负责持久化。
func (s *EventStore) Update(ctx context.Context, ex Execer, e *model.DoseEvent) error {
	var completedAt any
	if e.CompletedAt != nil {
		completedAt = clock.FormatTS(*e.CompletedAt)
	}
	res, err := pick(s.db, ex).ExecContext(ctx,
		`UPDATE dose_event SET status=?, was_missed=?, completed_at=?, actual_amount=?,
		   actual_unit=?, location_id=?, note=?, version=?, scheduled_at=?, updated_at=?
		 WHERE id = ?`,
		e.Status, boolToInt(e.WasMissed), completedAt, e.ActualAmount,
		e.ActualUnit, e.LocationID, e.Note, e.Version, clock.FormatTS(e.ScheduledAt),
		clock.FormatTS(e.UpdatedAt), e.ID)
	if err != nil {
		return fmt.Errorf("更新用药事件失败: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
