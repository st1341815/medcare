# MedCare Lite · 设计规格

单人自托管用药管理。从 `TechFunWay/medcare`（v0.4.0, 39.5k 行）重写，保留领域设计与算法细节，砍掉多人与 AI。

- 定位：一台 NAS、一个用户、一本用药本
- 部署目标：fnOS 应用包 / Docker / 裸二进制，x86 + arm64
- 文档地位：本文件是**唯一事实源**。代码与本文冲突时，改代码或改本文，不允许两者并存。

---

## 1. 目标与非目标

### 做

| 能力 | 说明 |
|---|---|
| 药品档案 | 名称/通用名/规格/剂型/给药途径/分类/单位/每包装含量 |
| 批次库存 | 批次号、剩余量、效期、供应商、入库来源；FEFO 扣减 |
| 库存流水 | 入库/出库/盘点/调整/丢弃，带 `quantity_after` 快照，7 天内可改 |
| 用药计划 | 每天 / 每 N 天 / 每周指定星期 / 每 N 小时 / 自定义日期，一条计划多时间点，可设疗程 |
| 今日看板 | 早/中/下/晚/夜分组，逾期置顶，一键打卡/撤销/跳过/稍后 |
| 提醒 | 提前 / 到点 / 逾期三级；站内 + SMTP + 钉钉/飞书 Webhook；90 秒合并；指数退避 |
| 统计 | 完成率、漏服、连续无漏服天数、趋势、日历热力图、按药品/时段分布 |
| 地点 | 居家/诊所/医院/药房/其他，计划绑定，单次可临时改 |
| 运维 | 单账号登录、改密码、备份/恢复、操作日志、`-reset-password` CLI |

### 不做（明确放弃，不要中途加回来）

- ❌ 多人协作：无 book / member / invite / 权限矩阵 / 角色。**单账号单租户**
- ❌ AI：无处方识别、无 OCR、无模型配置
- ❌ 图片库：不做病历/检查报告归档
- ❌ 多用药本切换
- ❌ 匿名统计上报（这是自托管健康数据，零外联）

---

## 2. 技术选型（与原项目的差异）

| 层 | 原项目 | 本项目 | 理由 |
|---|---|---|---|
| SQLite 驱动 | `mattn/go-sqlite3`（CGO） | **`modernc.org/sqlite`（纯 Go）** | 原项目 Dockerfile 要 `apk add gcc musl-dev`、`CGO_ENABLED=1`，跨架构靠 QEMU/buildx。改纯 Go 后 `GOARCH=arm64` 一条命令交叉编译，CI 与打包成本归零。已验证 `CGO_ENABLED=0` 跑通 |
| 路由 | Gin | **标准库 `net/http` ServeMux**（Go 1.22+ 方法+通配符路由） | 45 条路由不值得一个框架。零依赖、`http.Handler` 原生可测 |
| 数据访问 | GORM + AutoMigrate | **`database/sql` + 手写 SQL + 显式 `schema.sql`** | GORM 的 AutoMigrate 不删列不删表（原项目遗留 3 张死表），软删除隐式加 `deleted_at` 过滤。手写 SQL 让事务边界与查询计划都可见 |
| 应用框架 | smallgo（同仓库自带的 auth/user/sysconfig/backup/audit/stats/update） | **自建 ~600 行** | 单人版不需要用户管理/注册审核/统计上报。自建比裁剪别人的框架便宜 |
| 认证 | JWT header + 多用户 | **单账号 + HttpOnly Cookie Session** | 单人自托管，cookie 更安全（免 XSS 取 token），也免掉前端 token 管理 |
| 前端 | Vue3 + TS + Vite + Pinia + Tailwind，46 组件 | 同栈保留，页面砍到 12 个 | 设计系统（5 配色 × 亮暗、44px 触控、禁原生弹窗）是资产，直接复用思路 |
| 时区 | 固定 Asia/Shanghai，存 UTC | **同** | 用药提醒跨时区是伪需求；但存储统一 UTC，展示统一北京时间 |

**依赖总数目标：≤ 3 个直接依赖**（`modernc.org/sqlite` 唯一必需）。

---

## 3. 目录结构

```
medcare-lite/
├── cmd/medcare/main.go          # 入口：flag 解析、db、scheduler、http server、优雅退出
├── internal/
│   ├── config/config.go         # flag + env，端口/数据目录/限流
│   ├── clock/clock.go           # 时区、LocalDate、NowUTC（唯一时间来源）
│   ├── db/
│   │   ├── schema.sql           # 全量 DDL，embed
│   │   └── db.go                # Open(WAL/busy_timeout/foreign_keys) + Migrate
│   ├── model/model.go           # 纯结构体，无 ORM tag
│   ├── store/                   # 手写 SQL repository，一个聚合一个文件
│   │   ├── medicine.go batch.go plan.go event.go stats.go setting.go
│   ├── domain/                  # 纯函数，无 IO —— 全部可单测
│   │   ├── recurrence.go        # 排程展开
│   │   ├── event.go             # 状态机 + 乐观锁
│   │   ├── stock.go             # FEFO 扣减/回滚（纯计算，IO 由 store 做）
│   │   └── stats.go             # 口径计算
│   ├── notify/                  # 渠道、job worker、退避
│   ├── auth/                    # 密码哈希、session
│   └── httpapi/                 # router.go + handler_*.go + middleware.go
├── web/                         # Vue3 + TS + Vite
├── deploy/                      # Dockerfile, compose, fnpack/
├── scripts/                     # build.sh, smoke.sh
└── docs/                        # 本文件
```

**关键分层约束**：`domain/` 不 import `store/`、不 import `database/sql`。所有算法都是纯函数，输入结构体输出结构体。这是原项目最大的教训 —— 它的 `expandPlan` 绑在 `Plan` 模型和 `utils.Atoi` 上，导致只能靠 HTTP 层测。

---

## 4. 数据模型

14 张表。全部时间戳 `TEXT`（RFC3339 UTC），日期 `TEXT`（`YYYY-MM-DD` 北京时间）。

| 表 | 关键字段 | 说明 |
|---|---|---|
| `account` | id 恒 = 1, username, password_hash, must_change_password | 单账号，`CHECK (id = 1)` |
| `setting` | key, value | SMTP/通用配置，替代原项目 sysconfig |
| `medicine` | name, spec, form, route, unit, per_pack_qty, stock_quantity, low_stock_threshold, expiry_warn_days, archived_at | `stock_quantity` 是批次汇总的物化值，由事务内重算保证一致 |
| `batch` | medicine_id, batch_no, quantity_remaining, expiry_date, supplier, source | 效期空串 = 无有效期 |
| `stock_movement` | medicine_id, batch_id, event_id, type, quantity_delta, quantity_after, entry_source | `quantity_after` 是事后快照，用于对账 |
| `stock_allocation` | event_id, batch_id, movement_id, quantity | 一次打卡可能跨多批次，撤销靠它精确回滚 |
| `location` | name, kind, address, archived_at | kind: home/clinic/hospital/pharmacy/other |
| `plan` | medicine_id, dose_amount, dose_unit, frequency_type, interval_days, interval_hours, weekdays, times, custom_schedule, anchor_date, start_date, end_date, start_at, location_id, status, notifications_enabled, type | `times` = `"09:00,18:00"`，`weekdays` = `"1,3,5"`（1=周一…7=周日） |
| `dose_event` | plan_id, medicine_id, local_date, scheduled_at, status, was_missed, completed_at, actual_amount, actual_unit, location_id, note, version | **`UNIQUE(plan_id, scheduled_at)`** 幂等；`version` 乐观锁 |
| `plan_adjustment` | plan_id, event_id, scope, before_json, after_json, reason | 改前改后都留，历史不覆盖 |
| `channel` | type, name, config_encrypted, enabled | type: smtp/dingtalk/feishu/webhook；配置 AES-GCM 加密 |
| `notification_job` | kind, event_id, channel_id, run_at, status, attempts, next_retry_at, dedupe_key UNIQUE, payload_json | `dedupe_key` 保证不重复投递 |
| `notification_attempt` | job_id, channel_id, ok, error, created_at | 每次投递留痕，可查可重试 |
| `inbox` | kind, title, body, read_at | 站内消息 |
| `operation_log` | entity, entity_id, action, detail_json | 变更史，单人版就是「我自己的操作记录」 |

**状态枚举**（字符串常量，与 DB 值一致）：

```
plan.status   : active | paused | ended | completed | archived
event.status  : pending | done | skipped | missed
freq_type     : daily | every_n_days | weekly | interval_hours | custom_dates
movement.type : in | out | adjust | stocktake | discard
job.status    : pending | sending | sent | failed | canceled
```

**索引**（必须显式建，原项目靠 GORM 隐式索引）：

```sql
CREATE INDEX idx_event_date      ON dose_event(local_date, status);
CREATE INDEX idx_event_plan      ON dose_event(plan_id, scheduled_at);
CREATE INDEX idx_event_pending   ON dose_event(status, scheduled_at) WHERE status='pending';
CREATE INDEX idx_batch_medicine  ON batch(medicine_id, expiry_date);
CREATE INDEX idx_movement_med    ON stock_movement(medicine_id, created_at DESC);
CREATE INDEX idx_job_due         ON notification_job(status, run_at);
```

---

## 5. 算法规格（三块核心，必须精确复刻）

### 5.1 排程展开 `domain.ExpandPlan`

签名（纯函数，无 IO）：

```go
type ExpandInput struct {
    FrequencyType string
    Times         []string   // "HH:MM"
    IntervalDays  int
    IntervalHours int
    Weekdays      []int      // 1..7
    CustomSchedule []ScheduleDay // {Date, Times}
    AnchorDate    string     // 每 N 天的锚点，空则用 StartDate
    StartDate     string
    EndDate       string
    StartAt       *time.Time // interval_hours 的锚点（UTC）
    Limit         int        // 默认 2000
}
func ExpandPlan(in ExpandInput, fromDate, toDate string, loc *time.Location) ([]time.Time, error)
```

规则：

1. `from = max(fromDate, StartDate)`，`to = min(toDate, EndDate)`；`to < from` 返回空切片（不是 nil）。
2. `daily`：区间内每天 × 每个时间点。
3. `every_n_days`：`(d - anchor) / 24h` 必须是 `interval_days` 的整数倍且 ≥ 0；`anchor` 取 `AnchorDate`，空则 `StartDate`。**用日期差而非取模日期序数**，否则锚点漂移。
4. `weekly`：`Weekday()` 为 0（周日）时映射成 7，再查 `weekdays` 集合。
5. `interval_hours`：从 `StartAt` 起按步长推进；若 `StartAt < from`，用 `ceil((from - StartAt) / step)` 直接跳到区间内（**不要循环推进**，否则跨年计划会跑几十万次）。
6. `custom_dates`：只取落在区间内的日期，按各自的 `Times` 展开。
7. 时间点解析失败（非 `HH:MM`）→ **跳过该时间点，不报错**（原项目行为，避免一条脏数据炸掉整个看板）。
8. 末尾：按时间升序排序 → 去重相邻重复 → 截断到 `Limit`。
9. 输出的 `time.Time` 一律 `.UTC()`；构造时用 `loc`（Asia/Shanghai）。

**测试要求**：表驱动，至少覆盖 ①每天×多时间点 ②每 N 天锚点对齐 ③每周含周日 ④每 N 小时跨天 ⑤EndDate 截断 ⑥脏时间点跳过 ⑦去重 ⑧Limit 截断。

### 5.2 事件状态机 `domain`

```
                 ┌─────────── undo ───────────┐
                 ↓                            │
  pending ──complete──► done ─────────────────┘
     │
     ├──skip──► skipped  （终态，complete 返回 ErrInvalidTransition）
     ├──miss──► missed ──complete──► done（was_missed 置 1，用于统计区分）
     └──snooze─► pending（scheduled_at 后移，不改 local_date）
```

规则：

1. **幂等**：`complete` 一个已 `done` 的事件 → 返回成功且不做任何副作用（不重复扣库存）。
2. **非法转移**：`skipped → done` 返回 `ErrInvalidTransition`。
3. **乐观锁**：请求带 `version`，与库里不符返回 `ErrVersionConflict`（409）。单人版理论上无并发，但双击/双标签页会撞，必须留。
4. **`was_missed`**：曾漏服后又补打卡的，`done` 但不计入「按时完成」，统计单独口径。
5. **撤销** `undo`：`done → pending`，按 `stock_allocation` 逐条恢复批次余量，删 allocation，写一条 `type=in` 的流水（`reason=撤销用药`）。**必须事务内完成**。
6. **扣库存可关**：`complete` 可带 `deduct_stock=false`（如「药已停但记录一下」）。
7. **库存不足**：默认返回 `ErrStockShortage` 且不落库；带 `allow_shortage=true` 才允许部分扣减（`shortage > 0` 记入流水备注）。

### 5.3 FEFO 扣减 `domain` + 事务

```
输入: batches(按 expiry_date ASC, 空效期排最后), required, today
输出: takes [{batchID, qty, remainingAfter}], total, shortage
```

规则：

1. **过期批次不参与**：`expiry_date != '' && expiry_date < today` → 计入 `expired`，跳过。
2. 若 `available == 0 && expired > 0` → 返回 `ErrStockExpired`（「库存都过期了」，不是「没库存」）。
3. 逐批 `take = min(remaining_qty, still_required)`，累减。
4. `total = required - still_required`，`shortage = still_required`。
5. 一次完成**只写一条** `stock_movement`（`type=out`, `delta=-total`），避免列表里看着像重复扣；按批次写 N 条 `stock_allocation`。
6. `quantity_after = medicine.stock_quantity - total`，**下限 0**（防御历史脏数据）。
7. 全程在 `BEGIN IMMEDIATE` 事务内；SQLite 单写者，用 `busy_timeout` 排队而不是重试。

### 5.4 统计口径 `domain.Stats`

```go
completion_rate = done / (done + skipped + missed)   // pending 不进分母
on_time_rate    = done && !was_missed / (done + missed)
missed_days     = 有 missed 事件的 local_date 去重计数
clean_streak    = 从 to 往前数，连续没有 missed 且至少有一天有事件的天数
```

**口径必须随接口一起下发**（`definitions` 字段），页面上能解释每个数字怎么来的。这是原项目做得对的地方，保留。

---

## 6. API 面（45 条，无 bookId 前缀）

```
认证     POST /api/auth/login      POST /api/auth/logout     GET /api/auth/me
         POST /api/auth/password   GET  /api/health           GET /api/version

今日     GET  /api/dashboard?date=  GET /api/calendar?from=&to=
事件     GET  /api/events?date=     POST /api/events/{id}/complete|undo|skip|miss|snooze
         POST /api/events/{id}/note POST /api/events/{id}/location
         POST /api/events/{id}/adjust   POST /api/events/{id}/remind

药品     GET|POST /api/medicines    GET|PUT|DELETE /api/medicines/{id}
         GET  /api/medicines/{id}/batches   GET /api/medicines/{id}/movements
         POST /api/medicines/{id}/stock-in|stock-out|adjust|stocktake
         GET  /api/stock/movements    GET /api/stock/alerts

计划     GET|POST /api/plans        GET|PUT|DELETE /api/plans/{id}
         GET  /api/plans/{id}/preview   POST /api/plans/{id}/pause|resume|end

地点     GET|POST /api/locations    PUT|DELETE /api/locations/{id}

统计     GET  /api/stats/overview|trend|heatmap|breakdown|stock

通知     GET|POST /api/channels     PUT|DELETE /api/channels/{id}
         POST /api/channels/{id}/test   GET /api/inbox
         POST /api/inbox/{id}/read      POST /api/inbox/read-all

系统     GET|PUT /api/settings      POST /api/settings/smtp/test
         GET  /api/logs             GET|POST /api/backup
```

统一响应：成功直接返回资源 JSON；失败 `{"error": {"code": "...", "message": "..."}}` + 语义化 HTTP 状态码。

---

## 7. 页面清单（12 个）

| 页面 | 核心交互 |
|---|---|
| 登录 | 单账号；首次启动引导设密码 |
| 今日 | 时间分组、逾期置顶、打卡/撤销/跳过/稍后、库存角标 |
| 计划 | 列表 + 新建/编辑（频率、时间点标签式选择、未来 7 天预览） |
| 药品 | 列表（搜索/分类/低库存/临期筛选） |
| 药品详情 | 基本信息 / 库存批次 / 出入库明细 三标签 |
| 入库 | 包装数 × 每包装含量换算，批次号、效期、来源 |
| 出入库明细 | 筛选、7 天内可改、数量合计 |
| 统计 | 完成率卡 + 趋势 + 热力图 + 按药/时段分布 |
| 地点 | CRUD |
| 提醒渠道 | SMTP/Webhook 配置 + 测试发送 |
| 消息 | 站内消息列表 |
| 设置 | 改密码、备份恢复、操作日志、通用配置 |

设计系统沿用原项目原则：**禁原生 `alert/confirm/prompt`**、禁原生日期时间选择器、输入框 16px、触控区 44px、375×667 无横向滚动、亮/暗/跟随系统。

---

## 8. 实施阶段

| 阶段 | 产出 | 验收 |
|---|---|---|
| **P0** | 骨架：config / clock / db / schema / model / httpapi / main | `make build` 通过，`GET /api/health` 返回 200，`go test ./...` 绿 |
| **P1** | `domain/` 三块纯函数 + 表驱动测试 | 覆盖率 ≥ 80%，`ExpandPlan` 8 类用例全过 |
| **P2** | store 层 + 认证 + 药品/库存 API | 能建药、入库、扣减、撤销，库存数对得上 |
| **P3** | 计划 + 事件 API + 今日看板 + 日终结算 | 建计划能排出未来 7 天，打卡扣库存，改计划不伤历史 |
| **P4** | 通知：渠道 + job worker + 退避 + 合并 | 站内/邮件/webhook 都能收到，失败能重试 |
| **P5** | 统计 + 操作日志 + 备份 | 每个数字可下钻 |
| **P6** | 前端 12 页 | 手机 375px 无横滚，亮暗切换正常 |
| **P7** | 部署：Dockerfile 多架构 + fnpack + smoke.sh | `docker run` 与真机 fpk 都能起 |

---

## 9. 从原项目继承的「关键约定」

1. **端口 8913**，且 `config.go` / `app.json` / `fnpack/manifest` / 向导 四处必须一致（原项目踩过）。
2. **时区**：存储 UTC，比较 UTC，展示北京时间；`local_date` 是北京时间的日期串，**不要用 UTC 日期**（否则 00:00-08:00 的用药会错到前一天）。
3. **禁止原生弹窗**（`alert/confirm/prompt`）—— 全部用 `AppModal`。
   **但日期/时间允许原生 `input[type=date|time]`**：移动端系统级选择器比自研滚轮更好用，
   原项目「全部自研」的约束在重写时被重新评估并放宽。列表筛选、下拉选择仍用自研组件。
4. **所有金额/剂量用 `REAL`**，比较时用 `1e-6` 容差（原项目用 `0.000001`）。
5. **数据目录**：`<data-dir>/medcare.db` + `<data-dir>/backup/`，升级不迁移格式时靠 `schema_version` 表判断。
