package ocr

import "testing"

// 典型处方笺：抬头信息 + 三行药，坐标模拟真实 OCR 输出。
func TestExtractPrescriptionTypical(t *testing.T) {
	lines := []Line{
		{Text: "北京市朝阳区社区卫生服务中心", Top: 20, Left: 90, Height: 20, Score: 0.99},
		{Text: "处方笺", Top: 50, Left: 250, Height: 24, Score: 0.99},
		{Text: "姓名：张三", Top: 92, Left: 40, Height: 16, Score: 0.98},
		{Text: "日期 2026-12-03", Top: 93, Left: 400, Height: 16, Score: 0.98},
		{Text: "临床诊断：上呼吸道感染", Top: 120, Left: 40, Height: 16, Score: 0.98},
		{Text: "内科", Top: 150, Left: 40, Height: 16, Score: 0.98},
		{Text: "1. 阿莫西林胶囊 0.25g×24粒 1粒 每日三次 口服 7天", Top: 190, Left: 40, Height: 18, Score: 0.97},
		{Text: "2. 布洛芬缓释胶囊 0.3g×20粒 1粒 每日两次 口服 3天", Top: 220, Left: 40, Height: 18, Score: 0.97},
		{Text: "3. 维生素C片 100mg 1片 qd 口服 14天", Top: 250, Left: 40, Height: 18, Score: 0.96},
		{Text: "医师签名：李医生", Top: 320, Left: 380, Height: 16, Score: 0.98},
	}

	got := ExtractPrescription(lines)

	if got.Hospital != "北京市朝阳区社区卫生服务中心" {
		t.Errorf("hospital = %q", got.Hospital)
	}
	if got.Department != "内科" {
		t.Errorf("department = %q", got.Department)
	}
	if got.Doctor != "李医生" {
		t.Errorf("doctor = %q, 期望 李医生", got.Doctor)
	}
	if got.Diagnosis != "上呼吸道感染" {
		t.Errorf("diagnosis = %q", got.Diagnosis)
	}
	if got.Date != "2026-12-03" {
		t.Errorf("date = %q", got.Date)
	}
	if len(got.Items) != 3 {
		t.Fatalf("药品行 = %d, 期望 3: %+v", len(got.Items), got.Items)
	}

	first := got.Items[0]
	if first.Name != "阿莫西林胶囊" {
		t.Errorf("第 1 行药名 = %q", first.Name)
	}
	if first.Spec != "0.25g×24粒" {
		t.Errorf("第 1 行规格 = %q", first.Spec)
	}
	if first.DoseAmount != 1 || first.DoseUnit != "粒" {
		t.Errorf("第 1 行剂量 = %v%s，期望 1粒（不能把 0.25g 当剂量）", first.DoseAmount, first.DoseUnit)
	}
	if first.FrequencyText != "每日三次" {
		t.Errorf("第 1 行频次 = %q", first.FrequencyText)
	}
	if len(first.Times) != 3 {
		t.Errorf("每日三次应折算出 3 个时间点，实际 %v", first.Times)
	}
	if first.Days != 7 {
		t.Errorf("第 1 行天数 = %d, 期望 7", first.Days)
	}
	if first.Route != "口服" {
		t.Errorf("第 1 行途径 = %q", first.Route)
	}

	// 拉丁频次 qd
	third := got.Items[2]
	if third.FrequencyText != "QD" {
		t.Errorf("第 3 行频次 = %q, 期望 QD", third.FrequencyText)
	}
	if len(third.Times) != 1 || third.Times[0] != "09:00" {
		t.Errorf("qd 应折算出 09:00，实际 %v", third.Times)
	}
}

// 表格版式：同一行的若干格被 OCR 拆成多个 box，要先聚行再拼接。
func TestExtractPrescriptionTableLayout(t *testing.T) {
	lines := []Line{
		{Text: "1.", Top: 200, Left: 30, Height: 16, Score: 0.99},
		{Text: "二甲双胍缓释片", Top: 201, Left: 60, Height: 16, Score: 0.99},
		{Text: "0.5g×30片", Top: 202, Left: 230, Height: 16, Score: 0.99},
		{Text: "1片", Top: 200, Left: 330, Height: 16, Score: 0.99},
		{Text: "每日两次", Top: 201, Left: 390, Height: 16, Score: 0.99},
	}
	got := ExtractPrescription(lines)
	if len(got.Items) != 1 {
		t.Fatalf("药品行 = %d, 期望 1（同一行的多个 box 应聚成一行）", len(got.Items))
	}
	it := got.Items[0]
	if it.Name != "二甲双胍缓释片" {
		t.Errorf("药名 = %q", it.Name)
	}
	if it.DoseAmount != 1 || it.DoseUnit != "片" {
		t.Errorf("剂量 = %v%s, 期望 1片", it.DoseAmount, it.DoseUnit)
	}
	if len(it.Times) != 2 {
		t.Errorf("每日两次应折算 2 个时间点，实际 %v", it.Times)
	}
}

// 没有序号的处方（手写体常见）也要能认出一行药。
func TestExtractPrescriptionWithoutItemNo(t *testing.T) {
	lines := []Line{
		{Text: "阿司匹林肠溶片 100mg 1片 每日一次 口服 30天", Top: 100, Left: 40, Height: 18, Score: 0.95},
	}
	got := ExtractPrescription(lines)
	if len(got.Items) != 1 {
		t.Fatalf("药品行 = %d, 期望 1", len(got.Items))
	}
	if got.Items[0].Name != "阿司匹林肠溶片" {
		t.Errorf("药名 = %q", got.Items[0].Name)
	}
	if got.Items[0].Days != 30 {
		t.Errorf("天数 = %d, 期望 30", got.Items[0].Days)
	}
}

// 抬头栏目不能被当成药品行。
func TestExtractPrescriptionSkipsHeaders(t *testing.T) {
	lines := []Line{
		{Text: "姓名：李四", Top: 20, Left: 40, Height: 16, Score: 0.99},
		{Text: "性别：男  年龄：35", Top: 20, Left: 300, Height: 16, Score: 0.99},
		{Text: "合计：45.60 元", Top: 300, Left: 40, Height: 16, Score: 0.99},
	}
	got := ExtractPrescription(lines)
	if len(got.Items) != 0 {
		t.Errorf("抬头行不应被识别成药品，实际 %+v", got.Items)
	}
}

// 空输入不 panic。
func TestExtractPrescriptionEmpty(t *testing.T) {
	got := ExtractPrescription(nil)
	if len(got.Items) != 0 {
		t.Errorf("空输入应无药品，实际 %+v", got.Items)
	}
}
