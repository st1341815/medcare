package ocr

import (
	"regexp"
	"sort"
	"strings"
)

// PrescriptionItem 是处方上的一行药。
type PrescriptionItem struct {
	Name          string   `json:"name"`
	Spec          string   `json:"spec"`
	DoseAmount    float64  `json:"dose_amount"`
	DoseUnit      string   `json:"dose_unit"`
	FrequencyText string   `json:"frequency_text"`
	Times         []string `json:"times"`
	Days          int      `json:"days"`
	Route         string   `json:"route"`
	Raw           string   `json:"raw"`
}

// Prescription 是从处方笺照片里提取到的内容。
type Prescription struct {
	Hospital   string             `json:"hospital"`
	Department string             `json:"department"`
	Doctor     string             `json:"doctor"`
	Diagnosis  string             `json:"diagnosis"`
	Date       string             `json:"date"`
	Items      []PrescriptionItem `json:"items"`
	Raw        []string           `json:"raw"`
}

var (
	// 行首序号：1. / 1、/ 一、/ (1)
	itemNoRe = regexp.MustCompile(`^\s*(?:[（(]?\d{1,2}[.、)）]|[一二三四五六七八九十]{1,3}[、.])\s*`)
	// 规格里的剂量 + 包装
	specDoseRe = regexp.MustCompile(`\d+(?:\.\d+)?\s*(?:mg|MG|Mg|g|G|ml|mL|ML|μg|ug|IU|万单位|单位)`)
	// 单次剂量：1粒 / 2片 / 10ml
	takeDoseRe = regexp.MustCompile(`(\d+(?:\.\d+)?)\s*(片|粒|支|袋|包|ml|mL|毫克|mg|g|滴|丸|喷|贴)`)
	// 紧跟规格的包装数量：×24粒
	specPackRe = regexp.MustCompile(`^\s*[×xX*]\s*\d+\s*[片粒支付袋包瓶盒丸滴喷贴]?`)
	// 频次：每日三次 / 一日 2 次 / 一天两次 / tid
	freqCNRe = regexp.MustCompile(`(?:每日|每天|一日|一天|1日)\s*([一二三四两\d])\s*次`)
	freqLatinRe = regexp.MustCompile(`(?i)\b(qd|bid|tid|qid)\b`)
	// 天数：7天 / 7日 / ×7天
	daysRe = regexp.MustCompile(`[×xX*]?\s*(\d{1,3})\s*(?:天|日)`)
	// 给药途径
	routeRe = regexp.MustCompile(`(口服|外用|静脉滴注|静脉注射|肌内注射|皮下注射|雾化|吸入|舌下含服)`)
	// 日期：2026-12-03 / 2026年12月3日 / 2026/12/03
	dateRe = regexp.MustCompile(`(20\d{2})\s*[-./年]\s*(\d{1,2})\s*[-./月]\s*(\d{1,2})`)
)

// 抬头信息的关键词
var (
	hospitalMarkers   = []string{"医院", "卫生院", "诊所", "医疗中心", "门诊部", "卫生服务"}
	departmentMarkers = []string{"科", "门诊"}
	doctorMarkers     = []string{"医师", "医生", "开单", "签名"}
	diagnosisMarkers  = []string{"诊断", "临床诊断", "印象"}
)

// ExtractPrescription 从处方笺的 OCR 结果里提取抬头信息与药品行。
//
// 处方笺普遍是表格版式，OCR 会把同一行的若干格识别成多个 box，
// 所以先把 top 相近的 box 聚成一行、按 left 拼接，才能还原出「一行一种药」。
func ExtractPrescription(lines []Line) Prescription {
	rows := groupRows(lines)
	out := Prescription{Items: make([]PrescriptionItem, 0, 4)}
	out.Raw = rows

	for _, row := range rows {
		text := strings.TrimSpace(row)
		if text == "" {
			continue
		}

		// 抬头信息：只取第一次命中的
		if out.Hospital == "" && containsAny(text, hospitalMarkers) && len([]rune(text)) <= 30 {
			out.Hospital = text
			continue
		}
		if out.Doctor == "" && containsAny(text, doctorMarkers) && len([]rune(text)) <= 30 {
			out.Doctor = cleanDoctor(text)
			continue
		}
		if out.Diagnosis == "" && containsAny(text, diagnosisMarkers) && len([]rune(text)) <= 40 {
			out.Diagnosis = cleanAfter(text, diagnosisMarkers)
			continue
		}
		if out.Department == "" && containsAny(text, departmentMarkers) && len([]rune(text)) <= 20 &&
			!containsAny(text, hospitalMarkers) {
			out.Department = text
			continue
		}
		if out.Date == "" {
			if m := dateRe.FindStringSubmatch(text); m != nil {
				out.Date = formatDate(m[1], m[2], m[3])
			}
		}

		// 药品行：带序号，或者既有剂量又有频次
		if it, ok := parseItemRow(text); ok {
			out.Items = append(out.Items, it)
		}
	}

	return out
}

// groupRows 把 OCR 的 box 按纵向位置聚成行，行内按横向位置拼接。
//
// 阈值 8px：同行的 box 中心线通常相差不到半个字高，跨行至少差一个字高。
func groupRows(lines []Line) []string {
	if len(lines) == 0 {
		return nil
	}
	type box struct {
		text       string
		top, left  float64
		height     float64
	}
	boxes := make([]box, 0, len(lines))
	for _, l := range lines {
		t := strings.TrimSpace(l.Text)
		if t == "" {
			continue
		}
		boxes = append(boxes, box{text: t, top: l.Top, left: l.Left, height: l.Height})
	}
	sort.Slice(boxes, func(i, j int) bool { return boxes[i].top < boxes[j].top })

	rows := make([]string, 0, len(boxes))
	cur := []box{}
	flush := func() {
		if len(cur) == 0 {
			return
		}
		sort.Slice(cur, func(i, j int) bool { return cur[i].left < cur[j].left })
		parts := make([]string, len(cur))
		for i, b := range cur {
			parts[i] = b.text
		}
		rows = append(rows, strings.Join(parts, " "))
		cur = cur[:0]
	}
	for _, b := range boxes {
		if len(cur) == 0 || b.top-cur[0].top <= rowThreshold(cur[0].height, b.height) {
			cur = append(cur, b)
			continue
		}
		flush()
		cur = append(cur, b)
	}
	flush()
	return rows
}

// rowThreshold 同行判定阈值：取两个字高中较小者的一半，最小 6px。
func rowThreshold(h1, h2 float64) float64 {
	m := h1
	if h2 < m {
		m = h2
	}
	if m <= 0 {
		return 8
	}
	t := m * 0.5
	if t < 6 {
		return 6
	}
	if t > 14 {
		return 14
	}
	return t
}

// parseItemRow 尝试把一行解析成处方药品。
func parseItemRow(text string) (PrescriptionItem, bool) {
	hasNo := itemNoRe.MatchString(text)
	body := itemNoRe.ReplaceAllString(text, "")

	// 药名：截到第一个「剂量+单位」之前
	nameEnd := len(body)
	if loc := specDoseRe.FindStringIndex(body); loc != nil && loc[0] > 0 {
		nameEnd = loc[0]
	} else if loc := takeDoseRe.FindStringIndex(body); loc != nil && loc[0] > 0 {
		nameEnd = loc[0]
	}
	name := strings.TrimSpace(body[:nameEnd])
	name = cleanTrailingPunct(name)
	if len([]rune(name)) < 2 {
		return PrescriptionItem{}, false
	}

	it := PrescriptionItem{Name: name, Raw: text}

	// 规格
	if m := specDoseRe.FindString(body); m != "" {
		// 连同后面的 ×N单位 一起带上
		if loc := specDoseRe.FindStringIndex(body); loc != nil {
			rest := body[loc[1]:]
			if pm := regexp.MustCompile(`^\s*[×xX*]\s*\d+\s*[片粒支付袋包瓶盒丸滴喷贴]?`).FindString(rest); pm != "" {
				it.Spec = (m + pm)
			} else {
				it.Spec = m
			}
		}
	}

	// 单次剂量：必须从规格之后找，否则「0.25g」会被当成一次吃 0.25g
	{
		seg := body
		if loc := specDoseRe.FindStringIndex(body); loc != nil {
			seg = body[loc[1]:]
		}
		// 跳过紧跟规格的包装数量「×24粒」，那是每盒含量不是单次剂量
		seg = specPackRe.ReplaceAllString(seg, "")
		if m := takeDoseRe.FindStringSubmatch(seg); m != nil {
			it.DoseAmount = parseFloat(m[1])
			it.DoseUnit = m[2]
		}
	}

	// 频次
	if m := freqCNRe.FindStringSubmatch(body); m != nil {
		it.FrequencyText = m[0]
		it.Times = timesFromFrequency(m[1])
	} else if m := freqLatinRe.FindStringSubmatch(body); m != nil {
		it.FrequencyText = strings.ToUpper(m[1])
		it.Times = timesFromLatin(m[1])
	}

	// 天数
	if m := daysRe.FindStringSubmatch(body); m != nil {
		it.Days = int(parseFloat(m[1]))
	}

	// 途径
	if m := routeRe.FindStringSubmatch(body); m != nil {
		it.Route = m[1]
	}

	// 判定是不是药品行：要有序号，或者至少有剂量/频次之一
	if !hasNo && it.DoseAmount == 0 && it.FrequencyText == "" {
		return PrescriptionItem{}, false
	}
	return it, true
}

// timesFromFrequency 把「每日 N 次」折算成默认可编辑的时间点。
// 这只是给表单一个起点，用户可以改。
func timesFromFrequency(cn string) []string {
	switch cn {
	case "一", "1":
		return []string{"09:00"}
	case "二", "两", "2":
		return []string{"08:00", "20:00"}
	case "三", "3":
		return []string{"08:00", "12:00", "18:00"}
	case "四", "4":
		return []string{"08:00", "12:00", "18:00", "22:00"}
	default:
		return nil
	}
}

func timesFromLatin(code string) []string {
	switch strings.ToLower(code) {
	case "qd":
		return timesFromFrequency("一")
	case "bid":
		return timesFromFrequency("二")
	case "tid":
		return timesFromFrequency("三")
	case "qid":
		return timesFromFrequency("四")
	default:
		return nil
	}
}

func containsAny(s string, subs []string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

// cleanDoctor 去掉「医师」「签名」等标签，只留名字。
func cleanDoctor(s string) string {
	for _, kw := range []string{"医师签名", "开单医师", "处方医师", "医师", "签名"} {
		s = strings.ReplaceAll(s, kw, "")
	}
	return strings.TrimSpace(strings.Trim(s, "：: "))
}

// cleanAfter 取标签后的内容，例如「临床诊断：上呼吸道感染」→「上呼吸道感染」。
func cleanAfter(s string, markers []string) string {
	for _, m := range markers {
		if idx := strings.Index(s, m); idx >= 0 {
			rest := s[idx+len(m):]
			rest = strings.TrimLeft(rest, "：: 　")
			if rest != "" {
				return strings.TrimSpace(rest)
			}
		}
	}
	return strings.TrimSpace(s)
}

func cleanTrailingPunct(s string) string {
	return strings.TrimRight(s, " ：:　-—、,，")
}

func formatDate(y, m, d string) string {
	mm := m
	if len(mm) == 1 {
		mm = "0" + mm
	}
	dd := d
	if len(dd) == 1 {
		dd = "0" + dd
	}
	return y + "-" + mm + "-" + dd
}
