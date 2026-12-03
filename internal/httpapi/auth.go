package httpapi

import (
	"context"
	"net"
	"net/http"
	"sync"
	"time"

	"medcare/internal/auth"
)

const (
	sessionCookie = "medcare_session"
	sessionTTL    = 30 * 24 * time.Hour
)

// loginLimiter 是登录失败计数器，防爆破。
// 单人自托管场景不需要分布式限流，内存 map 足够；重启清零也无所谓。
type loginLimiter struct {
	mu    sync.Mutex
	fails map[string][]time.Time
}

const (
	maxLoginFails = 10
	loginWindow   = time.Minute
)

func newLoginLimiter() *loginLimiter {
	return &loginLimiter{fails: make(map[string][]time.Time)}
}

func (l *loginLimiter) allow(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.prune(ip)
	return len(l.fails[ip]) < maxLoginFails
}

func (l *loginLimiter) fail(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.fails[ip] = append(l.fails[ip], time.Now())
}

func (l *loginLimiter) clear(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.fails, ip)
}

func (l *loginLimiter) prune(ip string) {
	cutoff := time.Now().Add(-loginWindow)
	kept := l.fails[ip][:0]
	for _, t := range l.fails[ip] {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) == 0 {
		delete(l.fails, ip)
		return
	}
	l.fails[ip] = kept
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// requireAuth 校验身份。
//
// 两条路径：
//  1. 飞牛网关 socket 上的请求：直接信任网关注入的 X-Trim-Username（飞牛已认证过浏览器会话）
//  2. 其他请求：校验会话 cookie（TCP 直连、调试、非飞牛环境）
func (s *Server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := fnosIdentity(r); ok {
			next(w, r)
			return
		}
		c, err := r.Cookie(sessionCookie)
		if err != nil || c.Value == "" {
			writeError(w, http.StatusUnauthorized, "unauthorized", "请先登录")
			return
		}
		if _, ok := s.Signer.Verify(c.Value); !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized", "登录已过期，请重新登录")
			return
		}
		// 首次登录必须先改密：初始密码明文写在数据目录的 initial-password.txt 里，
		// 不逼用户改掉，那个文件就一直是一把万能钥匙。
		if s.needsPasswordChange(r.Context()) && !passwordChangeAllowed(r) {
			writeError(w, http.StatusForbidden, "password_change_required",
				"首次登录需要先修改初始密码")
			return
		}
		next(w, r)
	}
}

// needsPasswordChange 报告当前账号是否被标记为「必须改密」。
// 查不到账号时不拦截（由后续接口自行报错），避免把系统锁死。
func (s *Server) needsPasswordChange(ctx context.Context) bool {
	acc, err := s.Accounts.Get(ctx)
	if err != nil {
		return false
	}
	return acc.MustChangePassword
}

// passwordChangeAllowed 是「必须改密」状态下仍然放行的接口。
//
// 只有改密本身、登出、以及读当前身份能过 —— 否则用户连改密页都进不去。
func passwordChangeAllowed(r *http.Request) bool {
	path := r.URL.Path
	switch {
	case r.Method == http.MethodPost && path == "/api/auth/password":
		return true
	case r.Method == http.MethodPost && path == "/api/auth/logout":
		return true
	case r.Method == http.MethodGet && path == "/api/auth/me":
		return true
	}
	return false
}

type loginInput struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if !s.limiter.allow(ip) {
		writeError(w, http.StatusTooManyRequests, "too_many_attempts", "登录尝试过于频繁，请稍后再试")
		return
	}

	var in loginInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "请求格式错误")
		return
	}

	acc, err := s.Accounts.Get(r.Context())
	if err != nil {
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "用户名或密码错误")
		return
	}
	if in.Username != acc.Username || !auth.Verify(in.Password, acc.PasswordHash) {
		s.limiter.fail(ip)
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "用户名或密码错误")
		return
	}
	s.limiter.clear(ip)

	token := s.Signer.Issue(acc.Username, sessionTTL)
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(sessionTTL.Seconds()),
		// 自托管常见 http 场景，不能设 Secure，否则 cookie 直接不生效
	})
	writeOK(w, map[string]any{
		"username":             acc.Username,
		"must_change_password": acc.MustChangePassword,
	})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		MaxAge:   -1,
	})
	writeOK(w, map[string]any{"ok": true})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	// 飞牛网关：身份来自 X-Trim-Username，不需要应用自己的账号
	if name, ok := fnosIdentity(r); ok {
		writeOK(w, map[string]any{
			"username":             name,
			"must_change_password": false,
			"fnos":                 true,
		})
		return
	}
	acc, err := s.Accounts.Get(r.Context())
	if err != nil {
		writeError(w, http.StatusUnauthorized, "unauthorized", "账号不存在")
		return
	}
	writeOK(w, map[string]any{
		"username":             acc.Username,
		"must_change_password": acc.MustChangePassword,
		"fnos":                 false,
	})
}

type changePasswordInput struct {
	OldPassword string `json:"old_password"`
	NewPassword string `json:"new_password"`
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	var in changePasswordInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "请求格式错误")
		return
	}
	acc, err := s.Accounts.Get(r.Context())
	if err != nil {
		writeError(w, http.StatusUnauthorized, "unauthorized", "账号不存在")
		return
	}
	if !auth.Verify(in.OldPassword, acc.PasswordHash) {
		writeError(w, http.StatusForbidden, "wrong_password", "原密码不正确")
		return
	}
	if err := s.Accounts.SetPassword(r.Context(), in.NewPassword); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_password", err.Error())
		return
	}
	// 改密后旧令牌仍然有效（同一密钥签的），但对单人场景够用；
	// 若要多端登出，改密时应轮换 session_key。
	writeOK(w, map[string]any{"ok": true})
}
