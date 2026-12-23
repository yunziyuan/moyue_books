#!/usr/bin/env bash
# =============================================================================
# 将已打包的 Android APK 作为前端静态资源嵌入构建产物
#
# 选取策略（releases/app/*.apk）：
#   1) 优先匹配当前 APP_VERSION 的包；
#   2) 同版本优先 release 包；
#   3) 其余按修改时间取最新。
# 也可用环境变量 MOYUE_APK 直接指定 APK 路径（CI / 自定义打包）。
#
# 产物写入 frontend/public/download/：
#   - moyue.apk  ：固定文件名，vite build 复制到 dist/download/moyue.apk，
#                  再由 backend/html/embed.go 的 go:embed all:dist 内嵌进单二进制；
#   - info.json  ：版本 / 体积 / 原始文件名，供下载页展示。
# 下载链接：/<prefix>/download/moyue.apk（prefix 为飞牛网关前缀时自动带上）。
# =============================================================================
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
APK_DIR="$ROOT/releases/app"
OUT_DIR="$ROOT/frontend/public/download"
VERSION_JS="$ROOT/frontend/src/utils/version.js"

VERSION="$(grep '^export const APP_VERSION' "$VERSION_JS" 2>/dev/null | sed -E "s/.*'([^']+)'.*/\1/" | tr -d '\r')"
VERSION="${VERSION:-0.0.0}"

mtime() {
  if [ "$(uname)" = "Darwin" ]; then
    stat -f %m "$1" 2>/dev/null || echo 0
  else
    stat -c %Y "$1" 2>/dev/null || echo 0
  fi
}

BEST=""
if [ -n "${MOYUE_APK:-}" ] && [ -f "$MOYUE_APK" ]; then
  BEST="$MOYUE_APK"
else
  shopt -s nullglob
  APKS=("$APK_DIR"/*.apk)
  BEST_VER=-1
  BEST_REL=-1
  BEST_MTIME=-1
  for f in "${APKS[@]}"; do
    base="$(basename "$f")"
    ver_match=0
    [[ "$base" == *"v${VERSION}-"* ]] && ver_match=1
    rel=0
    [[ "$base" == *-release.apk ]] && rel=1
    mt="$(mtime "$f")"
    if [ "$ver_match" -gt "$BEST_VER" ] || \
       { [ "$ver_match" -eq "$BEST_VER" ] && [ "$rel" -gt "$BEST_REL" ]; } || \
       { [ "$ver_match" -eq "$BEST_VER" ] && [ "$rel" -eq "$BEST_REL" ] && [ "$mt" -gt "$BEST_MTIME" ]; }; then
      BEST="$f"
      BEST_VER=$ver_match
      BEST_REL=$rel
      BEST_MTIME=$mt
    fi
  done
fi

mkdir -p "$OUT_DIR"
if [ -z "$BEST" ]; then
  echo "[embed-apk] 未找到 APK（$APK_DIR），跳过内嵌；下载页将显示暂不可用" >&2
  rm -f "$OUT_DIR/moyue.apk" "$OUT_DIR/info.json"
  exit 0
fi

FILENAME="$(basename "$BEST")"
BUILD_TYPE="debug"
[[ "$FILENAME" == *-release.apk ]] && BUILD_TYPE="release"
SIZE="$(wc -c < "$BEST" | tr -d ' ')"

INFO_JSON="{
  \"version\": \"${VERSION}\",
  \"build\": \"${BUILD_TYPE}\",
  \"filename\": \"${FILENAME}\",
  \"size\": ${SIZE},
  \"apk_url\": \"download/moyue.apk\"
}"

# 内容未变时不覆盖 mtime，避免 start.sh 的增量构建检查每次都触发全量重建
if cmp -s "$BEST" "$OUT_DIR/moyue.apk" && [ -f "$OUT_DIR/info.json" ] && \
   [ "$(cat "$OUT_DIR/info.json")" = "$INFO_JSON" ]; then
  echo "[embed-apk] APK 未变化，沿用：$FILENAME -> frontend/public/download/moyue.apk"
  exit 0
fi

cp -f "$BEST" "$OUT_DIR/moyue.apk"
printf '%s\n' "$INFO_JSON" > "$OUT_DIR/info.json"
echo "[embed-apk] 已内嵌 APK：$FILENAME ($((SIZE / 1024 / 1024)) MB, ${BUILD_TYPE}) -> frontend/public/download/moyue.apk"
