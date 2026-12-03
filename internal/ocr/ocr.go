// Package ocr 调用本机 OCR 引擎把药品包装照片读成文字，再从中提取药品字段。
//
// 设计取舍：
//   - 引擎是外部进程（rapidocr 的 Python 实现），不是为了省依赖而硬编 CGO ——
//     我们全项目 CGO_ENABLED=0，引入 tesseract 绑定会毁掉跨架构交叉编译。
//   - OCR 是「增强」不是「必需」：引擎不可用时接口返回明确错误，
//     用户仍可手填表单，主流程不受影响。
package ocr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// ErrUnavailable 表示本机没有可用的 OCR 引擎。
var ErrUnavailable = errors.New("本机未找到可用的 OCR 引擎")

// Line 是 OCR 识别出的一行文字。
type Line struct {
	Text   string  `json:"text"`
	Score  float64 `json:"score"`
	Top    float64 `json:"top"`
	Left   float64 `json:"left"`
	Height float64 `json:"height"`
}

// Engine 是一次 OCR 调用的执行器。
type Engine struct {
	Python     string
	Script     string
	PythonPath string // 显式传给子进程的 PYTHONPATH（空则继承当前环境）
	Timeout    time.Duration
}

// 飞牛系统里自带的 Python 3.12 应用路径（rapidocr 的依赖装在这套环境里）。
var knownPythons = []string{
	"/var/apps/python312/target/bin/python3.12",
	"/var/apps/python312/target/bin/python3",
}

// New 探测本机可用的 OCR 引擎。探测不到时返回的 Engine 里 Python/Script 为空，
// 调用 Available() 判断。
func New() *Engine {
	e := &Engine{Timeout: 45 * time.Second}
	e.Python = detectPython()
	e.Script = detectScript()
	e.PythonPath = os.Getenv("MEDCARE_OCR_PYTHONPATH")
	return e
}

// Available 报告引擎是否可以调用。
func (e *Engine) Available() bool {
	return e != nil && e.Python != "" && e.Script != ""
}

// Describe 返回引擎信息，用于界面上说明「用的是哪个 OCR」。
func (e *Engine) Describe() string {
	if !e.Available() {
		return ""
	}
	return fmt.Sprintf("%s + %s", filepath.Base(e.Python), filepath.Base(e.Script))
}

// detectPython 找一个「真的能 import rapidocr」的 python。
//
// 不能只看 PATH 里的 python3：系统 python 通常没装 rapidocr，
// 而飞牛的 python312 应用才带这套依赖。所以逐个试 import，第一个成功的才算数。
func detectPython() string {
	cands := make([]string, 0, 4)
	if p := os.Getenv("MEDCARE_OCR_PYTHON"); p != "" {
		cands = append(cands, p)
	}
	cands = append(cands, knownPythons...)
	if p, err := exec.LookPath("python3"); err == nil {
		cands = append(cands, p)
	}
	for _, p := range cands {
		if pythonHasRapidOCR(p) {
			return p
		}
	}
	return ""
}

// pythonHasRapidOCR 跑一次 `python -c "import rapidocr"` 验证依赖齐全。
// 限时 6 秒，避免某个 python 卡住拖慢启动。
func pythonHasRapidOCR(python string) bool {
	if _, err := os.Stat(python); err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, python, "-c", "import rapidocr")
	cmd.Env = os.Environ()
	return cmd.Run() == nil
}

// detectScript 找随包分发的 ocr.py。
// 打包后它和可执行文件同级（app/ocr/ocr.py），开发时在项目的 ocr/ocr.py。
func detectScript() string {
	if p := os.Getenv("MEDCARE_OCR_SCRIPT"); p != "" {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	candidates := []string{}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(dir, "ocr", "ocr.py"),
			filepath.Join(dir, "..", "ocr", "ocr.py"),
		)
	}
	candidates = append(candidates, "ocr/ocr.py")
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// Recognize 对图片执行 OCR，返回按版面顺序排列的文字行。
func (e *Engine) Recognize(ctx context.Context, imagePath string) ([]Line, error) {
	if !e.Available() {
		return nil, ErrUnavailable
	}
	timeout := e.Timeout
	if timeout <= 0 {
		timeout = 45 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, e.Python, e.Script, imagePath)
	// 继承当前环境：rapidocr 依赖 PYTHONPATH 里的 numpy 等依赖
	cmd.Env = os.Environ()
	if e.PythonPath != "" {
		cmd.Env = append(cmd.Env, "PYTHONPATH="+e.PythonPath)
	}
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return nil, fmt.Errorf("OCR 超时（%s）", timeout)
		}
		var stderr string
		if ee, ok := err.(*exec.ExitError); ok && len(ee.Stderr) > 0 {
			stderr = string(ee.Stderr)
		}
		if stderr == "" {
			stderr = err.Error()
		}
		return nil, fmt.Errorf("OCR 执行失败: %s", trim(stderr, 300))
	}

	var payload struct {
		Lines []Line `json:"lines"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(out, &payload); err != nil {
		return nil, fmt.Errorf("OCR 输出无法解析: %s", trim(string(out), 200))
	}
	if payload.Error != "" {
		return nil, fmt.Errorf("OCR 引擎报错: %s", payload.Error)
	}
	return payload.Lines, nil
}

func trim(s string, n int) string {
	s = string([]rune(s))
	if len([]rune(s)) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}
