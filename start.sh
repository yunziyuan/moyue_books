#!/bin/bash
# 个人图书管理系统启动脚本
# 默认：开发热更新模式（DEV=1）——后端监听局域网（0.0.0.0:18080）提供 API，
#       同时启动 Vite 热更新服务（默认 0.0.0.0:3000），改前端源码自动刷新；
#       手机/局域网设备访问 http://<局域网IP>:3000 也能热更新（/api、/static 自动代理到 18080）。
# 生产模式：PROD=1 ./start.sh（或 DEV=0）——按需构建前端并内嵌到后端二进制，仅监听 18080。
# 仅本机：MB_LISTEN=loopback ./start.sh
# 热更新地址/端口：VITE_HOST=127.0.0.1 VITE_PORT=3000 ./start.sh

set -e

echo "=========================================="
echo "  个人图书管理系统 - 启动脚本"
echo "=========================================="

command -v go >/dev/null 2>&1 || { echo "错误：需要安装 Go"; exit 1; }
command -v npm >/dev/null 2>&1 || { echo "错误：需要安装 Node.js/npm"; exit 1; }

PROJECT_DIR="$(cd "$(dirname "$0")" && pwd)"
DEV="${DEV:-1}"
if [ "${PROD:-0}" = "1" ]; then
  DEV=0
fi
# 默认监听局域网 IPv4（0.0.0.0）；如需仅本机可设 MB_LISTEN=loopback
export MB_LISTEN="${MB_LISTEN:-lan}"

# 探测本机局域网 IPv4 地址（用于提示手机/局域网设备访问地址）
get_lan_ip() {
  local ip=""
  if [ "$(uname)" = "Darwin" ]; then
    for iface in en0 en1 en2 en3; do
      ip="$(ipconfig getifaddr "$iface" 2>/dev/null || true)"
      if [ -n "$ip" ] && [ "$ip" != "127.0.0.1" ]; then break; fi
    done
  fi
  if [ -z "$ip" ] && command -v hostname >/dev/null 2>&1; then
    ip="$(hostname -I 2>/dev/null | awk '{for(i=1;i<=NF;i++) if($i !~ /^127\./) {print $i; exit}}')"
  fi
  if [ -z "$ip" ] && command -v ifconfig >/dev/null 2>&1; then
    ip="$(ifconfig 2>/dev/null | awk '/inet / && $2 !~ /^127\./ {print $2; exit}')"
  fi
  printf '%s' "$ip"
}
LAN_IP="$(get_lan_ip)"

# 将已打包 APK 放入前端静态资源（内容未变不刷新 mtime，不会触发无谓重建）
"$PROJECT_DIR/scripts/embed-apk.sh"

# 检查前端源码是否比内嵌产物更新，有更新才重新构建（避免每次启动都耗时）
needs_frontend_build() {
  local dist_index="$PROJECT_DIR/backend/html/dist/index.html"
  [ -f "$dist_index" ] || return 0
  local newer
  newer="$(find "$PROJECT_DIR/frontend/src" \
    "$PROJECT_DIR/frontend/public" \
    "$PROJECT_DIR/frontend/index.html" \
    "$PROJECT_DIR/frontend/vite.config.js" \
    "$PROJECT_DIR/frontend/package.json" \
    -type f -newer "$dist_index" -print -quit 2>/dev/null || true)"
  [ -n "$newer" ]
}

# [1/3] 前端生产构建并同步到后端 embed 目录（仅生产模式需要；
#       开发模式由 Vite 直接服务源码，跳过以加快启动）
echo ""
if [ "$DEV" = "1" ] && [ "${BUILD_FRONTEND:-0}" != "1" ]; then
  echo "[1/3] 开发热更新模式：跳过生产构建（改前端源码自动刷新）"
elif needs_frontend_build || [ "${BUILD_FRONTEND:-0}" = "1" ]; then
  echo "[1/3] 前端源码有更新，正在构建并同步到后端内嵌目录..."
  cd "$PROJECT_DIR/frontend"
  if [ ! -d node_modules ]; then
    echo "      首次安装前端依赖..."
    npm install
  fi
  npm run build
  rm -rf "$PROJECT_DIR/backend/html/dist"
  cp -r "$PROJECT_DIR/frontend/dist" "$PROJECT_DIR/backend/html/dist"
else
  echo "[1/3] 使用已有前端构建产物（backend/html/dist，如需强制重建：BUILD_FRONTEND=1 ./start.sh）"
fi

# [2/3] 编译并启动后端（内嵌前端；MB_LISTEN=lan 监听 0.0.0.0:18080）
echo ""
echo "[2/3] 正在编译并启动后端服务 (MB_LISTEN=${MB_LISTEN})..."
cd "$PROJECT_DIR/backend"
CGO_ENABLED=0 go build -tags nocgo -o moyue-server .

# go-fitz(nocgo/purego) 运行期需 libmupdf 共享库且版本须匹配：
# 给本机二进制注入 LC_RPATH（受限进程也会经 @rpath 找到库），并设 FZ_VERSION。
if [ "$(uname)" = "Darwin" ] && command -v brew >/dev/null 2>&1; then
  MUPDF_PREFIX="$(brew --prefix mupdf 2>/dev/null || true)"
  if [ -n "$MUPDF_PREFIX" ] && [ -f "$MUPDF_PREFIX/lib/libmupdf.dylib" ]; then
    install_name_tool -add_rpath "$MUPDF_PREFIX/lib" moyue-server 2>/dev/null || true
    export DYLD_LIBRARY_PATH="$MUPDF_PREFIX/lib${DYLD_LIBRARY_PATH:+:$DYLD_LIBRARY_PATH}"
    VER="$(readlink -f "$MUPDF_PREFIX" 2>/dev/null | grep -oE '[0-9]+\.[0-9]+\.[0-9]+' | head -1)"
    [ -n "$VER" ] && export FZ_VERSION="${FZ_VERSION:-$VER}"
  fi
fi
[ -z "$FZ_VERSION" ] && export FZ_VERSION=1.28.5

./moyue-server &
BACKEND_PID=$!
echo "      后端 PID: $BACKEND_PID"
sleep 2

# [3/3] 开发热更新服务器（默认启动；/api、/static 由 vite.config.js 代理到 18080）
VITE_HOST="${VITE_HOST:-0.0.0.0}"
VITE_PORT="${VITE_PORT:-3000}"
FRONTEND_PID=""
if [ "$DEV" = "1" ]; then
  echo ""
  echo "[3/3] 正在启动前端热更新服务 (${VITE_HOST}:${VITE_PORT}，修改源码自动刷新)..."
  cd "$PROJECT_DIR/frontend"
  [ -d node_modules ] || npm install
  ./node_modules/.bin/vite --host "$VITE_HOST" --port "$VITE_PORT" &
  FRONTEND_PID=$!
  echo "      前端 PID: $FRONTEND_PID"
  sleep 2
fi

echo ""
echo "启动完成！"
echo ""
if [ "$DEV" = "1" ]; then
  echo "  🔥 热更新入口: http://localhost:${VITE_PORT}  (改前端源码自动刷新)"
  if [ -n "$LAN_IP" ] && [ "$VITE_HOST" != "127.0.0.1" ] && [ "$VITE_HOST" != "localhost" ]; then
    echo "  📱 手机/局域网: http://${LAN_IP}:${VITE_PORT}  (同源代理 /api 到后端 18080)"
  fi
  echo "  🌐 后端 API:   http://localhost:18080  (内嵌生产页，不会热更新)"
else
  echo "  🌐 本机访问:   http://localhost:18080"
  if [ -n "$LAN_IP" ] && [ "$MB_LISTEN" != "loopback" ] && [ "$MB_LISTEN" != "off" ]; then
    echo "  📱 手机/局域网: http://${LAN_IP}:18080  (生产构建 + 同源 API，加载快)"
  fi
fi
echo ""
echo "  生产模式(无热更新)：PROD=1 ./start.sh"
echo "  仅本机监听后端：   MB_LISTEN=loopback ./start.sh"
echo "  指定热更新地址：   VITE_HOST=127.0.0.1 VITE_PORT=3000 ./start.sh"
echo "  强制重建前端：     BUILD_FRONTEND=1 ./start.sh"
echo "  按 Ctrl+C 停止服务"
echo "=========================================="

cleanup() {
  echo ''
  echo '正在关闭服务...'
  kill $BACKEND_PID $FRONTEND_PID 2>/dev/null || true
  exit 0
}
trap cleanup INT TERM

wait
