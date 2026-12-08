// Package httpapi 是 HTTP 边界层：路由、中间件、编解码。
// 业务逻辑一律下沉到 domain/ 与 service/，这里只做参数解析与响应。
package httpapi

import (
	"database/sql"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"medcare/internal/auth"
	"medcare/internal/ocr"
	"medcare/internal/service"
	"medcare/internal/store"
)

// Deps 是所有 handler 需要的依赖，由 main 装配。
type Deps struct {
	DB        *sql.DB
	Version   string
	WebDir    string
	Accounts  *store.AccountStore
	Medicines *store.MedicineStore
	Batches   *store.BatchStore
	Movements *store.MovementStore
	Events    *store.EventStore
	Plans     *store.PlanStore
	Stock     *service.Stock
	EventSvc  *service.Event
	PlanSvc   *service.Plan
	Dashboard *service.Dashboard
	Notify    *service.Notify
	Stats     *service.Stats
	Backup    *service.Backup
	Logs      *store.LogStore
	Locations      *store.LocationStore
	MedicineImages *service.MedicineImages
	Prescriptions  *service.Prescription
	OCR            *ocr.Engine
	System         *service.System
	Signer         *auth.Signer
	AppKeys        *store.AppKeyStore
	Settings       *store.SettingStore
}

// Server 持有依赖与进程内状态（登录限流）。
type Server struct {
	Deps
	limiter *loginLimiter
}

// New 组装路由与中间件。
func New(d Deps) http.Handler {
	s := &Server{Deps: d, limiter: newLoginLimiter()}
	mux := http.NewServeMux()

	// 系统（无需登录：健康检查要给探针用）
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/version", s.handleVersion)

	// 认证
	mux.HandleFunc("POST /api/auth/login", s.handleLogin)
	mux.HandleFunc("POST /api/auth/logout", s.handleLogout)
	mux.HandleFunc("GET /api/auth/me", s.requireAuth(s.handleMe))
	mux.HandleFunc("POST /api/auth/password", s.requireAuth(s.handleChangePassword))

	// 药品
	mux.HandleFunc("GET /api/medicines", s.requireAuth(s.handleListMedicines))
	mux.HandleFunc("POST /api/medicines", s.requireAuth(s.handleCreateMedicine))
	mux.HandleFunc("GET /api/medicines/{id}", s.requireAuth(s.handleGetMedicine))
	mux.HandleFunc("PUT /api/medicines/{id}", s.requireAuth(s.handleUpdateMedicine))
	mux.HandleFunc("DELETE /api/medicines/{id}", s.requireAuth(s.handleArchiveMedicine))
	mux.HandleFunc("POST /api/medicines/{id}/restore", s.requireAuth(s.handleRestoreMedicine))
	mux.HandleFunc("GET /api/medicines/{id}/batches", s.requireAuth(s.handleListBatches))
	mux.HandleFunc("GET /api/medicines/{id}/movements", s.requireAuth(s.handleListMovements))

	// 库存操作
	mux.HandleFunc("POST /api/medicines/{id}/stock-in", s.requireAuth(s.handleStockIn))
	mux.HandleFunc("POST /api/medicines/{id}/stock-out", s.requireAuth(s.handleStockOut))
	mux.HandleFunc("POST /api/medicines/{id}/adjust", s.requireAuth(s.handleAdjustStock))
	mux.HandleFunc("POST /api/medicines/{id}/stocktake", s.requireAuth(s.handleStocktake))

	// 看板与日历
	mux.HandleFunc("GET /api/dashboard", s.requireAuth(s.handleDashboard))
	mux.HandleFunc("GET /api/calendar", s.requireAuth(s.handleCalendar))

	// 用药计划
	mux.HandleFunc("GET /api/plans", s.requireAuth(s.handleListPlans))
	mux.HandleFunc("POST /api/plans", s.requireAuth(s.handleCreatePlan))
	mux.HandleFunc("GET /api/plans/{id}", s.requireAuth(s.handleGetPlan))
	mux.HandleFunc("PUT /api/plans/{id}", s.requireAuth(s.handleUpdatePlan))
	mux.HandleFunc("GET /api/plans/{id}/preview", s.requireAuth(s.handlePreviewPlan))
	mux.HandleFunc("POST /api/plans/{id}/pause", s.requireAuth(s.handlePausePlan))
	mux.HandleFunc("POST /api/plans/{id}/resume", s.requireAuth(s.handleResumePlan))
	mux.HandleFunc("POST /api/plans/{id}/end", s.requireAuth(s.handleEndPlan))

	// 用药事件
	mux.HandleFunc("GET /api/events", s.requireAuth(s.handleListEvents))
	mux.HandleFunc("POST /api/events/{id}/complete", s.requireAuth(s.handleCompleteEvent))
	mux.HandleFunc("POST /api/events/{id}/undo", s.requireAuth(s.handleUndoEvent))
	mux.HandleFunc("POST /api/events/{id}/skip", s.requireAuth(s.handleSkipEvent))
	mux.HandleFunc("POST /api/events/{id}/miss", s.requireAuth(s.handleMissEvent))
	mux.HandleFunc("POST /api/events/{id}/snooze", s.requireAuth(s.handleSnoozeEvent))

	// 通知渠道与站内消息
	mux.HandleFunc("GET /api/channels", s.requireAuth(s.handleListChannels))
	mux.HandleFunc("POST /api/channels", s.requireAuth(s.handleCreateChannel))
	mux.HandleFunc("PUT /api/channels/{id}", s.requireAuth(s.handleUpdateChannel))
	mux.HandleFunc("DELETE /api/channels/{id}", s.requireAuth(s.handleDeleteChannel))
	mux.HandleFunc("POST /api/channels/{id}/test", s.requireAuth(s.handleTestChannel))
	mux.HandleFunc("GET /api/inbox", s.requireAuth(s.handleListInbox))
	mux.HandleFunc("GET /api/inbox/unread-count", s.requireAuth(s.handleUnreadCount))
	mux.HandleFunc("POST /api/inbox/{id}/read", s.requireAuth(s.handleReadInbox))
	mux.HandleFunc("POST /api/inbox/read-all", s.requireAuth(s.handleReadAllInbox))
	mux.HandleFunc("GET /api/deliveries", s.requireAuth(s.handleListDeliveries))

	// 批次与流水的编辑/删除
	mux.HandleFunc("PUT /api/medicines/{id}/batches/{batchId}", s.requireAuth(s.handleUpdateBatch))
	mux.HandleFunc("DELETE /api/medicines/{id}/batches/{batchId}", s.requireAuth(s.handleDeleteBatch))
	mux.HandleFunc("DELETE /api/medicines/{id}/movements/{movementId}", s.requireAuth(s.handleDeleteMovement))

	// 药品拍照识别（本地 OCR）
	mux.HandleFunc("POST /api/medicines/ocr", s.requireAuth(s.handleOCRMedicine))

	// 药品图片
	mux.HandleFunc("POST /api/medicines/{id}/image", s.requireAuth(s.handleUploadMedicineImage))
	mux.HandleFunc("DELETE /api/medicines/{id}/image", s.requireAuth(s.handleDeleteMedicineImage))
	mux.HandleFunc("GET /api/medicines/{id}/image", s.requireAuth(s.handleGetMedicineImage))

	// 处方（只有新增与作废，没有编辑与删除）
	mux.HandleFunc("GET /api/prescriptions", s.requireAuth(s.handleListPrescriptions))
	mux.HandleFunc("POST /api/prescriptions", s.requireAuth(s.handleCreatePrescription))
	mux.HandleFunc("GET /api/prescriptions/{id}", s.requireAuth(s.handleGetPrescription))
	mux.HandleFunc("POST /api/prescriptions/{id}/void", s.requireAuth(s.handleVoidPrescription))
	mux.HandleFunc("POST /api/prescriptions/ocr", s.requireAuth(s.handleOCRPrescription))

	// 地点
	mux.HandleFunc("GET /api/locations", s.requireAuth(s.handleListLocations))
	mux.HandleFunc("POST /api/locations", s.requireAuth(s.handleCreateLocation))
	mux.HandleFunc("PUT /api/locations/{id}", s.requireAuth(s.handleUpdateLocation))
	mux.HandleFunc("DELETE /api/locations/{id}", s.requireAuth(s.handleArchiveLocation))
	mux.HandleFunc("POST /api/locations/{id}/restore", s.requireAuth(s.handleArchiveLocation))

	// 统计与日志
	mux.HandleFunc("GET /api/stats/overview", s.requireAuth(s.handleStatsOverview))
	mux.HandleFunc("GET /api/stats/trend", s.requireAuth(s.handleStatsTrend))
	mux.HandleFunc("GET /api/stats/breakdown", s.requireAuth(s.handleStatsBreakdown))
	mux.HandleFunc("GET /api/stats/stock", s.requireAuth(s.handleStatsStock))
	mux.HandleFunc("GET /api/logs", s.requireAuth(s.handleListLogs))
	mux.HandleFunc("GET /api/logs/facets", s.requireAuth(s.handleLogFacets))
	mux.HandleFunc("POST /api/logs/clear", s.requireAuth(s.handleClearLogs))

	// 系统维护
	mux.HandleFunc("POST /api/system/reset", s.requireAuth(s.handleResetSystem))

	// 偏好开关（补录等）：白名单键，默认值由后端下发
	mux.HandleFunc("GET /api/settings/prefs", s.requireAuth(s.handleGetPrefs))
	mux.HandleFunc("PUT /api/settings/prefs", s.requireAuth(s.handlePutPrefs))

	// App 接入密钥（安卓客户端用它换 token）
	mux.HandleFunc("GET /api/app-keys", s.requireAuth(s.handleListAppKeys))
	mux.HandleFunc("POST /api/app-keys", s.requireAuth(s.handleCreateAppKey))
	mux.HandleFunc("GET /api/app-keys/{id}/reveal", s.requireAuth(s.handleRevealAppKey))
	mux.HandleFunc("PUT /api/app-keys/{id}", s.requireAuth(s.handleRenameAppKey))
	mux.HandleFunc("DELETE /api/app-keys/{id}", s.requireAuth(s.handleRevokeAppKey))
	// verify 不要求登录：它本身就是「用密钥证明身份」，靠限流防爆破
	mux.HandleFunc("POST /api/app-keys/verify", s.handleVerifyAppKey)

	// 备份
	mux.HandleFunc("GET /api/backups", s.requireAuth(s.handleListBackups))

	// 备份 → 对象存储
	mux.HandleFunc("GET /api/backups/s3/config", s.requireAuth(s.handleGetS3Config))
	mux.HandleFunc("PUT /api/backups/s3/config", s.requireAuth(s.handleSaveS3Config))
	mux.HandleFunc("POST /api/backups/s3/test", s.requireAuth(s.handleTestS3))
	mux.HandleFunc("GET /api/backups/s3/list", s.requireAuth(s.handleListRemoteBackups))
	mux.HandleFunc("POST /api/backups/s3/upload", s.requireAuth(s.handleUploadBackupS3))
	mux.HandleFunc("POST /api/backups/s3/restore", s.requireAuth(s.handleRestoreFromS3))

	// 备份 → 定时
	mux.HandleFunc("GET /api/backups/schedule", s.requireAuth(s.handleGetSchedule))
	mux.HandleFunc("PUT /api/backups/schedule", s.requireAuth(s.handleSaveSchedule))
	mux.HandleFunc("POST /api/backups/run", s.requireAuth(s.handleRunBackupNow))
	mux.HandleFunc("POST /api/backups", s.requireAuth(s.handleCreateBackup))
	mux.HandleFunc("POST /api/backups/upload", s.requireAuth(s.handleUploadBackupS3))
	mux.HandleFunc("GET /api/backups/{name}", s.requireAuth(s.handleDownloadBackup))
	mux.HandleFunc("DELETE /api/backups/{name}", s.requireAuth(s.handleDeleteBackup))
	mux.HandleFunc("POST /api/backups/{name}/restore", s.requireAuth(s.handleRestoreBackup))

	// 未实现的 API 统一返回 501 JSON，避免前端拿到 SPA 的 HTML 去 JSON.parse。
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotImplemented, "not_implemented", "该接口尚未实现: "+r.Method+" "+r.URL.Path)
	})

	// 前端 SPA
	mux.Handle("/", s.spaHandler())

	return chain(mux, recoverMW, logMW, securityHeadersMW)
}

type middleware func(http.Handler) http.Handler

func chain(h http.Handler, mws ...middleware) http.Handler {
	for i := len(mws) - 1; i >= 0; i-- {
		h = mws[i](h)
	}
	return h
}

// --- 响应 helper --------------------------------------------------------

type errBody struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if v == nil {
		return
	}
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Error("写响应失败", "err", err)
	}
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	var b errBody
	b.Error.Code = code
	b.Error.Message = msg
	writeJSON(w, status, b)
}

func writeOK(w http.ResponseWriter, v any) { writeJSON(w, http.StatusOK, v) }

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20))
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}

// --- 中间件 -------------------------------------------------------------

func recoverMW(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				slog.Error("panic 已恢复", "path", r.URL.Path, "panic", rec)
				writeError(w, http.StatusInternalServerError, "internal", "服务内部错误")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func logMW(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: 200}
		next.ServeHTTP(sw, r)
		slog.Info("http",
			"method", r.Method, "path", r.URL.Path,
			"status", sw.status, "ms", time.Since(start).Milliseconds())
	})
}

func securityHeadersMW(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		// 必须是 SAMEORIGIN 而不是 DENY：飞牛可能用 iframe 嵌入应用，
		// 而网关路径与飞牛主界面同源（同 host:port），SAMEORIGIN 放行、DENY 拒绝。
		// DENY 的表现是点开应用一片空白 / 窗口闪退。
		h.Set("X-Frame-Options", "SAMEORIGIN")
		h.Set("Referrer-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

// --- SPA ---------------------------------------------------------------

// spaHandler 提供前端静态文件；找不到文件时回落到 index.html（前端路由接管）。
func (s *Server) spaHandler() http.Handler {
	fs := http.Dir(s.WebDir)
	fileServer := http.FileServer(fs)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "不支持的方法")
			return
		}
		p := strings.TrimPrefix(filepath.Clean(r.URL.Path), string(filepath.Separator))
		if p != "" && p != "." {
			if st, err := os.Stat(filepath.Join(s.WebDir, p)); err == nil && !st.IsDir() {
				if strings.HasPrefix(r.URL.Path, "/assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				fileServer.ServeHTTP(w, r)
				return
			}
		}
		index := filepath.Join(s.WebDir, "index.html")
		if _, err := os.Stat(index); err != nil {
			writeError(w, http.StatusNotFound, "web_missing",
				"前端产物不存在，请先执行 `make web` 或指定 -web-dir")
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, index)
	})
}

// --- 系统接口 -----------------------------------------------------------

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if err := s.DB.Ping(); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"status": "unhealthy", "error": err.Error(),
		})
		return
	}
	writeOK(w, map[string]any{
		"status": "ok",
		"db":     "ok",
		"time":   time.Now().UTC().Format(time.RFC3339),
	})
}

func (s *Server) handleVersion(w http.ResponseWriter, r *http.Request) {
	writeOK(w, map[string]any{
		"name":    "medcare-lite",
		"version": s.Version,
	})
}
