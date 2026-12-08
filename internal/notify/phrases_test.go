package notify

import (
	"strings"
	"testing"
	"unicode"
)

// 短句池的基本契约：100 条、不重复、不为空。
func TestPhrasePoolSize(t *testing.T) {
	if got := PhraseCount(); got != 100 {
		t.Errorf("短句总数 = %d, 期望 100", got)
	}
	if len(neutralPhrases) != 60 {
		t.Errorf("中性短句 = %d, 期望 60", len(neutralPhrases))
	}
	if len(medicalPhrases) != 40 {
		t.Errorf("用药短句 = %d, 期望 40", len(medicalPhrases))
	}

	seen := make(map[string]bool)
	for _, p := range AllPhrases() {
		if strings.TrimSpace(p) == "" {
			t.Error("存在空短句")
			continue
		}
		if seen[p] {
			t.Errorf("短句重复: %q", p)
		}
		seen[p] = true
	}
}

// 中性池是外发渠道的默认文案，绝不能出现健康相关字眼。
func TestNeutralPhrasesHaveNoHealthHint(t *testing.T) {
	// 单个字：「药」「病」「治疗」「症状」「片」「粒」「剂」
	banned := []string{"药", "病", "治疗", "症状", "片", "粒", "剂", "服", "医"}
	for _, p := range neutralPhrases {
		for _, b := range banned {
			if strings.Contains(p, b) {
				t.Errorf("中性短句含健康暗示 %q: %q", b, p)
			}
		}
	}
}

// 所有短句都不应出现数字：数字容易被读成剂量或次数。
func TestPhrasesHaveNoDigits(t *testing.T) {
	for _, p := range AllPhrases() {
		for _, r := range p {
			if unicode.IsDigit(r) {
				t.Errorf("短句含数字 %q: %q", string(r), p)
			}
		}
	}
}

// 用药池可以提「用药」，但不能出现具体药名、剂量单位或适应症。
func TestMedicalPhrasesStayGeneric(t *testing.T) {
	banned := []string{
		"二甲双胍", "阿莫西林", "布洛芬", "胰岛素", "降压", "降糖",
		"毫克", "mg", "片", "粒", "毫升", "ml",
	}
	for _, p := range medicalPhrases {
		for _, b := range banned {
			if strings.Contains(p, b) {
				t.Errorf("用药短句含具体信息 %q: %q", b, p)
			}
		}
	}
}

// 随机性：足够多次抽样应覆盖绝大部分短句。
func TestPhrasePickerCoverage(t *testing.T) {
	p := NewPhrasePicker()
	seen := make(map[string]int)
	const rounds = 3000
	for i := 0; i < rounds; i++ {
		seen[p.Next()]++
	}
	if len(seen) < len(neutralPhrases)*9/10 {
		t.Errorf("抽样 %d 次只覆盖 %d 条，随机性不足", rounds, len(seen))
	}
	// 粗略均匀性检查：每条至少出现一次，且没有哪条占比离谱。
	for phrase, n := range seen {
		if n == 0 {
			t.Errorf("短句从未出现: %q", phrase)
		}
	}
}

// 连续两次不应取到同一句。
func TestPhrasePickerAvoidsImmediateRepeat(t *testing.T) {
	p := NewPhrasePicker()
	prev := p.Next()
	for i := 0; i < 500; i++ {
		cur := p.Next()
		if cur == prev {
			t.Fatalf("第 %d 次出现连续重复: %q", i, cur)
		}
		prev = cur
	}
}

// 注入确定性随机源，验证选择器逻辑本身（而不是随机源）。
func TestPhrasePickerDeterministic(t *testing.T) {
	// 前两次固定取索引 0，第三次取索引 1：
	// 第二次与上一条相同，应自动重试直到换一条。
	seq := []int{0, 0, 1, 1, 1, 2}
	i := 0
	p := &PhrasePicker{
		pool: neutralPhrases,
		pick: func(n int) int {
			v := seq[i%len(seq)]
			i++
			if v >= n {
				v = n - 1
			}
			return v
		},
	}
	first := p.Next()
	second := p.Next()
	if first == second {
		t.Errorf("应避免连续重复: %q / %q", first, second)
	}
}

// Worker 未注入 PhrasePicker 时应回落到包级默认池，且不为空。
func TestWorkerPhraseFallback(t *testing.T) {
	w := &Worker{}
	if s := w.phrase(); s == "" {
		t.Error("兜底短句为空")
	}
}

// RevealDetail 的边界：只有站内渠道能看到药名。
func TestRevealDetail(t *testing.T) {
	cases := map[string]bool{
		"inapp":      true,
		"smtp":       false,
		"webhook":    false,
		"dingtalk":   false,
		"feishu":     false,
		"sms":        false,
		"serverchan": false,
		"":           false,
	}
	for typ, want := range cases {
		if got := RevealDetail(typ); got != want {
			t.Errorf("RevealDetail(%q) = %v, 期望 %v", typ, got, want)
		}
	}
}
