package config

import (
	"flag"
	"os"
	"strconv"
)

// Config 是进程级配置。来源优先级：命令行 flag > 环境变量 > 默认值。
type Config struct {
	Port             int
	DataDir          string
	WebDir           string
	RateLimit        int
	ResetPassword    bool
	NewPassword      string
	InitUsername     string
	DisableScheduler bool

	// 飞牛 fnOS 统一网关集成（仅 fpk 安装时启用）。
	// 启用后额外监听一个 Unix socket，飞牛网关把已验证的浏览器会话转发进来，
	// 并注入 X-Trim-Userid / X-Trim-Username 头 —— 此时无需应用自己的登录页。
	FnOSApp       bool
	GatewaySocket string
	GatewayPrefix string
}

// Load 解析 flag 与环境变量。
func Load() Config {
	c := Config{}
	flag.IntVar(&c.Port, "port", envInt("PORT", 8913), "监听端口；0 表示不监听 TCP，只走飞牛网关 socket")
	flag.StringVar(&c.DataDir, "data-dir", envStr("DATA_DIR", "./data"), "数据目录（数据库与备份）")
	flag.StringVar(&c.WebDir, "web-dir", envStr("WEB_DIR", "./web/dist"), "前端静态目录")
	flag.IntVar(&c.RateLimit, "rate-limit", envInt("RATE_LIMIT", 60), "公开接口每分钟限流，0 表示不限")
	flag.BoolVar(&c.ResetPassword, "reset-password", false, "重置管理员密码后退出")
	flag.StringVar(&c.NewPassword, "new-password", "", "配合 -reset-password 指定新密码（留空则随机生成并打印）")
	flag.StringVar(&c.InitUsername, "init-username", envStr("INIT_USERNAME", "admin"), "首次启动时创建的账号名")
	flag.BoolVar(&c.DisableScheduler, "disable-scheduler", false, "关闭后台定时任务（调试用）")
	flag.BoolVar(&c.FnOSApp, "fnos-app", false, "以飞牛统一网关应用模式运行（额外监听 Unix socket）")
	flag.StringVar(&c.GatewaySocket, "gateway-socket", "", "飞牛网关 Unix socket 路径（仅 -fnos-app）")
	flag.StringVar(&c.GatewayPrefix, "gateway-prefix", "/app/medcare-lite", "飞牛网关路径前缀（仅 -fnos-app）")
	flag.Parse()
	return c
}

func envStr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func envInt(key string, def int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}
