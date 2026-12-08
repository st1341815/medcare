package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"medcare/internal/auth"
	"medcare/internal/clock"
	"medcare/internal/config"
	"medcare/internal/db"
	"medcare/internal/httpapi"
	"medcare/internal/notify"
	"medcare/internal/ocr"
	"medcare/internal/scheduler"
	"medcare/internal/secure"
	"medcare/internal/service"
	"medcare/internal/store"
)

// version 由 -ldflags "-X main.version=..." 注入。
var version = "dev"

func main() {
	if err := run(); err != nil {
		slog.Error("启动失败", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg := config.Load()
	setupLogger()

	d, err := db.Open(cfg.DataDir)
	if err != nil {
		return err
	}
	defer d.Close()

	accounts := store.NewAccountStore(d)
	ctx := context.Background()

	// 运维命令：重置密码后直接退出，不启动服务。
	if cfg.ResetPassword {
		return resetPassword(ctx, accounts, cfg)
	}

	if err := ensureInitialAccount(ctx, accounts, cfg); err != nil {
		return err
	}

	// 会话密钥持久化在 setting 表：重启后不能变，否则所有人都被登出。
	settings := store.NewSettingStore(d)
	sessionKey, err := settings.GetOrCreate(ctx, "session_key", func() (string, error) {
		return auth.RandomPassword(48)
	})
	if err != nil {
		return err
	}

	stockSvc := service.NewStock(d)
	eventSvc := service.NewEvent(d)
	planSvc := service.NewPlan(d)
	dashboardSvc := service.NewDashboard(d)

	// 渠道配置加密密钥从会话密钥派生，不单独存一份秘密。
	notifySvc := service.NewNotify(d, secure.DeriveKey(sessionKey))
	if _, err := notifySvc.Channels.EnsureInApp(ctx); err != nil {
		return fmt.Errorf("初始化站内渠道失败: %w", err)
	}
	notifyWorker := notify.NewWorker(d, notifySvc.Dispatcher)

	prescriptionSvc := service.NewPrescription(d, notifySvc.Dispatcher)

	// 本地 OCR：探测失败时不阻塞启动，接口会返回「引擎不可用」
	ocrEngine := ocr.New()
	if ocrEngine.Available() {
		slog.Info("本地 OCR 引擎已就绪", "engine", ocrEngine.Describe())
	} else {
		slog.Warn("未探测到本地 OCR 引擎，药品拍照识别将不可用")
	}
	statsSvc := service.NewStats(d)
	systemSvc := service.NewSystem(d, cfg.DataDir)
	backupSvc := service.NewBackup(d, cfg.DataDir)
	logStore := store.NewLogStore(d)

	deps := httpapi.Deps{
		DB:        d,
		Version:   version,
		WebDir:    cfg.WebDir,
		Accounts:  accounts,
		Medicines: store.NewMedicineStore(d),
		Batches:   store.NewBatchStore(d),
		Movements: store.NewMovementStore(d),
		Events:    store.NewEventStore(d),
		Plans:     store.NewPlanStore(d),
		Stock:     stockSvc,
		EventSvc:  eventSvc,
		PlanSvc:   planSvc,
		Dashboard: dashboardSvc,
		Notify:    notifySvc,
		Stats:     statsSvc,
		Backup:    backupSvc,
		Logs:      logStore,
		Locations:      store.NewLocationStore(d),
		MedicineImages: service.NewMedicineImages(cfg.DataDir),
		Prescriptions:  prescriptionSvc,
		OCR:            ocrEngine,
		System:         systemSvc,
		Signer:    auth.NewSigner([]byte(sessionKey)),
		AppKeys:   store.NewAppKeyStore(d, secure.AppKeyKey(sessionKey)),
		Settings:  settings,
	}

	// 后台定时任务：每分钟补齐未来 2 天待办，每天 00:10 结算漏服。
	sched := scheduler.New()
	if !cfg.DisableScheduler {
		sched.Add(scheduler.Job{
			Name: "ensure_events", Interval: time.Minute, RunAtStart: true,
			Run: func(ctx context.Context) error {
				today := clock.Today()
				to, err := clock.AddDays(today, 2)
				if err != nil {
					return err
				}
				_, err = planSvc.EnsureEvents(ctx, today, to)
				return err
			},
		})
		sched.Add(scheduler.Job{
			Name: "settle_missed", Daily: "00:10", RunAtStart: true,
			Run: func(ctx context.Context) error {
				n, err := eventSvc.SettleMissed(ctx, clock.Today())
				if err != nil {
					return err
				}
				if n > 0 {
					slog.Info("日终结算完成", "missed", n)
				}
				return nil
			},
		})
		// 每天 00:05 检查处方疗程是否结束（在 00:10 日终结算之前）。
		// 只处理 end_date 早于今天的处方：今天到期的要等最后一天的药吃完。
		// 定时备份：每分钟检查一次「是否到了配置的时间且今天还没跑」。
		// 用轮询而不是注册固定时间点，是因为用户可以随时改时间，不必重启生效。
		sched.Add(scheduler.Job{
			Name: "backup_schedule", Interval: time.Minute, RunAtStart: true,
			Run: func(ctx context.Context) error {
				if !backupSvc.ShouldRunNow(ctx, clock.NowLocal()) {
					return nil
				}
				f, err := backupSvc.RunScheduled(ctx)
				if err != nil {
					slog.Warn("定时备份未完全成功", "err", err)
					return nil // 不返回错误，避免每分钟重试刷屏
				}
				slog.Info("定时备份完成", "file", f.Name, "size", f.Size)
				return nil
			},
		})
		sched.Add(scheduler.Job{
			Name: "prescription_expire", Daily: "00:05", RunAtStart: true,
			Run: func(ctx context.Context) error {
				handled, notified, err := prescriptionSvc.CheckExpired(ctx)
				if err != nil {
					return err
				}
				if handled > 0 {
					slog.Info("处方到期检查完成", "handled", handled, "notified", notified)
				}
				return nil
			},
		})
		sched.Add(scheduler.Job{
			Name: "notify_generate", Interval: time.Minute, RunAtStart: true,
			Run: func(ctx context.Context) error {
				if _, err := notifyWorker.EnsureJobs(ctx); err != nil {
					return err
				}
				_, err := notifyWorker.EnsureOverdue(ctx)
				return err
			},
		})
		sched.Add(scheduler.Job{
			Name: "notify_deliver", Interval: 10 * time.Second, RunAtStart: true,
			Run: func(ctx context.Context) error {
				n, err := notifyWorker.RunDue(ctx)
				if err != nil {
					return err
				}
				if n > 0 {
					slog.Info("通知投递完成", "count", n)
				}
				return nil
			},
		})
		sched.Start(context.Background())
		defer sched.Stop()
	}

	handler := httpapi.New(deps)

	errc := make(chan error, 2)

	// -port 0 表示不监听 TCP 端口，只走飞牛网关 socket。
	// 微应用（micro_app）模式下飞牛通过 Unix socket 转发，应用不需要占端口。
	var srv *http.Server
	if cfg.Port > 0 {
		srv = &http.Server{
			Addr:    fmt.Sprintf(":%d", cfg.Port),
			Handler: handler,
			// 只限读取头部，不设 WriteTimeout —— SSE 长连接需要。
			ReadHeaderTimeout: 10 * time.Second,
			IdleTimeout:       120 * time.Second,
		}
		go func() {
			slog.Info("medcare-lite 已启动",
				"addr", srv.Addr, "version", version, "data_dir", cfg.DataDir)
			if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errc <- err
			}
		}()
	} else if !cfg.FnOSApp {
		return errors.New("非网关模式必须指定 -port（大于 0）")
	} else {
		slog.Info("medcare-lite 已启动（仅网关 socket 模式）",
			"version", version, "data_dir", cfg.DataDir)
	}

	// 飞牛统一网关：额外监听一个 Unix socket。
	//
	// 网关把已验证的浏览器会话转发过来，并注入 X-Trim-Username 等身份头；
	// 这些头只有在 socket 连接上才可信（TCP 直连可以伪造），
	// 所以身份判定挂在 ConnContext 上，而不是看请求头。
	var gwSrv *http.Server
	var gwSocket string
	if cfg.FnOSApp {
		if cfg.GatewaySocket == "" {
			return errors.New("-fnos-app 需要 -gateway-socket")
		}
		_ = os.Remove(cfg.GatewaySocket)
		ln, err := net.Listen("unix", cfg.GatewaySocket)
		if err != nil {
			return fmt.Errorf("监听飞牛网关 socket 失败: %w", err)
		}
		_ = os.Chmod(cfg.GatewaySocket, 0o660)
		gwSocket = cfg.GatewaySocket

		prefix := strings.TrimSuffix(cfg.GatewayPrefix, "/")
		if prefix == "" {
			prefix = "/app/medcare-lite"
		}
		gwSrv = &http.Server{
			Handler: httpapi.StripGatewayPrefix(prefix, handler),
			ConnContext: func(ctx context.Context, c net.Conn) context.Context {
				return httpapi.WithGateway(ctx)
			},
			ReadHeaderTimeout: 10 * time.Second,
		}
		go func() {
			if err := gwSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errc <- fmt.Errorf("网关 socket 服务失败: %w", err)
			}
		}()
		slog.Info("飞牛网关已就绪", "socket", cfg.GatewaySocket, "prefix", prefix)
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)

	select {
	case err := <-errc:
		return err
	case sig := <-stop:
		slog.Info("收到退出信号，开始优雅关闭", "signal", sig.String())
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	// 关闭流程整体限时，超时直接硬退出。
	//
	// 为什么必须兜底：gwSrv.Shutdown 结束后会走到 defer 里的 d.Close()，
	// 而 sql.DB.Close 要等所有连接归还。只要有一个后台 goroutine（比如
	// 提醒任务）还捏着连接，Close 就会一直等下去 —— 进程既没退出，
	// socket 又已经被删。飞牛应用中心看到 pid 还在就不重启，
	// 表现就是「应用无法启动」，且日志里只有 not ready within 10s。
	done := make(chan struct{})
	go func() {
		defer close(done)
		if gwSrv != nil {
			_ = gwSrv.Shutdown(shutdownCtx)
			if gwSocket != "" {
				_ = os.Remove(gwSocket)
			}
		}
		if srv != nil {
			_ = srv.Shutdown(shutdownCtx)
		}
	}()

	select {
	case <-done:
		slog.Info("优雅关闭完成")
	case <-time.After(12 * time.Second):
		slog.Warn("优雅关闭超时，强制退出")
	}
	// 刻意不走 defer d.Close()：在这里等数据库连接归还可能永久阻塞，
	// 交给操作系统回收更可靠。
	os.Exit(0)
	return nil
}

// ensureInitialAccount 首次启动时创建账号，并把随机密码打印到终端。
// 自托管应用没有「注册」入口，初始密码必须让用户看得到。
//
// 同时写一份到 <data-dir>/initial-password.txt：fpk / Docker 场景下
// 进程的 stdout 常常被重定向或丢弃，用户翻不到终端输出。
func ensureInitialAccount(ctx context.Context, accounts *store.AccountStore, cfg config.Config) error {
	if _, err := accounts.Get(ctx); err == nil {
		return nil
	} else if !errors.Is(err, store.ErrNoAccount) {
		return err
	}

	password, err := auth.RandomPassword(16)
	if err != nil {
		return err
	}
	if _, err := accounts.Ensure(ctx, cfg.InitUsername, password, true); err != nil {
		return err
	}

	// 权限 0600：只有运行用户可读
	pwFile := filepath.Join(cfg.DataDir, "initial-password.txt")
	content := fmt.Sprintf(`首次启动，已创建账号

  用户名：%s
  密  码：%s

登录后请立即修改密码，并删除本文件。
忘记密码可在服务器上执行：medcare -data-dir <数据目录> -reset-password
`, cfg.InitUsername, password)
	if err := os.WriteFile(pwFile, []byte(content), 0o600); err != nil {
		slog.Warn("写入初始密码文件失败（不影响启动）", "path", pwFile, "err", err)
	}

	fmt.Printf(`
┌──────────────────────────────────────────────┐
│  首次启动，已创建账号                          │
│                                              │
│  用户名：%-34s│
│  密  码：%-34s│
│                                              │
│  登录后请立即修改密码（-reset-password 可重置） │
│  密码同时写入：%s
└──────────────────────────────────────────────┘
`, cfg.InitUsername, password, pwFile)
	return nil
}

// resetPassword 实现 `medcare -reset-password [-new-password xxx]`。
func resetPassword(ctx context.Context, accounts *store.AccountStore, cfg config.Config) error {
	password := cfg.NewPassword
	if password == "" {
		var err error
		password, err = auth.RandomPassword(16)
		if err != nil {
			return err
		}
	}
	if err := accounts.SetPassword(ctx, password); err != nil {
		if errors.Is(err, store.ErrNoAccount) {
			return errors.New("账号尚未初始化，请先正常启动一次服务")
		}
		return err
	}
	fmt.Printf("\n密码已重置\n\n  用户名：%s\n  新密码：%s\n\n", cfg.InitUsername, password)
	return nil
}

func setupLogger() {
	level := slog.LevelInfo
	if os.Getenv("ENV") == "debug" {
		level = slog.LevelDebug
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: level})))
}
