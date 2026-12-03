package ocr

import (
	"fmt"
	"regexp"
	"strings"
)

// Extracted 是从包装照片里提取到的药品字段。空字符串表示没认出来。
type Extracted struct {
	Name         string   `json:"name"`
	Spec         string   `json:"spec"`
	Manufacturer string   `json:"manufacturer"`
	ExpiryDate   string   `json:"expiry_date"`
	PerPackQty   float64  `json:"per_pack_qty"`
	Unit         string   `json:"unit"`
	Raw          []string `json:"raw"`
}

var (
	// 剂量：0.5g / 20mg / 10ml / 400IU
	doseRe = regexp.MustCompile(`\d+(?:\.\d+)?\s*(?:mg|MG|Mg|g|G|ml|mL|ML|ml|μg|ug|IU|万单位|单位)`)
	// 包装：×24片 / *7粒 / x10
	packRe = regexp.MustCompile(`[×xX*]\s*(\d{1,4})\s*([片粒支付袋包瓶盒丸滴喷贴]?)`)
	// 有效期：2027-06 / 2027/06 / 2027.06 / 2027年6月
	expiryRe = regexp.MustCompile(`(20\d{2})\s*[-./年]\s*(\d{1,2})`)
)

// 出现这些词的行不是药品名（说明书固定栏目、批号、监管信息等）。
var notNameMarkers = []string{
	"OTC", "otc", "国药准字", "批准文号", "药品名称", "说明书", "成 分", "成分",
	"用法", "用量", "贮藏", "储藏", "注意", "禁忌", "不良反应", "规格", "性状",
	"有效期", "生产日期", "产品批号", "批号", "执行标准", "贮藏条件", "适应症",
	"功能主治", "生产企业", "生产厂家", "包装", "规格", "净含量", "请仔细阅读",
}

var manufacturerMarkers = []string{
	"制药", "药业", "有限公司", "集团", "生物", "医药", "药厂", "pharma", "Pharma",
}

// Extract 从 OCR 文字行里挑出药品字段。
//
// 用的是「包装盒版式常识」而不是通用 NLP：
//   - 药名字号最大、位置靠上，且不会是说明书的固定栏目；
//   - 规格一定带剂量单位（mg/g/ml/IU），通常还带 ×N；
//   - 厂家一定带「制药/药业/有限公司」这类词；
//   - 有效期前面通常有「有效期至」字样。
func Extract(lines []Line) Extracted {
	out := Extracted{}
	texts := make([]string, 0, len(lines))
	for _, l := range lines {
		t := strings.TrimSpace(l.Text)
		if t != "" {
			texts = append(texts, t)
		}
	}
	out.Raw = texts

	// 规格 + 每包装含量 + 单位
	for i, l := range lines {
		t := strings.TrimSpace(l.Text)
		if t == "" || out.Spec != "" {
			continue
		}
		if !doseRe.MatchString(t) {
			continue
		}
		// 规格行要短，长句更可能是用法说明
		if len([]rune(t)) > 30 {
			continue
		}
		spec := t
		if m := packRe.FindStringSubmatch(t); m != nil {
			// 把规格整理成「剂量×数量单位」的紧凑形式
			if spec == "" {
				spec = t
			}
			out.PerPackQty = parseFloat(m[1])
			if m[2] != "" {
				out.Unit = m[2]
			}
		}
		out.Spec = spec
		_ = i
	}

	// 厂家
	for _, l := range lines {
		t := strings.TrimSpace(l.Text)
		if t == "" || out.Manufacturer != "" {
			continue
		}
		if len([]rune(t)) > 40 {
			continue
		}
		low := t
		for _, kw := range manufacturerMarkers {
			if strings.Contains(low, kw) {
				out.Manufacturer = t
				break
			}
		}
	}

	// 有效期：只在提到「有效期 / 失效期」的行里找，避免把规格里的数字当年份
	for _, l := range lines {
		t := strings.TrimSpace(l.Text)
		if out.ExpiryDate != "" {
			break
		}
		if !strings.Contains(t, "有效期") && !strings.Contains(t, "失效期") {
			continue
		}
		if m := expiryRe.FindStringSubmatch(t); m != nil {
			month := m[2]
			if len(month) == 1 {
				month = "0" + month
			}
			out.ExpiryDate = fmt.Sprintf("%s-%s-01", m[1], month)
		}
	}

	// 药品名：字号大、位置靠上、不是说明书栏目
	type cand struct {
		text  string
		score float64
	}
	var best cand
	for _, l := range lines {
		t := strings.TrimSpace(l.Text)
		if t == "" || t == out.Spec || t == out.Manufacturer {
			continue
		}
		r := []rune(t)
		if len(r) < 2 || len(r) > 24 {
			continue
		}
		if isNotName(t) {
			continue
		}
		if doseRe.MatchString(t) && len(r) < 8 {
			continue // 短且带剂量，是规格不是名字
		}
		// 打分：字数 × 字号权重 × 置信度
		score := float64(len(r)) * (1 + l.Height/40) * clamp01(l.Score)
		if score > best.score {
			best = cand{text: t, score: score}
		}
	}
	out.Name = best.text

	return out
}

func isNotName(t string) bool {
	for _, m := range notNameMarkers {
		if strings.Contains(t, m) {
			return true
		}
	}
	// 纯数字 / 纯符号
	hasLetter := false
	for _, r := range t {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r > 0x4E00 {
			hasLetter = true
			break
		}
	}
	return !hasLetter
}

func clamp01(v float64) float64 {
	if v <= 0 {
		return 0.5
	}
	if v > 1 {
		return 1
	}
	return v
}

func parseFloat(s string) float64 {
	var v float64
	for _, r := range s {
		if r < '0' || r > '9' {
			return v
		}
		v = v*10 + float64(r-'0')
	}
	return v
}
