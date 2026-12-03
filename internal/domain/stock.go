package domain

import (
	"errors"
	"fmt"
	"math"
	"sort"
)

// QtyEpsilon 是剂量/库存比较的容差。浮点累减必然产生 1e-16 级残渣，
// 不设容差会出现「明明够 10 粒却提示库存不足」。
const QtyEpsilon = 1e-6

var (
	// ErrStockExpired 表示有库存，但全部已过期。
	// 与「没库存」区分开：前者该提示「药过期了，别吃」，后者提示「去补货」。
	ErrStockExpired = errors.New("可用批次均已过期")
	// ErrStockShortage 由上层在 shortage > 0 且不允许缺货时返回。
	ErrStockShortage = errors.New("库存不足")
)

// BatchStock 是参与扣减的批次视图（与存储层解耦）。
type BatchStock struct {
	BatchID    int64
	ExpiryDate string // YYYY-MM-DD，空串表示无有效期
	Remaining  float64
}

// Take 表示「从某批次扣多少」。
type Take struct {
	BatchID        int64
	Quantity       float64
	RemainingAfter float64
}

// DeductPlan 是一次 FEFO 扣减的完整计划，供存储层在事务内执行。
type DeductPlan struct {
	Takes      []Take
	Total      float64 // 实际能扣的总量
	Shortage   float64 // 扣不出来的缺口
	ExpiredQty float64 // 被跳过（已过期）的总量，用于提示
	Available  float64 // 未过期的可用总量
}

// PlanDeductFEFO 按「先到期先出」计算扣减方案。
//
// 纯计算：不修改入参、不碰数据库。存储层拿到 Takes 后在事务里落库。
//
// 规则（DESIGN 5.3）：
//  1. 过期批次（expiry != "" && expiry < today）不参与扣减，计入 ExpiredQty
//  2. 有库存但全过期 → ErrStockExpired
//  3. 完全没库存 → 不报错，Shortage = required，由上层决定是否容忍
//  4. 排序：有效期升序，空有效期排最后（无有效期的药先用有期的）
//  5. 剩余量 ≤ 容差视为已空，跳过
//  6. 扣减结果保留 1e-6 容差，避免浮点残渣
func PlanDeductFEFO(batches []BatchStock, required float64, today string) (DeductPlan, error) {
	plan := DeductPlan{Takes: []Take{}}

	if required < -QtyEpsilon {
		return plan, fmt.Errorf("剂量不能为负: %v", required)
	}
	if required <= QtyEpsilon {
		return plan, nil
	}

	// 排序副本，保证纯函数语义（调用方的切片顺序不被改动）
	sorted := make([]BatchStock, len(batches))
	copy(sorted, batches)
	sort.SliceStable(sorted, func(i, j int) bool {
		return expiryBefore(sorted[i].ExpiryDate, sorted[j].ExpiryDate)
	})

	// 先盘点可用与过期
	for _, b := range sorted {
		if b.Remaining <= QtyEpsilon {
			continue
		}
		if expired(b.ExpiryDate, today) {
			plan.ExpiredQty += b.Remaining
			continue
		}
		plan.Available += b.Remaining
	}

	if plan.Available <= QtyEpsilon {
		if plan.ExpiredQty > QtyEpsilon {
			return plan, ErrStockExpired
		}
		plan.Shortage = required
		return plan, nil
	}

	// 逐批扣减
	remaining := required
	for _, b := range sorted {
		if remaining <= QtyEpsilon {
			break
		}
		if b.Remaining <= QtyEpsilon {
			continue
		}
		if expired(b.ExpiryDate, today) {
			continue
		}
		take := math.Min(b.Remaining, remaining)
		after := b.Remaining - take
		if after < QtyEpsilon {
			after = 0 // 清掉浮点残渣，避免批次永远显示「剩 0.0000001」
		}
		plan.Takes = append(plan.Takes, Take{
			BatchID:        b.BatchID,
			Quantity:       take,
			RemainingAfter: after,
		})
		remaining -= take
	}

	plan.Total = required - remaining
	if plan.Total < QtyEpsilon {
		plan.Total = 0
	}
	if remaining > QtyEpsilon {
		plan.Shortage = remaining
	}
	return plan, nil
}

// expired 判断批次是否过期。空效期永远不算过期。
func expired(expiryDate, today string) bool {
	return expiryDate != "" && expiryDate < today
}

// expiryBefore 是 FEFO 的排序规则：有效期升序，空效期排最后。
func expiryBefore(a, b string) bool {
	if a == b {
		return false
	}
	if a == "" {
		return false // a 无有效期 → 排后面
	}
	if b == "" {
		return true
	}
	return a < b
}

// PlanRestore 计算撤销打卡后的批次余量恢复方案。
//
// allocations 来自 stock_allocation（一次打卡可能跨多个批次），
// 按批次累加后得到新的余量。纯计算，存储层负责落库。
func PlanRestore(current map[int64]float64, allocations []Take) []Take {
	merged := make(map[int64]float64, len(allocations))
	order := make([]int64, 0, len(allocations))
	for _, a := range allocations {
		if a.Quantity <= QtyEpsilon {
			continue
		}
		if _, ok := merged[a.BatchID]; !ok {
			order = append(order, a.BatchID)
		}
		merged[a.BatchID] += a.Quantity
	}
	out := make([]Take, 0, len(order))
	for _, id := range order {
		out = append(out, Take{
			BatchID:        id,
			Quantity:       merged[id],
			RemainingAfter: current[id] + merged[id],
		})
	}
	return out
}
