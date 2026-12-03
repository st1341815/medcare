package service

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"medcare/internal/store"
)

// openSQLiteForTest 直接打开一个裸 SQLite 文件（sqlite 驱动已由 db 包注册）。
func openSQLiteForTest(path string) (*sql.DB, error) {
	return sql.Open("sqlite", "file:"+path)
}

// 快照创建 → 数据被改 → 恢复 → 数据回到快照状态。
func TestBackupCreateAndRestore(t *testing.T) {
	d := openTestDB(t)
	ctx := context.Background()
	med := seedMedicine(t, d, "阿司匹林")

	b := NewBackup(d, t.TempDir())
	f, err := b.Create(ctx)
	if err != nil {
		t.Fatalf("创建备份失败: %v", err)
	}
	if f.Size <= 0 {
		t.Errorf("备份大小 = %d", f.Size)
	}
	if !strings.HasSuffix(f.Name, ".db") {
		t.Errorf("备份名 = %q", f.Name)
	}

	// 改数据：归档药品
	ms := store.NewMedicineStore(d)
	if err := ms.Archive(ctx, nil, med.ID, true); err != nil {
		t.Fatalf("归档失败: %v", err)
	}
	got, _ := ms.Get(ctx, nil, med.ID)
	if !got.Archived() {
		t.Fatal("前置条件失败：药品应已归档")
	}

	// 恢复
	if err := b.Restore(ctx, f.Name); err != nil {
		t.Fatalf("恢复失败: %v", err)
	}

	restored, err := ms.Get(ctx, nil, med.ID)
	if err != nil {
		t.Fatalf("恢复后读取药品失败: %v", err)
	}
	if restored.Archived() {
		t.Error("恢复后药品应回到未归档状态")
	}
	if restored.Name != "阿司匹林" {
		t.Errorf("恢复后药品名 = %q", restored.Name)
	}
}

// 列表按时间倒序，且能正确删除。
func TestBackupListAndDelete(t *testing.T) {
	d := openTestDB(t)
	ctx := context.Background()
	b := NewBackup(d, t.TempDir())

	f1, err := b.Create(ctx)
	if err != nil {
		t.Fatalf("第一次备份失败: %v", err)
	}
	list, err := b.List()
	if err != nil {
		t.Fatalf("列表失败: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("备份数 = %d, 期望 1", len(list))
	}

	if err := b.Delete(f1.Name); err != nil {
		t.Fatalf("删除失败: %v", err)
	}
	list2, _ := b.List()
	if len(list2) != 0 {
		t.Errorf("删除后备份数 = %d, 期望 0", len(list2))
	}
}

// 路径穿越必须被挡住。
func TestBackupPathTraversal(t *testing.T) {
	d := openTestDB(t)
	b := NewBackup(d, t.TempDir())

	for _, name := range []string{"../etc/passwd", "a/b.db", "", ".", "x.txt"} {
		if _, err := b.Path(name); err == nil {
			t.Errorf("非法文件名 %q 应被拒绝", name)
		}
	}
}

// 恢复一个不存在的备份应报错，且不影响现有数据。
func TestRestoreMissingBackup(t *testing.T) {
	d := openTestDB(t)
	ctx := context.Background()
	med := seedMedicine(t, d, "布洛芬")
	b := NewBackup(d, t.TempDir())

	if err := b.Restore(ctx, "nope.db"); err == nil {
		t.Fatal("恢复不存在的备份应报错")
	}

	// 数据应完好
	ms := store.NewMedicineStore(d)
	if _, err := ms.Get(ctx, nil, med.ID); err != nil {
		t.Errorf("恢复失败后数据不应受影响: %v", err)
	}
}

// 恢复一个版本不兼容的库应被拒绝。
func TestRestoreRejectsWrongVersion(t *testing.T) {
	d := openTestDB(t)
	ctx := context.Background()
	dir := t.TempDir()
	b := NewBackup(d, dir)

	// 造一个 schema_version=99 的假备份
	fake := filepath.Join(b.Dir, "fake.db")
	if err := os.MkdirAll(b.Dir, 0o755); err != nil {
		t.Fatalf("建目录失败: %v", err)
	}
	f, err := os.Create(fake)
	if err != nil {
		t.Fatalf("建文件失败: %v", err)
	}
	f.Close()

	// 用一个临时库写入错误的版本号
	tmp, err := openSQLiteForTest(fake)
	if err != nil {
		t.Fatalf("打开临时库失败: %v", err)
	}
	if _, err := tmp.Exec(`CREATE TABLE schema_version(version INTEGER NOT NULL, applied_at TEXT NOT NULL)`); err != nil {
		t.Fatalf("建表失败: %v", err)
	}
	if _, err := tmp.Exec(`INSERT INTO schema_version VALUES(99, '2026-01-01')`); err != nil {
		t.Fatalf("写版本失败: %v", err)
	}
	tmp.Close()

	if err := b.Restore(ctx, "fake.db"); err == nil {
		t.Error("版本不兼容的备份应被拒绝")
	} else if !strings.Contains(err.Error(), "版本") {
		t.Errorf("错误信息应提到版本，实际: %v", err)
	}
}
