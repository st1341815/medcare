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

// MedicineStore 药品档案存取。
type MedicineStore struct{ db *sql.DB }

func NewMedicineStore(db *sql.DB) *MedicineStore { return &MedicineStore{db: db} }

// MedicineFilter 是列表过滤条件。
type MedicineFilter struct {
	Keyword         string
	Category        string
	IncludeArchived bool
	OnlyLowStock    bool
	Limit           int
}

const medicineCols = `id, name, generic_name, spec, form, route, category,
	manufacturer, image_path, unit,
	per_pack_qty, stock_quantity, low_stock_threshold, expiry_warn_days, note,
	archived_at, created_at, updated_at`

func scanMedicine(row interface{ Scan(...any) error }) (*model.Medicine, error) {
	var m model.Medicine
	var archived sql.NullString
	var created, updated string
	err := row.Scan(&m.ID, &m.Name, &m.GenericName, &m.Spec, &m.Form, &m.Route,
		&m.Category, &m.Manufacturer, &m.ImagePath, &m.Unit,
		&m.PerPackQty, &m.StockQuantity, &m.LowStockThreshold,
		&m.ExpiryWarnDays, &m.Note, &archived, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("读取药品失败: %w", err)
	}
	m.ArchivedAt = optTime(archived)
	m.CreatedAt = parseTS(created)
	m.UpdatedAt = parseTS(updated)
	return &m, nil
}

// Create 新建药品档案。库存从 0 开始，由入库推上去。
func (s *MedicineStore) Create(ctx context.Context, ex Execer, m *model.Medicine) error {
	now := clock.FormatTS(clock.NowUTC())
	res, err := pick(s.db, ex).ExecContext(ctx,
		`INSERT INTO medicine(name, generic_name, spec, form, route, category,
		   manufacturer, image_path, unit,
		   per_pack_qty, stock_quantity, low_stock_threshold, expiry_warn_days, note,
		   created_at, updated_at)
		 VALUES(?,?,?,?,?,?,?,?,?,?,0,?,?,?,?,?)`,
		m.Name, m.GenericName, m.Spec, m.Form, m.Route, m.Category,
		m.Manufacturer, m.ImagePath, m.Unit,
		m.PerPackQty, m.LowStockThreshold, m.ExpiryWarnDays, m.Note, now, now)
	if err != nil {
		return fmt.Errorf("创建药品失败: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return fmt.Errorf("获取药品 ID 失败: %w", err)
	}
	m.ID = id
	m.CreatedAt = parseTS(now)
	m.UpdatedAt = m.CreatedAt
	return nil
}

// Get 按 ID 读取（含已归档，由调用方判断）。
func (s *MedicineStore) Get(ctx context.Context, ex Execer, id int64) (*model.Medicine, error) {
	row := pick(s.db, ex).QueryRowContext(ctx,
		`SELECT `+medicineCols+` FROM medicine WHERE id = ?`, id)
	return scanMedicine(row)
}

// List 列表查询。
func (s *MedicineStore) List(ctx context.Context, ex Execer, f MedicineFilter) ([]model.Medicine, error) {
	var where []string
	var args []any
	if !f.IncludeArchived {
		where = append(where, "archived_at IS NULL")
	}
	if kw := strings.TrimSpace(f.Keyword); kw != "" {
		where = append(where, "(name LIKE ? OR generic_name LIKE ? OR spec LIKE ?)")
		like := "%" + kw + "%"
		args = append(args, like, like, like)
	}
	if f.Category != "" {
		where = append(where, "category = ?")
		args = append(args, f.Category)
	}
	if f.OnlyLowStock {
		where = append(where, "low_stock_threshold > 0 AND stock_quantity <= low_stock_threshold")
	}
	q := `SELECT ` + medicineCols + ` FROM medicine`
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	q += " ORDER BY archived_at IS NOT NULL, name COLLATE NOCASE"
	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	q += " LIMIT ?"
	args = append(args, limit)

	rows, err := pick(s.db, ex).QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("查询药品列表失败: %w", err)
	}
	defer rows.Close()

	out := make([]model.Medicine, 0, 16)
	for rows.Next() {
		m, err := scanMedicine(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *m)
	}
	return out, rows.Err()
}

// Update 更新档案字段。刻意不改 stock_quantity —— 库存只能由批次变动推动。
func (s *MedicineStore) Update(ctx context.Context, ex Execer, m *model.Medicine) error {
	res, err := pick(s.db, ex).ExecContext(ctx,
		`UPDATE medicine SET name=?, generic_name=?, spec=?, form=?, route=?, category=?,
		   manufacturer=?, image_path=?, unit=?, per_pack_qty=?, low_stock_threshold=?,
		   expiry_warn_days=?, note=?, updated_at=?
		 WHERE id = ?`,
		m.Name, m.GenericName, m.Spec, m.Form, m.Route, m.Category,
		m.Manufacturer, m.ImagePath, m.Unit,
		m.PerPackQty, m.LowStockThreshold, m.ExpiryWarnDays, m.Note,
		ts(clock.NowUTC()), m.ID)
	if err != nil {
		return fmt.Errorf("更新药品失败: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Archive 归档（软删除）。批次与历史记录保留，可恢复。
func (s *MedicineStore) Archive(ctx context.Context, ex Execer, id int64, archived bool) error {
	var archivedAt any
	if archived {
		archivedAt = ts(clock.NowUTC())
	}
	res, err := pick(s.db, ex).ExecContext(ctx,
		`UPDATE medicine SET archived_at = ?, updated_at = ? WHERE id = ?`,
		archivedAt, ts(clock.NowUTC()), id)
	if err != nil {
		return fmt.Errorf("归档药品失败: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// RecalcStock 按批次重算物化库存。
//
// 必须在批次变动的同一个事务里调用：stock_quantity 是冗余字段，
// 唯一目的是让列表页不用每次聚合批次表。
func (s *MedicineStore) RecalcStock(ctx context.Context, ex Execer, id int64) (float64, error) {
	row := pick(s.db, ex).QueryRowContext(ctx,
		`SELECT COALESCE(SUM(quantity_remaining), 0) FROM batch WHERE medicine_id = ?`, id)
	var total float64
	if err := row.Scan(&total); err != nil {
		return 0, fmt.Errorf("汇总库存失败: %w", err)
	}
	if total < 0 {
		total = 0
	}
	_, err := pick(s.db, ex).ExecContext(ctx,
		`UPDATE medicine SET stock_quantity = ?, updated_at = ? WHERE id = ?`,
		total, ts(clock.NowUTC()), id)
	if err != nil {
		return 0, fmt.Errorf("更新库存汇总失败: %w", err)
	}
	return total, nil
}
