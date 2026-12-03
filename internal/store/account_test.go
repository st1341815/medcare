package store

import (
	"context"
	"errors"
	"testing"

	"medcare/internal/auth"
	"medcare/internal/db"
)

func newAccountStore(t *testing.T) *AccountStore {
	t.Helper()
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("打开测试库失败: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	return NewAccountStore(d)
}

func TestGetBeforeEnsure(t *testing.T) {
	s := newAccountStore(t)
	if _, err := s.Get(context.Background()); !errors.Is(err, ErrNoAccount) {
		t.Errorf("空库应返回 ErrNoAccount，实际 %v", err)
	}
}

func TestEnsureCreatesOnce(t *testing.T) {
	s := newAccountStore(t)
	ctx := context.Background()

	created, err := s.Ensure(ctx, "admin", "init-pass-1", true)
	if err != nil {
		t.Fatalf("Ensure 失败: %v", err)
	}
	if !created {
		t.Error("首次 Ensure 应返回 created=true")
	}

	acc, err := s.Get(ctx)
	if err != nil {
		t.Fatalf("Get 失败: %v", err)
	}
	if acc.Username != "admin" {
		t.Errorf("用户名 = %s, 期望 admin", acc.Username)
	}
	if !acc.MustChangePassword {
		t.Error("must_change_password 应为 true")
	}
	if !auth.Verify("init-pass-1", acc.PasswordHash) {
		t.Error("初始密码无法校验")
	}

	// 第二次不应覆盖
	created2, err := s.Ensure(ctx, "hacker", "other-pass", false)
	if err != nil {
		t.Fatalf("二次 Ensure 失败: %v", err)
	}
	if created2 {
		t.Error("已有账号时 Ensure 不应再创建")
	}
	acc2, _ := s.Get(ctx)
	if acc2.Username != "admin" {
		t.Errorf("账号被覆盖为 %s", acc2.Username)
	}
}

func TestSetPassword(t *testing.T) {
	s := newAccountStore(t)
	ctx := context.Background()
	if _, err := s.Ensure(ctx, "admin", "init-pass-1", true); err != nil {
		t.Fatalf("Ensure 失败: %v", err)
	}
	if err := s.SetPassword(ctx, "new-pass-2"); err != nil {
		t.Fatalf("SetPassword 失败: %v", err)
	}
	acc, _ := s.Get(ctx)
	if !auth.Verify("new-pass-2", acc.PasswordHash) {
		t.Error("新密码无法校验")
	}
	if auth.Verify("init-pass-1", acc.PasswordHash) {
		t.Error("旧密码仍然有效")
	}
	if acc.MustChangePassword {
		t.Error("重置密码后 must_change_password 应清零")
	}
}

func TestSetPasswordWithoutAccount(t *testing.T) {
	s := newAccountStore(t)
	if err := s.SetPassword(context.Background(), "new-pass-2"); !errors.Is(err, ErrNoAccount) {
		t.Errorf("无账号时应返回 ErrNoAccount，实际 %v", err)
	}
}
