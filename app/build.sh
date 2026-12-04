#!/bin/bash
# MedCare 安卓客户端 —— 纯命令行构建，不依赖 Gradle
#
# 要求：
#   JDK 17+
#   Android SDK：platforms/android-35 + 任一 build-tools（含 aapt2/d8/apksigner/zipalign）
#
# 用法：
#   ANDROID_SDK_ROOT=/path/to/android-sdk ./build.sh
#   不设 ANDROID_SDK_ROOT 时依次尝试 /opt/android-sdk、$HOME/Android/Sdk
set -e

SDK="${ANDROID_SDK_ROOT:-}"
if [ -z "$SDK" ]; then
    for d in /opt/android-sdk "$HOME/Android/Sdk" "$HOME/Library/Android/sdk"; do
        [ -d "$d/platforms" ] && SDK="$d" && break
    done
fi
[ -n "$SDK" ] || { echo "找不到 Android SDK，请设置 ANDROID_SDK_ROOT" >&2; exit 1; }

# build-tools 目录名各版本/发行版不一（build-tools/35.0.0 或 bt/android-14），自动挑一个能用的
BT=""
for d in "$SDK"/build-tools/*/ "$SDK"/bt/*/; do
    if [ -x "${d}aapt2" ] && [ -x "${d}d8" ]; then BT="$d"; break; fi
done
[ -n "$BT" ] || { echo "没找到 build-tools（需要 aapt2 与 d8）" >&2; exit 1; }

PLATFORM=""
for v in 35 34 33; do
    [ -f "$SDK/platforms/android-$v/android.jar" ] && PLATFORM="$SDK/platforms/android-$v/android.jar" && break
done
[ -n "$PLATFORM" ] || { echo "没找到 platforms/android-3x/android.jar" >&2; exit 1; }

OUT=build
KS=medcare-release.jks
KSPASS_FILE=keystore.pass

# 版本号优先用环境变量（CI 打 tag 时注入），否则回落到 git tag，再否则 1.0.0
if [ -z "${VERSION_NAME:-}" ]; then
    VERSION_NAME=$(git describe --tags --abbrev=0 2>/dev/null | sed 's/^v//' || true)
    [ -n "$VERSION_NAME" ] || VERSION_NAME="1.0.0"
fi
VERSION_NAME="${VERSION_NAME#v}"
# versionCode 必须是单调递增的正整数，缺省用当天日期
VERSION_CODE="${VERSION_CODE:-$(date +%y%m%d)}"

cd "$(dirname "$0")"

rm -rf "$OUT"
mkdir -p "$OUT/gen" "$OUT/classes" "$OUT/dex"

echo "[1/7] 编译资源"
"${BT}aapt2" compile --dir res -o "$OUT/res.zip"

echo "[2/7] 链接资源与清单（版本 $VERSION_NAME / code $VERSION_CODE）"
"${BT}aapt2" link \
    -o "$OUT/base.apk" \
    -I "$PLATFORM" \
    --manifest AndroidManifest.xml \
    --java "$OUT/gen" \
    --min-sdk-version 24 \
    --target-sdk-version 34 \
    --version-code "$VERSION_CODE" \
    --version-name "$VERSION_NAME" \
    --auto-add-overlay \
    "$OUT/res.zip"

echo "[3/7] javac 编译"
find src "$OUT/gen" -name '*.java' > "$OUT/sources.txt"
# --release 8 用 JDK 自带的 Java 8 签名（提供 java.lang.invoke，lambda 才能编），
# android.* 从 android.jar 走普通 classpath。用 -bootclasspath 会缺 LambdaMetafactory。
javac --release 8 -encoding UTF-8 -nowarn \
    -classpath "$PLATFORM" \
    -d "$OUT/classes" \
    @"$OUT/sources.txt"

echo "[4/7] d8 转 dex"
find "$OUT/classes" -name '*.class' > "$OUT/classes.txt"
"${BT}d8" --min-api 24 --lib "$PLATFORM" --output "$OUT/dex" @"$OUT/classes.txt"

echo "[5/7] 打包"
cp "$OUT/base.apk" "$OUT/unsigned.apk"
(cd "$OUT/dex" && zip -q -X ../unsigned.apk classes.dex)

echo "[6/7] zipalign"
"${BT}zipalign" -f -p 4 "$OUT/unsigned.apk" "$OUT/aligned.apk"

echo "[7/7] 签名"
if [ ! -f "$KS" ]; then
    echo "生成签名密钥 $KS（升级 App 必须一直用同一个，请备份）"
    PASS=$(head -c 18 /dev/urandom | base64 | tr -dc 'A-Za-z0-9' | head -c 20)
    echo "$PASS" > "$KSPASS_FILE"
    chmod 600 "$KSPASS_FILE"
    keytool -genkeypair -v -keystore "$KS" -alias medcare \
        -keyalg RSA -keysize 2048 -validity 10950 \
        -storepass "$PASS" -keypass "$PASS" \
        -dname "CN=MedCare, OU=Home, O=TechFunWay, L=Hefei, ST=Anhui, C=CN" >/dev/null 2>&1
fi
PASS=$(cat "$KSPASS_FILE")
"${BT}apksigner" sign \
    --ks "$KS" --ks-key-alias medcare \
    --ks-pass "pass:$PASS" --key-pass "pass:$PASS" \
    --min-sdk-version 24 \
    --out medcare.apk "$OUT/aligned.apk"

"${BT}apksigner" verify --print-certs medcare.apk | head -4
echo
echo "构建完成：$(pwd)/medcare.apk  ($(du -h medcare.apk | cut -f1))"
