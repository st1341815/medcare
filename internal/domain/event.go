package domain

import (
	"errors"
	"fmt"
	"time"

	"medcare/internal/clock"
	"medcare/internal/model"
)

// 状态机错误。HTTP 层据此映射状态码：
//
//	ErrInvalidTransition → 409
//	ErrVersionConflict   → 409
//	ErrStockShortage     → 409（可带 allow_shortage 重试）
//	ErrStockExpired      → 409
var (
	ErrInvalidTransition = errors.New("当前状态不允许该操作")
	ErrVersionConflict   = errors.New("数据已被修改，请刷新后重试")
)

// CompleteInput 是一次打卡的全部输入。
//
// Version / Note / Amount / Unit / LocationID / Now 由状态机消费；
// DeductStock / AllowShortage 由上层 service 消费（决定是否扣库存、是否容忍缺货），
// 状态机本身不碰库存 —— 这样库存扣减失败时状态机还没产生任何副作用。
type CompleteInput struct {
	Version       int
	DeductStock   bool
	AllowShortage bool
	Note          string
	Amount        *float64
	Unit          string
	LocationID    *int64
	Now           time.Time
}

// CompleteOutcome 是打卡结果。Changed=false 表示幂等命中（本来就已完成）。
type CompleteOutcome struct {
	Event   model.DoseEvent
	Changed bool
}

// ApplyComplete 计算打卡后的新事件。
//
// 规则（DESIGN 5.2）：
//  1. 已完成 → 幂等返回，Changed=false，不报错（双击不该报错，也不该重复扣库存）
//  2. 已跳过 → ErrInvalidTransition（终态）
//  3. 版本不符 → ErrVersionConflict（乐观锁）
//  4. 曾漏服后补打卡 → was_missed 保留为 true，统计里与按时完成区分
//  5. 备注为空时不覆盖已有备注（可能先经 /note 接口写过）
func ApplyComplete(ev model.DoseEvent, in CompleteInput) (CompleteOutcome, error) {
	now := in.Now
	if now.IsZero() {
		now = clock.NowUTC()
	}
	now = now.UTC()

	if ev.Status == model.EventDone {
		return CompleteOutcome{Event: ev, Changed: false}, nil
	}
	if ev.Status == model.EventSkipped {
		return CompleteOutcome{}, fmt.Errorf("%w：已跳过的事件不能打卡", ErrInvalidTransition)
	}
	if in.Version > 0 && in.Version != ev.Version {
		return CompleteOutcome{}, ErrVersionConflict
	}

	ev.WasMissed = ev.WasMissed || ev.Status == model.EventMissed
	ev.Status = model.EventDone
	ev.CompletedAt = &now
	ev.UpdatedAt = now
	ev.Version++

	if in.Note != "" {
		ev.Note = in.Note
	}
	if in.Amount != nil {
		ev.ActualAmount = in.Amount
	}
	if in.Unit != "" {
		ev.ActualUnit = in.Unit
	}
	if in.LocationID != nil {
		ev.LocationID = in.LocationID
	}
	return CompleteOutcome{Event: ev, Changed: true}, nil
}

// ApplyUndo 撤销打卡，回到待办。
//
// was_missed 刻意保留：它记录的是「历史上确实漏过」这一事实，
// 撤销只是撤回「这次点了完成」，不该抹掉漏服史。
func ApplyUndo(ev model.DoseEvent, now time.Time) (model.DoseEvent, error) {
	if ev.Status != model.EventDone {
		return ev, fmt.Errorf("%w：只有已完成的事件可以撤销", ErrInvalidTransition)
	}
	if now.IsZero() {
		now = clock.NowUTC()
	}
	now = now.UTC()

	ev.Status = model.EventPending
	ev.CompletedAt = nil
	ev.ActualAmount = nil
	ev.UpdatedAt = now
	ev.Version++
	return ev, nil
}

// ApplySkip 明确跳过本次用药（如医嘱停药一天）。
func ApplySkip(ev model.DoseEvent, reason string, now time.Time) (model.DoseEvent, error) {
	if ev.Status == model.EventSkipped {
		return ev, fmt.Errorf("%w：已经跳过", ErrInvalidTransition)
	}
	if ev.Status == model.EventDone {
		return ev, fmt.Errorf("%w：已完成的记录不能改成跳过，请先撤销", ErrInvalidTransition)
	}
	if now.IsZero() {
		now = clock.NowUTC()
	}
	now = now.UTC()

	ev.Status = model.EventSkipped
	ev.UpdatedAt = now
	ev.Version++
	if reason != "" {
		ev.Note = reason
	}
	return ev, nil
}

// ApplyMiss 手动标记漏服。日终结算（00:10）也走这里。
func ApplyMiss(ev model.DoseEvent, now time.Time) (model.DoseEvent, error) {
	if ev.Status != model.EventPending {
		return ev, fmt.Errorf("%w：只有待办事件可以标记漏服", ErrInvalidTransition)
	}
	if now.IsZero() {
		now = clock.NowUTC()
	}
	now = now.UTC()

	ev.Status = model.EventMissed
	ev.WasMissed = true
	ev.UpdatedAt = now
	ev.Version++
	return ev, nil
}

// ApplySnooze 稍后提醒：把待办时刻后移。
//
// local_date 刻意不改：它表示「这条用药本来属于哪一天」。
// 若 23:50 的药稍后到次日 00:10，它仍归属前一天，
// 否则统计里会凭空多出一次漏服、少掉一次用药。
func ApplySnooze(ev model.DoseEvent, until time.Time, now time.Time) (model.DoseEvent, error) {
	if ev.Status != model.EventPending {
		return ev, fmt.Errorf("%w：只有待办事件可以稍后提醒", ErrInvalidTransition)
	}
	if until.IsZero() {
		return ev, fmt.Errorf("稍后提醒需要目标时间")
	}
	if !until.After(ev.ScheduledAt) {
		return ev, fmt.Errorf("稍后提醒的目标时间必须晚于原计划时间")
	}
	if now.IsZero() {
		now = clock.NowUTC()
	}
	now = now.UTC()

	ev.ScheduledAt = until.UTC()
	ev.UpdatedAt = now
	ev.Version++
	return ev, nil
}

// IsFinal 报告该状态是否终态（不再有待办动作）。
func IsFinal(status string) bool {
	return status == model.EventSkipped
}

// IsActionable 报告该事件是否还能被打卡（pending / missed）。
func IsActionable(status string) bool {
	return status == model.EventPending || status == model.EventMissed
}
