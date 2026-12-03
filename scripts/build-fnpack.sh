#!/usr/bin/env bash
# 打飞牛 fpk：交叉编译 + 组装 + fnpack build
#
# 用法：bash scripts/build-fnpack.sh [amd64|arm64|both]
# 产物：release/<版本>/medcare-lite_<版本>_{x86,arm64}.fpk
#
# 本项目 CGO_ENABLED=0（纯 Go SQLite），交叉编译只需换 GOARCH，
# 不需要 gcc / QEMU / zig —— 这是重写时选 modernc.org/sqlite 的直接收益。
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

# fpk 的 version 字段只接受 x.y.z[-r]（不能带 -beta 这类后缀），
# 而界面要显示 beta 标记，所以拆成两个值：
#   VERSION → 写进 manifest（安装包版本，必须合规）
#   LABEL   → 注入二进制（界面与 /api/version 显示）
VERSION="$(tr -d '\n' < VERSION)"
LABEL="$(cat VERSION_LABEL 2>/dev/null | tr -d '\n' || true)"
[ -n "$LABEL" ] || LABEL="$VERSION"
APP_NAME="$(awk -F'=' '/^appname/ {gsub(/^[ \t]+|[ \t]+$/, "", $2); print $2}' fnpack/manifest)"
[ -n "$APP_NAME" ] || { echo "✗ 无法从 manifest 读取 appname" >&2; exit 1; }

OUT="release/${VERSION}"

command -v fnpack >/dev/null 2>&1 || {
  echo "✗ 未找到 fnpack（飞牛打包工具），请先安装 https://developer.fnnas.com/" >&2
  exit 1
}

echo "→ 构建前端（飞牛网关前缀版）"
# 网关下 SPA 挂在 /app/<appname>/ 前缀下，资源与 API 路径都必须带这个前缀，
# 否则网关转发的请求会打到根路径 404。
(cd web && VITE_BASE_PATH="/app/${APP_NAME}/" npm run build >/dev/null)

mkdir -p "$OUT" build

build_one() {
  local goarch="$1" filearch="$2" platform="$3"

  echo "→ 编译 linux/${goarch}（CGO_ENABLED=0）"
  CGO_ENABLED=0 GOOS=linux GOARCH="$goarch" \
    go build -trimpath -ldflags "-s -w -X main.version=${LABEL}" \
    -o "build/medcare-linux-${goarch}" ./cmd/medcare

  local pack="build/pack-${goarch}"
  rm -rf "$pack"
  mkdir -p "$pack/app"
  cp -r fnpack/cmd fnpack/config fnpack/wizard "$pack/"
  cp -r fnpack/app/ui "$pack/app/"
  # OCR 脚本随包分发：安装后与 medcare 同级（${TRIM_APPDEST}/ocr/ocr.py）
  cp -r ocr "$pack/app/"

  # OCR 运行时（rapidocr + numpy + opencv + onnxruntime + 模型，压缩后约 140MB）。
  # 打进包内由 install_callback 解压，这样装完即可拍照识别、不依赖外网。
  # 压缩产物缓存在 build/ 下，源码没变就不重复压（压一次要几分钟）。
  if [ -f "build/ocr-runtime.tar.gz" ]; then
    cp "build/ocr-runtime.tar.gz" "$pack/app/"
  elif [ -d "${OCR_PYLIBS:-}" ]; then
    echo "→ 首次打包：压缩 OCR 运行时（约 140MB，只需一次）"
    ( cd "${OCR_PYLIBS}" && tar czf "$ROOT/build/ocr-runtime.tar.gz" . )
    cp "build/ocr-runtime.tar.gz" "$pack/app/"
  else
    echo "  ⚠ 未提供 OCR 运行时（设置 OCR_PYLIBS=<pylibs 路径>），拍照识别需另行安装" >&2
  fi
  cp fnpack/ICON.PNG fnpack/ICON_256.PNG "$pack/"
  cp "build/medcare-linux-${goarch}" "$pack/app/medcare"
  chmod 755 "$pack/app/medcare"
  cp -R web/dist/. "$pack/app/ui/"

  sed "s/^platform.*/platform                    = ${platform}/" fnpack/manifest > "$pack/manifest"
  sed -i "s/^version.*/version                     = ${VERSION}/" "$pack/manifest"
  find "$pack" -name '.DS_Store' -delete

  ( cd "$pack" && fnpack build --nosign )

  local produced="$pack/${APP_NAME}.fpk"
  [ -f "$produced" ] || produced="build/${APP_NAME}.fpk"
  [ -f "$produced" ] || { echo "✗ 打包失败：未找到 fpk" >&2; exit 1; }

  mv "$produced" "$OUT/${APP_NAME}_${VERSION}_${filearch}.fpk"
  rm -rf "$pack"
  echo "  ✓ ${OUT}/${APP_NAME}_${VERSION}_${filearch}.fpk"
}

case "${1:-both}" in
  amd64 | x86) build_one amd64 x86 x86 ;;
  arm64) build_one arm64 arm64 arm ;;
  both)
    build_one amd64 x86 x86
    build_one arm64 arm64 arm
    ;;
  *)
    echo "用法: $0 [amd64|arm64|both]" >&2
    exit 1
    ;;
esac

echo
echo "产物："
ls -lh "$OUT"/*.fpk

# 打包用的是网关前缀版 dist；恢复成标准版，免得后续直接跑二进制时资源 404
echo "→ 恢复标准前端构建（直连端口用）"
(cd web && npm run build >/dev/null)
echo "✓ 完成"
