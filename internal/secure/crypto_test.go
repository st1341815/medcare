package secure

import (
	"strings"
	"testing"
)

func TestEncryptDecryptRoundTrip(t *testing.T) {
	key := DeriveKey("test-session-key")
	plain := `{"host":"smtp.example.com","password":"p@ssw0rd 中文"}`

	enc, err := Encrypt(key, plain)
	if err != nil {
		t.Fatalf("加密失败: %v", err)
	}
	if strings.Contains(enc, "smtp") || strings.Contains(enc, "p@ss") {
		t.Error("密文里泄露了明文片段")
	}

	got, err := Decrypt(key, enc)
	if err != nil {
		t.Fatalf("解密失败: %v", err)
	}
	if got != plain {
		t.Errorf("解密结果 = %q, 期望 %q", got, plain)
	}
}

func TestEncryptUsesRandomNonce(t *testing.T) {
	key := DeriveKey("k")
	a, _ := Encrypt(key, "same")
	b, _ := Encrypt(key, "same")
	if a == b {
		t.Error("两次加密结果相同，nonce 没有随机化")
	}
}

func TestDecryptWithWrongKeyFails(t *testing.T) {
	enc, _ := Encrypt(DeriveKey("key-a"), "secret")
	if _, err := Decrypt(DeriveKey("key-b"), enc); err == nil {
		t.Error("错误密钥不应解密成功")
	}
}

func TestDecryptEmpty(t *testing.T) {
	got, err := Decrypt(DeriveKey("k"), "")
	if err != nil {
		t.Fatalf("空密文不应报错: %v", err)
	}
	if got != "" {
		t.Errorf("空密文应返回空串，实际 %q", got)
	}
}

func TestEncryptRejectsBadKeyLength(t *testing.T) {
	if _, err := Encrypt([]byte("short"), "x"); err == nil {
		t.Error("非 32 字节密钥应被拒绝")
	}
}

func TestDeriveKeyIsStableAndDistinct(t *testing.T) {
	a := DeriveKey("same")
	b := DeriveKey("same")
	c := DeriveKey("other")
	if string(a) != string(b) {
		t.Error("同一口令派生结果不一致")
	}
	if string(a) == string(c) {
		t.Error("不同口令派生出了相同密钥")
	}
	if len(a) != 32 {
		t.Errorf("密钥长度 = %d, 期望 32", len(a))
	}
}
