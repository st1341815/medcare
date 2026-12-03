// Package service 承载事务边界：把纯函数（domain）和存储（store）拼成一次完整业务操作。
// 约定：所有会改数据的公开方法都在事务内完成，失败一律整体回滚。
package service

import (
	"context"
	"database/sql"
	"fmt"

	"medcare/internal/clock"
	"medcare/internal/domain"
	"medcare/internal/model"
	"medcare/internal/store"
)

// Stock 库存服务。
type Stock struct {
	DB          *sql.DB
	Medicines   *store.MedicineStore
	Batches     *store.BatchStore
	Movements   *store.MovementStore
	Allocations *store.AllocationStore
}

func NewStock(db *sql.DB) *Stock {
	return &Stock{
		DB:        db,
		Medicines:   store.NewMedicineStore(db),
		Batches:     store.NewBatchStore(db),
		Movements:   store.NewMovementStore(db),
		Allocations: store.NewAllocationStore(db),
	}
}

// StockInInput 入库参数。两种用法：
//
//	Packs × PerPack：入 2 盒、每盒 24 粒 → 48 粒（PerPack 为 0 时取药品档案的每包装含量）
//	Quantity：直接给总量
type StockInInput struct {
	MedicineID int64
	Packs      float64
	PerPack    float64
	Quantity   float64
	BatchNo    string
	ExpiryDate string
	Supplier   string
	Source     string
	Reason     string
}

// StockIn 入库：建批次 + 写流水 + 重算库存，一个事务。
// 返回新建批次与入库后的库存总量。
func (s *Stock) StockIn(ctx context.Context, in StockInInput) (*model.Batch, float64, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, 0, fmt.Errorf("开启事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	med, err := s.Medicines.Get(ctx, tx, in.MedicineID)
	if err != nil {
		return nil, 0, err
	}
	if med.Archived() {
		return nil, 0, fmt.Errorf("药品已归档，请先恢复")
	}

	qty := in.Quantity
	if qty <= domain.QtyEpsilon {
		per := in.PerPack
		if per <= domain.QtyEpsilon {
			per = med.PerPackQty
		}
		if in.Packs <= domain.QtyEpsilon {
			return nil, 0, fmt.Errorf("入库数量无效：请填写包装数或直接填写数量")
		}
		if per <= domain.QtyEpsilon {
			return nil, 0, fmt.Errorf("无法换算：药品档案没有「每包装含量」，请直接填写数量")
		}
		qty = in.Packs * per
	}
	if qty <= domain.QtyEpsilon {
		return nil, 0, fmt.Errorf("入库数量必须大于 0")
	}

	source := in.Source
	if source == "" {
		source = "manual"
	}
	batch := &model.Batch{
		MedicineID:        med.ID,
		BatchNo:           in.BatchNo,
		QuantityRemaining: qty,
		ExpiryDate:        in.ExpiryDate,
		Supplier:          in.Supplier,
		Source:            source,
	}
	if err := s.Batches.Create(ctx, tx, batch); err != nil {
		return nil, 0, err
	}

	newStock, err := s.Medicines.RecalcStock(ctx, tx, med.ID)
	if err != nil {
		return nil, 0, err
	}

	reason := in.Reason
	if reason == "" {
		reason = "入库"
	}
	mv := &model.StockMovement{
		MedicineID:    med.ID,
		BatchID:       &batch.ID,
		Type:          model.MoveIn,
		QuantityDelta: qty,
		QuantityAfter: newStock,
		Reason:        reason,
		EntrySource:   source,
	}
	if err := s.Movements.Create(ctx, tx, mv); err != nil {
		return nil, 0, err
	}
	if err := store.Log(ctx, tx, "medicine", med.ID, "stock_in",
		fmt.Sprintf(`{"qty":%g,"batch_id":%d,"after":%g}`, qty, batch.ID, newStock)); err != nil {
		return nil, 0, err
	}

	if err := tx.Commit(); err != nil {
		return nil, 0, fmt.Errorf("提交事务失败: %w", err)
	}
	return batch, newStock, nil
}

// StockOut 出库（丢弃/报废/外用消耗），按 FEFO 扣批次。
// allowShortage=false 时库存不足直接报错，不留半条流水。
func (s *Stock) StockOut(ctx context.Context, medicineID int64, qty float64, reason string, allowShortage bool) (float64, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("开启事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	// 先确认药品存在且未归档，避免对已删档案产生流水
	if _, err := s.Medicines.Get(ctx, tx, medicineID); err != nil {
		return 0, err
	}
	if qty <= domain.QtyEpsilon {
		return 0, fmt.Errorf("出库数量必须大于 0")
	}

	batches, err := s.Batches.ListByMedicine(ctx, tx, medicineID, false)
	if err != nil {
		return 0, err
	}
	plan, err := domain.PlanDeductFEFO(toBatchStock(batches), qty, clock.Today())
	if err != nil {
		return 0, err
	}
	if plan.Shortage > domain.QtyEpsilon && !allowShortage {
		return 0, fmt.Errorf("%w：还差 %g", domain.ErrStockShortage, plan.Shortage)
	}
	if plan.Total <= domain.QtyEpsilon {
		return 0, fmt.Errorf("%w：没有可用库存", domain.ErrStockShortage)
	}

	for _, t := range plan.Takes {
		if err := s.Batches.SetRemaining(ctx, tx, t.BatchID, t.RemainingAfter); err != nil {
			return 0, err
		}
	}
	newStock, err := s.Medicines.RecalcStock(ctx, tx, medicineID)
	if err != nil {
		return 0, err
	}
	if reason == "" {
		reason = "出库"
	}
	mv := &model.StockMovement{
		MedicineID:    medicineID,
		Type:          model.MoveOut,
		QuantityDelta: -plan.Total,
		QuantityAfter: newStock,
		Reason:        reason,
		EntrySource:   model.SourceManual,
	}
	if err := s.Movements.Create(ctx, tx, mv); err != nil {
		return 0, err
	}
	if err := store.Log(ctx, tx, "medicine", medicineID, "stock_out",
		fmt.Sprintf(`{"qty":%g,"after":%g}`, plan.Total, newStock)); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("提交事务失败: %w", err)
	}
	return newStock, nil
}

// Adjust 把库存调整到指定总量（盘亏盘盈、录入纠错）。
// 增加时新建一个「调整」批次；减少时按 FEFO 扣。
func (s *Stock) Adjust(ctx context.Context, medicineID int64, newTotal float64, reason string) (float64, error) {
	if newTotal < 0 {
		return 0, fmt.Errorf("目标库存不能为负")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("开启事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	med, err := s.Medicines.Get(ctx, tx, medicineID)
	if err != nil {
		return 0, err
	}
	delta := newTotal - med.StockQuantity

	if delta > domain.QtyEpsilon {
		b := &model.Batch{
			MedicineID:        medicineID,
			QuantityRemaining: delta,
			Source:            model.SourceAdjust,
		}
		if err := s.Batches.Create(ctx, tx, b); err != nil {
			return 0, err
		}
	} else if delta < -domain.QtyEpsilon {
		batches, err := s.Batches.ListByMedicine(ctx, tx, medicineID, false)
		if err != nil {
			return 0, err
		}
		plan, err := domain.PlanDeductFEFO(toBatchStock(batches), -delta, clock.Today())
		if err != nil {
			return 0, err
		}
		for _, t := range plan.Takes {
			if err := s.Batches.SetRemaining(ctx, tx, t.BatchID, t.RemainingAfter); err != nil {
				return 0, err
			}
		}
	}

	newStock, err := s.Medicines.RecalcStock(ctx, tx, medicineID)
	if err != nil {
		return 0, err
	}
	if reason == "" {
		reason = "库存调整"
	}
	mv := &model.StockMovement{
		MedicineID:    medicineID,
		Type:          model.MoveAdjust,
		QuantityDelta: delta,
		QuantityAfter: newStock,
		Reason:        reason,
		EntrySource:   model.SourceAdjust,
	}
	if err := s.Movements.Create(ctx, tx, mv); err != nil {
		return 0, err
	}
	if err := store.Log(ctx, tx, "medicine", medicineID, "stock_adjust",
		fmt.Sprintf(`{"delta":%g,"after":%g}`, delta, newStock)); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("提交事务失败: %w", err)
	}
	return newStock, nil
}

// StocktakeItem 盘点单行。
type StocktakeItem struct {
	BatchID   int64
	ActualQty float64
}

// Stocktake 盘点：把各批次余量设为实际清点值，差额记一条盘点流水。
func (s *Stock) Stocktake(ctx context.Context, medicineID int64, items []StocktakeItem, reason string) (float64, error) {
	if len(items) == 0 {
		return 0, fmt.Errorf("盘点明细不能为空")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("开启事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	med, err := s.Medicines.Get(ctx, tx, medicineID)
	if err != nil {
		return 0, err
	}
	before := med.StockQuantity

	for _, it := range items {
		if it.ActualQty < 0 {
			return 0, fmt.Errorf("盘点数量不能为负")
		}
		b, err := s.Batches.Get(ctx, tx, it.BatchID)
		if err != nil {
			return 0, err
		}
		if b.MedicineID != medicineID {
			return 0, fmt.Errorf("批次 %d 不属于该药品", it.BatchID)
		}
		if err := s.Batches.SetRemaining(ctx, tx, it.BatchID, it.ActualQty); err != nil {
			return 0, err
		}
	}

	newStock, err := s.Medicines.RecalcStock(ctx, tx, medicineID)
	if err != nil {
		return 0, err
	}
	if reason == "" {
		reason = "盘点"
	}
	mv := &model.StockMovement{
		MedicineID:    medicineID,
		Type:          model.MoveStocktake,
		QuantityDelta: newStock - before,
		QuantityAfter: newStock,
		Reason:        reason,
		EntrySource:   model.SourceStocktake,
	}
	if err := s.Movements.Create(ctx, tx, mv); err != nil {
		return 0, err
	}
	if err := store.Log(ctx, tx, "medicine", medicineID, "stocktake",
		fmt.Sprintf(`{"before":%g,"after":%g}`, before, newStock)); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("提交事务失败: %w", err)
	}
	return newStock, nil
}

// toBatchStock 把存储模型转成 FEFO 需要的纯数据结构。
func toBatchStock(bs []model.Batch) []domain.BatchStock {
	out := make([]domain.BatchStock, len(bs))
	for i, b := range bs {
		out[i] = domain.BatchStock{
			BatchID:    b.ID,
			ExpiryDate: b.ExpiryDate,
			Remaining:  b.QuantityRemaining,
		}
	}
	return out
}

// BatchUpdateInput 批次编辑输入。Quantity 为 nil 表示不修改数量。
type BatchUpdateInput struct {
	BatchNo    string
	ExpiryDate string
	Supplier   string
	Quantity   *float64
}

// UpdateBatch 编辑批次。改数量会同步汇总库存并记一条调整流水。
func (s *Stock) UpdateBatch(ctx context.Context, medicineID, batchID int64, in BatchUpdateInput) (*model.Batch, float64, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, 0, fmt.Errorf("开启事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	b, err := s.Batches.Get(ctx, tx, batchID)
	if err != nil {
		return nil, 0, err
	}
	if b.MedicineID != medicineID {
		return nil, 0, fmt.Errorf("批次不属于该药品")
	}

	oldQty := b.QuantityRemaining
	b.BatchNo = in.BatchNo
	b.ExpiryDate = in.ExpiryDate
	b.Supplier = in.Supplier
	qtyChanged := false
	if in.Quantity != nil {
		if *in.Quantity < 0 {
			return nil, 0, fmt.Errorf("数量不能为负")
		}
		if *in.Quantity != oldQty {
			b.QuantityRemaining = *in.Quantity
			qtyChanged = true
		}
	}
	if err := s.Batches.Update(ctx, tx, b); err != nil {
		return nil, 0, err
	}

	newStock, err := s.Medicines.RecalcStock(ctx, tx, medicineID)
	if err != nil {
		return nil, 0, err
	}

	if qtyChanged {
		delta := b.QuantityRemaining - oldQty
		mv := &model.StockMovement{
			MedicineID:    medicineID,
			BatchID:       &batchID,
			Type:          model.MoveAdjust,
			QuantityDelta: delta,
			QuantityAfter: newStock,
			Reason:        "修改批次数量",
			EntrySource:   model.SourceAdjust,
		}
		if err := s.Movements.Create(ctx, tx, mv); err != nil {
			return nil, 0, err
		}
	}
	if err := store.Log(ctx, tx, "batch", batchID, "update",
		fmt.Sprintf(`{"batch_no":%q,"qty_before":%g,"qty_after":%g}`, b.BatchNo, oldQty, b.QuantityRemaining)); err != nil {
		return nil, 0, err
	}
	if err := tx.Commit(); err != nil {
		return nil, 0, fmt.Errorf("提交事务失败: %w", err)
	}
	return b, newStock, nil
}

// DeleteBatch 删除批次。
//
// 如果该批次已被用药记录引用（stock_allocation 非空）就拒绝 ——
// 撤销用药要靠它精确回滚批次余量，删了会破坏历史。
func (s *Stock) DeleteBatch(ctx context.Context, medicineID, batchID int64) (float64, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("开启事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	b, err := s.Batches.Get(ctx, tx, batchID)
	if err != nil {
		return 0, err
	}
	if b.MedicineID != medicineID {
		return 0, fmt.Errorf("批次不属于该药品")
	}

	n, err := s.Allocations.CountByBatch(ctx, tx, batchID)
	if err != nil {
		return 0, err
	}
	if n > 0 {
		return 0, fmt.Errorf("该批次已被 %d 条用药记录引用，不能删除；如需清空请把数量改为 0", n)
	}

	removed := b.QuantityRemaining
	if err := s.Batches.Delete(ctx, tx, batchID); err != nil {
		return 0, err
	}
	newStock, err := s.Medicines.RecalcStock(ctx, tx, medicineID)
	if err != nil {
		return 0, err
	}
	if removed > domain.QtyEpsilon {
		mv := &model.StockMovement{
			MedicineID:    medicineID,
			Type:          model.MoveDiscard,
			QuantityDelta: -removed,
			QuantityAfter: newStock,
			Reason:        "删除批次",
			EntrySource:   model.SourceManual,
		}
		if err := s.Movements.Create(ctx, tx, mv); err != nil {
			return 0, err
		}
	}
	if err := store.Log(ctx, tx, "batch", batchID, "delete",
		fmt.Sprintf(`{"batch_no":%q,"removed_qty":%g}`, b.BatchNo, removed)); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("提交事务失败: %w", err)
	}
	return newStock, nil
}

// DeleteMovement 删除一条出入库记录。
//
// 只删记录本身，不回滚库存 —— 流水是「发生过什么」的账本，
// 它和当前库存是两回事（库存由批次余量决定）。
func (s *Stock) DeleteMovement(ctx context.Context, medicineID, movementID int64) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("开启事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := s.Movements.Delete(ctx, tx, medicineID, movementID); err != nil {
		return err
	}
	if err := store.Log(ctx, tx, "movement", movementID, "delete",
		fmt.Sprintf(`{"medicine_id":%d}`, medicineID)); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("提交事务失败: %w", err)
	}
	return nil
}
