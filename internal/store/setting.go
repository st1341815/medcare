package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"medcare/internal/clock"
)

// SettingStore 键值配置（会话密钥、SMTP 配置等）。
type SettingStore struct{ db *sql.DB }

func NewSettingStore(db *sql.DB) *SettingStore { return &SettingStore{db: db} }

// Get 读取配置，不存在时返回空串。
func (s *SettingStore) Get(ctx context.Context, ex Execer, key string) (string, error) {
	var v string
	err := pick(s.db, ex).QueryRowContext(ctx, `SELECT value FROM setting WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("读取配置 %s 失败: %w", key, err)
	}
	return v, nil
}

// Set 写入或覆盖配置。
func (s *SettingStore) Set(ctx context.Context, ex Execer, key, value string) error {
	_, err := pick(s.db, ex).ExecContext(ctx,
		`INSERT INTO setting(key, value, updated_at) VALUES(?,?,?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		key, value, clock.FormatTS(clock.NowUTC()))
	if err != nil {
		return fmt.Errorf("写入配置 %s 失败: %w", key, err)
	}
	return nil
}

// GetOrCreate 读取配置，不存在时用 gen 生成并落库。
// 用于会话密钥：重启后必须保持不变，否则所有人都被登出。
func (s *SettingStore) GetOrCreate(ctx context.Context, key string, gen func() (string, error)) (string, error) {
	v, err := s.Get(ctx, nil, key)
	if err != nil {
		return "", err
	}
	if v != "" {
		return v, nil
	}
	created, err := gen()
	if err != nil {
		return "", err
	}
	if err := s.Set(ctx, nil, key, created); err != nil {
		return "", err
	}
	return created, nil
}
