package db

import (
	"database/sql"
	_ "embed"
	"fmt"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"
)

//go:embed schema.sql
var schemaSQL string

// SchemaVersion 是当前 DDL 版本。改 schema.sql 时必须 +1 并在 Migrate 里加迁移分支。
//
//	v1: 初始结构
//	v2: dose_event 增加 dose_amount（打卡扣库存要用「当时的剂量」，
//	    计划改剂量后历史事件不能跟着变）
//	v3: medicine 增加 manufacturer（制药厂）与 image_path（药品图片）
//	v4: 新增 prescription / prescription_item（处方），plan 增加 prescription_id
//	v5: 新增 app_key（安卓客户端接入密钥）
//	v6: app_key 增加可解密明文与访问统计（客户端/IP/UA/次数/首末时间）
const SchemaVersion = 6

// Open 打开（必要时创建）数据库并完成迁移。
//
// 连接策略：MaxOpenConns(1)。SQLite 只有单写者，单连接把「写冲突」变成
// 「排队」，代价是读也被序列化 —— 单人场景完全够用，换来的是
// 永远不需要处理 SQLITE_BUSY。约定：事务内只能用 tx，不能再用 db。
func Open(dataDir string) (*sql.DB, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, fmt.Errorf("创建数据目录失败: %w", err)
	}
	path := filepath.Join(dataDir, "medcare.db")
	dsn := "file:" + path +
		"?_pragma=journal_mode(WAL)" +
		"&_pragma=busy_timeout(5000)" +
		"&_pragma=foreign_keys(1)" +
		"&_pragma=synchronous(NORMAL)"

	d, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("打开数据库失败: %w", err)
	}
	d.SetMaxOpenConns(1)
	d.SetMaxIdleConns(1)
	d.SetConnMaxLifetime(0)

	if err := d.Ping(); err != nil {
		d.Close()
		return nil, fmt.Errorf("连接数据库失败: %w", err)
	}
	if err := Migrate(d); err != nil {
		d.Close()
		return nil, err
	}
	return d, nil
}

// Migrate 建表或升级。SQLite 的 ALTER 能力有限，跨版本变更一律
// 「新建表 + 搬数据 + 删旧表」，不要依赖 ORM 的自动迁移。
func Migrate(d *sql.DB) error {
	var exists int
	err := d.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='table' AND name='schema_version'`).Scan(&exists)
	if err != nil {
		return fmt.Errorf("检查 schema 版本失败: %w", err)
	}

	if exists == 0 {
		if _, err := d.Exec(schemaSQL); err != nil {
			return fmt.Errorf("初始化 schema 失败: %w", err)
		}
		_, err := d.Exec(`INSERT INTO schema_version(version, applied_at) VALUES(?, datetime('now'))`, SchemaVersion)
		if err != nil {
			return fmt.Errorf("写入 schema 版本失败: %w", err)
		}
		return nil
	}

	var current int
	if err := d.QueryRow(`SELECT version FROM schema_version ORDER BY version DESC LIMIT 1`).Scan(&current); err != nil {
		return fmt.Errorf("读取 schema 版本失败: %w", err)
	}
	if current > SchemaVersion {
		return fmt.Errorf("数据库版本 %d 高于程序支持的 %d，请升级程序", current, SchemaVersion)
	}

	// 迁移按版本递增逐步执行，每一步自己一个事务。
	if current < 2 {
		if err := migrateV2(d); err != nil {
			return err
		}
		current = 2
	}
	if current < 3 {
		if err := migrateV3(d); err != nil {
			return err
		}
		current = 3
	}
	if current < 4 {
		if err := migrateV4(d); err != nil {
			return err
		}
		current = 4
	}
	if current < 5 {
		if err := migrateV5(d); err != nil {
			return err
		}
		current = 5
	}
	if current < 6 {
		if err := migrateV6(d); err != nil {
			return err
		}
		current = 6
	}

	if current != SchemaVersion {
		return fmt.Errorf("缺少从版本 %d 到 %d 的迁移", current, SchemaVersion)
	}
	return nil
}

// migrateV2 给 dose_event 补 dose_amount 列。
// 幂等：列已存在时只补版本记录，方便手工修过的库也能起来。
func migrateV2(d *sql.DB) error {
	tx, err := d.Begin()
	if err != nil {
		return fmt.Errorf("开启 v2 迁移事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var n int
	if err := tx.QueryRow(`SELECT count(*) FROM pragma_table_info('dose_event') WHERE name = 'dose_amount'`).Scan(&n); err != nil {
		return fmt.Errorf("检查 dose_amount 列失败: %w", err)
	}
	if n == 0 {
		if _, err := tx.Exec(`ALTER TABLE dose_event ADD COLUMN dose_amount REAL NOT NULL DEFAULT 0`); err != nil {
			return fmt.Errorf("v2 迁移（加 dose_amount）失败: %w", err)
		}
	}
	if _, err := tx.Exec(`INSERT INTO schema_version(version, applied_at) VALUES(2, datetime('now'))`); err != nil {
		return fmt.Errorf("记录 v2 版本失败: %w", err)
	}
	return tx.Commit()
}

// migrateV3 给 medicine 补 manufacturer / image_path 两列。
// 幂等：列已存在时只补版本记录。
func migrateV3(d *sql.DB) error {
	tx, err := d.Begin()
	if err != nil {
		return fmt.Errorf("开启 v3 迁移事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	cols := []struct {
		name string
		ddl  string
	}{
		{"manufacturer", `ALTER TABLE medicine ADD COLUMN manufacturer TEXT NOT NULL DEFAULT ''`},
		{"image_path", `ALTER TABLE medicine ADD COLUMN image_path TEXT NOT NULL DEFAULT ''`},
	}
	for _, c := range cols {
		var n int
		if err := tx.QueryRow(`SELECT count(*) FROM pragma_table_info('medicine') WHERE name = ?`, c.name).Scan(&n); err != nil {
			return fmt.Errorf("检查 medicine.%s 失败: %w", c.name, err)
		}
		if n == 0 {
			if _, err := tx.Exec(c.ddl); err != nil {
				return fmt.Errorf("v3 迁移（加 %s）失败: %w", c.name, err)
			}
		}
	}
	if _, err := tx.Exec(`INSERT INTO schema_version(version, applied_at) VALUES(3, datetime('now'))`); err != nil {
		return fmt.Errorf("记录 v3 版本失败: %w", err)
	}
	return tx.Commit()
}

// migrateV4 引入处方：建两张表，并给 plan 加 prescription_id。
//
// 新表用 IF NOT EXISTS 保证幂等；plan 的列通过 pragma_table_info 检查。
func migrateV4(d *sql.DB) error {
	tx, err := d.Begin()
	if err != nil {
		return fmt.Errorf("开启 v4 迁移事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	ddl := []string{
		`CREATE TABLE IF NOT EXISTS prescription (
			id          INTEGER PRIMARY KEY AUTOINCREMENT,
			title       TEXT    NOT NULL,
			hospital    TEXT    NOT NULL DEFAULT '',
			department  TEXT    NOT NULL DEFAULT '',
			doctor      TEXT    NOT NULL DEFAULT '',
			diagnosis   TEXT    NOT NULL DEFAULT '',
			start_date  TEXT    NOT NULL DEFAULT '',
			end_date    TEXT    NOT NULL DEFAULT '',
			status      TEXT    NOT NULL DEFAULT 'active',
			voided_at   TEXT,
			notified_at TEXT,
			note        TEXT    NOT NULL DEFAULT '',
			created_at  TEXT    NOT NULL,
			updated_at  TEXT    NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS prescription_item (
			id              INTEGER PRIMARY KEY AUTOINCREMENT,
			prescription_id INTEGER NOT NULL REFERENCES prescription(id) ON DELETE CASCADE,
			medicine_id     INTEGER NOT NULL,
			dose_amount     REAL    NOT NULL DEFAULT 0,
			dose_unit       TEXT    NOT NULL DEFAULT '',
			type            TEXT    NOT NULL DEFAULT 'oral',
			frequency_type  TEXT    NOT NULL DEFAULT 'daily',
			interval_days   INTEGER NOT NULL DEFAULT 0,
			interval_hours  INTEGER NOT NULL DEFAULT 0,
			weekdays        TEXT    NOT NULL DEFAULT '',
			times           TEXT    NOT NULL DEFAULT '',
			note            TEXT    NOT NULL DEFAULT '',
			created_at      TEXT    NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_presc_status ON prescription(status, end_date)`,
		`CREATE INDEX IF NOT EXISTS idx_presc_item   ON prescription_item(prescription_id)`,
	}
	for _, q := range ddl {
		if _, err := tx.Exec(q); err != nil {
			return fmt.Errorf("v4 迁移建表失败: %w", err)
		}
	}

	var n int
	if err := tx.QueryRow(`SELECT count(*) FROM pragma_table_info('plan') WHERE name = 'prescription_id'`).Scan(&n); err != nil {
		return fmt.Errorf("检查 plan.prescription_id 失败: %w", err)
	}
	if n == 0 {
		if _, err := tx.Exec(`ALTER TABLE plan ADD COLUMN prescription_id INTEGER`); err != nil {
			return fmt.Errorf("v4 迁移（加 prescription_id）失败: %w", err)
		}
	}
	if _, err := tx.Exec(`CREATE INDEX IF NOT EXISTS idx_plan_presc ON plan(prescription_id)`); err != nil {
		return fmt.Errorf("v4 迁移建索引失败: %w", err)
	}
	if _, err := tx.Exec(`INSERT INTO schema_version(version, applied_at) VALUES(4, datetime('now'))`); err != nil {
		return fmt.Errorf("记录 v4 版本失败: %w", err)
	}
	return tx.Commit()
}

// migrateV5 引入 App 接入密钥表。
//
// 只建表 + 索引，不动既有数据；新表用 IF NOT EXISTS 保证幂等。
func migrateV5(d *sql.DB) error {
	tx, err := d.Begin()
	if err != nil {
		return fmt.Errorf("开启 v5 迁移事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	ddl := []string{
		`CREATE TABLE IF NOT EXISTS app_key (
			id           INTEGER PRIMARY KEY AUTOINCREMENT,
			name         TEXT NOT NULL DEFAULT '',
			key_hash     TEXT NOT NULL UNIQUE,
			prefix       TEXT NOT NULL DEFAULT '',
			created_at   TEXT NOT NULL,
			last_used_at TEXT,
			revoked_at   TEXT
		)`,
		`CREATE INDEX IF NOT EXISTS idx_appkey_hash ON app_key(key_hash)`,
	}
	for _, q := range ddl {
		if _, err := tx.Exec(q); err != nil {
			return fmt.Errorf("v5 迁移建表失败: %w", err)
		}
	}
	if _, err := tx.Exec(`INSERT INTO schema_version(version, applied_at) VALUES(5, datetime('now'))`); err != nil {
		return fmt.Errorf("记录 v5 版本失败: %w", err)
	}
	return tx.Commit()
}

// migrateV6 给 app_key 补「可查看的明文」与「访问统计」。
//
// 明文用 AES-GCM 加密存 key_enc，校验仍旧只比对 key_hash；
// 加密密钥从 session_key 派生（见 secure.AppKeyKey）。
// 幂等：列已存在时只补版本记录。
func migrateV6(d *sql.DB) error {
	tx, err := d.Begin()
	if err != nil {
		return fmt.Errorf("开启 v6 迁移事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	cols := []struct{ name, ddl string }{
		{"key_enc", `ALTER TABLE app_key ADD COLUMN key_enc TEXT NOT NULL DEFAULT ''`},
		{"first_used_at", `ALTER TABLE app_key ADD COLUMN first_used_at TEXT`},
		{"access_count", `ALTER TABLE app_key ADD COLUMN access_count INTEGER NOT NULL DEFAULT 0`},
		{"last_ip", `ALTER TABLE app_key ADD COLUMN last_ip TEXT NOT NULL DEFAULT ''`},
		{"last_ua", `ALTER TABLE app_key ADD COLUMN last_ua TEXT NOT NULL DEFAULT ''`},
		{"last_client", `ALTER TABLE app_key ADD COLUMN last_client TEXT NOT NULL DEFAULT ''`},
	}
	for _, c := range cols {
		var n int
		if err := tx.QueryRow(`SELECT count(*) FROM pragma_table_info('app_key') WHERE name = ?`, c.name).Scan(&n); err != nil {
			return fmt.Errorf("检查 app_key.%s 失败: %w", c.name, err)
		}
		if n == 0 {
			if _, err := tx.Exec(c.ddl); err != nil {
				return fmt.Errorf("v6 迁移（加 %s）失败: %w", c.name, err)
			}
		}
	}
	if _, err := tx.Exec(`INSERT INTO schema_version(version, applied_at) VALUES(6, datetime('now'))`); err != nil {
		return fmt.Errorf("记录 v6 版本失败: %w", err)
	}
	return tx.Commit()
}
