package service

import (
	"regexp"
	"strings"

	"medcare/internal/model"
)

// 归一化时要去掉的部分：括号内容、规格剂量、空白。
var (
	parenRe  = regexp.MustCompile(`[（(][^）)]*[）)]`)
	specRe   = regexp.MustCompile(`\d+(?:\.\d+)?\s*(?:mg|MG|g|G|ml|mL|ML|μg|ug|IU|万单位|单位)`)
	spaceRe  = regexp.MustCompile(`[\s　]+`)
)

// NormalizeMedicineName 把药名压成可比较的形式。
//
// 处方 OCR 读出来的名字常带规格与括号说明（「阿莫西林胶囊(再林) 0.25g×24粒」），
// 而药品档案里存的是干净名字（「阿莫西林胶囊」）。不归一化就没法比。
func NormalizeMedicineName(s string) string {
	s = strings.TrimSpace(s)
	s = parenRe.ReplaceAllString(s, "")
	s = specRe.ReplaceAllString(s, "")
	s = spaceRe.ReplaceAllString(s, "")
	return strings.TrimRight(s, "：:、,，-—")
}

// MatchMedicine 从药品档案里找与 OCR 名称最接近的一条。
// 返回 nil 表示没找到可信的匹配（交给用户手动选）。
func MatchMedicine(meds []model.Medicine, name string) *model.Medicine {
	target := NormalizeMedicineName(name)
	if len([]rune(target)) < 2 {
		return nil
	}
	var best *model.Medicine
	bestScore := 0
	for i := range meds {
		cand := NormalizeMedicineName(meds[i].Name)
		if cand == "" {
			continue
		}
		score := nameScore(target, cand)
		if score > bestScore {
			bestScore = score
			best = &meds[i]
		}
	}
	// 阈值 70：只接受「完全相同」和「包含且长度接近」，
	// 低分匹配宁可留空让用户选，也不要自动填错药。
	if bestScore < 70 {
		return nil
	}
	return best
}

// nameScore 给两个归一化后的药名打分。
func nameScore(a, b string) int {
	if a == b {
		return 100
	}
	ra, rb := []rune(a), []rune(b)

	// 包含关系：短的被长的包含，且长度差不超过 4 个字
	if strings.Contains(a, b) || strings.Contains(b, a) {
		short, long := ra, rb
		if len(ra) > len(rb) {
			short, long = rb, ra
		}
		diff := len(long) - len(short)
		if diff <= 2 {
			return 90
		}
		if diff <= 4 {
			return 78
		}
		return 55
	}

	// 前缀相同且只差一两个字的（「阿莫西林胶囊」vs「阿莫西林胶囊剂」）
	n := len(ra)
	if len(rb) < n {
		n = len(rb)
	}
	common := 0
	for i := 0; i < n; i++ {
		if ra[i] != rb[i] {
			break
		}
		common++
	}
	if common >= 4 && len(ra)-common <= 2 && len(rb)-common <= 2 {
		return 72
	}
	return 0
}
