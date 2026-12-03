package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"medcare/internal/clock"
	"medcare/internal/model"
)

// LocationStore 用药地点存取。
type LocationStore struct{ db *sql.DB }

func NewLocationStore(db *sql.DB) *LocationStore { return &LocationStore{db: db} }

const locationCols = `id, name, kind, address, archived_at, created_at, updated_at`

func scanLocation(row interface{ Scan(...any) error }) (*model.Location, error) {
	var l model.Location
	var archived sql.NullString
	var created, updated string
	err := row.Scan(&l.ID, &l.Name, &l.Kind, &l.Address, &archived, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("读取地点失败: %w", err)
	}
	l.ArchivedAt = optTime(archived)
	l.CreatedAt = parseTS(created)
	l.UpdatedAt = parseTS(updated)
	return &l, nil
}

func (s *LocationStore) Create(ctx context.Context, ex Execer, l *model.Location) error {
	now := clock.FormatTS(clock.NowUTC())
	res, err := pick(s.db, ex).ExecContext(ctx,
		`INSERT INTO location(name, kind, address, created_at, updated_at) VALUES(?,?,?,?,?)`,
		l.Name, l.Kind, l.Address, now, now)
	if err != nil {
		return fmt.Errorf("创建地点失败: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return fmt.Errorf("获取地点 ID 失败: %w", err)
	}
	l.ID = id
	l.CreatedAt = parseTS(now)
	l.UpdatedAt = l.CreatedAt
	return nil
}

func (s *LocationStore) Get(ctx context.Context, ex Execer, id int64) (*model.Location, error) {
	row := pick(s.db, ex).QueryRowContext(ctx, `SELECT `+locationCols+` FROM location WHERE id = ?`, id)
	return scanLocation(row)
}

func (s *LocationStore) List(ctx context.Context, ex Execer, includeArchived bool) ([]model.Location, error) {
	q := `SELECT ` + locationCols + ` FROM location`
	if !includeArchived {
		q += " WHERE archived_at IS NULL"
	}
	q += " ORDER BY archived_at IS NOT NULL, id"
	rows, err := pick(s.db, ex).QueryContext(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("查询地点失败: %w", err)
	}
	defer rows.Close()

	out := make([]model.Location, 0, 8)
	for rows.Next() {
		l, err := scanLocation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *l)
	}
	return out, rows.Err()
}

func (s *LocationStore) Update(ctx context.Context, ex Execer, l *model.Location) error {
	res, err := pick(s.db, ex).ExecContext(ctx,
		`UPDATE location SET name = ?, kind = ?, address = ?, updated_at = ? WHERE id = ?`,
		l.Name, l.Kind, l.Address, ts(clock.NowUTC()), l.ID)
	if err != nil {
		return fmt.Errorf("更新地点失败: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *LocationStore) Archive(ctx context.Context, ex Execer, id int64, archived bool) error {
	var archivedAt any
	if archived {
		archivedAt = ts(clock.NowUTC())
	}
	res, err := pick(s.db, ex).ExecContext(ctx,
		`UPDATE location SET archived_at = ?, updated_at = ? WHERE id = ?`,
		archivedAt, ts(clock.NowUTC()), id)
	if err != nil {
		return fmt.Errorf("归档地点失败: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
