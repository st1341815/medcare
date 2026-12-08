package notify

import (
	crand "crypto/rand"
	"math/big"
	"sync"
	"time"
)

// 提醒短句池。
//
// 背景：早期版本把「药名 + 剂量」直接写进推送正文。短信、微信、钉钉、
// Server 酱这类外发渠道一旦被旁人看到、被群消息转发、被第三方留存，
// 就等于把用药史交了出去。短句池的作用是：外发渠道只承载
// 「该做某件事了」这个信号，事件细节留在站内。
//
// 两组池子：
//
//   - neutralPhrases：60 条，完全不提「药 / 病 / 治疗 / 症状」。
//     短信、邮件、webhook、Server 酱等外发渠道默认用这组。
//   - medicalPhrases：40 条，点明「用药」但不含药名、剂量、适应症。
//     只建议用在站内渠道，或用户本人独占、不会外泄的设备上。
//
// 两组合计 100 条。短句里刻意不写数字、不写时间，
// 因为这些信息由正文承载，且不同渠道的可见性不同。
var neutralPhrases = []string{
	"到点了，别忘了那件小事。",
	"时间到了，照顾一下自己。",
	"提醒一下：现在有个固定安排。",
	"嘿，该处理今天的例行事项了。",
	"此刻有一件重要的小事等你。",
	"别错过这一段的安排。",
	"到时间啦，记得完成它。",
	"例行时刻到了。",
	"现在是你计划好的时间。",
	"小提醒：该做的事别拖。",
	"时间刚好，动一下吧。",
	"这一刻，有件小事需要你。",
	"记得哦，现在有安排。",
	"到点了，给自己一点照顾。",
	"此刻有个固定动作要做。",
	"提醒：现在轮到你照顾自己了。",
	"这件事，现在处理正好。",
	"时间到，例行一下。",
	"有个小事，现在该做了。",
	"别让这一刻溜走。",
	"到点提醒，记得完成。",
	"现在是你安排的时刻。",
	"小事情，大坚持。",
	"该做的事，就在此刻。",
	"提醒你一下，现在有安排。",
	"时间到了，别忘了自己。",
	"此刻，有一件例行的事。",
	"现在，动起来。",
	"到点了，把这件事做完。",
	"例行提醒，请查收。",
	"现在有个小任务等你完成。",
	"时间到了，记得照顾好自己。",
	"今天这一刻，有安排。",
	"到点啦，别偷懒。",
	"小事不小，记得做。",
	"现在，给自己一分钟。",
	"提醒：此刻有一件事。",
	"时间到了，完成它。",
	"这一刻属于例行。",
	"到点提醒，记得哦。",
	"有件小事，现在刚好。",
	"该做的事，别等会儿。",
	"现在是你安排好的节点。",
	"小提醒：此刻有安排。",
	"时间到了，动一下。",
	"那件固定的小事，现在做。",
	"到点了，做该做的事。",
	"此刻有安排，请查收。",
	"例行时刻，照顾好自己。",
	"提醒一下，现在该做了。",
	"别错过现在这一刻。",
	"到时间了，记得完成安排。",
	"现在有一件小事，等你。",
	"这一刻该做的事，别落下。",
	"到点，例行一下。",
	"提醒：这件事别忘。",
	"到点了，给自己一点时间。",
	"该做的，现在做。",
	"现在，完成那个小安排。",
	"此刻的例行事项，请查收。",
}

var medicalPhrases = []string{
	"该吃药了，别忘了。",
	"到点啦，记得按时用药。",
	"提醒：现在是用药时间。",
	"别忘了今天的这一次用药。",
	"用药时间到，照顾好自己。",
	"按时用药，别漏了。",
	"该服药了，记得喝水。",
	"现在是你的用药时刻。",
	"小提醒：用药别拖。",
	"到点了，记得服药。",
	"用药提醒，请按时。",
	"别忘了，此刻该用药了。",
	"时间到了，该服药啦。",
	"按时用药，身体会感谢你。",
	"提醒一下：现在该用药。",
	"该吃药了，别等太久。",
	"用药时刻到，记得完成。",
	"别忘了这一次的用药。",
	"到点提醒：该服药了。",
	"现在，按时用药。",
	"服药时间到了，记得哦。",
	"该用药了，照顾好自己。",
	"提醒：别漏掉这次用药。",
	"时间刚好，该服药了。",
	"用药时间，别忘了。",
	"到点了，该吃药啦。",
	"别忘了按时服药。",
	"此刻该用药了，记得。",
	"服药提醒，请查收。",
	"现在是用药时间，别忘。",
	"该吃药了，动一下吧。",
	"用药别迟到，现在正好。",
	"提醒你：该服药了。",
	"时间到，记得用药。",
	"别忘了这一刻的用药。",
	"该服药啦，别拖。",
	"现在，完成这次用药。",
	"用药提醒：按时，别漏。",
	"到点了，服药时间。",
	"该用药了，记得照顾自己。",
}

// AllPhrases 返回全部短句（先中性后用药），供文档、前端预览或配置页使用。
func AllPhrases() []string {
	out := make([]string, 0, len(neutralPhrases)+len(medicalPhrases))
	out = append(out, neutralPhrases...)
	out = append(out, medicalPhrases...)
	return out
}

// PhraseCount 返回短句总数（应为 100）。
func PhraseCount() int { return len(neutralPhrases) + len(medicalPhrases) }

// randomIndex 用 crypto/rand 做无偏采样。
//
// 不用 math/rand 是为了避免「同一秒启动的多个实例选出同一条」这种
// 低熵巧合；也不用 % 取模，因为那会引入模偏差（虽然 100 条时偏差
// 微乎其微，但既然是隐私相关，就顺手做对）。
func randomIndex(n int) int {
	if n <= 1 {
		return 0
	}
	v, err := crand.Int(crand.Reader, big.NewInt(int64(n)))
	if err != nil {
		// 熵源不可用属于极罕见情况，退化为时间取模，宁可重复也不要空消息。
		return int(time.Now().UnixNano() % int64(n))
	}
	return int(v.Int64())
}

// PhrasePicker 随机取短句，并尽量避免连续两次取到同一句。
//
// 纯随机会出现「同一句话连发三天」的体感，用户会以为推送卡住了；
// 这里记住上一条，重试几次仍撞上才接受。
type PhrasePicker struct {
	mu   sync.Mutex
	last string
	pool []string
	pick func(int) int // 便于测试注入确定性随机源
}

// NewPhrasePicker 返回默认使用中性短句池的选择器。
func NewPhrasePicker() *PhrasePicker {
	return &PhrasePicker{pool: neutralPhrases, pick: randomIndex}
}

// Next 取一条与上一条不同的短句。
func (p *PhrasePicker) Next() string {
	p.mu.Lock()
	defer p.mu.Unlock()

	if len(p.pool) == 0 {
		return ""
	}
	for i := 0; i < 8; i++ {
		s := p.pool[p.pick(len(p.pool))]
		if s != p.last {
			p.last = s
			return s
		}
	}
	// 8 次都没换到（池子极小或随机源坏了），接受重复，保证有输出。
	s := p.pool[p.pick(len(p.pool))]
	p.last = s
	return s
}

// defaultPhrases 是包级兜底选择器，供未显式注入 PhrasePicker 的 Worker 使用。
var defaultPhrases = NewPhrasePicker()

// phrase 返回一条外发安全的短句。
func (w *Worker) phrase() string {
	if w.Phrases != nil {
		return w.Phrases.Next()
	}
	return defaultPhrases.Next()
}
