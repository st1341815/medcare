package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"medcare/internal/auth"
	"medcare/internal/clock"
	"medcare/internal/model"
)

// ErrNoAccount 表示还没有初始化账号。
var ErrNoAccount = errors.New("尚未初始化账号")

// AccountStore 单账号存取。所有方法都假定 id = 1。
type AccountStore struct{ db *sql.DB }

func NewAccountStore(db *sql.DB) *AccountStore { return &AccountStore{db: db} }

// Get 读取唯一账号。
func (s *AccountStore) Get(ctx context.Context) (*model.Account, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT id, username, password_hash, must_change_password, created_at, updated_at
		   FROM account WHERE id = 1`)
	var a model.Account
	var created, updated string
	err := row.Scan(&a.ID, &a.Username, &a.PasswordHash, &a.MustChangePassword, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoAccount
	}
	if err != nil {
		return nil, fmt.Errorf("读取账号失败: %w", err)
	}
	a.CreatedAt, _ = clock.ParseTS(created)
	a.UpdatedAt, _ = clock.ParseTS(updated)
	return &a, nil
}

// Ensure 在没有任何账号时创建初始账号，返回是否真的创建了。
// 首次启动用随机密码 + must_change_password=1，逼用户登录后立即改。
func (s *AccountStore) Ensure(ctx context.Context, username, password string, mustChange bool) (bool, error) {
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM account`).Scan(&n); err != nil {
		return false, fmt.Errorf("检查账号失败: %w", err)
	}
	if n > 0 {
		return false, nil
	}
	hash, err := auth.Hash(password)
	if err != nil {
		return false, err
	}
	now := clock.FormatTS(clock.NowUTC())
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO account(id, username, password_hash, must_change_password, created_at, updated_at)
		 VALUES(1, ?, ?, ?, ?, ?)`,
		username, hash, boolToInt(mustChange), now, now)
	if err != nil {
		return false, fmt.Errorf("创建账号失败: %w", err)
	}
	return true, nil
}

// SetPassword 重置密码并清掉「必须改密」标记。
func (s *AccountStore) SetPassword(ctx context.Context, password string) error {
	hash, err := auth.Hash(password)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE account SET password_hash = ?, must_change_password = 0, updated_at = ? WHERE id = 1`,
		hash, clock.FormatTS(clock.NowUTC()))
	if err != nil {
		return fmt.Errorf("更新密码失败: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoAccount
	}
	return nil
}

// Touch 更新 updated_at，登录成功时调用。
func (s *AccountStore) Touch(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE account SET updated_at = ? WHERE id = 1`, clock.FormatTS(time.Now().UTC()))
	return err
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
