package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"

	"medcare/internal/clock"
	"medcare/internal/model"
	"medcare/internal/secure"
)

// AppKeyPrefix 是生成密钥的固定前缀，方便在日志和配置里一眼认出这是什么。
const AppKeyPrefix = "mck_"

// AppKeyStore 管理安卓客户端的接入密钥。
//
// 存储策略：
//   - key_hash：sha256，校验时比对用，永不解密
//   - key_enc ：AES-GCM 密文，设置页「查看密钥」时解密
//
// 两者并存是为了同时满足「能被再次查看」和「库里不留裸明文」。
// 加密密钥从 session_key 派生（secure.AppKeyKey），所以库被拖走也解不开
// —— 除非连 setting 表里的 session_key 一起被拿走。
type AppKeyStore struct {
	db  *sql.DB
	key []byte // 32 字节 AES-256
}

func NewAppKeyStore(db *sql.DB, cipherKey []byte) *AppKeyStore {
	return &AppKeyStore{db: db, key: cipherKey}
}

// HashAppKey 计算密钥哈希。校验时也算一次哈希再比对，不在库里存裸明文。
func HashAppKey(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

// GenerateAppKey 生成一把新密钥，返回明文与前缀。
func GenerateAppKey() (key, prefix string, err error) {
	buf := make([]byte, 16)
	if _, err = rand.Read(buf); err != nil {
		return "", "", fmt.Errorf("生成随机密钥失败: %w", err)
	}
	key = AppKeyPrefix + hex.EncodeToString(buf)
	prefix = key[:len(AppKeyPrefix)+8]
	return key, prefix, nil
}

// AccessInfo 是一次校验请求带上的客户端信息。
type AccessInfo struct {
	IP     string // 客户端真实 IP（由 bridge 从 X-Forwarded-For 还原）
	UA     string // User-Agent
	Client string // 客户端自报的名字，如 "Pixel 7 · Android 14"
}

const appKeyCols = `id, name, key_hash, key_enc, prefix, created_at,
	first_used_at, last_used_at, access_count, last_ip, last_ua, last_client, revoked_at`

func scanAppKey(row interface{ Scan(...any) error }) (*model.AppKey, error) {
	var k model.AppKey
	var created string
	var firstUsed, lastUsed, revoked sql.NullString
	err := row.Scan(&k.ID, &k.Name, &k.KeyHash, &k.KeyEnc, &k.Prefix, &created,
		&firstUsed, &lastUsed, &k.AccessCount, &k.LastIP, &k.LastUA, &k.LastClient, &revoked)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("读取 App 密钥失败: %w", err)
	}
	k.CreatedAt = parseTS(created)
	k.FirstUsedAt = optTime(firstUsed)
	k.LastUsedAt = optTime(lastUsed)
	k.RevokedAt = optTime(revoked)
	return &k, nil
}

// Create 写入一把新密钥：哈希用于校验，密文用于查看。
func (s *AppKeyStore) Create(ctx context.Context, ex Execer, name, key string) (*model.AppKey, error) {
	now := clock.FormatTS(clock.NowUTC())
	prefix := key
	if len(prefix) > len(AppKeyPrefix)+8 {
		prefix = prefix[:len(AppKeyPrefix)+8]
	}
	enc, err := secure.Encrypt(s.key, key)
	if err != nil {
		return nil, fmt.Errorf("加密 App 密钥失败: %w", err)
	}
	res, err := pick(s.db, ex).ExecContext(ctx,
		`INSERT INTO app_key(name, key_hash, key_enc, prefix, created_at) VALUES(?,?,?,?,?)`,
		name, HashAppKey(key), enc, prefix, now)
	if err != nil {
		return nil, fmt.Errorf("创建 App 密钥失败: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, fmt.Errorf("获取 App 密钥 ID 失败: %w", err)
	}
	return &model.AppKey{
		ID:        id,
		Name:      name,
		KeyHash:   HashAppKey(key),
		KeyEnc:    enc,
		Prefix:    prefix,
		CreatedAt: parseTS(now),
	}, nil
}

// List 列出密钥，默认不含已撤销的。
func (s *AppKeyStore) List(ctx context.Context, ex Execer, includeRevoked bool) ([]model.AppKey, error) {
	q := `SELECT ` + appKeyCols + ` FROM app_key`
	if !includeRevoked {
		q += " WHERE revoked_at IS NULL"
	}
	q += " ORDER BY revoked_at IS NOT NULL, id DESC"
	rows, err := pick(s.db, ex).QueryContext(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("查询 App 密钥失败: %w", err)
	}
	defer rows.Close()

	out := make([]model.AppKey, 0, 4)
	for rows.Next() {
		k, err := scanAppKey(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *k)
	}
	return out, rows.Err()
}

// Get 按 ID 取一把密钥。
func (s *AppKeyStore) Get(ctx context.Context, ex Execer, id int64) (*model.AppKey, error) {
	row := pick(s.db, ex).QueryRowContext(ctx,
		`SELECT `+appKeyCols+` FROM app_key WHERE id = ?`, id)
	return scanAppKey(row)
}

// Reveal 解密出明文。只有在这里才会把明文交出去（供设置页查看）。
func (s *AppKeyStore) Reveal(ctx context.Context, ex Execer, id int64) (string, error) {
	k, err := s.Get(ctx, ex, id)
	if err != nil {
		return "", err
	}
	if k.KeyEnc == "" {
		return "", errors.New("这把密钥是旧版本生成的，没有保存可查看的副本，请重新生成")
	}
	plain, err := secure.Decrypt(s.key, k.KeyEnc)
	if err != nil {
		return "", fmt.Errorf("解密 App 密钥失败: %w", err)
	}
	return plain, nil
}

// Rename 给密钥改名（用于区分不同设备）。
func (s *AppKeyStore) Rename(ctx context.Context, ex Execer, id int64, name string) error {
	res, err := pick(s.db, ex).ExecContext(ctx,
		`UPDATE app_key SET name = ? WHERE id = ? AND revoked_at IS NULL`, name, id)
	if err != nil {
		return fmt.Errorf("重命名 App 密钥失败: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Revoke 撤销一把密钥。已经撤销过的视为成功（幂等）。
func (s *AppKeyStore) Revoke(ctx context.Context, ex Execer, id int64) error {
	res, err := pick(s.db, ex).ExecContext(ctx,
		`UPDATE app_key SET revoked_at = ? WHERE id = ? AND revoked_at IS NULL`,
		ts(clock.NowUTC()), id)
	if err != nil {
		return fmt.Errorf("撤销 App 密钥失败: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		var exists int
		if err := pick(s.db, ex).QueryRowContext(ctx,
			`SELECT count(*) FROM app_key WHERE id = ?`, id).Scan(&exists); err != nil {
			return fmt.Errorf("检查 App 密钥失败: %w", err)
		}
		if exists == 0 {
			return ErrNotFound
		}
	}
	return nil
}

// FindByKey 按明文查一把仍然有效的密钥。找不到返回 ErrNotFound。
func (s *AppKeyStore) FindByKey(ctx context.Context, ex Execer, key string) (*model.AppKey, error) {
	if key == "" {
		return nil, ErrNotFound
	}
	row := pick(s.db, ex).QueryRowContext(ctx,
		`SELECT `+appKeyCols+` FROM app_key WHERE key_hash = ? AND revoked_at IS NULL`,
		HashAppKey(key))
	return scanAppKey(row)
}

// RecordAccess 记一次成功接入：累加次数、更新首末时间与客户端信息。
//
// 失败不影响校验结果，调用方可以忽略错误 —— 统计信息丢了不该拦人打卡。
func (s *AppKeyStore) RecordAccess(ctx context.Context, ex Execer, id int64, info AccessInfo) error {
	now := ts(clock.NowUTC())
	_, err := pick(s.db, ex).ExecContext(ctx,
		`UPDATE app_key SET
			last_used_at  = ?,
			first_used_at = COALESCE(first_used_at, ?),
			access_count  = access_count + 1,
			last_ip       = CASE WHEN ? <> '' THEN ? ELSE last_ip END,
			last_ua       = CASE WHEN ? <> '' THEN ? ELSE last_ua END,
			last_client   = CASE WHEN ? <> '' THEN ? ELSE last_client END
		WHERE id = ?`,
		now, now,
		info.IP, info.IP,
		info.UA, info.UA,
		info.Client, info.Client,
		id)
	if err != nil {
		return fmt.Errorf("记录 App 密钥访问失败: %w", err)
	}
	return nil
}
