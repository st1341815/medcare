import json
import sys

# 被 Go 后端调用：python3 ocr.py <image>，stdout 输出 {"lines": [...]}
#
# 为什么不用 rapidocr 的命令行入口：它的 __main__ 会 print 整个 RapidOCROutput
# （含整张图的 numpy 数组），没法在程序里解析。这里只取文本、置信度和包围盒。


def main() -> int:
    if len(sys.argv) < 2:
        print(json.dumps({"error": "缺少图片路径", "lines": []}, ensure_ascii=False))
        return 2

    try:
        from rapidocr import RapidOCR
    except Exception as exc:  # noqa: BLE001
        print(json.dumps({"error": f"rapidocr 不可用: {exc}", "lines": []}, ensure_ascii=False))
        return 3

    try:
        engine = RapidOCR()
        result = engine(sys.argv[1])
    except Exception as exc:  # noqa: BLE001
        print(json.dumps({"error": f"识别失败: {exc}", "lines": []}, ensure_ascii=False))
        return 4

    texts = list(getattr(result, "txts", None) or [])
    scores = list(getattr(result, "scores", None) or [])
    boxes = getattr(result, "boxes", None)

    lines = []
    for i, text in enumerate(texts):
        if not text:
            continue
        item = {
            "text": str(text),
            "score": float(scores[i]) if i < len(scores) else 0.0,
        }
        if boxes is not None and i < len(boxes):
            box = boxes[i]
            xs = [float(p[0]) for p in box]
            ys = [float(p[1]) for p in box]
            item["left"] = min(xs)
            item["top"] = min(ys)
            item["height"] = max(ys) - min(ys)
        lines.append(item)

    # 按「行（按高度聚档）→ 从左到右」排序，接近人读包装的顺序
    lines.sort(key=lambda x: (round(x.get("top", 0) / 12), x.get("left", 0)))
    print(json.dumps({"lines": lines}, ensure_ascii=False))
    return 0


if __name__ == "__main__":
    sys.exit(main())
