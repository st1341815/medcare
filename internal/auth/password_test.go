package auth

import "testing"

func TestHashAndVerify(t *testing.T) {
	h, err := Hash("correct-horse")
	if err != nil {
		t.Fatalf("Hash 失败: %v", err)
	}
	if !Verify("correct-horse", h) {
		t.Error("正确密码校验失败")
	}
	if Verify("wrong-password", h) {
		t.Error("错误密码竟然校验通过")
	}
}

func TestHashRejectsShortPassword(t *testing.T) {
	if _, err := Hash("12345"); err == nil {
		t.Error("5 位密码应被拒绝")
	}
}

func TestHashUsesUniqueSalt(t *testing.T) {
	h1, _ := Hash("same-password")
	h2, _ := Hash("same-password")
	if h1 == h2 {
		t.Error("相同密码产生相同密文，说明盐没有随机化")
	}
	if !Verify("same-password", h1) || !Verify("same-password", h2) {
		t.Error("加盐后的密文无法校验")
	}
}

func TestVerifyRejectsMalformed(t *testing.T) {
	bad := []string{
		"",
		"plaintext",
		"pbkdf2_sha256$abc$xx$yy",  // 迭代数非数字
		"pbkdf2_sha256$600000$xx",  // 段数不足
		"md5$600000$xx$yy",         // 算法不符
		"pbkdf2_sha256$600000$!!!$!!!", // base64 非法
	}
	for _, b := range bad {
		if Verify("anything", b) {
			t.Errorf("畸形密文 %q 不应校验通过", b)
		}
	}
}

func TestRandomPassword(t *testing.T) {
	p, err := RandomPassword(16)
	if err != nil {
		t.Fatalf("RandomPassword 失败: %v", err)
	}
	if len(p) != 16 {
		t.Errorf("长度 = %d, 期望 16", len(p))
	}
	for _, r := range p {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '2' && r <= '9')) {
			t.Errorf("密码含非预期字符 %q（应排除易混淆字符 0/o/1/l/I）", r)
		}
	}
	p2, _ := RandomPassword(16)
	if p == p2 {
		t.Error("两次生成相同密码")
	}
}
