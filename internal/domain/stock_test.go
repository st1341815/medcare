package domain

import (
	"errors"
	"math"
	"testing"
)

const testToday = "2026-01-01"

func b(id int64, expiry string, qty float64) BatchStock {
	return BatchStock{BatchID: id, ExpiryDate: expiry, Remaining: qty}
}

func assertTakes(t *testing.T, got []Take, want ...Take) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("扣减批次数 = %d, 期望 %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i].BatchID != want[i].BatchID {
			t.Errorf("第 %d 批 batchID = %d, 期望 %d", i, got[i].BatchID, want[i].BatchID)
		}
		if math.Abs(got[i].Quantity-want[i].Quantity) > QtyEpsilon {
			t.Errorf("第 %d 批扣减量 = %v, 期望 %v", i, got[i].Quantity, want[i].Quantity)
		}
		if math.Abs(got[i].RemainingAfter-want[i].RemainingAfter) > QtyEpsilon {
			t.Errorf("第 %d 批剩余 = %v, 期望 %v", i, got[i].RemainingAfter, want[i].RemainingAfter)
		}
	}
}

func TestDeductSingleBatch(t *testing.T) {
	plan, err := PlanDeductFEFO([]BatchStock{b(1, "2026-06-01", 30)}, 10, testToday)
	if err != nil {
		t.Fatalf("扣减失败: %v", err)
	}
	assertTakes(t, plan.Takes, Take{BatchID: 1, Quantity: 10, RemainingAfter: 20})
	if plan.Total != 10 || plan.Shortage != 0 {
		t.Errorf("Total=%v Shortage=%v, 期望 10/0", plan.Total, plan.Shortage)
	}
}

// FEFO 的核心：先扣最早到期的，跨批次时按效期顺序累加。
func TestDeductAcrossBatchesInExpiryOrder(t *testing.T) {
	batches := []BatchStock{
		b(1, "2026-03-01", 10),
		b(2, "2026-02-01", 5), // 最早到期，但排在中间
		b(3, "2026-04-01", 8),
	}
	plan, err := PlanDeductFEFO(batches, 12, testToday)
	if err != nil {
		t.Fatalf("扣减失败: %v", err)
	}
	// 先扣 02-01 的 5 粒，再从 03-01 扣 7 粒
	assertTakes(t, plan.Takes,
		Take{BatchID: 2, Quantity: 5, RemainingAfter: 0},
		Take{BatchID: 1, Quantity: 7, RemainingAfter: 3},
	)
	if plan.Total != 12 || plan.Shortage != 0 {
		t.Errorf("Total=%v Shortage=%v", plan.Total, plan.Shortage)
	}
}

func TestDeductSkipsExpired(t *testing.T) {
	batches := []BatchStock{
		b(1, "2025-12-01", 10), // 已过期
		b(2, "2026-06-01", 5),
	}
	plan, err := PlanDeductFEFO(batches, 5, testToday)
	if err != nil {
		t.Fatalf("扣减失败: %v", err)
	}
	assertTakes(t, plan.Takes, Take{BatchID: 2, Quantity: 5, RemainingAfter: 0})
	if math.Abs(plan.ExpiredQty-10) > QtyEpsilon {
		t.Errorf("ExpiredQty = %v, 期望 10", plan.ExpiredQty)
	}
}

// 有库存但全过期：要区分「药过期了」和「没库存」，提示语完全不同。
func TestDeductAllExpired(t *testing.T) {
	plan, err := PlanDeductFEFO([]BatchStock{b(1, "2025-12-01", 10)}, 5, testToday)
	if !errors.Is(err, ErrStockExpired) {
		t.Fatalf("全过期应返回 ErrStockExpired，实际 %v", err)
	}
	if len(plan.Takes) != 0 {
		t.Error("全过期时不应产生任何扣减")
	}
	if math.Abs(plan.ExpiredQty-10) > QtyEpsilon {
		t.Errorf("ExpiredQty = %v, 期望 10", plan.ExpiredQty)
	}
}

func TestDeductNoStock(t *testing.T) {
	plan, err := PlanDeductFEFO(nil, 5, testToday)
	if err != nil {
		t.Fatalf("无库存不应报错（是否容忍由上层决定），实际 %v", err)
	}
	if math.Abs(plan.Shortage-5) > QtyEpsilon {
		t.Errorf("Shortage = %v, 期望 5", plan.Shortage)
	}
	if plan.Total != 0 {
		t.Errorf("Total = %v, 期望 0", plan.Total)
	}
}

func TestDeductPartialShortage(t *testing.T) {
	plan, err := PlanDeductFEFO([]BatchStock{b(1, "2026-06-01", 3)}, 5, testToday)
	if err != nil {
		t.Fatalf("扣减失败: %v", err)
	}
	assertTakes(t, plan.Takes, Take{BatchID: 1, Quantity: 3, RemainingAfter: 0})
	if plan.Total != 3 {
		t.Errorf("Total = %v, 期望 3", plan.Total)
	}
	if math.Abs(plan.Shortage-2) > QtyEpsilon {
		t.Errorf("Shortage = %v, 期望 2", plan.Shortage)
	}
}

// 无有效期的药排在有效期之后：先吃会过期的。
func TestDeductEmptyExpiryLast(t *testing.T) {
	batches := []BatchStock{
		b(1, "", 5),
		b(2, "2026-02-01", 5),
	}
	plan, err := PlanDeductFEFO(batches, 6, testToday)
	if err != nil {
		t.Fatalf("扣减失败: %v", err)
	}
	assertTakes(t, plan.Takes,
		Take{BatchID: 2, Quantity: 5, RemainingAfter: 0},
		Take{BatchID: 1, Quantity: 1, RemainingAfter: 4},
	)
}

// 浮点残渣：剩 1e-7 视为已空，不能让用户看到「剩 0.0000001 粒」。
func TestDeductEpsilonTolerance(t *testing.T) {
	plan, err := PlanDeductFEFO([]BatchStock{b(1, "2026-06-01", 1e-7)}, 1, testToday)
	if err != nil {
		t.Fatalf("扣减失败: %v", err)
	}
	if len(plan.Takes) != 0 {
		t.Errorf("残渣批次不应参与扣减，实际 %+v", plan.Takes)
	}
	if math.Abs(plan.Shortage-1) > QtyEpsilon {
		t.Errorf("Shortage = %v, 期望 1", plan.Shortage)
	}
}

func TestDeductClearsResidual(t *testing.T) {
	// 扣完之后余量必须是精确 0，不能是 1e-16
	plan, err := PlanDeductFEFO([]BatchStock{b(1, "2026-06-01", 0.3)}, 0.1+0.2, testToday)
	if err != nil {
		t.Fatalf("扣减失败: %v", err)
	}
	if len(plan.Takes) != 1 {
		t.Fatalf("应扣 1 个批次，实际 %d", len(plan.Takes))
	}
	if plan.Takes[0].RemainingAfter != 0 {
		t.Errorf("剩余 = %v, 期望精确 0", plan.Takes[0].RemainingAfter)
	}
}

func TestDeductZeroRequired(t *testing.T) {
	plan, err := PlanDeductFEFO([]BatchStock{b(1, "2026-06-01", 10)}, 0, testToday)
	if err != nil {
		t.Fatalf("剂量 0 不应报错: %v", err)
	}
	if len(plan.Takes) != 0 || plan.Total != 0 {
		t.Error("剂量 0 不应产生扣减")
	}
}

func TestDeductNegativeRequired(t *testing.T) {
	if _, err := PlanDeductFEFO(nil, -1, testToday); err == nil {
		t.Error("负剂量应报错")
	}
}

// 纯函数：入参切片的顺序和内容都不能被改动。
func TestDeductDoesNotMutateInput(t *testing.T) {
	batches := []BatchStock{
		b(1, "2026-03-01", 10),
		b(2, "2026-02-01", 5),
	}
	orig := make([]BatchStock, len(batches))
	copy(orig, batches)

	if _, err := PlanDeductFEFO(batches, 12, testToday); err != nil {
		t.Fatalf("扣减失败: %v", err)
	}
	for i := range orig {
		if batches[i] != orig[i] {
			t.Errorf("第 %d 个批次被修改：%+v → %+v", i, orig[i], batches[i])
		}
	}
}

func TestPlanRestoreMergesBatches(t *testing.T) {
	current := map[int64]float64{1: 10, 2: 5}
	allocations := []Take{
		{BatchID: 1, Quantity: 2},
		{BatchID: 1, Quantity: 3},
		{BatchID: 2, Quantity: 1},
	}
	got := PlanRestore(current, allocations)
	assertTakes(t, got,
		Take{BatchID: 1, Quantity: 5, RemainingAfter: 15},
		Take{BatchID: 2, Quantity: 1, RemainingAfter: 6},
	)
}

func TestPlanRestoreIgnoresZero(t *testing.T) {
	got := PlanRestore(map[int64]float64{1: 0}, []Take{{BatchID: 1, Quantity: 0}})
	if len(got) != 0 {
		t.Errorf("零量分配应被忽略，实际 %+v", got)
	}
}

// 同效期与双空效期的排序稳定性：相等时保持原顺序，空效期之间也不应乱序。
func TestDeductTieAndBothEmptyExpiry(t *testing.T) {
	batches := []BatchStock{
		b(1, "", 5),
		b(2, "", 5),
		b(3, "2026-05-01", 5),
		b(4, "2026-05-01", 5),
	}
	plan, err := PlanDeductFEFO(batches, 20, testToday)
	if err != nil {
		t.Fatalf("扣减失败: %v", err)
	}
	if len(plan.Takes) != 4 {
		t.Fatalf("应扣 4 个批次，实际 %d", len(plan.Takes))
	}
	if plan.Takes[0].BatchID != 3 || plan.Takes[1].BatchID != 4 {
		t.Errorf("有有效期的批次应先扣且保持原顺序，实际 %d,%d",
			plan.Takes[0].BatchID, plan.Takes[1].BatchID)
	}
	if plan.Takes[2].BatchID != 1 || plan.Takes[3].BatchID != 2 {
		t.Errorf("空效期批次应排在最后且保持原顺序，实际 %d,%d",
			plan.Takes[2].BatchID, plan.Takes[3].BatchID)
	}
	if plan.Total != 20 || plan.Shortage != 0 {
		t.Errorf("Total=%v Shortage=%v, 期望 20/0", plan.Total, plan.Shortage)
	}
}
