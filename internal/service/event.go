package service

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"medcare/internal/clock"
	"medcare/internal/domain"
	"medcare/internal/model"
	"medcare/internal/store"
)

// Event 用药事件服务：打卡、撤销、跳过、漏服、稍后提醒。
type Event struct {
	DB          *sql.DB
	Events      *store.EventStore
	Medicines   *store.MedicineStore
	Batches     *store.BatchStore
	Movements   *store.MovementStore
	Allocations *store.AllocationStore
	Plans       *store.PlanStore
	Jobs        *store.JobStore
}

func NewEvent(db *sql.DB) *Event {
	return &Event{
		DB:          db,
		Events:      store.NewEventStore(db),
		Medicines:   store.NewMedicineStore(db),
		Batches:     store.NewBatchStore(db),
		Movements:   store.NewMovementStore(db),
		Allocations: store.NewAllocationStore(db),
		Plans:       store.NewPlanStore(db),
		Jobs:        store.NewJobStore(db),
	}
}

// Complete 打卡。整个操作在一个事务里：
//
//	① 读事件 → ② 幂等短路 → ③ 算 FEFO 扣减方案（纯函数，可能直接失败）
//	→ ④ 状态机计算新状态（纯函数，可能直接失败）→ ⑤ 落库存 → ⑥ 写事件
//
// ③④ 都在任何写入之前完成，所以「库存不足」「版本冲突」不会留下半条脏数据。
func (s *Event) Complete(ctx context.Context, eventID int64, in domain.CompleteInput) (domain.CompleteOutcome, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return domain.CompleteOutcome{}, fmt.Errorf("开启事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	ev, err := s.Events.Get(ctx, tx, eventID)
	if err != nil {
		return domain.CompleteOutcome{}, err
	}

	// 幂等：已完成的事件直接返回，不重复扣库存、不改版本。
	if ev.Status == model.EventDone {
		return domain.CompleteOutcome{Event: *ev, Changed: false}, nil
	}

	// ③ 先算扣减方案
	var plan domain.DeductPlan
	deduct := in.DeductStock && ev.DoseAmount > domain.QtyEpsilon
	if deduct {
		batches, err := s.Batches.ListByMedicine(ctx, tx, ev.MedicineID, false)
		if err != nil {
			return domain.CompleteOutcome{}, err
		}
		plan, err = domain.PlanDeductFEFO(toBatchStock(batches), ev.DoseAmount, clock.Today())
		if err != nil {
			return domain.CompleteOutcome{}, err
		}
		if plan.Shortage > domain.QtyEpsilon && !in.AllowShortage {
			return domain.CompleteOutcome{}, fmt.Errorf("%w：还差 %g，可先入库或允许缺货记录",
				domain.ErrStockShortage, plan.Shortage)
		}
	}

	// ④ 状态机
	out, err := domain.ApplyComplete(*ev, in)
	if err != nil {
		return domain.CompleteOutcome{}, err
	}

	// ⑤ 落库存
	if deduct && plan.Total > domain.QtyEpsilon {
		if err := s.applyDeduct(ctx, tx, ev, plan); err != nil {
			return domain.CompleteOutcome{}, err
		}
	}

	// ⑥ 写事件
	if err := s.Events.Update(ctx, tx, &out.Event); err != nil {
		return domain.CompleteOutcome{}, err
	}
	// ⑦ 打卡后取消尚未发出的提醒：吃了就不该再响
	if out.Changed {
		if _, err := s.Jobs.CancelByEvent(ctx, tx, ev.ID); err != nil {
			return domain.CompleteOutcome{}, err
		}
		if err := store.Log(ctx, tx, "event", ev.ID, "complete",
			fmt.Sprintf(`{"deduct":%t,"was_missed":%t}`, deduct, out.Event.WasMissed)); err != nil {
			return domain.CompleteOutcome{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return domain.CompleteOutcome{}, fmt.Errorf("提交事务失败: %w", err)
	}
	return out, nil
}

// applyDeduct 按 FEFO 方案落库：批次余量、一条出库流水、每批一条分配记录。
// 一次打卡只写一条流水（跨批次合并），避免列表里看着像重复扣库存。
func (s *Event) applyDeduct(ctx context.Context, tx *sql.Tx, ev *model.DoseEvent, plan domain.DeductPlan) error {
	for _, t := range plan.Takes {
		if err := s.Batches.SetRemaining(ctx, tx, t.BatchID, t.RemainingAfter); err != nil {
			return err
		}
	}

	med, err := s.Medicines.Get(ctx, tx, ev.MedicineID)
	if err != nil {
		return err
	}
	after := med.StockQuantity - plan.Total
	if after < 0 {
		after = 0
	}
	eventID := ev.ID
	mv := &model.StockMovement{
		MedicineID:    ev.MedicineID,
		EventID:       &eventID,
		Type:          model.MoveOut,
		QuantityDelta: -plan.Total,
		QuantityAfter: after,
		Reason:        "用药完成",
		EntrySource:   model.SourceCompletion,
	}
	if err := s.Movements.Create(ctx, tx, mv); err != nil {
		return err
	}

	for _, t := range plan.Takes {
		a := &model.StockAllocation{
			EventID:    ev.ID,
			BatchID:    t.BatchID,
			MovementID: mv.ID,
			Quantity:   t.Quantity,
		}
		if err := s.Allocations.Create(ctx, tx, a); err != nil {
			return err
		}
	}

	_, err = s.Medicines.RecalcStock(ctx, tx, ev.MedicineID)
	return err
}

// Undo 撤销打卡：按分配记录把批次余量加回去，删分配，写一条回库流水。
// 打卡时若没扣库存（deduct_stock=false），这里也不动库存，只改状态。
func (s *Event) Undo(ctx context.Context, eventID int64) (model.DoseEvent, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return model.DoseEvent{}, fmt.Errorf("开启事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	ev, err := s.Events.Get(ctx, tx, eventID)
	if err != nil {
		return model.DoseEvent{}, err
	}
	allocs, err := s.Allocations.ListByEvent(ctx, tx, eventID)
	if err != nil {
		return model.DoseEvent{}, err
	}

	updated, err := domain.ApplyUndo(*ev, clock.NowUTC())
	if err != nil {
		return model.DoseEvent{}, err
	}

	var restored float64
	for _, a := range allocs {
		if err := s.Batches.AddRemaining(ctx, tx, a.BatchID, a.Quantity); err != nil {
			return model.DoseEvent{}, err
		}
		restored += a.Quantity
	}

	if restored > domain.QtyEpsilon {
		med, err := s.Medicines.Get(ctx, tx, ev.MedicineID)
		if err != nil {
			return model.DoseEvent{}, err
		}
		eventID := ev.ID
		mv := &model.StockMovement{
			MedicineID:    ev.MedicineID,
			EventID:       &eventID,
			Type:          model.MoveIn,
			QuantityDelta: restored,
			QuantityAfter: med.StockQuantity + restored,
			Reason:        "撤销用药",
			EntrySource:   model.SourceUndo,
		}
		if err := s.Movements.Create(ctx, tx, mv); err != nil {
			return model.DoseEvent{}, err
		}
		if _, err := s.Medicines.RecalcStock(ctx, tx, ev.MedicineID); err != nil {
			return model.DoseEvent{}, err
		}
	}

	if err := s.Allocations.DeleteByEvent(ctx, tx, eventID); err != nil {
		return model.DoseEvent{}, err
	}
	if err := s.Events.Update(ctx, tx, &updated); err != nil {
		return model.DoseEvent{}, err
	}
	// 撤销后重置提醒任务：事件回到待办，应该能重新收到提醒。
	// 删掉未成功的记录让 EnsureJobs 能重建；已投递成功的历史保留。
	if _, err := s.Jobs.ResetByEvent(ctx, tx, eventID); err != nil {
		return model.DoseEvent{}, err
	}
	if err := store.Log(ctx, tx, "event", eventID, "undo",
		fmt.Sprintf(`{"restored_qty":%g}`, restored)); err != nil {
		return model.DoseEvent{}, err
	}
	if err := tx.Commit(); err != nil {
		return model.DoseEvent{}, fmt.Errorf("提交事务失败: %w", err)
	}
	return updated, nil
}

// Skip 跳过本次用药。
func (s *Event) Skip(ctx context.Context, eventID int64, reason string) (model.DoseEvent, error) {
	return s.transition(ctx, eventID, func(ev model.DoseEvent) (model.DoseEvent, error) {
		return domain.ApplySkip(ev, reason, clock.NowUTC())
	})
}

// Miss 标记漏服。
func (s *Event) Miss(ctx context.Context, eventID int64) (model.DoseEvent, error) {
	return s.transition(ctx, eventID, func(ev model.DoseEvent) (model.DoseEvent, error) {
		return domain.ApplyMiss(ev, clock.NowUTC())
	})
}

// Snooze 稍后提醒。
func (s *Event) Snooze(ctx context.Context, eventID int64, until time.Time) (model.DoseEvent, error) {
	return s.transition(ctx, eventID, func(ev model.DoseEvent) (model.DoseEvent, error) {
		return domain.ApplySnooze(ev, until, clock.NowUTC())
	})
}

// transition 是所有「不改库存、只改状态」的公共实现。
func (s *Event) transition(ctx context.Context, eventID int64, fn func(model.DoseEvent) (model.DoseEvent, error)) (model.DoseEvent, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return model.DoseEvent{}, fmt.Errorf("开启事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	ev, err := s.Events.Get(ctx, tx, eventID)
	if err != nil {
		return model.DoseEvent{}, err
	}
	updated, err := fn(*ev)
	if err != nil {
		return model.DoseEvent{}, err
	}
	if err := s.Events.Update(ctx, tx, &updated); err != nil {
		return model.DoseEvent{}, err
	}
	if err := tx.Commit(); err != nil {
		return model.DoseEvent{}, fmt.Errorf("提交事务失败: %w", err)
	}
	return updated, nil
}

// ListByDate 读取某天（北京时间）的全部事件。
func (s *Event) ListByDate(ctx context.Context, localDate string) ([]model.DoseEvent, error) {
	return s.Events.ListByDate(ctx, nil, localDate)
}

// SettleMissed 日终结算：把 beforeDate 之前仍未完成的待办标记为漏服。
//
// 由调度器在每天 00:10 调用，beforeDate 传今天 —— 即处理「昨天及更早」。
// 今天的不能结算，因为还没过完。
func (s *Event) SettleMissed(ctx context.Context, beforeDate string) (int64, error) {
	return s.Events.SettleMissed(ctx, nil, beforeDate)
}

// CountPendingBefore 统计 beforeDate 之前仍未完成的数量（给结算日志用）。
func (s *Event) CountPendingBefore(ctx context.Context, beforeDate string) (int, error) {
	return s.Events.CountPendingBefore(ctx, nil, beforeDate)
}
