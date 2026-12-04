// Package model 是纯数据结构，不带任何 ORM tag 或 SQL 语义。
// 枚举值以字符串常量的形式与数据库中的取值保持一致。
package model

import "time"

// 计划状态
const (
	PlanActive    = "active"
	PlanPaused    = "paused"
	PlanEnded     = "ended"
	PlanCompleted = "completed"
	PlanArchived  = "archived"
)

// 事件状态
const (
	EventPending = "pending"
	EventDone    = "done"
	EventSkipped = "skipped"
	EventMissed  = "missed"
)

// 频率类型
const (
	FreqDaily         = "daily"
	FreqEveryNDays    = "every_n_days"
	FreqWeekly        = "weekly"
	FreqIntervalHours = "interval_hours"
	FreqCustomDates   = "custom_dates"
)

// 库存变动类型
const (
	MoveIn        = "in"
	MoveOut       = "out"
	MoveAdjust    = "adjust"
	MoveStocktake = "stocktake"
	MoveDiscard   = "discard"
)

// 录入来源
const (
	SourceManual     = "manual"
	SourceCompletion = "completion"
	SourceStocktake  = "stocktake"
	SourceAdjust     = "adjust"
	SourceUndo       = "undo"
)

// 通知任务状态
const (
	JobPending  = "pending"
	JobSending  = "sending"
	JobSent     = "sent"
	JobFailed   = "failed"
	JobCanceled = "canceled"
)

// 通知类型
const (
	JobLead      = "lead"
	JobDue       = "due"
	JobOverdue   = "overdue"
	JobSummary   = "summary"
	JobLowStock  = "low_stock"
)

// Account 单账号，ID 恒为 1。
type Account struct {
	ID                 int64
	Username           string
	PasswordHash       string
	MustChangePassword bool
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// Medicine 药品档案。StockQuantity 是批次的物化汇总，只在事务内重算。
type Medicine struct {
	ID                int64
	Name              string
	GenericName       string
	Spec              string
	Form              string
	Route             string
	Category          string
	Manufacturer      string // 制药厂
	ImagePath         string // 药品图片相对路径，空表示无图
	Unit              string
	PerPackQty        float64
	StockQuantity     float64
	LowStockThreshold float64
	ExpiryWarnDays    int
	Note              string
	ArchivedAt        *time.Time
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// Archived 表示药品是否已归档（软删除）。
func (m Medicine) Archived() bool { return m.ArchivedAt != nil }

// Batch 批次。ExpiryDate 为空串表示无有效期。
type Batch struct {
	ID                int64
	MedicineID        int64
	BatchNo           string
	QuantityRemaining float64
	ExpiryDate        string
	Supplier          string
	Source            string
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// StockMovement 库存流水。QuantityAfter 是本次变动后的快照，用于对账。
type StockMovement struct {
	ID            int64
	MedicineID    int64
	BatchID       *int64
	EventID       *int64
	Type          string
	QuantityDelta float64
	QuantityAfter float64
	Reason        string
	EntrySource   string
	CreatedAt     time.Time
}

// StockAllocation 记录「某次打卡从哪个批次扣了多少」，撤销时据此精确回滚。
type StockAllocation struct {
	ID         int64
	EventID    int64
	BatchID    int64
	MovementID int64
	Quantity   float64
	CreatedAt  time.Time
}

// Location 用药地点。
type Location struct {
	ID         int64
	Name       string
	Kind       string
	Address    string
	ArchivedAt *time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// ScheduleDay 用于 custom_dates 频率。
type ScheduleDay struct {
	Date  string   `json:"date"`
	Times []string `json:"times"`
}

// Plan 用药计划。
type Plan struct {
	ID                   int64
	MedicineID           int64
	// PrescriptionID 非空表示这条计划由处方生成；作废处方时一并结束。
	PrescriptionID       *int64
	Title                string
	DoseAmount           float64
	DoseUnit             string
	Type                 string // oral / injection / infusion
	FrequencyType        string
	IntervalDays         int
	IntervalHours        int
	Weekdays             []int // 1=周一 … 7=周日
	Times                []string
	CustomSchedule       []ScheduleDay
	AnchorDate           string
	StartDate            string
	EndDate              string
	StartAt              *time.Time
	LocationID           *int64
	Status               string
	NotificationsEnabled bool
	Note                 string
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

// DoseEvent 一次待用药/已用药。UNIQUE(plan_id, scheduled_at) 保证幂等。
type DoseEvent struct {
	ID           int64
	PlanID       int64
	MedicineID   int64
	DoseAmount   float64 // 生成时的计划剂量快照，计划改剂量后历史事件不跟着变
	LocalDate    string
	ScheduledAt  time.Time
	Status       string
	WasMissed    bool
	CompletedAt  *time.Time
	ActualAmount *float64
	ActualUnit   string
	LocationID   *int64
	Note         string
	Version      int
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// PlanAdjustment 计划/单次调整的历史，改前改后都留。
type PlanAdjustment struct {
	ID         int64
	PlanID     int64
	EventID    *int64
	Scope      string
	BeforeJSON string
	AfterJSON  string
	Reason     string
	CreatedAt  time.Time
}

// Channel 通知渠道。ConfigEncrypted 是 AES-GCM 密文，永不明文落库。
type Channel struct {
	ID              int64
	Type            string // smtp / dingtalk / feishu / webhook
	Name            string
	ConfigEncrypted string
	Enabled         bool
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// NotificationJob 一条待投递任务。DedupeKey 唯一，保证不重复投递。
type NotificationJob struct {
	ID           int64
	Kind         string
	EventID      *int64
	ChannelID    int64
	ScheduledAt  time.Time
	RunAt        time.Time
	Status       string
	Attempts     int
	NextRetryAt  *time.Time
	DedupeKey    string
	PayloadJSON  string
	LastError    string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Inbox 站内消息。
type Inbox struct {
	ID        int64
	Kind      string
	Title     string
	Body      string
	EventID   *int64
	ReadAt    *time.Time
	CreatedAt time.Time
}

// 处方状态
const (
	PrescriptionActive  = "active"  // 进行中
	PrescriptionVoided  = "voided"  // 已作废（用户操作）
	PrescriptionExpired = "expired" // 疗程结束（系统自动）
)

// Prescription 一次开药的整体记录。
//
// 只有「新增」和「作废」两种用户操作：不提供编辑（要改就作废重建），
// 也不提供删除（历史要留）。疗程到期由系统自动转 expired。
type Prescription struct {
	ID         int64
	Title      string
	Hospital   string
	Department string
	Doctor     string
	Diagnosis  string
	StartDate  string
	EndDate    string
	Status     string
	VoidedAt   *time.Time
	// NotifiedAt 记录到期通知是否已推送，避免每天重复发。
	NotifiedAt *time.Time
	Note       string
	CreatedAt  time.Time
	UpdatedAt  time.Time
	Items      []PrescriptionItem
}

// PrescriptionItem 处方里的一种药，生成时对应一条用药计划。
type PrescriptionItem struct {
	ID             int64
	PrescriptionID int64
	MedicineID     int64
	DoseAmount     float64
	DoseUnit       string
	Type           string
	FrequencyType  string
	IntervalDays   int
	IntervalHours  int
	Weekdays       []int
	Times          []string
	Note           string
	CreatedAt      time.Time
}

// OperationLog 变更史。
type OperationLog struct {
	ID         int64
	Entity     string
	EntityID   int64
	Action     string
	DetailJSON string
	CreatedAt  time.Time
}

// AppKey 是安卓客户端的接入密钥。
//
// 明文用 AES-GCM 加密存在 KeyEnc 里（供设置页「查看」），
// 校验只用 KeyHash 比对 —— 任何时候都不会拿明文去和库里的值比。
type AppKey struct {
	ID       int64
	Name     string
	KeyHash  string
	KeyEnc   string
	Prefix   string
	CreatedAt time.Time
	// FirstUsedAt 首次使用时间；从未用过为 nil
	FirstUsedAt *time.Time
	LastUsedAt  *time.Time
	// AccessCount 累计校验成功次数
	AccessCount int
	// LastIP / LastUA / LastClient 最近一次接入的客户端信息
	LastIP     string
	LastUA     string
	LastClient string
	RevokedAt  *time.Time
}

// Revoked 表示该密钥已被撤销。
func (k AppKey) Revoked() bool { return k.RevokedAt != nil }
