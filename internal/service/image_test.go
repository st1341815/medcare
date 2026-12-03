package service

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func makePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{R: 200, G: 120, B: 80, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("编码 PNG 失败: %v", err)
	}
	return buf.Bytes()
}

func makeJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatalf("编码 JPEG 失败: %v", err)
	}
	return buf.Bytes()
}

func TestSaveImageByContentNotExtension(t *testing.T) {
	m := NewMedicineImages(t.TempDir())

	// 名字假装是 .png，内容是 JPEG —— 应被识别为 jpg
	name, err := m.Save(7, bytes.NewReader(makeJPEG(t, 4, 4)))
	if err != nil {
		t.Fatalf("保存失败: %v", err)
	}
	if !strings.HasSuffix(name, ".jpg") {
		t.Errorf("文件名 = %q, 期望 .jpg（按内容嗅探而非扩展名）", name)
	}
	if !strings.HasPrefix(name, "7-") {
		t.Errorf("文件名 = %q, 期望以药品 ID 开头", name)
	}
	if _, err := m.Abs(name); err != nil {
		t.Errorf("保存后应能解析路径: %v", err)
	}
}

func TestSavePNG(t *testing.T) {
	m := NewMedicineImages(t.TempDir())
	name, err := m.Save(3, bytes.NewReader(makePNG(t, 2, 2)))
	if err != nil {
		t.Fatalf("保存失败: %v", err)
	}
	if !strings.HasSuffix(name, ".png") {
		t.Errorf("文件名 = %q, 期望 .png", name)
	}
}

func TestRejectNonImage(t *testing.T) {
	m := NewMedicineImages(t.TempDir())
	if _, err := m.Save(1, strings.NewReader("这不是图片")); err == nil {
		t.Error("文本文件应被拒绝")
	}
}

func TestRejectEmpty(t *testing.T) {
	m := NewMedicineImages(t.TempDir())
	if _, err := m.Save(1, bytes.NewReader(nil)); err == nil {
		t.Error("空文件应被拒绝")
	}
}

func TestRejectOversize(t *testing.T) {
	m := NewMedicineImages(t.TempDir())
	// 构造一个超过 8MB 的 PNG 头 + 大量填充
	head := makePNG(t, 2, 2)
	big := append(head, bytes.Repeat([]byte{0}, maxMedicineImageBytes+1024)...)
	if _, err := m.Save(1, bytes.NewReader(big)); err == nil {
		t.Error("超过 8MB 的图片应被拒绝")
	}
}

func TestDeleteImage(t *testing.T) {
	dir := t.TempDir()
	m := NewMedicineImages(dir)
	name, err := m.Save(1, bytes.NewReader(makePNG(t, 2, 2)))
	if err != nil {
		t.Fatalf("保存失败: %v", err)
	}
	if err := m.Delete(name); err != nil {
		t.Fatalf("删除失败: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "images", "medicines", name)); !os.IsNotExist(err) {
		t.Error("文件应已删除")
	}
	// 再删一次不应报错（幂等）
	if err := m.Delete(name); err != nil {
		t.Errorf("重复删除应幂等，实际报错: %v", err)
	}
}

func TestAbsRejectsTraversal(t *testing.T) {
	m := NewMedicineImages(t.TempDir())
	for _, bad := range []string{"../etc/passwd", "a/b.png", "", ".", `..\win.ini`} {
		if _, err := m.Abs(bad); err == nil {
			t.Errorf("非法文件名 %q 应被拒绝", bad)
		}
	}
}
