package service

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// MedicineImages 管理药品图片。
//
// 存储约定：文件落在 <data-dir>/images/medicines/，数据库里只存文件名
// （例如 "12-a1b2c3d4.jpg"）。存文件名而不是完整路径，是为了让数据目录
// 整体搬迁时不用改库。
type MedicineImages struct {
	Dir string
}

// 单张图片上限。药品包装照通常 1–3 MB，8 MB 留足余量。
const maxMedicineImageBytes = 8 << 20

func NewMedicineImages(dataDir string) *MedicineImages {
	return &MedicineImages{Dir: filepath.Join(dataDir, "images", "medicines")}
}

// 只接受这三种格式：手机拍照几乎都是 JPEG，截图是 PNG，WebP 体积小。
var allowedImageTypes = map[string]string{
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/webp": ".webp",
}

// Save 保存一张药品图片，返回存库用的文件名。
func (m *MedicineImages) Save(medicineID int64, src io.Reader) (string, error) {
	// 先整体读进内存：既要准确判断 MIME，又要防止超大文件占满磁盘。
	// 上限 8 MB，读满即拒，不会把大文件真的读进来。
	data, err := io.ReadAll(io.LimitReader(src, maxMedicineImageBytes+1))
	if err != nil {
		return "", fmt.Errorf("读取图片失败: %w", err)
	}
	if len(data) == 0 {
		return "", fmt.Errorf("图片内容为空")
	}
	if len(data) > maxMedicineImageBytes {
		return "", fmt.Errorf("图片不能超过 %d MB", maxMedicineImageBytes>>20)
	}

	// 用内容嗅探而不是扩展名：改后缀的恶意文件挡得住。
	contentType := http.DetectContentType(data)
	ext, ok := allowedImageTypes[contentType]
	if !ok {
		return "", fmt.Errorf("只支持 JPG / PNG / WebP 图片，当前是 %s", contentType)
	}

	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("生成文件名失败: %w", err)
	}
	name := fmt.Sprintf("%d-%s%s", medicineID, hex.EncodeToString(buf), ext)

	if err := os.MkdirAll(m.Dir, 0o755); err != nil {
		return "", fmt.Errorf("创建图片目录失败: %w", err)
	}
	path := filepath.Join(m.Dir, name)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return "", fmt.Errorf("写入图片失败: %w", err)
	}
	return name, nil
}

// Abs 把存库的文件名解析成绝对路径，并挡住路径穿越。
func (m *MedicineImages) Abs(name string) (string, error) {
	if name == "" || name != filepath.Base(name) || strings.ContainsAny(name, `/\`) {
		return "", fmt.Errorf("图片名无效")
	}
	path := filepath.Join(m.Dir, name)
	if _, err := os.Stat(path); err != nil {
		return "", fmt.Errorf("图片不存在")
	}
	return path, nil
}

// Delete 删除图片。文件不存在不算错误（幂等）。
func (m *MedicineImages) Delete(name string) error {
	if name == "" {
		return nil
	}
	p, err := m.Abs(name)
	if err != nil {
		return nil // 已经没了
	}
	return os.Remove(p)
}
