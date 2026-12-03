package ocr

import "testing"

func lines(texts ...string) []Line {
	out := make([]Line, len(texts))
	for i, t := range texts {
		out[i] = Line{Text: t, Score: 0.98, Height: 20}
	}
	return out
}

// 典型药盒：商品名最大、规格带 ×N、厂家带「制药」、有效期带「有效期至」。
func TestExtractTypicalBox(t *testing.T) {
	got := Extract(lines(
		"OTC",
		"阿莫西林胶囊",
		"0.25g×24粒",
		"华北制药股份有限公司",
		"有效期至2027年06月",
		"国药准字H13023964",
	))
	if got.Name != "阿莫西林胶囊" {
		t.Errorf("name = %q, 期望 阿莫西林胶囊", got.Name)
	}
	if got.Spec != "0.25g×24粒" {
		t.Errorf("spec = %q", got.Spec)
	}
	if got.Manufacturer != "华北制药股份有限公司" {
		t.Errorf("manufacturer = %q", got.Manufacturer)
	}
	if got.ExpiryDate != "2027-06-01" {
		t.Errorf("expiry = %q, 期望 2027-06-01", got.ExpiryDate)
	}
	if got.PerPackQty != 24 {
		t.Errorf("per_pack_qty = %v, 期望 24", got.PerPackQty)
	}
	if got.Unit != "粒" {
		t.Errorf("unit = %q, 期望 粒", got.Unit)
	}
}

// 没有「有效期至」字样的年份不该被误认成有效期。
func TestExtractIgnoresBareYear(t *testing.T) {
	got := Extract(lines(
		"二甲双胍缓释片",
		"0.5g×30片",
		"2026年10月生产",
	))
	if got.ExpiryDate != "" {
		t.Errorf("没有有效期字样时不应提取，实际 %q", got.ExpiryDate)
	}
}

// 说明书固定栏目不能被当成药名。
func TestExtractSkipsInstructionColumns(t *testing.T) {
	got := Extract(lines(
		"请仔细阅读说明书",
		"用法用量",
		"布洛芬缓释胶囊",
		"0.3g*20粒",
	))
	if got.Name != "布洛芬缓释胶囊" {
		t.Errorf("name = %q, 期望 布洛芬缓释胶囊", got.Name)
	}
}

// 规格里的数字不能被当成药品名。
func TestExtractSkipsSpecAsName(t *testing.T) {
	got := Extract(lines(
		"10mg",
		"维生素D3滴剂",
		"400IU",
	))
	if got.Name == "10mg" || got.Name == "400IU" {
		t.Errorf("name 落在了规格行: %q", got.Name)
	}
	if got.Name != "维生素D3滴剂" {
		t.Errorf("name = %q, 期望 维生素D3滴剂", got.Name)
	}
}

// 空输入不 panic，返回空结构。
func TestExtractEmpty(t *testing.T) {
	got := Extract(nil)
	if got.Name != "" || got.Spec != "" {
		t.Errorf("空输入应返回空结构，实际 %+v", got)
	}
}

// 字号更大的行优先当选药名。
func TestExtractPrefersBiggerFont(t *testing.T) {
	got := Extract([]Line{
		{Text: "复方甘草片", Score: 0.99, Height: 40, Top: 10},
		{Text: "某药业有限公司", Score: 0.99, Height: 12, Top: 120},
		{Text: "100片", Score: 0.99, Height: 12, Top: 60},
	})
	if got.Name != "复方甘草片" {
		t.Errorf("name = %q, 期望 复方甘草片（字号最大）", got.Name)
	}
}
