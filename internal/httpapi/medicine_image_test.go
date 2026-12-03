package httpapi

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"testing"
)

func pngBytes(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	img.Set(0, 0, color.RGBA{R: 220, G: 140, B: 90, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("编码 PNG 失败: %v", err)
	}
	return buf.Bytes()
}

// 上传图片 → DTO 带 has_image → 能取回 → 删除后 404
func TestMedicineImageAPI(t *testing.T) {
	srv, c := newTestEnv(t)
	mustLogin(t, srv, c)

	_, med := request(t, c, http.MethodPost, srv.URL+"/api/medicines",
		map[string]any{"name": "带图的药", "manufacturer": "某制药厂"})
	medID := int64(num(med, "id"))
	if med["manufacturer"] != "某制药厂" {
		t.Errorf("制造商 = %v, 期望 某制药厂", med["manufacturer"])
	}
	if has, _ := med["has_image"].(bool); has {
		t.Error("新建时不应有图片")
	}

	// 上传
	body := &bytes.Buffer{}
	w := multipart.NewWriter(body)
	part, err := w.CreateFormFile("file", "pill.png")
	if err != nil {
		t.Fatalf("构造表单失败: %v", err)
	}
	if _, err := part.Write(pngBytes(t)); err != nil {
		t.Fatalf("写入图片失败: %v", err)
	}
	w.Close()

	req, err := http.NewRequest(http.MethodPost, srv.URL+"/api/medicines/"+itoa(medID)+"/image", body)
	if err != nil {
		t.Fatalf("构造请求失败: %v", err)
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	resp, err := c.Do(req)
	if err != nil {
		t.Fatalf("上传失败: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("上传图片 = %d, 期望 200", resp.StatusCode)
	}

	// DTO 应带 has_image
	_, got := request(t, c, http.MethodGet, srv.URL+"/api/medicines/"+itoa(medID), nil)
	m, _ := got["medicine"].(map[string]any)
	if has, _ := m["has_image"].(bool); !has {
		t.Error("上传后 has_image 应为 true")
	}

	// 取回图片
	code, _ := request(t, c, http.MethodGet, srv.URL+"/api/medicines/"+itoa(medID)+"/image", nil)
	if code != http.StatusOK {
		t.Errorf("获取图片 = %d, 期望 200", code)
	}

	// 删除
	if code, _ := request(t, c, http.MethodDelete, srv.URL+"/api/medicines/"+itoa(medID)+"/image", nil); code != http.StatusOK {
		t.Fatalf("删除图片 = %d", code)
	}
	code, _ = request(t, c, http.MethodGet, srv.URL+"/api/medicines/"+itoa(medID)+"/image", nil)
	if code != http.StatusNotFound {
		t.Errorf("删除后获取 = %d, 期望 404", code)
	}
}

// 非图片内容必须被拒绝
func TestMedicineImageRejectsText(t *testing.T) {
	srv, c := newTestEnv(t)
	mustLogin(t, srv, c)

	_, med := request(t, c, http.MethodPost, srv.URL+"/api/medicines", map[string]any{"name": "测试药"})
	medID := int64(num(med, "id"))

	body := &bytes.Buffer{}
	w := multipart.NewWriter(body)
	part, _ := w.CreateFormFile("file", "fake.png")
	_, _ = part.Write([]byte("这不是图片内容"))
	w.Close()

	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/medicines/"+itoa(medID)+"/image", body)
	req.Header.Set("Content-Type", w.FormDataContentType())
	resp, err := c.Do(req)
	if err != nil {
		t.Fatalf("请求失败: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("上传文本 = %d, 期望 400", resp.StatusCode)
	}
}
