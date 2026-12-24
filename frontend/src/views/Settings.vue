<template>
  <div class="settings-page">
    <div class="bg-glow bg-glow-1"></div>
    <div class="bg-glow bg-glow-2"></div>

    <div class="settings-container">

      <div class="settings-body">
        <!-- 分类导航：保持原布局，箭头浮动于左右边缘，支持拖动/滚轮 -->
        <div
          class="settings-nav-wrap cardIn"
          :class="{ 'can-left': canScrollLeft, 'can-right': canScrollRight }"
          style="--i: 0"
        >
          <nav
            ref="navRef"
            class="settings-nav"
            :class="{ 'is-dragging': dragging }"
            @scroll.passive="updateScrollState"
            @wheel="onNavWheel"
            @pointerdown="onPointerDown"
            @pointermove="onPointerMove"
          >
            <div
              v-for="s in sections"
              :key="s.key"
              class="nav-item"
              :class="{ active: activeTab === s.key }"
              @click="switchTab(s.key)"
            >
              <el-icon :size="18"><component :is="s.icon" /></el-icon>
              <div class="nav-text">
                <span class="nav-label">{{ s.label }}</span>
                <span class="nav-desc">{{ s.desc }}</span>
              </div>
            </div>
            <div class="nav-footer">更多设置即将上线</div>
          </nav>

          <button
            class="nav-arrow nav-arrow-prev"
            :class="{ 'is-hidden': !canScrollLeft }"
            type="button"
            title="向左查看更多分类"
            aria-label="向左查看更多分类"
            @click="scrollNav(-1)"
          >
            <el-icon :size="16"><ArrowLeft /></el-icon>
          </button>
          <button
            class="nav-arrow nav-arrow-next"
            :class="{ 'is-hidden': !canScrollRight }"
            type="button"
            title="向右查看更多分类（也可拖动或滚动鼠标滚轮）"
            aria-label="向右查看更多分类"
            @click="scrollNav(1)"
          >
            <el-icon :size="16"><ArrowRight /></el-icon>
          </button>
        </div>

        <!-- 内容区 -->
        <div class="settings-content cardIn" style="--i: 1">
          <transition name="fade" mode="out-in">
            <component :is="activeComp" :key="activeTab" />
          </transition>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup>
import { ref, computed, markRaw, watch, onMounted, onBeforeUnmount, nextTick } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ArrowLeft, ArrowRight } from '@element-plus/icons-vue'
import ReadingPrefs from './settings/ReadingPrefs.vue'
import UserFonts from './settings/UserFonts.vue'
import TtsSettings from './settings/TtsSettings.vue'
import AccountSettings from './settings/AccountSettings.vue'
import Appearance from './settings/Appearance.vue'
import Feedback from './settings/Feedback.vue'
import OpenSource from './settings/OpenSource.vue'
import ReleaseNotes from './settings/ReleaseNotes.vue'
import UsageGuide from './settings/UsageGuide.vue'
import ServerSettings from './settings/ServerSettings.vue'
import DataCleanup from './settings/DataCleanup.vue'
import { isAndroidNative } from '@/utils/platform'

// ===== 设置分类注册表：后续新增设置功能时，只需在此追加一项 =====
const allSections = [
  {
    key: 'appearance',
    label: '外观设置',
    desc: '主题色 · 名称 · 图标',
    icon: 'Brush',
    component: markRaw(Appearance)
  },
  {
    key: 'reading',
    label: '阅读偏好',
    desc: '主题 · 字体 · 排版',
    icon: 'Reading',
    component: markRaw(ReadingPrefs)
  },
  {
    key: 'fonts',
    label: '字体管理',
    desc: '上传 · 管理 · 阅读字体',
    icon: 'Files',
    component: markRaw(UserFonts)
  },
  {
    key: 'tts',
    label: '语音合成',
    desc: '讯飞 · DeepSeek 密钥',
    icon: 'Service',
    component: markRaw(TtsSettings)
  },
  {
    key: 'account',
    label: '账号安全',
    desc: '昵称 · 密码 · 登录',
    icon: 'User',
    component: markRaw(AccountSettings)
  },
  {
    key: 'guide',
    label: '使用说明',
    desc: '快速上手 · 常见问题',
    icon: 'QuestionFilled',
    component: markRaw(UsageGuide)
  },
  {
    key: 'feedback',
    label: '问题反馈',
    desc: 'QQ · 邮件反馈',
    icon: 'ChatDotRound',
    component: markRaw(Feedback)
  },
  {
    key: 'opensource',
    label: '开源说明',
    desc: '协议 · 开源地址',
    icon: 'Link',
    component: markRaw(OpenSource)
  },
  {
    key: 'releasenotes',
    label: '版本升级',
    desc: '更新日志 · 说明',
    icon: 'Histogram',
    component: markRaw(ReleaseNotes)
  },
  {
    key: 'server',
    label: '服务器地址',
    desc: '连接 · 飞牛 · 重配',
    icon: 'Connection',
    component: markRaw(ServerSettings)
  },
  {
    key: 'cleanup',
    label: '数据清理',
    desc: '去重 · 无效数据',
    icon: 'Delete',
    component: markRaw(DataCleanup)
  }
]

// 「服务器地址」仅安卓原生端展示（远程客户端需配置飞牛服务器）；
// 移动网页 / PC 网页由服务器同源托管，不暴露该配置。
const sections = computed(() =>
  isAndroidNative ? allSections : allSections.filter((s) => s.key !== 'server')
)

const route = useRoute()
const router = useRouter()

const activeTab = ref('appearance')

const activeComp = computed(() => {
  const list = sections.value
  const s = list.find((x) => x.key === activeTab.value)
  return s ? s.component : list[0].component
})

const switchTab = (key) => {
  if (suppressClick || activeTab.value === key) return
  router.replace({ path: '/settings', query: { tab: key } })
}

// ===== 分类导航横向滚动：箭头按钮 + 鼠标拖动 + 滚轮 =====
const navRef = ref(null)
const canScrollLeft = ref(false)
const canScrollRight = ref(false)
const dragging = ref(false)
let dragStartX = 0
let dragStartScroll = 0
let dragMoved = false
let suppressClick = false
let resizeObserver = null

const updateScrollState = () => {
  const el = navRef.value
  if (!el) return
  canScrollLeft.value = el.scrollLeft > 2
  canScrollRight.value = el.scrollLeft + el.clientWidth < el.scrollWidth - 2
}

const scrollNav = (dir) => {
  const el = navRef.value
  if (!el) return
  el.scrollBy({ left: dir * Math.max(220, el.clientWidth * 0.7), behavior: 'smooth' })
}

const onPointerDown = (e) => {
  if (e.pointerType !== 'mouse' || e.button !== 0) return
  const el = navRef.value
  if (!el) return
  dragging.value = true
  dragMoved = false
  dragStartX = e.clientX
  dragStartScroll = el.scrollLeft
}

const onPointerMove = (e) => {
  if (!dragging.value) return
  const el = navRef.value
  if (!el) return
  const dx = e.clientX - dragStartX
  if (!dragMoved && Math.abs(dx) > 4) dragMoved = true
  if (dragMoved) {
    e.preventDefault()
    el.scrollLeft = dragStartScroll - dx
  }
}

const onPointerUp = () => {
  if (!dragging.value) return
  dragging.value = false
  if (dragMoved) {
    // click 在 pointerup 之后同步派发，延迟复位以吞掉这一次误触
    suppressClick = true
    setTimeout(() => { suppressClick = false }, 0)
  }
}

const onNavWheel = (e) => {
  const el = navRef.value
  if (!el || Math.abs(e.deltaY) <= Math.abs(e.deltaX)) return
  const maxScroll = el.scrollWidth - el.clientWidth
  if (maxScroll <= 0) return
  const atStart = e.deltaY < 0 && el.scrollLeft <= 1
  const atEnd = e.deltaY > 0 && el.scrollLeft >= maxScroll - 1
  if (atStart || atEnd) return
  e.preventDefault()
  el.scrollLeft += e.deltaY
}

// 当前选中分类始终随路由变化滚动至可见区域
const scrollActiveIntoView = () => {
  const el = navRef.value
  const active = el?.querySelector('.nav-item.active')
  if (!el || !active) return
  const navRect = el.getBoundingClientRect()
  const itemRect = active.getBoundingClientRect()
  const pad = 12
  if (itemRect.left < navRect.left + pad) {
    el.scrollBy({ left: itemRect.left - navRect.left - pad, behavior: 'smooth' })
  } else if (itemRect.right > navRect.right - pad) {
    el.scrollBy({ left: itemRect.right - navRect.right + pad, behavior: 'smooth' })
  }
}

// 支持 ?tab=xxx 深链接定位到对应设置分类
const syncFromRoute = () => {
  const t = route.query.tab
  if (t && sections.value.some((s) => s.key === t)) {
    activeTab.value = t
  }
}

watch(() => route.query.tab, syncFromRoute)
watch(activeTab, () => nextTick(scrollActiveIntoView))
watch(sections, () => nextTick(updateScrollState))

onMounted(() => {
  syncFromRoute()
  nextTick(() => {
    scrollActiveIntoView()
    updateScrollState()
    if (navRef.value && typeof ResizeObserver !== 'undefined') {
      resizeObserver = new ResizeObserver(updateScrollState)
      resizeObserver.observe(navRef.value)
    }
  })
  window.addEventListener('pointerup', onPointerUp)
  window.addEventListener('pointercancel', onPointerUp)
})

onBeforeUnmount(() => {
  resizeObserver?.disconnect()
  window.removeEventListener('pointerup', onPointerUp)
  window.removeEventListener('pointercancel', onPointerUp)
})
</script>

<style scoped>
.settings-page {
  position: relative;
  min-height: calc(100vh - 120px);
  /* 与首页 .bookshelf 完全一致：1400px 居中，无左右内边距，内容铺满 */
  max-width: 1400px;
  margin: 0 auto;
  padding: 0px 0 60px;
}

.bg-glow {
  position: fixed;
  border-radius: 50%;
  filter: blur(90px);
  pointer-events: none;
  z-index: 0;
}
.bg-glow-1 {
  width: 460px;
  height: 460px;
  background: radial-gradient(circle, color-mix(in srgb, var(--app-primary) 16%, transparent), transparent 70%);
  top: -100px;
  left: -100px;
  animation: float 12s ease-in-out infinite;
}
.bg-glow-2 {
  width: 400px;
  height: 400px;
  background: radial-gradient(circle, rgba(34, 211, 238, 0.12), transparent 70%);
  bottom: -80px;
  right: -80px;
  animation: float 14s ease-in-out infinite reverse;
}
@keyframes float {
  0%, 100% { transform: translate(0, 0); }
  50% { transform: translate(30px, -20px); }
}

.settings-container {
  position: relative;
  z-index: 1;
  width: 100%;
}

.page-header {
  margin-bottom: 24px;
}
.header-left h1 {
  margin: 0 0 6px;
  font-size: 26px;
  font-weight: 800;
  color: #0f172a;
  display: flex;
  align-items: center;
  gap: 10px;
}
.header-left h1 .el-icon { color: var(--app-primary); }
.header-left p {
  margin: 0;
  font-size: 14px;
  color: #64748b;
}

/* 布局：与首页一致的全宽单栏结构 */
.settings-body {
  display: flex;
  flex-direction: column;
  gap: 20px;
  align-items: stretch;
}

/* 分类导航：保持原横向 tab 条布局，箭头浮动于边缘不占宽度 */
.settings-nav-wrap {
  position: relative;
}
/* 边缘渐隐，仅在对应方向还有分类时出现 */
.settings-nav-wrap::before,
.settings-nav-wrap::after {
  content: '';
  position: absolute;
  top: 1px;
  bottom: 1px;
  width: 44px;
  z-index: 1;
  opacity: 0;
  pointer-events: none;
  transition: opacity 0.2s;
}
.settings-nav-wrap::before {
  left: 1px;
  border-radius: 17px 0 0 17px;
  background: linear-gradient(to right, rgba(255, 255, 255, 0.96), rgba(255, 255, 255, 0));
}
.settings-nav-wrap::after {
  right: 1px;
  border-radius: 0 17px 17px 0;
  background: linear-gradient(to left, rgba(255, 255, 255, 0.96), rgba(255, 255, 255, 0));
}
.settings-nav-wrap.can-left::before,
.settings-nav-wrap.can-right::after {
  opacity: 1;
}
.nav-arrow {
  position: absolute;
  top: 50%;
  z-index: 2;
  width: 30px;
  height: 30px;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 0;
  border: 1px solid rgba(255, 255, 255, 0.9);
  border-radius: 50%;
  background: rgba(255, 255, 255, 0.96);
  color: var(--app-primary);
  box-shadow: 0 4px 14px rgba(31, 38, 135, 0.16);
  cursor: pointer;
  transform: translateY(-50%);
  transition: opacity 0.2s, transform 0.15s, box-shadow 0.15s;
}
.nav-arrow:hover {
  transform: translateY(-50%) scale(1.1);
  box-shadow: 0 6px 18px color-mix(in srgb, var(--app-primary) 32%, transparent);
}
.nav-arrow-prev { left: 4px; }
.nav-arrow-next { right: 4px; }
.nav-arrow.is-hidden {
  opacity: 0;
  pointer-events: none;
}
.settings-nav {
  display: flex;
  align-items: stretch;
  gap: 8px;
  padding: 10px;
  border-radius: 18px;
  background: rgba(255, 255, 255, 0.8);
  border: 1px solid rgba(255, 255, 255, 0.75);
  box-shadow: 0 8px 28px rgba(31, 38, 135, 0.08);
  overflow-x: auto;
  scrollbar-width: none;
  cursor: grab;
}
.settings-nav::-webkit-scrollbar {
  display: none;
}
.settings-nav.is-dragging,
.settings-nav.is-dragging .nav-item {
  cursor: grabbing;
}
.nav-item {
  flex-shrink: 0;
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 12px 20px;
  border-radius: 12px;
  cursor: grab;
  color: #475569;
  transition: background 0.2s, color 0.2s, box-shadow 0.2s;
  user-select: none;
}
.nav-item:hover {
  background: color-mix(in srgb, var(--app-primary) 6%, transparent);
  color: var(--app-primary);
}
.nav-item.active {
  /* 兜底底色 + JS 计算好的渐变：旧版 WebView 不支持 color-mix 时仍能保证白字可见 */
  background-color: var(--app-primary);
  background-image: var(--app-gradient);
  color: #fff;
  box-shadow: 0 8px 20px color-mix(in srgb, var(--app-primary) 35%, transparent);
}
.nav-text {
  display: flex;
  flex-direction: column;
  min-width: 0;
}
.nav-label {
  font-size: 14px;
  font-weight: 600;
}
.nav-desc {
  font-size: 11px;
  opacity: 0.75;
  margin-top: 2px;
  white-space: nowrap;
}
.nav-footer {
  display: none;
}

/* 内容区：不套大卡片，子组件自带卡片背景，与首页一样直接铺满全宽 */
.settings-content {
  min-width: 0;
}

/* 各设置子组件统一卡片样式（原 settings-content 大白卡片样式迁移至此） */
.settings-content :deep(.settings-section) {
  padding: 28px 32px;
  border-radius: 20px;
  background: rgba(255, 255, 255, 0.8);
  border: 1px solid rgba(255, 255, 255, 0.75);
  box-shadow: 0 8px 28px rgba(31, 38, 135, 0.08);
}

.fade-enter-active,
.fade-leave-active {
  transition: opacity 0.2s ease, transform 0.2s ease;
}
.fade-enter-from {
  opacity: 0;
  transform: translateY(8px);
}
.fade-leave-to {
  opacity: 0;
  transform: translateY(-8px);
}

/* ===== 入场动画 ===== */
.cardIn {
  animation: cardIn 0.55s cubic-bezier(0.22, 1, 0.36, 1) both;
  animation-delay: calc(var(--i, 0) * 90ms);
}
@keyframes cardIn {
  from {
    opacity: 0;
    transform: translateY(18px) scale(0.98);
  }
  to {
    opacity: 1;
    transform: translateY(0) scale(1);
  }
}

/* 移动端 */
@media (max-width: 768px) {
  .settings-page {
    padding: 0px 0 40px;
  }
  .settings-body {
    flex-direction: column;
  }
  /* 手机端同样显示浮动箭头，点击翻阅或原生横滑均可 */
  .nav-arrow {
    width: 26px;
    height: 26px;
  }
  .nav-arrow-prev { left: 2px; }
  .nav-arrow-next { right: 2px; }
  .settings-nav-wrap::before,
  .settings-nav-wrap::after {
    width: 34px;
  }
  .settings-nav {
    padding: 8px;
    gap: 4px;
  }
  .nav-item {
    flex-shrink: 0;
    flex-direction: column;
    gap: 4px;
    padding: 10px 14px;
    text-align: center;
  }
  .nav-text {
    align-items: center;
  }
  .nav-desc {
    display: none;
  }
  .settings-content :deep(.settings-section) {
    padding: 20px 16px;
  }
}
</style>
