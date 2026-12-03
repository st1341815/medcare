package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Signer 签发/校验无状态会话令牌（HMAC-SHA256）。
//
// 为什么不用 JWT：这里只需要「一个用户名 + 一个过期时间」，
// 自签的 `base64(payload).base64(hmac)` 更短、更少解析、没有 alg 混淆风险。
type Signer struct{ key []byte }

func NewSigner(key []byte) *Signer { return &Signer{key: key} }

// Issue 生成令牌，payload 形如 `admin|1735689600`。
func (s *Signer) Issue(sub string, ttl time.Duration) string {
	exp := time.Now().Add(ttl).Unix()
	payload := fmt.Sprintf("%s|%d", sub, exp)
	p := base64.RawURLEncoding.EncodeToString([]byte(payload))
	return p + "." + s.sign(p)
}

// Verify 校验签名与过期时间，返回 subject。
func (s *Signer) Verify(token string) (string, bool) {
	parts := strings.Split(token, ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", false
	}
	if subtle.ConstantTimeCompare([]byte(s.sign(parts[0])), []byte(parts[1])) != 1 {
		return "", false
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return "", false
	}
	sub, expStr, ok := strings.Cut(string(raw), "|")
	if !ok || sub == "" {
		return "", false
	}
	exp, err := strconv.ParseInt(expStr, 10, 64)
	if err != nil || time.Now().Unix() > exp {
		return "", false
	}
	return sub, true
}

func (s *Signer) sign(payload string) string {
	mac := hmac.New(sha256.New, s.key)
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}
