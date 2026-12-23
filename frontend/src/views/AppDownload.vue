<template>
  <div class="download-page">
    <div class="bg-glow bg-glow-1"></div>
    <div class="bg-glow bg-glow-2"></div>

    <!-- 页面头部：与书架 / 统计等页面保持一致的标题栏 -->
    <div class="page-head cardIn" style="--i: 0">
      <div class="head-title">
        <span class="head-title-icon"><el-icon :size="22"><Cellphone /></el-icon></span>
        <div class="head-title-text">
          <h2>下载 App</h2>
          <p>扫码安装安卓客户端，连接服务器即可随时阅读、听书，数据与网页版同步</p>
        </div>
      </div>
      <span class="head-version">Android APK · v{{ appInfo.version }}</span>
    </div>

    <main class="download-card cardIn" style="--i: 1">
      <div class="card-intro">
        <h3 class="intro-title">安装到手机</h3>
        <p class="intro-desc">
          用手机扫描右侧二维码，或点击下方按钮下载安装包。首次启动后填写服务器地址即可连接你的书库。
        </p>

        <div class="feature-list">
          <div class="feature-item">
            <el-icon><Reading /></el-icon>
            <span>书架、分类、收藏夹与网页版实时同步</span>
          </div>
          <div class="feature-item">
            <el-icon><Headset /></el-icon>
            <span>支持在线阅读、有声书与后台播放</span>
          </div>
          <div class="feature-item">
            <el-icon><Connection /></el-icon>
            <span>首次启动填写服务器地址即可连接书库</span>
          </div>
        </div>

        <div class="apk-meta">
          <span class="meta-chip">{{ appInfo.build === 'release' ? '正式版' : '测试版' }}</span>
          <span v-if="appInfo.size" class="meta-chip">{{ sizeText }}</span>
        </div>

        <div v-if="apkAvailable" class="card-actions">
          <el-button
            type="primary"
            class="download-btn"
            tag="a"
            :href="apkPath"
            :download="appInfo.filename || 'moyue.apk'"
            :icon="Download"
          >直接下载 APK</el-button>
          <el-button :icon="DocumentCopy" @click="copyLink">复制下载链接</el-button>
        </div>
        <el-alert
          v-else
          class="unavailable"
          type="warning"
          :closable="false"
          show-icon
          title="当前部署未包含 APK 安装包"
          description="请先执行 ./build-android.sh 打包，再运行 ./build.sh 或 ./fnos/build.sh 重新构建。"
        />
      </div>

      <div class="card-qr">
        <div class="qr-title"><el-icon><Grid /></el-icon><span>扫码下载安装</span></div>
        <div class="qr-box">
          <img v-if="qrDataUrl && apkAvailable" :src="qrDataUrl" alt="APK 下载二维码" class="qr-img" />
          <div v-else class="qr-empty">
            <el-icon :size="32"><Grid /></el-icon>
            <span>{{ apkAvailable ? '二维码生成中…' : '暂无安装包' }}</span>
          </div>
        </div>
        <p class="qr-tip">用手机相机或浏览器扫一扫，即可下载安装包</p>

        <el-alert
          v-if="isLocalHost && !customBase"
          class="local-warn"
          type="info"
          :closable="false"
          show-icon
          title="当前是本机地址"
          description="手机无法访问 localhost，请改用局域网 IP 访问本页，或在下方填写手机可访问的地址。"
        />

        <div class="qr-custom">
          <div class="qr-custom-label">自定义下载域名</div>
          <div class="qr-custom-row">
            <el-input
              v-model="customBaseInput"
              size="small"
              placeholder="如 http://192.168.1.10:18080"
              clearable
              @keyup.enter="applyCustomBase"
            />
            <el-button size="small" :icon="Refresh" @click="applyCustomBase">更新</el-button>
          </div>
        </div>
        <div v-if="qrUrl" class="qr-url" :title="qrUrl">{{ qrUrl }}</div>
      </div>
    </main>

    <p class="page-foot">墨阅图书 · 个人图书管理与阅读</p>
  </div>
</template>

<script setup>
import { computed, onMounted, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import QRCode from 'qrcode'
import {
  Cellphone, Download, Reading, Headset, Connection,
  DocumentCopy, Grid, Refresh
} from '@element-plus/icons-vue'
import { staticBase } from '@/config'
import { APP_VERSION } from '@/utils/version'

// 静态资源基础地址：同源根路径 ''、飞牛网关 '/app/moyue'、安卓原生端为已保存的服务器地址
const assetBase = staticBase()
const apkPath = `${assetBase}/download/moyue.apk`
const infoPath = `${assetBase}/download/info.json`

const apkAvailable = ref(false)
const appInfo = ref({ version: APP_VERSION, build: 'debug', filename: '', size: 0 })
const qrDataUrl = ref('')
const customBaseInput = ref('')
const customBase = ref('')

const isLocalHost = computed(
  () => /^(localhost|127\.0\.0\.1|\[::1\])$/i.test(window.location.hostname || '')
)

const sizeText = computed(() => {
  const s = Number(appInfo.value.size) || 0
  return s >= 1024 * 1024 ? `${(s / 1024 / 1024).toFixed(1)} MB` : `${Math.ceil(s / 1024)} KB`
})

// 二维码内容：有 APK 时指向 APK 直链；否则指向下载页本身
const qrUrl = computed(() => {
  const defaultBase = assetBase.startsWith('http')
    ? assetBase
    : `${window.location.origin}${assetBase}`
  const base = (customBase.value || defaultBase).replace(/\/+$/, '')
  if (!base || base === 'null') return ''
  return apkAvailable.value ? `${base}/download/moyue.apk` : `${base}/#/download`
})

const applyCustomBase = () => {
  const raw = customBaseInput.value.trim().replace(/\/+$/, '')
  if (raw && !/^https?:\/\//i.test(raw)) {
    ElMessage.warning('请填写完整地址，例如 http://192.168.1.10:18080')
    return
  }
  customBase.value = raw
  if (raw) ElMessage.success('二维码已更新')
}

watch(qrUrl, async (url) => {
  if (!url) {
    qrDataUrl.value = ''
    return
  }
  try {
    qrDataUrl.value = await QRCode.toDataURL(url, {
      width: 240,
      margin: 2,
      errorCorrectionLevel: 'M',
      color: { dark: '#0f172a', light: '#ffffff' }
    })
  } catch {
    qrDataUrl.value = ''
  }
}, { immediate: true })

const copyLink = async () => {
  const text = qrUrl.value
  if (!text) return
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text)
    } else {
      const ta = document.createElement('textarea')
      ta.value = text
      ta.style.position = 'fixed'
      ta.style.opacity = '0'
      document.body.appendChild(ta)
      ta.select()
      document.execCommand('copy')
      document.body.removeChild(ta)
    }
    ElMessage.success('下载链接已复制')
  } catch {
    ElMessage.error('复制失败，请手动选中下方链接复制')
  }
}

onMounted(async () => {
  try {
    const res = await fetch(infoPath, { cache: 'no-cache' })
    if (!res.ok) throw new Error('not found')
    const info = await res.json()
    appInfo.value = {
      version: info.version || APP_VERSION,
      build: info.build || 'debug',
      filename: info.filename || '',
      size: Number(info.size) || 0
    }
    // 确认 APK 文件确实存在，避免只有 info.json 的残留状态
    const head = await fetch(apkPath, { method: 'HEAD' })
    apkAvailable.value = head.ok
  } catch {
    apkAvailable.value = false
  }
})
</script>

<style scoped>
.download-page {
  position: relative;
  max-width: 1400px;
  margin: 0 auto;
  padding: 0 0 60px;
}
.bg-glow {
  position: fixed;
  border-radius: 50%;
  filter: blur(90px);
  pointer-events: none;
  z-index: 0;
  animation: float 12s ease-in-out infinite;
}
.bg-glow-1 {
  width: 460px; height: 460px;
  background: radial-gradient(circle, color-mix(in srgb, var(--app-primary) 16%, transparent), transparent 70%);
  top: -100px; left: -100px;
}
.bg-glow-2 {
  width: 400px; height: 400px;
  background: radial-gradient(circle, rgba(34, 211, 238, 0.12), transparent 70%);
  bottom: -80px; right: -80px;
  animation-direction: reverse;
  animation-duration: 14s;
}
@keyframes float {
  0%, 100% { transform: translate(0, 0); }
  50% { transform: translate(30px, -20px); }
}

/* ===== 页面头部（与书架 / 统计一致） ===== */
.page-head {
  position: relative;
  z-index: 1;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  margin-bottom: 20px;
  padding: 20px 24px;
  border-radius: 18px;
  background: rgba(255, 255, 255, 0.78);
  backdrop-filter: blur(14px);
  -webkit-backdrop-filter: blur(14px);
  border: 1px solid rgba(255, 255, 255, 0.7);
  box-shadow: 0 10px 36px rgba(31, 38, 135, 0.1);
}
.head-title {
  display: flex;
  align-items: center;
  gap: 14px;
  min-width: 0;
}
.head-title-icon {
  flex-shrink: 0;
  width: 46px; height: 46px;
  border-radius: 14px;
  display: flex; align-items: center; justify-content: center;
  color: #fff;
  background: var(--app-gradient);
  box-shadow: 0 10px 24px color-mix(in srgb, var(--app-primary) 35%, transparent);
}
.head-title-text {
  min-width: 0;
}
.head-title-text h2 {
  margin: 0 0 4px;
  font-size: 20px;
  font-weight: 700;
  color: var(--el-text-color-primary);
}
.head-title-text p {
  margin: 0;
  font-size: 13px;
  color: var(--el-text-color-secondary);
  line-height: 1.5;
}
.head-version {
  flex-shrink: 0;
  padding: 6px 12px;
  border-radius: 10px;
  font-size: 12px;
  font-weight: 600;
  color: var(--app-primary);
  background: color-mix(in srgb, var(--app-primary) 10%, transparent);
}

/* ===== 主体卡片（与设置 / 反馈等卡片一致） ===== */
.download-card {
  position: relative;
  z-index: 1;
  width: 100%;
  display: grid;
  grid-template-columns: minmax(0, 1fr) 380px;
  gap: 32px;
  padding: 28px 32px;
  box-sizing: border-box;
  border-radius: 18px;
  background: var(--el-bg-color);
  border: 1px solid var(--el-border-color-lighter);
  box-shadow: 0 8px 28px rgba(31, 38, 135, 0.08);
}
.card-intro {
  display: flex;
  flex-direction: column;
  justify-content: center;
}
.intro-title {
  margin: 0 0 10px;
  font-size: 18px;
  font-weight: 700;
  color: var(--el-text-color-primary);
}
.intro-desc {
  margin: 0 0 20px;
  font-size: 13px;
  line-height: 1.7;
  color: var(--el-text-color-secondary);
}
.feature-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
  margin-bottom: 20px;
}
.feature-item {
  display: flex;
  align-items: center;
  gap: 10px;
  font-size: 13px;
  color: var(--el-text-color-regular);
}
.feature-item .el-icon {
  flex: none;
  font-size: 16px;
  color: var(--app-primary);
  background: color-mix(in srgb, var(--app-primary) 10%, transparent);
  width: 28px; height: 28px;
  border-radius: 8px;
  justify-content: center;
}
.apk-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-bottom: 22px;
}
.meta-chip {
  padding: 4px 10px;
  border-radius: 8px;
  font-size: 12px;
  color: var(--el-text-color-regular);
  background: var(--el-fill-color-light);
}
.card-actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 10px;
}
/* 尺寸完全沿用 Element Plus 默认按钮，仅套用主题渐变 */
.download-btn.el-button--primary {
  background-color: var(--app-primary);
  background-image: var(--app-gradient);
  border: none;
  box-shadow: 0 6px 16px color-mix(in srgb, var(--app-primary) 30%, transparent);
}
.download-btn.el-button--primary:hover {
  opacity: 0.92;
}

.card-qr {
  display: flex;
  flex-direction: column;
  align-items: center;
  padding: 22px 20px;
  border-radius: 16px;
  background: var(--el-fill-color-blank);
  border: 1px solid var(--el-border-color-lighter);
  text-align: center;
}
.qr-title {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 15px;
  font-weight: 700;
  color: var(--el-text-color-primary);
  margin-bottom: 16px;
}
.qr-title .el-icon {
  color: var(--app-primary);
}
.qr-box {
  width: 204px; height: 204px;
  padding: 10px;
  box-sizing: border-box;
  border-radius: 12px;
  background: #fff;
  border: 1px solid var(--el-border-color-lighter);
  box-shadow: 0 6px 18px rgba(31, 38, 135, 0.1);
  display: flex;
  align-items: center;
  justify-content: center;
}
.qr-img {
  width: 100%; height: 100%;
  display: block;
  image-rendering: pixelated;
}
.qr-empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 8px;
  color: var(--el-text-color-placeholder);
  font-size: 12px;
}
.qr-tip {
  margin: 12px 0 0;
  font-size: 13px;
  color: var(--el-text-color-secondary);
}
/* 提示文案字号与页面正文统一，避免 el-alert 默认字号突兀 */
.local-warn,
.unavailable {
  margin-top: 14px;
  text-align: left;
  background: var(--el-fill-color-light);
  border-color: var(--el-border-color-lighter);
}
.local-warn :deep(.el-alert__title),
.unavailable :deep(.el-alert__title) {
  font-size: 13px;
  font-weight: 600;
  line-height: 1.5;
  color: var(--el-text-color-primary);
}
.local-warn :deep(.el-alert__description),
.unavailable :deep(.el-alert__description) {
  font-size: 12px;
  line-height: 1.6;
  color: var(--el-text-color-secondary);
  margin: 4px 0 0;
}
.qr-custom {
  width: 100%;
  margin-top: 16px;
  text-align: left;
}
.qr-custom-label {
  font-size: 13px;
  color: var(--el-text-color-secondary);
  margin-bottom: 6px;
}
.qr-custom-row {
  display: flex;
  gap: 6px;
}
.qr-url {
  width: 100%;
  margin-top: 8px;
  font-size: 12px;
  color: var(--el-text-color-placeholder);
  word-break: break-all;
  line-height: 1.5;
}

.page-foot {
  position: relative;
  z-index: 1;
  margin: 24px 0 0;
  text-align: center;
  font-size: 12px;
  color: var(--el-text-color-placeholder);
}

.cardIn {
  animation: cardIn 0.55s cubic-bezier(0.22, 1, 0.36, 1) both;
  animation-delay: calc(var(--i, 0) * 90ms);
}
@keyframes cardIn {
  from { opacity: 0; transform: translateY(18px) scale(0.98); }
  to { opacity: 1; transform: translateY(0) scale(1); }
}

@media (max-width: 1024px) {
  .download-card {
    grid-template-columns: minmax(0, 1fr) 320px;
    gap: 20px;
  }
}

@media (max-width: 768px) {
  .page-head {
    padding: 16px;
    border-radius: 16px;
  }
  .head-title-icon { width: 40px; height: 40px; border-radius: 12px; }
  .head-title-text h2 { font-size: 18px; }
  .head-version { display: none; }
  .download-card {
    grid-template-columns: 1fr;
    gap: 24px;
    padding: 20px 16px;
  }
  .card-qr { order: -1; padding: 20px 14px; }
  .qr-box { width: 188px; height: 188px; }
  .download-btn { flex: 1; }
}
</style>
