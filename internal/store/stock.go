package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"medcare/internal/clock"
	"medcare/internal/model"
)

// BatchStore 批次存取。
type BatchStore struct{ db *sql.DB }

func NewBatchStore(db *sql.DB) *BatchStore { return &BatchStore{db: db} }

const batchCols = `id, medicine_id, batch_no, quantity_remaining, expiry_date, supplier, source, created_at, updated_at`

func scanBatch(row interface{ Scan(...any) error }) (*model.Batch, error) {
	var b model.Batch
	var created, updated string
	err := row.Scan(&b.ID, &b.MedicineID, &b.BatchNo, &b.QuantityRemaining,
		&b.ExpiryDate, &b.Supplier, &b.Source, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("读取批次失败: %w", err)
	}
	b.CreatedAt = parseTS(created)
	b.UpdatedAt = parseTS(updated)
	return &b, nil
}

func (s *BatchStore) Create(ctx context.Context, ex Execer, b *model.Batch) error {
	now := clock.FormatTS(clock.NowUTC())
	res, err := pick(s.db, ex).ExecContext(ctx,
		`INSERT INTO batch(medicine_id, batch_no, quantity_remaining, expiry_date, supplier, source, created_at, updated_at)
		 VALUES(?,?,?,?,?,?,?,?)`,
		b.MedicineID, b.BatchNo, b.QuantityRemaining, b.ExpiryDate, b.Supplier, b.Source, now, now)
	if err != nil {
		return fmt.Errorf("创建批次失败: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return fmt.Errorf("获取批次 ID 失败: %w", err)
	}
	b.ID = id
	b.CreatedAt = parseTS(now)
	b.UpdatedAt = b.CreatedAt
	return nil
}

func (s *BatchStore) Get(ctx context.Context, ex Execer, id int64) (*model.Batch, error) {
	row := pick(s.db, ex).QueryRowContext(ctx, `SELECT `+batchCols+` FROM batch WHERE id = ?`, id)
	return scanBatch(row)
}

// ListByMedicine 返回该药的全部批次，按 FEFO 顺序（效期升序，空效期最后）。
func (s *BatchStore) ListByMedicine(ctx context.Context, ex Execer, medicineID int64, includeEmpty bool) ([]model.Batch, error) {
	q := `SELECT ` + batchCols + ` FROM batch WHERE medicine_id = ?`
	if !includeEmpty {
		q += " AND quantity_remaining > 0"
	}
	q += " ORDER BY CASE WHEN expiry_date = '' THEN 1 ELSE 0 END, expiry_date ASC, id ASC"

	rows, err := pick(s.db, ex).QueryContext(ctx, q, medicineID)
	if err != nil {
		return nil, fmt.Errorf("查询批次失败: %w", err)
	}
	defer rows.Close()

	out := make([]model.Batch, 0, 8)
	for rows.Next() {
		b, err := scanBatch(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *b)
	}
	return out, rows.Err()
}

// SetRemaining 直接设定批次余量（FEFO 扣减后回写）。
func (s *BatchStore) SetRemaining(ctx context.Context, ex Execer, id int64, qty float64) error {
	if qty < 0 {
		qty = 0
	}
	res, err := pick(s.db, ex).ExecContext(ctx,
		`UPDATE batch SET quantity_remaining = ?, updated_at = ? WHERE id = ?`,
		qty, ts(clock.NowUTC()), id)
	if err != nil {
		return fmt.Errorf("更新批次余量失败: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// AddRemaining 在现有余量上加减（撤销时用 +，且不覆盖并发写入）。
func (s *BatchStore) AddRemaining(ctx context.Context, ex Execer, id int64, delta float64) error {
	res, err := pick(s.db, ex).ExecContext(ctx,
		`UPDATE batch SET quantity_remaining = MAX(0, quantity_remaining + ?), updated_at = ? WHERE id = ?`,
		delta, ts(clock.NowUTC()), id)
	if err != nil {
		return fmt.Errorf("恢复批次余量失败: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// BatchWithMedicine 是批次 + 药品档案的联合视图，供库存统计用。
type BatchWithMedicine struct {
	model.Batch
	MedicineName   string
	ExpiryWarnDays int
}

// ListActiveWithMedicine 返回所有未归档药品的「有余量」批次，带药品名与临期预警天数。
func (s *BatchStore) ListActiveWithMedicine(ctx context.Context, ex Execer) ([]BatchWithMedicine, error) {
	rows, err := pick(s.db, ex).QueryContext(ctx,
		`SELECT b.id, b.medicine_id, b.batch_no, b.quantity_remaining, b.expiry_date,
		        b.supplier, b.source, b.created_at, b.updated_at, m.name, m.expiry_warn_days
		   FROM batch b
		   JOIN medicine m ON m.id = b.medicine_id
		  WHERE m.archived_at IS NULL AND b.quantity_remaining > 0
		  ORDER BY b.expiry_date`)
	if err != nil {
		return nil, fmt.Errorf("查询批次视图失败: %w", err)
	}
	defer rows.Close()

	out := make([]BatchWithMedicine, 0, 16)
	for rows.Next() {
		var b BatchWithMedicine
		var created, updated string
		if err := rows.Scan(&b.ID, &b.MedicineID, &b.BatchNo, &b.QuantityRemaining, &b.ExpiryDate,
			&b.Supplier, &b.Source, &created, &updated, &b.MedicineName, &b.ExpiryWarnDays); err != nil {
			return nil, fmt.Errorf("扫描批次视图失败: %w", err)
		}
		b.CreatedAt = parseTS(created)
		b.UpdatedAt = parseTS(updated)
		out = append(out, b)
	}
	return out, rows.Err()
}

// MovementStore 库存流水。
type MovementStore struct{ db *sql.DB }

func NewMovementStore(db *sql.DB) *MovementStore { return &MovementStore{db: db} }

const movementCols = `id, medicine_id, batch_id, event_id, type, quantity_delta, quantity_after, reason, entry_source, created_at`

func scanMovement(row interface{ Scan(...any) error }) (*model.StockMovement, error) {
	var m model.StockMovement
	var batchID, eventID sql.NullInt64
	var created string
	err := row.Scan(&m.ID, &m.MedicineID, &batchID, &eventID, &m.Type,
		&m.QuantityDelta, &m.QuantityAfter, &m.Reason, &m.EntrySource, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("读取流水失败: %w", err)
	}
	m.BatchID = optInt64(batchID)
	m.EventID = optInt64(eventID)
	m.CreatedAt = parseTS(created)
	return &m, nil
}

func (s *MovementStore) Create(ctx context.Context, ex Execer, m *model.StockMovement) error {
	now := clock.FormatTS(clock.NowUTC())
	res, err := pick(s.db, ex).ExecContext(ctx,
		`INSERT INTO stock_movement(medicine_id, batch_id, event_id, type, quantity_delta, quantity_after, reason, entry_source, created_at)
		 VALUES(?,?,?,?,?,?,?,?,?)`,
		m.MedicineID, m.BatchID, m.EventID, m.Type, m.QuantityDelta, m.QuantityAfter, m.Reason, m.EntrySource, now)
	if err != nil {
		return fmt.Errorf("创建流水失败: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return fmt.Errorf("获取流水 ID 失败: %w", err)
	}
	m.ID = id
	m.CreatedAt = parseTS(now)
	return nil
}

func (s *MovementStore) ListByMedicine(ctx context.Context, ex Execer, medicineID int64, limit int) ([]model.StockMovement, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := pick(s.db, ex).QueryContext(ctx,
		`SELECT `+movementCols+` FROM stock_movement WHERE medicine_id = ? ORDER BY created_at DESC, id DESC LIMIT ?`,
		medicineID, limit)
	if err != nil {
		return nil, fmt.Errorf("查询流水失败: %w", err)
	}
	defer rows.Close()

	out := make([]model.StockMovement, 0, 16)
	for rows.Next() {
		m, err := scanMovement(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *m)
	}
	return out, rows.Err()
}

// AllocationStore 事件↔批次分配，撤销时据此精确回滚。
type AllocationStore struct{ db *sql.DB }

func NewAllocationStore(db *sql.DB) *AllocationStore { return &AllocationStore{db: db} }

func (s *AllocationStore) Create(ctx context.Context, ex Execer, a *model.StockAllocation) error {
	now := clock.FormatTS(clock.NowUTC())
	res, err := pick(s.db, ex).ExecContext(ctx,
		`INSERT INTO stock_allocation(event_id, batch_id, movement_id, quantity, created_at)
		 VALUES(?,?,?,?,?)`,
		a.EventID, a.BatchID, a.MovementID, a.Quantity, now)
	if err != nil {
		return fmt.Errorf("创建库存分配失败: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return fmt.Errorf("获取分配 ID 失败: %w", err)
	}
	a.ID = id
	a.CreatedAt = parseTS(now)
	return nil
}

func (s *AllocationStore) ListByEvent(ctx context.Context, ex Execer, eventID int64) ([]model.StockAllocation, error) {
	rows, err := pick(s.db, ex).QueryContext(ctx,
		`SELECT id, event_id, batch_id, movement_id, quantity, created_at
		   FROM stock_allocation WHERE event_id = ? ORDER BY id`, eventID)
	if err != nil {
		return nil, fmt.Errorf("查询库存分配失败: %w", err)
	}
	defer rows.Close()

	out := make([]model.StockAllocation, 0, 4)
	for rows.Next() {
		var a model.StockAllocation
		var created string
		if err := rows.Scan(&a.ID, &a.EventID, &a.BatchID, &a.MovementID, &a.Quantity, &created); err != nil {
			return nil, fmt.Errorf("扫描库存分配失败: %w", err)
		}
		a.CreatedAt = parseTS(created)
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *AllocationStore) DeleteByEvent(ctx context.Context, ex Execer, eventID int64) error {
	_, err := pick(s.db, ex).ExecContext(ctx,
		`DELETE FROM stock_allocation WHERE event_id = ?`, eventID)
	if err != nil {
		return fmt.Errorf("删除库存分配失败: %w", err)
	}
	return nil
}

// Update 更新批次的可编辑属性（批号 / 余量 / 效期 / 供应商）。
func (s *BatchStore) Update(ctx context.Context, ex Execer, b *model.Batch) error {
	res, err := pick(s.db, ex).ExecContext(ctx,
		`UPDATE batch SET batch_no = ?, quantity_remaining = ?, expiry_date = ?, supplier = ?, updated_at = ?
		  WHERE id = ?`,
		b.BatchNo, b.QuantityRemaining, b.ExpiryDate, b.Supplier, ts(clock.NowUTC()), b.ID)
	if err != nil {
		return fmt.Errorf("更新批次失败: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Delete 物理删除批次。调用方需先确认它没有被用药记录引用。
func (s *BatchStore) Delete(ctx context.Context, ex Execer, id int64) error {
	res, err := pick(s.db, ex).ExecContext(ctx, `DELETE FROM batch WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("删除批次失败: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// CountByBatch 统计该批次被多少条用药记录引用（stock_allocation）。
// 大于 0 时不能删批次：撤销用药要靠它精确回滚。
func (s *AllocationStore) CountByBatch(ctx context.Context, ex Execer, batchID int64) (int, error) {
	var n int
	err := pick(s.db, ex).QueryRowContext(ctx,
		`SELECT COUNT(*) FROM stock_allocation WHERE batch_id = ?`, batchID).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("统计批次引用失败: %w", err)
	}
	return n, nil
}

// Delete 删除一条流水记录（仅删记录，不回滚库存）。
func (s *MovementStore) Delete(ctx context.Context, ex Execer, medicineID, id int64) error {
	res, err := pick(s.db, ex).ExecContext(ctx,
		`DELETE FROM stock_movement WHERE id = ? AND medicine_id = ?`, id, medicineID)
	if err != nil {
		return fmt.Errorf("删除流水失败: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
