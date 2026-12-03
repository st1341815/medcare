package service

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"medcare/internal/clock"
	"medcare/internal/db"
	"medcare/internal/store"
)

// Backup 数据库快照的创建、下载与恢复。
//
// 快照用 SQLite 的 VACUUM INTO：它在一个读事务里生成一致的副本，
// 不需要停服务，也不会像 cp 那样拷到写了一半的 WAL。
type Backup struct {
	DB       *sql.DB
	Dir      string
	Settings *store.SettingStore
}

func NewBackup(d *sql.DB, dataDir string) *Backup {
	return &Backup{
		DB:       d,
		Dir:      filepath.Join(dataDir, "backups"),
		Settings: store.NewSettingStore(d),
	}
}

// BackupFile 是一个快照文件。
type BackupFile struct {
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	CreatedAt string `json:"created_at"`
}

// 恢复时先按子表删除，再按父表插入，保证外键始终满足。
var (
	tablesParentFirst = []string{
		"account", "setting", "location", "medicine", "batch",
		"plan", "dose_event", "stock_movement", "stock_allocation",
		"plan_adjustment", "channel", "notification_job",
		"notification_attempt", "inbox", "operation_log", "schema_version",
	}
	tablesChildFirst = reverseStrings(tablesParentFirst)
)

func reverseStrings(in []string) []string {
	out := make([]string, len(in))
	for i := range in {
		out[i] = in[len(in)-1-i]
	}
	return out
}

// Create 生成一个快照，返回文件信息。
func (b *Backup) Create(ctx context.Context) (*BackupFile, error) {
	if err := os.MkdirAll(b.Dir, 0o755); err != nil {
		return nil, fmt.Errorf("创建备份目录失败: %w", err)
	}
	name := fmt.Sprintf("medcare-%s.db", time.Now().In(clock.Loc).Format("20060102-150405"))
	path := filepath.Join(b.Dir, name)

	// VACUUM INTO 的目标是字面量路径，用单引号转义拼接（路径由我们生成，不含用户输入）
	if _, err := b.DB.ExecContext(ctx, `VACUUM INTO '`+escapeSQL(path)+`'`); err != nil {
		return nil, fmt.Errorf("生成备份失败: %w", err)
	}
	st, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("读取备份文件失败: %w", err)
	}
	return &BackupFile{
		Name:      name,
		Size:      st.Size(),
		CreatedAt: clock.FormatTS(st.ModTime()),
	}, nil
}

// List 列出全部快照，按时间倒序。
func (b *Backup) List() ([]BackupFile, error) {
	entries, err := os.ReadDir(b.Dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []BackupFile{}, nil
		}
		return nil, fmt.Errorf("读取备份目录失败: %w", err)
	}
	out := make([]BackupFile, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".db") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, BackupFile{
			Name:      e.Name(),
			Size:      info.Size(),
			CreatedAt: clock.FormatTS(info.ModTime()),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name > out[j].Name })
	return out, nil
}

// Path 校验文件名并返回绝对路径，防路径穿越。
func (b *Backup) Path(name string) (string, error) {
	if name == "" || name != filepath.Base(name) || strings.ContainsAny(name, `/\`) {
		return "", fmt.Errorf("备份文件名无效")
	}
	if !strings.HasSuffix(name, ".db") {
		return "", fmt.Errorf("备份文件名无效")
	}
	p := filepath.Join(b.Dir, name)
	if _, err := os.Stat(p); err != nil {
		return "", fmt.Errorf("备份不存在")
	}
	return p, nil
}

// Delete 删除快照。
func (b *Backup) Delete(name string) error {
	p, err := b.Path(name)
	if err != nil {
		return err
	}
	return os.Remove(p)
}

// SaveUpload 保存上传的数据库文件为一份快照，并校验它确实可用。
func (b *Backup) SaveUpload(ctx context.Context, r io.Reader, name string) (*BackupFile, error) {
	if err := os.MkdirAll(b.Dir, 0o755); err != nil {
		return nil, fmt.Errorf("创建备份目录失败: %w", err)
	}
	safe := filepath.Base(strings.TrimSpace(name))
	if safe == "" || safe == "." || !strings.HasSuffix(safe, ".db") {
		safe = fmt.Sprintf("upload-%s.db", time.Now().In(clock.Loc).Format("20060102-150405"))
	}
	path := filepath.Join(b.Dir, safe)

	f, err := os.Create(path)
	if err != nil {
		return nil, fmt.Errorf("写入备份失败: %w", err)
	}
	if _, err := io.Copy(f, r); err != nil {
		f.Close()
		os.Remove(path)
		return nil, fmt.Errorf("写入备份失败: %w", err)
	}
	if err := f.Close(); err != nil {
		os.Remove(path)
		return nil, fmt.Errorf("写入备份失败: %w", err)
	}

	// 立刻校验，避免把坏文件存成「看起来能用」的备份
	if err := b.validate(ctx, path); err != nil {
		os.Remove(path)
		return nil, err
	}
	st, _ := os.Stat(path)
	return &BackupFile{Name: safe, Size: st.Size(), CreatedAt: clock.FormatTS(st.ModTime())}, nil
}

// validate 检查文件是不是一个版本兼容的本应用数据库。
func (b *Backup) validate(ctx context.Context, path string) error {
	probe, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		return fmt.Errorf("备份文件无法打开: %w", err)
	}
	defer probe.Close()

	var v int
	if err := probe.QueryRowContext(ctx, `SELECT MAX(version) FROM schema_version`).Scan(&v); err != nil {
		return fmt.Errorf("备份文件不是有效的用药管理数据库: %w", err)
	}
	if v != db.SchemaVersion {
		return fmt.Errorf("备份版本 %d 与当前程序支持的 %d 不一致", v, db.SchemaVersion)
	}
	return nil
}

// Restore 用快照覆盖当前数据库。
//
// 关键点：ATTACH / 事务 / DETACH 必须在**同一个连接**上完成。
// DETACH 不能放在事务里（会报 "database src is locked"），
// 所以流程是：conn → ATTACH → 事务内删+插 → commit → DETACH。
//
// 中途任何一步失败都整体回滚，不会留下半个库。
//
// 恢复后会话密钥可能来自另一个实例，当前登录会失效 —— 这是正确的，
// 用户需要重新登录。
func (b *Backup) Restore(ctx context.Context, name string) error {
	src, err := b.Path(name)
	if err != nil {
		return err
	}
	if err := b.validate(ctx, src); err != nil {
		return err
	}

	conn, err := b.DB.Conn(ctx)
	if err != nil {
		return fmt.Errorf("获取数据库连接失败: %w", err)
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, `ATTACH DATABASE '`+escapeSQL(src)+`' AS src`); err != nil {
		return fmt.Errorf("挂载备份失败: %w", err)
	}
	// 无论成功失败都要卸载，否则连接归还后下一次 ATTACH 会冲突
	defer func() {
		_, _ = conn.ExecContext(context.Background(), `DETACH DATABASE src`)
	}()

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("开启恢复事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	for _, t := range tablesChildFirst {
		if _, err := tx.ExecContext(ctx, `DELETE FROM main.`+t); err != nil {
			return fmt.Errorf("清空表 %s 失败: %w", t, err)
		}
	}
	for _, t := range tablesParentFirst {
		if _, err := tx.ExecContext(ctx, `INSERT INTO main.`+t+` SELECT * FROM src.`+t); err != nil {
			return fmt.Errorf("恢复表 %s 失败: %w", t, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("提交恢复失败: %w", err)
	}
	return nil
}

func escapeSQL(s string) string {
	return strings.ReplaceAll(s, "'", "''")
}
