package httpapi

import (
	"context"
	"net/http"
	"strings"
)

// GatewayContextKey 标记「这个请求来自飞牛网关的 Unix socket」。
//
// 为什么必须基于连接来源而不是请求头：X-Trim-* 是网关注入的身份头，
// TCP 直连的客户端可以随手伪造。只有 Unix socket 上的请求才可信。
// 所以判定放在 http.Server.ConnContext 里做，中间件只读 context。
type GatewayContextKey struct{}

// WithGateway 由 main 在网关 socket 的 ConnContext 里调用。
func WithGateway(ctx context.Context) context.Context {
	return context.WithValue(ctx, GatewayContextKey{}, true)
}

// IsGatewayRequest 判断请求是否来自飞牛网关。
func IsGatewayRequest(r *http.Request) bool {
	return r.Context().Value(GatewayContextKey{}) == true
}

// StripGatewayPrefix 去掉网关路径前缀，但不触发重定向。
//
// 直接用 http.StripPrefix 有个坑：请求 /app/medcare-lite（无尾部斜杠）时
// 路径被裁成空串，Go 的 http.ServeMux 会把空路径 307 重定向到 "/"，
// 浏览器随即跳到飞牛首页 —— 用户看到的就是「点开应用闪退」。
//
// 这里把「恰好等于前缀」的请求直接映射到 "/"（交给 SPA），其余按前缀裁剪。
func StripGatewayPrefix(prefix string, next http.Handler) http.Handler {
	prefix = strings.TrimSuffix(prefix, "/")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		switch {
		case p == prefix || p == prefix+"/":
			clone := r.Clone(r.Context())
			clone.URL.Path = "/"
			next.ServeHTTP(w, clone)
		case strings.HasPrefix(p, prefix+"/"):
			clone := r.Clone(r.Context())
			clone.URL.Path = strings.TrimPrefix(p, prefix)
			next.ServeHTTP(w, clone)
		default:
			http.NotFound(w, r)
		}
	})
}

// fnosIdentity 从网关注入的请求头读取飞牛身份。
//
// 飞牛网关会带上：
//
//	X-Trim-Userid    数字 UID
//	X-Trim-Username  用户名
//	X-Trim-Isadmin   "true" / "false"
//
// 只要 Username 非空就认为飞牛已经完成认证 —— 单人应用不再需要自己的登录页。
func fnosIdentity(r *http.Request) (username string, ok bool) {
	if !IsGatewayRequest(r) {
		return "", false
	}
	name := r.Header.Get("X-Trim-Username")
	if name == "" {
		return "", false
	}
	return name, true
}
