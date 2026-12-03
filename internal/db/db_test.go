package db

import "testing"

func TestMigrateCreatesAllTables(t *testing.T) {
	d, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("打开数据库失败: %v", err)
	}
	defer d.Close()

	want := []string{
		"schema_version", "account", "setting", "medicine", "batch",
		"stock_movement", "stock_allocation", "location", "plan", "dose_event",
		"plan_adjustment", "channel", "notification_job", "notification_attempt",
		"inbox", "operation_log",
	}
	for _, name := range want {
		var n int
		err := d.QueryRow(
			`SELECT count(*) FROM sqlite_master WHERE type='table' AND name=?`, name).Scan(&n)
		if err != nil {
			t.Fatalf("查询表 %s 失败: %v", name, err)
		}
		if n != 1 {
			t.Errorf("表 %s 未创建", name)
		}
	}

	var v int
	if err := d.QueryRow(`SELECT version FROM schema_version`).Scan(&v); err != nil {
		t.Fatalf("读取 schema 版本失败: %v", err)
	}
	if v != SchemaVersion {
		t.Errorf("schema 版本 = %d, 期望 %d", v, SchemaVersion)
	}
}

func TestMigrateIsIdempotent(t *testing.T) {
	dir := t.TempDir()

	d1, err := Open(dir)
	if err != nil {
		t.Fatalf("首次打开失败: %v", err)
	}
	d1.Close()

	d2, err := Open(dir)
	if err != nil {
		t.Fatalf("二次打开应幂等，实际失败: %v", err)
	}
	defer d2.Close()

	var n int
	if err := d2.QueryRow(`SELECT count(*) FROM schema_version`).Scan(&n); err != nil {
		t.Fatalf("查询版本表失败: %v", err)
	}
	if n != 1 {
		t.Errorf("schema_version 行数 = %d, 期望 1（迁移重复执行）", n)
	}
}

func TestForeignKeysEnabled(t *testing.T) {
	d, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("打开数据库失败: %v", err)
	}
	defer d.Close()

	var on int
	if err := d.QueryRow(`PRAGMA foreign_keys`).Scan(&on); err != nil {
		t.Fatalf("查询 foreign_keys 失败: %v", err)
	}
	if on != 1 {
		t.Error("foreign_keys 未开启，级联删除与引用完整性会失效")
	}
}

func TestDoseEventUniqueConstraint(t *testing.T) {
	d, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("打开数据库失败: %v", err)
	}
	defer d.Close()

	// 建最小引用链：medicine -> plan -> dose_event
	if _, err := d.Exec(`INSERT INTO medicine(id,name,created_at,updated_at) VALUES(1,'测试药','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`); err != nil {
		t.Fatalf("插入药品失败: %v", err)
	}
	if _, err := d.Exec(`INSERT INTO plan(id,medicine_id,created_at,updated_at) VALUES(1,1,'2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`); err != nil {
		t.Fatalf("插入计划失败: %v", err)
	}
	ins := `INSERT INTO dose_event(plan_id,medicine_id,local_date,scheduled_at,created_at,updated_at)
	        VALUES(1,1,'2026-01-02','2026-01-02T01:00:00Z','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`
	if _, err := d.Exec(ins); err != nil {
		t.Fatalf("首次插入事件失败: %v", err)
	}
	if _, err := d.Exec(ins); err == nil {
		t.Error("UNIQUE(plan_id, scheduled_at) 未生效，重复事件会被写入")
	}
}
