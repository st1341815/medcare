package service

import (
	"context"
	"testing"

	"medcare/internal/clock"
	"medcare/internal/domain"
	"medcare/internal/model"
	"medcare/internal/store"
)

// 改批次数量：库存跟着变，并留下一条调整流水。
func TestUpdateBatchQuantity(t *testing.T) {
	d := openTestDB(t)
	ctx := context.Background()
	med := seedMedicine(t, d, "测试药")
	stock := NewStock(d)

	batch, _, err := stock.StockIn(ctx, StockInInput{MedicineID: med.ID, Quantity: 10, BatchNo: "B1"})
	if err != nil {
		t.Fatalf("入库失败: %v", err)
	}

	qty := 7.0
	updated, newStock, err := stock.UpdateBatch(ctx, med.ID, batch.ID, BatchUpdateInput{
		BatchNo: "B1-改", ExpiryDate: "2027-01-01", Supplier: "某厂", Quantity: &qty,
	})
	if err != nil {
		t.Fatalf("编辑批次失败: %v", err)
	}
	if newStock != 7 {
		t.Errorf("库存 = %v, 期望 7", newStock)
	}
	if updated.BatchNo != "B1-改" || updated.Supplier != "某厂" {
		t.Errorf("批次属性未更新: %+v", updated)
	}

	// 应有一条 adjust 流水
	mvs, _ := store.NewMovementStore(d).ListByMedicine(ctx, nil, med.ID, 20)
	var adjust int
	for _, m := range mvs {
		if m.Type == model.MoveAdjust {
			adjust++
			if m.QuantityDelta != -3 {
				t.Errorf("调整流水 delta = %v, 期望 -3", m.QuantityDelta)
			}
		}
	}
	if adjust != 1 {
		t.Errorf("调整流水条数 = %d, 期望 1", adjust)
	}
}

// 只改批号不改数量：不应产生流水。
func TestUpdateBatchMetaOnly(t *testing.T) {
	d := openTestDB(t)
	ctx := context.Background()
	med := seedMedicine(t, d, "测试药")
	stock := NewStock(d)

	batch, _, _ := stock.StockIn(ctx, StockInInput{MedicineID: med.ID, Quantity: 5})
	_, newStock, err := stock.UpdateBatch(ctx, med.ID, batch.ID, BatchUpdateInput{BatchNo: "新批号"})
	if err != nil {
		t.Fatalf("编辑失败: %v", err)
	}
	if newStock != 5 {
		t.Errorf("库存 = %v, 期望仍是 5", newStock)
	}
	mvs, _ := store.NewMovementStore(d).ListByMedicine(ctx, nil, med.ID, 20)
	if len(mvs) != 1 { // 只有入库那一条
		t.Errorf("流水条数 = %d, 期望 1（不应新增）", len(mvs))
	}
}

// 未被引用的批次可以删，库存相应扣除。
func TestDeleteBatchRemovesStock(t *testing.T) {
	d := openTestDB(t)
	ctx := context.Background()
	med := seedMedicine(t, d, "测试药")
	stock := NewStock(d)

	batch, _, _ := stock.StockIn(ctx, StockInInput{MedicineID: med.ID, Quantity: 8})
	newStock, err := stock.DeleteBatch(ctx, med.ID, batch.ID)
	if err != nil {
		t.Fatalf("删除批次失败: %v", err)
	}
	if newStock != 0 {
		t.Errorf("删除后库存 = %v, 期望 0", newStock)
	}
	if _, err := store.NewBatchStore(d).Get(ctx, nil, batch.ID); err == nil {
		t.Error("批次应已被删除")
	}
}

// 被用药记录引用的批次不能删 —— 撤销要靠它回滚。
func TestDeleteBatchRejectedWhenReferenced(t *testing.T) {
	d := openTestDB(t)
	ctx := context.Background()
	med := seedMedicine(t, d, "测试药")
	seedPlan(t, d, med.ID, []string{"09:00"}, 1)
	stock := NewStock(d)

	if _, _, err := stock.StockIn(ctx, StockInInput{MedicineID: med.ID, Quantity: 10}); err != nil {
		t.Fatalf("入库失败: %v", err)
	}

	// 生成今日待办并打卡（会扣批次、写 allocation）
	plan := NewPlan(d)
	today := clock.Today()
	if _, err := plan.EnsureEvents(ctx, today, today); err != nil {
		t.Fatalf("生成待办失败: %v", err)
	}
	events, _ := store.NewEventStore(d).ListByDate(ctx, nil, today)
	if len(events) != 1 {
		t.Fatalf("待办数 = %d", len(events))
	}
	evSvc := NewEvent(d)
	if _, err := evSvc.Complete(ctx, events[0].ID, domain.CompleteInput{DeductStock: true}); err != nil {
		t.Fatalf("打卡失败: %v", err)
	}

	batches, _ := store.NewBatchStore(d).ListByMedicine(ctx, nil, med.ID, true)
	if len(batches) == 0 {
		t.Fatal("找不到批次")
	}
	if _, err := stock.DeleteBatch(ctx, med.ID, batches[0].ID); err == nil {
		t.Error("被用药记录引用的批次应拒绝删除")
	}
}

// 删流水只删记录，不动库存。
func TestDeleteMovementKeepsStock(t *testing.T) {
	d := openTestDB(t)
	ctx := context.Background()
	med := seedMedicine(t, d, "测试药")
	stock := NewStock(d)

	if _, _, err := stock.StockIn(ctx, StockInInput{MedicineID: med.ID, Quantity: 6}); err != nil {
		t.Fatalf("入库失败: %v", err)
	}
	mvs, _ := store.NewMovementStore(d).ListByMedicine(ctx, nil, med.ID, 20)
	if len(mvs) != 1 {
		t.Fatalf("流水数 = %d", len(mvs))
	}

	if err := stock.DeleteMovement(ctx, med.ID, mvs[0].ID); err != nil {
		t.Fatalf("删除流水失败: %v", err)
	}
	after, _ := store.NewMovementStore(d).ListByMedicine(ctx, nil, med.ID, 20)
	if len(after) != 0 {
		t.Errorf("删除后流水数 = %d, 期望 0", len(after))
	}

	// 库存不变
	m, _ := store.NewMedicineStore(d).Get(ctx, nil, med.ID)
	if m.StockQuantity != 6 {
		t.Errorf("库存 = %v, 期望仍是 6（删流水不回滚库存）", m.StockQuantity)
	}
}
