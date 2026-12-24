<template>
  <div ref="rootEl" class="book-spread-root" :style="rootStyle">
    <div class="book-pages">
      <template v-if="docUrl">
        <div class="book-cover-frame" />
        <!-- 左右书口厚度：随阅读进度变化，模拟 turn.js 的纸张堆叠深度 -->
        <div class="book-stack left" :style="{ width: stackWidth.left + 'px' }" />
        <div class="book-stack right" :style="{ width: stackWidth.right + 'px' }" />
        <iframe
          ref="leftFrame"
          class="book-page left"
          :src="docUrl"
          sandbox="allow-same-origin"
          scrolling="no"
          @load="onFrameLoad('left')"
        />
        <!-- 书脊内凹阴影与中缝 -->
        <div class="book-spine" />
        <iframe
          ref="rightFrame"
          class="book-page right"
          :class="{ hidden: page + 1 >= pageCount }"
          :src="docUrl"
          sandbox="allow-same-origin"
          scrolling="no"
          @load="onFrameLoad('right')"
        />
        <!-- 翻动书叶：正反两面都是真实书页，绕书脊做 3D 翻转并带随角度变化的折痕明暗 -->
        <div ref="turnHost" class="book-turn-host" :class="[{ 'is-active': turnActive, 'is-next': turnNext, 'is-prev': !turnNext }]">
          <div class="turn-leaf">
            <div class="turn-face front">
              <iframe
                ref="turnFrontFrame"
                class="turn-iframe"
                :src="leafUrl || undefined"
                sandbox="allow-same-origin"
                scrolling="no"
                @load="onTurnFrameLoad('front')"
              />
              <div class="turn-face-shade" />
            </div>
            <div class="turn-face back">
              <iframe
                ref="turnBackFrame"
                class="turn-iframe"
                :src="leafUrl || undefined"
                sandbox="allow-same-origin"
                scrolling="no"
                @load="onTurnFrameLoad('back')"
              />
              <div class="turn-face-shade" />
            </div>
          </div>
          <div class="turn-inner-shadow" />
        </div>
        <span class="book-page-num left">{{ page + 1 }}</span>
        <span v-if="page + 1 < pageCount" class="book-page-num right">{{ page + 2 }}</span>
        <div v-if="page + 1 >= pageCount" class="book-end-page">完</div>
        <!-- turn.js 风格四角卷角：平时平展，鼠标指向时从书角逐步卷起，点击翻页 -->
        <button
          v-for="c in corners"
          v-show="c.show"
          :key="c.key"
          class="book-corner"
          :class="[c.side, c.vert, { 'is-busy': flipping }]"
          type="button"
          :aria-label="c.label"
          :title="c.label"
          @click="onCornerFlip(c.dir)"
        >
          <span class="book-corner-inner">
            <span class="book-corner-peel">
              <span class="book-corner-shadow" />
              <span class="book-corner-flap" />
            </span>
          </span>
        </button>
      </template>
    </div>
    <!-- 提示层必须盖在已挂载的 iframe 之上，否则 iframe 不加载会永远停在这一步 -->
    <div v-if="loading && !error" class="book-state">
      <el-icon class="is-loading"><Loading /></el-icon>
      <span>正在排版书页…</span>
    </div>
    <div v-else-if="error" class="book-state error">{{ error }}</div>
  </div>
</template>

<script setup>
import { ref, computed, onMounted, onBeforeUnmount, watch, nextTick } from 'vue'
import { Loading } from '@element-plus/icons-vue'

const props = defineProps({
  sections: { type: Array, required: true },
  fontCss: { type: String, default: '' },
  initialIndex: { type: Number, default: 0 },
  initialFraction: { type: Number, default: 0 },
  annotations: { type: Array, default: () => [] },
})

const emit = defineEmits(['progress', 'ready', 'selection', 'selection-clear', 'annotation-click'])

const GAP = 0       // 双栏之间不留空隙，只用一条中线分隔
const OUTER = 20    // 最小留白
const SCALE = 0.94  // 书本相对可用区域的整体缩放，四周留出适当页面空白
const TURN_MS = 850    // 立体翻页时长：保留纸质手感，同时减少连续合成帧数
const MAX_STACK = 14   // 书口最大厚度（px）
// 常量 DOM 窗口：4 个 iframe 各只保留当前位置附近的若干章，
// 避免大书随阅读进度把整本 DOM（含多列盒与图片）无限累积到 4 份文档里，
// 造成 scrollWidth 过大、内存与 3D 合成层超限而出现翻页花屏/卡顿。
const INITIAL_SECTIONS = 8     // 首屏只排版前 8 章
const WINDOW_SECTIONS = 16     // 单个 iframe 同时排版的章节上限
const WINDOW_SHIFT = 8         // 每次向前滑动的章节数（须小于 WINDOW_SECTIONS 以保证窗口重叠）

const ANN_CSS = `
.fr-ann { cursor: pointer; border-radius: 2px; }
.fr-ann[data-style="highlight"] { background-color: rgba(255,235,59,0.45); }
.fr-ann[data-style="underline"] { text-decoration: underline; text-decoration-thickness: 2px; text-underline-offset: 2px; }
.fr-ann[data-style="wavy"] { text-decoration: underline wavy; text-decoration-thickness: 2px; text-underline-offset: 3px; }
.fr-ann[data-style="strikethrough"] { text-decoration: line-through; text-decoration-thickness: 2px; }
.fr-ann[data-has-note="1"]::after { content: '📝'; font-size: 0.8em; margin-left: 2px; vertical-align: super; opacity: 0.7; }
`

const rootEl = ref(null)
const leftFrame = ref(null)
const rightFrame = ref(null)
const turnHost = ref(null)
const turnFrontFrame = ref(null)
const turnBackFrame = ref(null)

const loading = ref(true)
const error = ref('')
const docUrl = ref('')
const leafUrl = ref('')   // 翻页书叶的两个 iframe 延迟到空闲时再加载，避免首屏同时解析 4 份整书
const pageWidth = ref(400)
const pageHeight = ref(600)
const pageLeft = ref(0)
const pageTop = ref(0)
const pageCount = ref(1)
const page = ref(0)
const flipping = ref(false)
const turnActive = ref(false)
const turnNext = ref(true)

const rootStyle = computed(() => ({
  '--page-w': pageWidth.value + 'px',
  '--page-h': pageHeight.value + 'px',
  '--page-left': pageLeft.value + 'px',
  '--page-top': pageTop.value + 'px',
}))
const stackWidth = computed(() => {
  const total = Math.max(1, pageCount.value - 1)
  const ratio = Math.max(0, Math.min(1, page.value / total))
  return {
    left: Math.round(MAX_STACK * Math.min(1, ratio * 2)),
    right: Math.round(MAX_STACK * Math.min(1, (1 - ratio) * 2)),
  }
})
// 与 pageFlip 的边界判定一致：一次翻整组双栏，首页无上一页、末页无下一页
const canPrev = computed(() => page.value >= 2)
const canNext = computed(() => page.value + 2 <= pageCount.value - 1)
// 左页上下角翻上一页、右页上下角翻下一页，四角共用一份卷起动画靠镜像区分
const corners = computed(() => [
  { key: 'lt', side: 'left', vert: 'top', dir: -1, show: canPrev.value, label: '上一页' },
  { key: 'lb', side: 'left', vert: 'bottom', dir: -1, show: canPrev.value, label: '上一页' },
  { key: 'rt', side: 'right', vert: 'top', dir: 1, show: canNext.value, label: '下一页' },
  { key: 'rb', side: 'right', vert: 'bottom', dir: 1, show: canNext.value, label: '下一页' },
])
function onCornerFlip(dir) {
  if (flipping.value || loading.value || error.value) return
  pageFlip(dir)
}

let loadedFrames = 0
let turnLoadedFrames = 0
let pendingTurnCols = null
let lastProgress = { index: props.initialIndex || 0, fraction: props.initialFraction || 0, totalFraction: 0 }
let resizeTimer = null
let resizeObserver = null
let loadGuardTimer = null
let currentUrl = ''
let cachedSectionStarts = null
let framePageState = new WeakMap()
let measureRaf = 0
let measureRafNested = 0
let measureGeneration = 0
let queuedFlipDirection = 0
let turnRaf = 0
let turnFinish = null
let leafWarmTimer = null
let leafWarmHandle = null

// 渐进式解析 + 恒定窗口排版：章节先惰性解析进缓存，iframe 只排版当前窗口内的章节。
const parsedSections = new Map()  // section index -> { styles, body }
const parsePromises = new Map()   // section index -> Promise
const sectionGlobalStarts = new Map() // section index -> 该章在全书中的起始列号（窗口滑动时递推）
let loadedSectionCount = 0        // 已解析到的最大章节数（单调增）
let windowStart = 0               // 当前 DOM 窗口起始章节
let windowEnd = 0                 // 当前 DOM 窗口结束章节（不含）
let windowBasePage = 0            // 窗口起始章节对应的全局列号
let localPageCount = 1            // 当前窗口内的列数
let appendTail = Promise.resolve()
let appendStopped = false
let appendIdleHandle = null
let appendTimer = null
let initialReady = false

// 剥离 EPUB 内的可执行内容：iframe 仅允许 same-origin、不含 allow-scripts，
// 直接保留 <script> 会触发 "Blocked script execution ... in a sandboxed frame" 报错，也有 XSS 风险。
// <template> 的内容在独立 DocumentFragment 中，querySelectorAll 不会遍历，需递归处理。
function sanitizeRoot(root) {
  for (const el of root.querySelectorAll('script, iframe, object, embed, applet, link, meta, base')) {
    el.remove()
  }
  for (const el of root.querySelectorAll('*')) {
    for (const attr of Array.from(el.attributes)) {
      const name = attr.name.toLowerCase()
      const value = attr.value.replace(/[\s\u0000-\u001f]/g, '').toLowerCase()
      if (name.startsWith('on') || ((name === 'href' || name === 'src' || name === 'xlink:href') && value.startsWith('javascript:'))) {
        el.removeAttribute(attr.name)
      }
    }
  }
  for (const tpl of root.querySelectorAll('template')) {
    if (tpl.content) sanitizeRoot(tpl.content)
  }
}

// 字符串级兜底：清除 DOM 解析/序列化后可能残留的 script 标签
function stripScripts(html) {
  return html.replace(/<script\b[^>]*>[\s\S]*?<\/script\s*>/gi, '').replace(/<script\b[^>]*\/?>/gi, '')
}

// 构建时给「叶子 div」打标记，替代运行期昂贵的 div:not(:has(...)) 选择器
function tagLeafDivs(doc) {
  const BLOCK = 'div, p, ul, ol, table, blockquote, h1, h2, h3, h4, h5, h6'
  for (const el of doc.querySelectorAll('div')) {
    if (!el.querySelector(BLOCK)) el.classList.add('fr-leaf')
    if (el.children.length === 1 && el.firstElementChild.tagName === 'BR') el.classList.add('fr-br')
  }
}

// 惰性解析单个章节并缓存，供首屏与后续增量追加复用
function parseSection(i) {
  if (parsedSections.has(i)) return Promise.resolve(parsedSections.get(i))
  if (parsePromises.has(i)) return parsePromises.get(i)
  const p = (async () => {
    const sec = props.sections[i]
    const src = await sec.load()
    const html = await fetch(src).then(r => r.text())
    const doc = new DOMParser().parseFromString(html, 'text/html')
    sanitizeRoot(doc)
    const styles = Array.from(doc.querySelectorAll('style'))
      .map(s => s.textContent || '')
      .filter(Boolean)
      .join('\n')
    for (const s of doc.querySelectorAll('style')) s.remove()
    tagLeafDivs(doc)
    return {
      i,
      styles: stripScripts(styles),
      body: stripScripts(`<div class="book-section" data-index="${i}">${doc.body?.innerHTML || ''}</div>`),
    }
  })()
  parsePromises.set(i, p)
  return p.then(res => { parsedSections.set(i, res); return res })
}

function buildInitialHtml(count) {
  const styles = []
  const bodies = []
  for (let i = 0; i < count; i++) {
    const sec = parsedSections.get(i)
    if (!sec) continue
    if (sec.styles) styles.push(sec.styles)
    bodies.push(sec.body)
  }
  return stripScripts(`<!doctype html><html><head><meta charset="utf-8"><style id="__book_font_style">${readerFontCss()}</style><style id="__book_section_styles">${styles.join('\n')}</style></head><body>${bodies.join('')}</body></html>`)
}

// 首屏只排版前若干章，其余章节惰性解析进缓存，DOM 只保留滑动窗口内的章节。
async function buildDocument() {
  loading.value = true
  error.value = ''
  loadedFrames = 0
  turnLoadedFrames = 0
  pendingTurnCols = null
  cachedSectionStarts = null
  framePageState = new WeakMap()
  leafUrl.value = ''
  parsedSections.clear()
  parsePromises.clear()
  sectionGlobalStarts.clear()
  appendStopped = false
  loadedSectionCount = 0
  windowStart = 0
  windowEnd = 0
  windowBasePage = 0
  localPageCount = 1
  initialReady = false
  clearTimeout(leafWarmTimer)
  clearTimeout(appendTimer)
  if (leafWarmHandle != null && typeof cancelIdleCallback === 'function') {
    cancelIdleCallback(leafWarmHandle)
    leafWarmHandle = null
  }
  if (appendIdleHandle != null && typeof cancelIdleCallback === 'function') {
    cancelIdleCallback(appendIdleHandle)
    appendIdleHandle = null
  }

  try {
    const firstCount = Math.min(props.sections.length, INITIAL_SECTIONS)
    for (let i = 0; i < firstCount; i++) await parseSection(i)
    windowEnd = firstCount
    loadedSectionCount = firstCount
    const html = buildInitialHtml(firstCount)
    if (currentUrl) URL.revokeObjectURL(currentUrl)
    currentUrl = URL.createObjectURL(new Blob([html], { type: 'text/html' }))
    docUrl.value = currentUrl
  } catch (e) {
    console.warn('[BookSpreadReader] build document failed', e)
    error.value = '书页排版失败，请重试'
    loading.value = false
  }
}

function allFrames() {
  return [leftFrame.value, rightFrame.value, turnFrontFrame.value, turnBackFrame.value]
}

function appendSectionStyles(doc, slice) {
  const css = slice.map(s => s.styles).filter(Boolean).join('\n')
  if (!css) return
  let sel = doc.getElementById('__book_section_styles')
  if (!sel) {
    sel = doc.createElement('style')
    sel.id = '__book_section_styles'
    doc.head?.appendChild(sel)
  }
  sel.appendChild(doc.createTextNode('\n' + css))
}

function applyAnnotationsInRange(frame, start, end) {
  for (const ann of props.annotations || []) {
    let pos = null
    try { pos = JSON.parse(ann.position || '{}') } catch { /* noop */ }
    if (pos?.kind === 'cr' && pos.index >= start && pos.index < end) {
      applyAnnotationToFrame(frame, ann)
    }
  }
}

// 把单个 iframe 的正文同步到 [from, to) 窗口；高频路径只裁头部 + 补尾部，
// 避免整本 DOM 累积，也避免每次重建全文档带来的重排。
function syncFrameWindow(frame, from, to, parsedTo) {
  const doc = frame?.contentDocument
  if (!doc?.body || !doc.__bookReady) return
  const availTo = Math.min(to, parsedTo)
  if (availTo <= from) return
  const nodes = Array.from(doc.querySelectorAll('.book-section'))
  const curFrom = nodes.length ? Number(nodes[0].dataset.index) : from
  const curTo = nodes.length ? Number(nodes[nodes.length - 1].dataset.index) + 1 : from
  const continuous = nodes.length === curTo - curFrom
  // 窗口与现有内容完全不重叠（如目录跳转到远处）时走重建，
  // 避免把中间的几十章全部插入 DOM
  const disjoint = !nodes.length || from >= curTo || availTo <= curFrom

  if (disjoint || !continuous || from < curFrom || curTo > availTo) {
    for (const n of nodes) n.remove()
    const slice = []
    for (let i = from; i < availTo; i++) {
      const s = parsedSections.get(i)
      if (!s) break
      slice.push(s)
    }
    appendSectionStyles(doc, slice)
    if (slice.length) doc.body.insertAdjacentHTML('beforeend', slice.map(s => s.body).join(''))
    applyAnnotationsInRange(frame, from, from + slice.length)
    doc.__windowFrom = from
    doc.__windowTo = from + slice.length
    return
  }

  if (from > curFrom) {
    for (const n of nodes) {
      if (Number(n.dataset.index) < from) n.remove()
    }
    doc.__windowFrom = from
  }
  if (availTo > curTo) {
    const slice = []
    for (let i = curTo; i < availTo; i++) {
      const s = parsedSections.get(i)
      if (!s) return
      slice.push(s)
    }
    appendSectionStyles(doc, slice)
    doc.body.insertAdjacentHTML('beforeend', slice.map(s => s.body).join(''))
    applyAnnotationsInRange(frame, curTo, availTo)
    doc.__windowTo = availTo
  }
}

// 测量当前窗口的列数与章节起点，并记录各章在全书中的全局列号
function measureWindow(doc, basePage) {
  const sw = doc.body.scrollWidth || pageWidth.value
  localPageCount = Math.max(1, Math.round(sw / pageWidth.value))
  const starts = measureSectionStarts(doc)
  if (starts) {
    for (let k = 0; k < starts.length; k++) {
      sectionGlobalStarts.set(windowStart + k, basePage + starts[k])
    }
  }
  pageCount.value = basePage + localPageCount
}

function rebuildWindow(newStart, newEnd, basePage) {
  windowStart = newStart
  windowEnd = Math.min(newEnd, loadedSectionCount)
  windowBasePage = basePage
  cachedSectionStarts = null
  for (const frame of allFrames()) {
    syncFrameWindow(frame, newStart, newEnd, loadedSectionCount)
  }
  const doc = leftFrame.value?.contentDocument
  if (doc?.body) {
    measureWindow(doc, windowBasePage)
    applyPages(true)
    emitProgress()
  }
}

// 向前滑动窗口：新起点落在旧窗口内，其全局列号已在 sectionGlobalStarts 中，
// 因此全局页码保持连续，无需一次性测量整本书。
function slideWindowForward() {
  if (appendStopped || !rootEl.value || flipping.value || loading.value) return false
  if (windowEnd >= props.sections.length) return false
  const newStart = Math.min(windowStart + WINDOW_SHIFT, Math.max(0, props.sections.length - WINDOW_SECTIONS))
  if (newStart <= windowStart || newStart >= windowEnd) return false
  const newEnd = Math.min(props.sections.length, newStart + WINDOW_SECTIONS)
  const base = sectionGlobalStarts.get(newStart)
  if (base == null) return false
  for (let i = windowEnd; i < newEnd; i++) {
    if (!parsedSections.has(i)) return false
  }
  rebuildWindow(newStart, newEnd, base)
  return true
}

function maybeSlideWindow() {
  if (flipping.value || loading.value || appendStopped) return
  const localPage = page.value - windowBasePage
  if (windowEnd < props.sections.length &&
      localPage > localPageCount * 0.55 &&
      windowStart + WINDOW_SHIFT < windowEnd) {
    slideWindowForward()
  }
}

// 串行解析一批章节进缓存；窗口未满时才扩展 DOM，绝不让 DOM 随阅读进度无限增长。
function enqueueAppend(count) {
  appendTail = appendTail.then(() => appendBatch(count)).catch(() => {})
  return appendTail
}

function extendWindowToLoaded() {
  const extendTo = Math.min(props.sections.length, Math.max(windowEnd, Math.min(loadedSectionCount, windowStart + WINDOW_SECTIONS)))
  if (extendTo <= windowEnd) return
  for (const frame of allFrames()) {
    syncFrameWindow(frame, windowStart, extendTo, loadedSectionCount)
  }
  windowEnd = extendTo
  const doc = leftFrame.value?.contentDocument
  if (doc?.body) measureWindow(doc, windowBasePage)
}

// 翻页动画期间不解析、不插入 DOM，避免与大书 3D 合成争抢主线程
async function waitForFlipEnd() {
  const deadline = performance.now() + 5000
  while (flipping.value && !appendStopped && rootEl.value && performance.now() < deadline) {
    await new Promise(r => setTimeout(r, 30))
  }
}

async function appendBatch(count) {
  if (appendStopped || !rootEl.value) return
  await waitForFlipEnd()
  if (appendStopped || !rootEl.value || flipping.value) return
  const from = loadedSectionCount
  const to = Math.min(props.sections.length, from + count)
  if (to <= from) return
  for (let i = from; i < to; i++) {
    if (appendStopped || !rootEl.value) return
    if (flipping.value) await waitForFlipEnd()
    if (appendStopped || !rootEl.value || flipping.value) return
    await parseSection(i)
    await new Promise(r => setTimeout(r, 0))
  }
  if (appendStopped || !rootEl.value || flipping.value) return
  loadedSectionCount = to
  extendWindowToLoaded()
}

// 按需加载：确保解析至 index 章（含少量缓冲），供目录/进度/TTS 跳转及窗口滑动使用
async function ensureSectionsUpTo(index) {
  const target = Math.min(props.sections.length, Math.max(0, index + 3))
  while (loadedSectionCount < target && !appendStopped && rootEl.value) {
    await enqueueAppend(Math.min(8, target - loadedSectionCount))
  }
}

// 把窗口移动到包含 index 章的位置，并返回该章的全局起始列号。
// 目标章从未进入窗口时，仅用 leftFrame 逐窗口递推测量，避免一次性排版整本书。
async function moveWindowToSection(index) {
  const target = Math.min(props.sections.length - 1, Math.max(0, index || 0))
  await ensureSectionsUpTo(target)
  const doc = leftFrame.value?.contentDocument
  if (!rootEl.value || !doc?.body || !doc.__bookReady) return null
  if (sectionGlobalStarts.get(target) == null) {
    let guard = 0
    while (!sectionGlobalStarts.has(target) && guard++ <= props.sections.length) {
      const from = windowStart
      const to = Math.min(props.sections.length, from + WINDOW_SECTIONS)
      if (to < props.sections.length) await ensureSectionsUpTo(to - 1)
      if (!rootEl.value) return null
      syncFrameWindow(leftFrame.value, from, to, loadedSectionCount)
      windowEnd = Math.max(windowEnd, Math.min(to, loadedSectionCount))
      const starts = measureSectionStarts(doc)
      if (starts) {
        for (let k = 0; k < starts.length; k++) {
          sectionGlobalStarts.set(from + k, windowBasePage + starts[k])
        }
      }
      if (to >= props.sections.length) break
      const nextStart = Math.min(from + WINDOW_SHIFT, Math.max(0, props.sections.length - WINDOW_SECTIONS))
      if (nextStart <= from) break
      const nextBase = sectionGlobalStarts.get(nextStart)
      if (nextBase == null) break
      windowBasePage = nextBase
      windowStart = nextStart
      windowEnd = Math.max(windowEnd, Math.min(props.sections.length, nextStart + WINDOW_SECTIONS, loadedSectionCount))
    }
  }
  const gStart = sectionGlobalStarts.get(target)
  const newStart = Math.max(0, Math.min(target - 2, props.sections.length - WINDOW_SECTIONS))
  const base = sectionGlobalStarts.get(newStart)
  if (gStart == null || base == null) return null
  rebuildWindow(newStart, Math.min(props.sections.length, newStart + WINDOW_SECTIONS), base)
  return gStart
}

function scheduleIdleAppend() {
  if (appendStopped || !rootEl.value) return
  clearTimeout(appendTimer)
  if (appendIdleHandle != null && typeof cancelIdleCallback === 'function') cancelIdleCallback(appendIdleHandle)
  const run = () => {
    appendIdleHandle = null
    appendTimer = null
    if (appendStopped || !rootEl.value || flipping.value || loading.value) return
    maybeSlideWindow()
    const remaining = props.sections.length - loadedSectionCount
    if (remaining <= 0) return
    enqueueAppend(Math.min(4, remaining)).then(() => {
      if (!appendStopped && loadedSectionCount < props.sections.length) scheduleIdleAppend()
    })
  }
  if (typeof requestIdleCallback === 'function') {
    appendIdleHandle = requestIdleCallback(run, { timeout: 1200 })
  } else {
    appendTimer = setTimeout(run, 200)
  }
}

async function finishInitialLoad() {
  if (initialReady || !rootEl.value) return
  initialReady = true
  clearTimeout(loadGuardTimer)
  emit('progress', lastProgress)
  const restoreIdx = Math.min(props.sections.length - 1, Math.max(0, props.initialIndex || 0))
  const doc = leftFrame.value?.contentDocument
  if (doc?.body) measureWindow(doc, windowBasePage)
  const gStart = await moveWindowToSection(restoreIdx)
  if (!rootEl.value) return
  const start = gStart ?? (windowBasePage + (cachedSectionStarts?.[Math.max(0, restoreIdx - windowStart)] ?? 0))
  const next = sectionGlobalStarts.get(restoreIdx + 1) ?? (pageCount.value + 1)
  const span = Math.max(1, next - start)
  const restorePage = start + (props.initialFraction || 0) * (span - 1)
  page.value = Math.min(pageCount.value - 1, Math.max(0, Math.round(restorePage)))
  applyPages(true)
  emitProgress()
  loading.value = false
  emit('ready')
  warmLeafFrames()
  scheduleIdleAppend()
}

// 首屏两张静态页排版完成后，利用浏览器空闲时间预热翻页书叶，避免首次翻页等待
function warmLeafFrames() {
  if (leafUrl.value || !currentUrl) return
  const load = () => { if (rootEl.value && !leafUrl.value) leafUrl.value = currentUrl }
  if (typeof requestIdleCallback === 'function') {
    leafWarmHandle = requestIdleCallback(load, { timeout: 2500 })
  } else {
    leafWarmTimer = setTimeout(load, 800)
  }
}

function measureGeometry() {
  const el = rootEl.value
  if (!el) return
  const usable = Math.max(400, el.clientWidth - GAP - OUTER * 2)
  pageWidth.value = Math.floor((usable / 2) * SCALE)
  pageHeight.value = Math.max(320, Math.floor((el.clientHeight - OUTER * 2) * SCALE))
  // 书页在 .book-pages 中水平/垂直居中后的实际偏移，供书框、书脊、页码、翻页层精确定位
  pageLeft.value = Math.floor((el.clientWidth - pageWidth.value * 2) / 2)
  pageTop.value = Math.floor((el.clientHeight - pageHeight.value) / 2)
}

function pageCss() {
  const w = pageWidth.value
  const h = pageHeight.value
  // 每页左右留白：用 column-gap 均分到相邻两栏，保证跨章的每一页都有对称页边距
  const m = Math.round(Math.min(72, Math.max(28, w * 0.11)))
  const colW = w - m * 2
  const padTop = Math.round(Math.min(80, Math.max(36, h * 0.11)))
  const padBottom = Math.round(Math.min(80, Math.max(48, h * 0.1)))
  return `
    html {
      margin: 0 !important; padding: 0 !important;
      height: 100% !important; overflow: hidden !important;
    }
    body {
      margin: 0 !important;
      box-sizing: border-box !important;
      padding: ${padTop}px ${m}px ${padBottom}px !important;
      width: ${w}px !important;
      height: ${h}px !important;
      column-width: ${colW}px !important;
      column-gap: ${m * 2}px !important;
      column-fill: auto !important;
      overflow-x: auto !important;
      overflow-y: hidden !important;
      scrollbar-width: none !important;
    }
    body::-webkit-scrollbar { display: none !important; }
    .book-section { padding: 0; }
    ${ANN_CSS}
    /* 纸质书排版：叶子 div 在构建时已打 .fr-leaf，避免运行期 :has() 全树匹配 */
    p, li, dd, div.fr-leaf {
      text-indent: 1.15em !important;
    }
    h1, h2, h3, h4, h5, h6, blockquote, cite, figcaption, caption {
      text-indent: 0 !important;
    }
    blockquote {
      font-style: italic !important;
      color: color-mix(in srgb, currentColor 72%, transparent) !important;
      margin: 0.9em 0 !important;
    }
    cite, figcaption, caption {
      font-size: 0.78em !important;
      color: color-mix(in srgb, currentColor 58%, transparent) !important;
    }
    img, svg { max-width: 100% !important; height: auto !important; }
    p, li, blockquote, dd, h1, h2, h3, h4, h5, h6, figure, img, svg, table {
      break-inside: avoid !important;
      page-break-inside: avoid !important;
      -webkit-column-break-inside: avoid !important;
    }
  `
}

function injectPageCss(frame) {
  const doc = frame?.contentDocument
  if (!doc?.body) return
  let style = doc.getElementById('__book_page_style')
  if (!style) {
    style = doc.createElement('style')
    style.id = '__book_page_style'
    doc.head?.appendChild(style)
  }
  style.textContent = pageCss()
  if (!doc.__bookWheelBlocked) {
    // 双栏翻页只允许点击热区翻页，屏蔽滚轮与触摸滑动
    doc.addEventListener('wheel', e => e.preventDefault(), { passive: false })
    doc.addEventListener('touchmove', e => e.preventDefault(), { passive: false })
    doc.__bookWheelBlocked = true
  }
}

// 每个 section 的文本节点索引只构建一次，供全部批注复用（否则批注数 × 全文遍历 × 4 iframe）
const textIndexCache = new WeakMap()

function getTextIndex(root) {
  let idx = textIndexCache.get(root)
  if (idx) return idx
  const walker = root.ownerDocument.createTreeWalker(root, NodeFilter.SHOW_TEXT)
  const nodes = []
  let node, full = ''
  while ((node = walker.nextNode())) {
    nodes.push({ node, start: full.length })
    full += node.textContent
  }
  idx = { nodes, full }
  textIndexCache.set(root, idx)
  return idx
}

function findTextRange(root, text, matchIndex = 0) {
  if (!text) return null
  const { nodes, full } = getTextIndex(root)
  let from = 0, found = -1
  for (let i = 0; i <= matchIndex; i++) {
    found = full.indexOf(text, from)
    if (found < 0) return null
    from = found + text.length
  }
  let sNode, sOff, eNode, eOff
  for (const { node: n, start } of nodes) {
    const end = start + n.textContent.length
    if (!sNode && end > found) { sNode = n; sOff = found - start }
    if (end >= found + text.length) { eNode = n; eOff = found + text.length - start; break }
  }
  if (!sNode || !eNode) return null
  const range = root.ownerDocument.createRange()
  try {
    range.setStart(sNode, sOff)
    range.setEnd(eNode, eOff)
    return range
  } catch { return null }
}

function makeAnnSpan(doc, ann, text) {
  const span = doc.createElement('span')
  span.className = 'fr-ann'
  span.dataset.id = String(ann.id)
  span.dataset.style = ann.style || 'highlight'
  span.dataset.hasNote = ann.note ? '1' : '0'
  if (text) span.textContent = text
  return span
}

function applyAnnotationToFrame(frame, ann) {
  const doc = frame?.contentDocument
  if (!doc?.body) return
  if (doc.querySelector(`.fr-ann[data-id="${ann.id}"]`)) return
  let pos = null
  try { pos = JSON.parse(ann.position || '{}') } catch { /* noop */ }
  if (pos?.kind !== 'cr' || typeof pos.index !== 'number') return
  const section = doc.querySelector(`.book-section[data-index="${pos.index}"]`)
  if (!section) return
  const range = findTextRange(section, pos.text || ann.content || '', pos.matchIndex || 0)
  if (!range) return
  try {
    if (range.startContainer === range.endContainer && range.startContainer.nodeType === Node.TEXT_NODE) {
      const node = range.startContainer
      const frag = doc.createDocumentFragment()
      const before = node.textContent.slice(0, range.startOffset)
      const mid = node.textContent.slice(range.startOffset, range.endOffset)
      const after = node.textContent.slice(range.endOffset)
      if (before) frag.appendChild(doc.createTextNode(before))
      frag.appendChild(makeAnnSpan(doc, ann, mid))
      if (after) frag.appendChild(doc.createTextNode(after))
      node.parentNode.replaceChild(frag, node)
    } else {
      const span = makeAnnSpan(doc, ann)
      span.appendChild(range.extractContents())
      range.insertNode(span)
    }
  } catch { /* noop */ }
  // 批注插入/拆分了文本节点，使该 section 的文本索引失效
  textIndexCache.delete(section)
}

function applyAllAnnotations(frame) {
  for (const ann of props.annotations || []) applyAnnotationToFrame(frame, ann)
}

function bindDocEvents(frame) {
  const doc = frame?.contentDocument
  if (doc?.__bookEventsBound) return
  doc.__bookEventsBound = true
  const sectionIndex = node => {
    const el = node?.nodeType === Node.ELEMENT_NODE ? node : node?.parentElement
    const sec = el?.closest?.('.book-section')
    return sec ? Number(sec.dataset.index) : 0
  }
  doc.addEventListener('mouseup', () => {
    const sel = doc.getSelection?.()
    if (!sel || sel.isCollapsed || !sel.rangeCount) { emit('selection-clear'); return }
    const text = sel.toString().trim()
    if (text.length < 2) { emit('selection-clear'); return }
    const rect = sel.getRangeAt(0).getBoundingClientRect()
    const frameRect = frame.getBoundingClientRect()
    emit('selection', {
      blockIdx: sectionIndex(sel.anchorNode),
      text,
      x: frameRect.left + rect.left + rect.width / 2,
      y: frameRect.top + rect.top - 6,
      rect: { top: frameRect.top + rect.top, left: frameRect.left + rect.left, width: rect.width, height: rect.height },
    })
  })
  doc.addEventListener('mousedown', () => emit('selection-clear'))
  doc.addEventListener('click', e => {
    const ann = e.target?.closest?.('.fr-ann')
    if (ann?.dataset.id) emit('annotation-click', { id: Number(ann.dataset.id), blockIdx: 0 })
  })
}

// target 为全书全局列号，转换为当前窗口内的局部列号后再滚动。
function applyPage(frame, target, force = false) {
  const doc = frame?.contentDocument
  if (!doc?.body) return
  const p = Math.min(Math.max(0, target - windowBasePage), Math.max(0, localPageCount - 1))
  const width = pageWidth.value
  const previous = framePageState.get(frame)
  if (!force && previous?.doc === doc && previous.page === p && previous.width === width && previous.base === windowBasePage) return
  doc.body.scrollLeft = p * width
  framePageState.set(frame, { doc, page: p, width, base: windowBasePage })
}

function applyPages(force = false) {
  applyPage(leftFrame.value, page.value, force)
  applyPage(rightFrame.value, page.value + 1, force)
}

function measureSectionStarts(doc) {
  if (!doc?.body) return null
  const bodyRect = doc.body.getBoundingClientRect()
  const bodyScrollLeft = doc.body.scrollLeft
  const starts = []
  doc.querySelectorAll('.book-section').forEach(el => {
    const x = el.getBoundingClientRect().left - bodyRect.left + bodyScrollLeft
    starts.push(Math.max(0, Math.floor(x / pageWidth.value)))
  })
  cachedSectionStarts = starts.length ? starts : null
  return cachedSectionStarts
}

// 页码变化不会移动章节边界；只在排版、字号或批注变化后重新测量。
function sectionStartPages() {
  if (cachedSectionStarts) return cachedSectionStarts
  return measureSectionStarts(leftFrame.value?.contentDocument)
}

function emitProgress() {
  const total = props.sections.length || 1
  const maxPage = Math.max(0, pageCount.value - 1)
  const ratio = maxPage > 0 ? page.value / maxPage : 0
  const starts = sectionStartPages()
  const localPage = page.value - windowBasePage
  let localIdx = 0
  let fraction = ratio
  if (starts) {
    for (let i = 0; i < starts.length; i++) {
      if (starts[i] <= localPage) localIdx = i
    }
    const next = starts[localIdx + 1] ?? (localPageCount + 1)
    fraction = Math.max(0, Math.min(1, (localPage - starts[localIdx]) / Math.max(1, next - starts[localIdx])))
  } else {
    const raw = Math.min(total, ratio * total)
    localIdx = Math.min(total - 1, Math.floor(raw))
    fraction = Math.max(0, Math.min(1, raw - localIdx))
  }
  const index = Math.min(total - 1, windowStart + localIdx)
  lastProgress = { index, fraction, totalFraction: Math.max(0, Math.min(1, (index + fraction) / total)) }
  emit('progress', lastProgress)
}

function cancelMeasure() {
  measureGeneration++
  cancelAnimationFrame(measureRaf)
  cancelAnimationFrame(measureRafNested)
  measureRaf = 0
  measureRafNested = 0
}

// 字号、行距或窗口尺寸变化后重新测量当前窗口，保持用户停在同一章的相对位置。
function measurePages(preserveRatio = false) {
  const doc = leftFrame.value?.contentDocument
  if (!doc?.body) return
  cancelMeasure()
  const generation = measureGeneration
  const oldLocalPage = page.value - windowBasePage
  const oldStarts = cachedSectionStarts ? cachedSectionStarts.slice() : null
  let anchorSec = windowStart
  let within = 0
  if (oldStarts?.length) {
    let idx = 0
    for (let i = 0; i < oldStarts.length; i++) if (oldStarts[i] <= oldLocalPage) idx = i
    anchorSec = windowStart + idx
    const span = Math.max(1, (oldStarts[idx + 1] ?? localPageCount + 1) - oldStarts[idx])
    within = (oldLocalPage - oldStarts[idx]) / span
  } else {
    within = preserveRatio ? 0 : (props.initialFraction || 0)
    anchorSec = preserveRatio
      ? windowStart
      : Math.min(props.sections.length - 1, Math.max(0, props.initialIndex || 0))
  }
  cachedSectionStarts = null
  const run = () => {
    if (generation !== measureGeneration || doc !== leftFrame.value?.contentDocument) return
    measureWindow(doc, windowBasePage)
    const starts = cachedSectionStarts
    const localIdx = Math.max(0, Math.min((starts?.length || 1) - 1, anchorSec - windowStart))
    const localStart = starts?.[localIdx] ?? 0
    const localEnd = starts?.[localIdx + 1] ?? (localPageCount + 1)
    const globalStart = sectionGlobalStarts.get(anchorSec) ?? (windowBasePage + localStart)
    const target = globalStart + within * Math.max(0, localEnd - localStart - 1)
    page.value = Math.min(pageCount.value - 1, Math.max(0, Math.round(target)))
    applyPages(true)
    emitProgress()
  }
  measureRaf = requestAnimationFrame(() => {
    measureRafNested = requestAnimationFrame(run)
  })
}

function onFrameLoad(side) {
  const frame = side === 'left' ? leftFrame.value : rightFrame.value
  nextTick(() => {
    if (frame?.contentDocument) frame.contentDocument.__bookReady = true
    updateFontCss(frame)
    injectPageCss(frame)
    applyAllAnnotations(frame)
    bindDocEvents(frame)
    applyPage(frame, side === 'left' ? page.value : page.value + 1)
    loadedFrames++
    if (loadedFrames >= 2) finishInitialLoad()
  })
}

function onTurnFrameLoad(side) {
  nextTick(() => {
    const frame = side === 'front' ? turnFrontFrame.value : turnBackFrame.value
    if (frame?.contentDocument) frame.contentDocument.__bookReady = true
    updateFontCss(frame)
    injectPageCss(frame)
    // 书叶 iframe 加载的是首屏 blob，同步到当前窗口（含批注）
    syncFrameWindow(frame, windowStart, windowEnd, loadedSectionCount)
    turnLoadedFrames++
    if (pendingTurnCols) {
      applyPage(turnFrontFrame.value, pendingTurnCols.front, true)
      applyPage(turnBackFrame.value, pendingTurnCols.back, true)
    }
  })
}

// 立体翻页：书叶绕书脊 3D 旋转，折痕明暗/内阴影随角度变化。
// 每帧只更新 transform 角度与 opacity 变量（均为合成器属性），静态渐变不再重绘，
// 避免大书翻页时每帧重算 gradient/box-shadow 导致花屏和掉帧。
let lastPastHalf = null
function setTurnVars(angle, fold) {
  const host = turnHost.value
  if (!host) return
  // 超过 90° 后显式切换正反面，避免 Safari 对 iframe 的 backface-visibility 处理不一致
  const pastHalf = Math.abs(angle) >= 90
  if (pastHalf !== lastPastHalf) {
    lastPastHalf = pastHalf
    const frontFace = turnFrontFrame.value?.parentElement
    const backFace = turnBackFrame.value?.parentElement
    if (frontFace) frontFace.style.visibility = pastHalf ? 'hidden' : 'visible'
    if (backFace) backFace.style.visibility = pastHalf ? 'visible' : 'hidden'
  }
  host.style.setProperty('--turn-angle', angle + 'deg')
  host.style.setProperty('--fold', (fold * 0.20).toFixed(3))
  host.style.setProperty('--shade-front', (0.04 + 0.30 * fold).toFixed(3))
  host.style.setProperty('--shade-back', (0.04 + 0.26 * fold).toFixed(3))
  host.style.setProperty('--shade-inner', (0.36 * fold).toFixed(3))
}

function runTurnAnimation(next) {
  return new Promise(resolve => {
    let done = false
    const finish = () => {
      if (done) return
      done = true
      cancelAnimationFrame(turnRaf)
      turnRaf = 0
      turnFinish = null
      resolve()
    }
    turnFinish = finish
    let start = null
    const step = ts => {
      if (start == null) start = ts
      const raw = Math.min(1, (ts - start) / TURN_MS)
      // easeInOutCubic：起手缓、中段快、落页轻，贴近 turn.js 的纸质翻页手感
      const eased = raw < 0.5 ? 4 * raw * raw * raw : 1 - Math.pow(-2 * raw + 2, 3) / 2
      const angle = eased * 180
      const fold = Math.sin(eased * Math.PI)
      setTurnVars(next ? -angle : angle, fold)
      if (raw < 1) turnRaf = requestAnimationFrame(step)
      else finish()
    }
    setTurnVars(0, 0)
    turnRaf = requestAnimationFrame(step)
  })
}

function cleanupTurn() {
  turnActive.value = false
  turnFinish = null
}

async function pageFlip(direction) {
  const next = direction > 0
  if (flipping.value) {
    // 只保留最近一次方向，连续按键不再被静默丢弃，也不会积压无限任务。
    queuedFlipDirection = next ? 1 : -1
    return
  }
  if (loading.value || error.value) return
  // 接近窗口末尾时先按需解析并扩展/滑动窗口，保证翻页目标列始终在窗口内
  if (next && windowEnd < props.sections.length && pageCount.value - 1 - page.value <= 6) {
    await ensureSectionsUpTo(windowEnd + 4)
    if (!rootEl.value) return
    extendWindowToLoaded()
    if (pageCount.value - 1 - page.value <= 6) maybeSlideWindow()
    if (!rootEl.value) return
  }
  const maxPage = pageCount.value - 1
  const oldPage = page.value
  // 一次翻整组双栏：左栏不再重复显示刚才右栏的内容
  if (next && oldPage + 2 > maxPage) return
  if (!next && oldPage - 2 < 0) return

  const targetLeft = oldPage + (next ? 2 : -2)
  const targetRight = targetLeft + 1
  flipping.value = true

  // 翻起的书叶：正面=当前被翻走的一页，背面=翻过去后落到对侧的新页
  const frontCol = next ? oldPage + 1 : oldPage
  const backCol = next ? targetLeft : targetRight
  pendingTurnCols = { front: frontCol, back: backCol }
  applyPage(turnFrontFrame.value, frontCol)
  applyPage(turnBackFrame.value, backCol)
  // 书叶下方的静态页先备好"被掀起后露出"的那一栏
  applyPage(next ? rightFrame.value : leftFrame.value, next ? targetRight : targetLeft)

  turnNext.value = next
  lastPastHalf = null
  setTurnVars(0, 0)
  await nextTick()
  const reduceMotion = window.matchMedia?.('(prefers-reduced-motion: reduce)').matches
  if (!reduceMotion && turnLoadedFrames < 2) {
    // 用户翻页早于空闲预热：立即开始加载书叶，最多等 1.5s，超时则直接切页不卡住交互
    if (!leafUrl.value) leafUrl.value = currentUrl
    const deadline = performance.now() + 1500
    while (turnLoadedFrames < 2 && performance.now() < deadline && rootEl.value) {
      await new Promise(r => setTimeout(r, 40))
    }
  }
  if (!reduceMotion && turnLoadedFrames >= 2) {
    applyPage(turnFrontFrame.value, frontCol)
    applyPage(turnBackFrame.value, backCol)
    turnActive.value = true
    await runTurnAnimation(next)
  }
  if (!rootEl.value) return

  applyPage(next ? leftFrame.value : rightFrame.value, next ? targetLeft : targetRight)
  page.value = targetLeft
  flipping.value = false
  cleanupTurn()
  emitProgress()
  // 翻页动画已结束、静态页就位，此时滑动窗口不会打断 3D 合成
  maybeSlideWindow()

  const queued = queuedFlipDirection
  queuedFlipDirection = 0
  if (queued) requestAnimationFrame(() => { if (rootEl.value) pageFlip(queued) })
  else scheduleIdleAppend()
}

function goToPage(target) {
  if (loading.value || !pageCount.value) return
  const max = pageCount.value - 1
  page.value = Math.min(max, Math.max(0, target))
  applyPages()
  emitProgress()
}
async function scrollToSection(index, opts = {}) {
  if (loading.value || !pageCount.value) return
  const gStart = await moveWindowToSection(index)
  if (!rootEl.value || gStart == null) return
  goToPage(gStart)
}
async function scrollToFraction(fraction) {
  if (loading.value || !pageCount.value) return
  // 进度条是按全书章节比例映射的，先移动窗口到目标章节再换算全局列号
  const total = props.sections.length || 1
  const idx = Math.min(total - 1, Math.max(0, Math.floor((fraction || 0) * total)))
  const gStart = await moveWindowToSection(idx)
  if (!rootEl.value || gStart == null) return
  const gNext = sectionGlobalStarts.get(idx + 1) ?? pageCount.value
  const within = (fraction || 0) * total - idx
  goToPage(Math.round(gStart + within * Math.max(0, gNext - gStart)))
}

// 以下接口与 ScrollContinuousReader 对齐，供外壳的目录/进度/朗读逻辑统一调用
function getProgress() { return lastProgress }
function setCursor() {}
function clearSentenceHighlight() {}
function resetSentenceSearch() {}
function scrollHighlightedIntoView() {}
function highlightSentence() {}
async function loadSection(index) { await ensureSectionsUpTo(index) }
function isSectionLoaded(index) { return index < loadedSectionCount }
function getSectionText(index) {
  const doc = leftFrame.value?.contentDocument
  const el = doc?.querySelector(`.book-section[data-index="${index}"]`)
  if (el) return el.innerText || ''
  // 窗口外章节从解析缓存取文本，保证目录/朗读/搜索不受滑动窗口影响
  const cached = parsedSections.get(index)
  if (!cached || !doc) return ''
  const holder = doc.createElement('div')
  holder.innerHTML = cached.body.replace(/<br\s*\/?>/gi, '\n').replace(/<\/(p|div|h[1-6]|li)>/gi, '\n')
  return holder.textContent || ''
}
function getSectionTextLength(index) { return getSectionText(index).length }
function clearSelection() {
  for (const frame of [leftFrame.value, rightFrame.value]) {
    try { frame?.contentDocument?.getSelection?.()?.removeAllRanges?.() } catch { /* noop */ }
  }
}
function applyAnnotation(ann) {
  for (const frame of [leftFrame.value, rightFrame.value, turnFrontFrame.value, turnBackFrame.value]) {
    applyAnnotationToFrame(frame, ann)
  }
  measurePages(true)
  return true
}
function removeAnnotation(id) {
  for (const frame of [leftFrame.value, rightFrame.value, turnFrontFrame.value, turnBackFrame.value]) {
    const doc = frame?.contentDocument
    doc?.querySelectorAll(`.fr-ann[data-id="${id}"]`).forEach(el => {
      const section = el.closest?.('.book-section')
      el.replaceWith(...el.childNodes)
      if (section) textIndexCache.delete(section)
    })
  }
  measurePages(true)
}
function scrollToAnnotation() {}

// FoliateReader 注入的 fontCss 含 div:not(:has(...)) / div:has(> br:only-child)，
// 在大书上会让每个 iframe 每次排版都做全树匹配；替换为构建时打好的类选择器。
function readerFontCss() {
  return (props.fontCss || '')
    .replace(/div:not\(:has\([^)]*\)\)/g, 'div.fr-leaf')
    .replace(/div:has\(\s*>\s*br:only-child\s*\)/g, 'div.fr-br')
}

function updateFontCss(frame) {
  const doc = frame?.contentDocument
  if (!doc?.head) return
  let style = doc.getElementById('__book_font_style')
  if (!style) {
    style = doc.createElement('style')
    style.id = '__book_font_style'
    doc.head.insertBefore(style, doc.head.firstChild)
  }
  style.textContent = readerFontCss()
}

watch(() => props.fontCss, () => {
  // 字号、行距和字体只更新四个 style 节点，不再重新抓取、解析并加载整本书。
  for (const frame of [leftFrame.value, rightFrame.value, turnFrontFrame.value, turnBackFrame.value]) {
    updateFontCss(frame)
  }
  if (!loading.value) measurePages(true)
})

watch(() => props.annotations, () => {
  if (loading.value) return
  for (const frame of [leftFrame.value, rightFrame.value, turnFrontFrame.value, turnBackFrame.value]) {
    applyAllAnnotations(frame)
  }
  measurePages(true)
}, { deep: true })

onMounted(async () => {
  measureGeometry()
  // 兜底：任何异常导致 load 事件缺失时也不能一直停在"正在排版书页"
  loadGuardTimer = setTimeout(() => {
    if (!rootEl.value || !loading.value) return
    const doc = leftFrame.value?.contentDocument
    if (doc?.body?.querySelector?.('.book-section')) {
      for (const frame of allFrames()) injectPageCss(frame)
      if (doc.__bookReady == null) doc.__bookReady = true
      finishInitialLoad()
    } else {
      error.value = '书页加载超时，请切换版式后重试'
      loading.value = false
    }
  }, 10000)
  await buildDocument()
  if (typeof ResizeObserver !== 'undefined') {
    resizeObserver = new ResizeObserver(() => {
      clearTimeout(resizeTimer)
      resizeTimer = setTimeout(() => {
        measureGeometry()
        for (const frame of [leftFrame.value, rightFrame.value, turnFrontFrame.value, turnBackFrame.value]) {
          injectPageCss(frame)
        }
        measurePages(true)
      }, 200)
    })
    resizeObserver.observe(rootEl.value)
  }
})

onBeforeUnmount(() => {
  appendStopped = true
  clearTimeout(resizeTimer)
  clearTimeout(loadGuardTimer)
  clearTimeout(leafWarmTimer)
  clearTimeout(appendTimer)
  if (leafWarmHandle != null && typeof cancelIdleCallback === 'function') cancelIdleCallback(leafWarmHandle)
  if (appendIdleHandle != null && typeof cancelIdleCallback === 'function') cancelIdleCallback(appendIdleHandle)
  cancelMeasure()
  queuedFlipDirection = 0
  cancelAnimationFrame(turnRaf)
  turnRaf = 0
  turnFinish?.()
  cleanupTurn()
  resizeObserver?.disconnect()
  if (currentUrl) URL.revokeObjectURL(currentUrl)
  for (const sec of props.sections) {
    try { sec.unload?.() } catch { /* noop */ }
  }
})

defineExpose({
  pageFlip, scrollToSection, scrollToFraction, getProgress,
  setCursor, clearSentenceHighlight, resetSentenceSearch, scrollHighlightedIntoView,
  highlightSentence, loadSection, isSectionLoaded, getSectionText, getSectionTextLength,
  clearSelection, applyAnnotation, removeAnnotation, scrollToAnnotation,
})
</script>

<style scoped>
.book-spread-root {
  width: 100%;
  height: 100%;
  position: relative;
  overflow: hidden;
  background: var(--cr-bg, #f4f4f5);
}
.book-state {
  position: absolute; inset: 0; z-index: 20;
  display: flex; flex-direction: column; align-items: center; justify-content: center;
  gap: 10px; color: #64748b; font-size: 14px;
  background: var(--cr-bg, #f4f4f5);
}
.book-state.error { color: #ef4444; }
.book-pages {
  width: 100%; height: 100%;
  display: flex; align-items: center; justify-content: center;
  gap: 0;
  perspective: 2200px;
  position: relative;
  isolation: isolate;
}
/* 摊开书籍的白色纸面外框 + 柔和投影 + 上下书脊压条 */
.book-cover-frame {
  position: absolute;
  left: calc(var(--page-left) - 10px);
  top: calc(var(--page-top) - 10px);
  width: calc(var(--page-w) * 2 + 20px);
  height: calc(var(--page-h) + 20px);
  border-radius: 3px;
  background: var(--book-paper, var(--cr-paper, #fdfaf3));
  border: 1px solid rgba(15, 23, 42, 0.08);
  box-shadow: 0 2px 14px rgba(0, 0, 0, 0.12), 0 1px 3px rgba(0, 0, 0, 0.06);
  pointer-events: none;
}
.book-cover-frame::before,
.book-cover-frame::after {
  content: '';
  position: absolute;
  left: 50%;
  transform: translateX(-50%);
  width: 16px;
  height: 10px;
  background: linear-gradient(90deg, #5b5b5b, #7a7a7a 50%, #5b5b5b);
  border-radius: 1px;
}
.book-cover-frame::before { top: -1px; }
.book-cover-frame::after { bottom: -1px; }
.book-page {
  position: relative;
  z-index: 1;
  width: var(--page-w);
  height: var(--page-h);
  border: 0;
  background: var(--book-paper, var(--cr-paper, #fdfaf3));
  display: block;
  flex: 0 0 auto;
  contain: layout paint;
}
.book-page.left { border-radius: 2px 0 0 2px; }
.book-page.right { border-radius: 0 2px 2px 0; }
.book-page.hidden { visibility: hidden; }
/* 书口纸张堆叠厚度，随阅读进度增减（对应 turn.js 的 updateDepth） */
.book-stack {
  position: absolute;
  top: var(--page-top);
  height: var(--page-h);
  z-index: 2;
  pointer-events: none;
  background:
    linear-gradient(90deg, rgba(0, 0, 0, 0.10), transparent 45%),
    repeating-linear-gradient(90deg, #e5e5e5 0 1px, #fafafa 1px 2px, #efefef 2px 3px);
}
.book-stack.left {
  left: calc(var(--page-left) - 10px);
  border-radius: 2px 0 0 2px;
}
.book-stack.right {
  right: calc(var(--page-left) - 10px);
  border-radius: 0 2px 2px 0;
  background:
    linear-gradient(270deg, rgba(0, 0, 0, 0.10), transparent 45%),
    repeating-linear-gradient(90deg, #e5e5e5 0 1px, #fafafa 1px 2px, #efefef 2px 3px);
}
/* 书脊凹槽：两侧渐变 + 中线 */
.book-spine {
  position: absolute;
  left: calc(var(--page-left) + var(--page-w) - 20px);
  top: var(--page-top);
  width: 40px;
  height: var(--page-h);
  background: linear-gradient(
    90deg,
    transparent 0%,
    rgba(0, 0, 0, 0.02) 24%,
    rgba(0, 0, 0, 0.07) 46%,
    rgba(0, 0, 0, 0.12) 50%,
    rgba(0, 0, 0, 0.07) 54%,
    rgba(0, 0, 0, 0.02) 76%,
    transparent 100%
  );
  z-index: 6;
  pointer-events: none;
}
.book-spine::after {
  content: '';
  position: absolute;
  left: 50%;
  top: 0;
  bottom: 0;
  width: 1px;
  background: rgba(0, 0, 0, 0.10);
}
/* 页码居中于每页底部（对标 steve-jobs 示例） */
.book-page-num {
  position: absolute;
  top: calc(var(--page-top) + var(--page-h) - 30px);
  width: var(--page-w);
  text-align: center;
  z-index: 4;
  color: #9ca3af;
  font-size: 11px;
  line-height: 1;
  pointer-events: none;
}
.book-page-num.left { left: var(--page-left); }
.book-page-num.right { left: calc(var(--page-left) + var(--page-w)); }
.book-end-page {
  position: absolute;
  left: calc(var(--page-left) + var(--page-w));
  width: var(--page-w);
  text-align: center;
  top: calc(var(--page-top) + var(--page-h) / 2);
  transform: translateY(-50%);
  color: #94a3b8;
  font-size: 13px;
  letter-spacing: 4px;
  z-index: 4;
  pointer-events: none;
}
/* turn.js 风格 3D 翻页舞台：与书页严格对齐，透视 2000px */
.book-turn-host {
  --turn-angle: 0deg;
  --fold: 0;
  --shade-front: 0.04;
  --shade-back: 0.04;
  --shade-inner: 0;
  position: absolute;
  left: var(--page-left);
  top: var(--page-top);
  width: calc(var(--page-w) * 2);
  height: var(--page-h);
  perspective: 2000px;
  transform-style: preserve-3d;
  z-index: 10;
  visibility: hidden;
  pointer-events: none;
}
.book-turn-host.is-active { visibility: visible; }
.turn-leaf {
  position: absolute;
  top: 0;
  width: var(--page-w);
  height: var(--page-h);
  transform-style: preserve-3d;
  transform: rotateY(var(--turn-angle));
  z-index: 2;
}
/* 仅在翻页动画期间提升为合成层，避免平时占用大块 GPU 纹理 */
.book-turn-host.is-active .turn-leaf { will-change: transform; }
.book-turn-host.is-active .turn-face-shade,
.book-turn-host.is-active .turn-inner-shadow { will-change: opacity; }
.book-turn-host.is-next .turn-leaf { left: var(--page-w); transform-origin: 0 50%; }
.book-turn-host.is-prev .turn-leaf { left: 0; transform-origin: 100% 50%; }
.turn-face {
  position: absolute;
  inset: 0;
  overflow: hidden;
  background: var(--book-paper, var(--cr-paper, #fdfaf3));
  backface-visibility: hidden;
  -webkit-backface-visibility: hidden;
  contain: paint;
  box-shadow: 0 8px 28px rgba(0, 0, 0, 0.18);
}
.turn-face.back { transform: rotateY(180deg); }
.turn-iframe {
  width: 100%;
  height: 100%;
  border: 0;
  display: block;
  background: var(--book-paper, var(--cr-paper, #fdfaf3));
  contain: layout paint;
}
.turn-face-shade {
  position: absolute;
  inset: 0;
  pointer-events: none;
}
/* 静态渐变 + opacity 控制折痕明暗与纸面高光：每帧只改 opacity，绝不重绘 gradient */
.book-turn-host.is-next .turn-face.front .turn-face-shade {
  background: linear-gradient(90deg, #000 0%, rgba(0, 0, 0, 0.35) 42%, transparent 82%);
  opacity: var(--shade-front);
}
.book-turn-host.is-prev .turn-face.front .turn-face-shade {
  background: linear-gradient(270deg, #000 0%, rgba(0, 0, 0, 0.35) 42%, transparent 82%);
  opacity: var(--shade-front);
}
.book-turn-host.is-next .turn-face.back .turn-face-shade {
  background: linear-gradient(270deg, #000 0%, transparent 72%);
  opacity: var(--shade-back);
}
.book-turn-host.is-prev .turn-face.back .turn-face-shade {
  background: linear-gradient(90deg, #000 0%, transparent 72%);
  opacity: var(--shade-back);
}
.turn-face.front .turn-face-shade::after {
  content: '';
  position: absolute;
  inset: 0;
  background: linear-gradient(90deg, transparent 10%, #fff 42%, transparent 82%);
  opacity: var(--fold);
}
/* 翻起书叶投在下方露出的书页上的内阴影 */
.turn-inner-shadow {
  position: absolute;
  top: 0;
  height: var(--page-h);
  width: calc(var(--page-w) * 0.8);
  z-index: 1;
  pointer-events: none;
}
.book-turn-host.is-next .turn-inner-shadow {
  left: var(--page-w);
  background: linear-gradient(90deg, #000 0%, transparent 100%);
  opacity: var(--shade-inner);
}
.book-turn-host.is-prev .turn-inner-shadow {
  right: var(--page-w);
  background: linear-gradient(270deg, #000 0%, transparent 100%);
  opacity: var(--shade-inner);
}
/* turn.js 风格四角卷角：平时平展不可见，鼠标指向时从书角逐步卷起 */
.book-corner {
  position: absolute;
  width: 126px;
  height: 126px;
  padding: 0;
  border: 0;
  background: transparent;
  z-index: 12;
  cursor: pointer;
  appearance: none;
  -webkit-tap-highlight-color: transparent;
  transition: opacity 0.18s ease;
}
.book-corner.left { left: var(--page-left); }
.book-corner.right { left: calc(var(--page-left) + var(--page-w) * 2 - 126px); }
.book-corner.top { top: var(--page-top); }
.book-corner.bottom { top: calc(var(--page-top) + var(--page-h) - 126px); }
.book-corner.is-busy { opacity: 0; pointer-events: none; }
.book-corner-inner {
  position: absolute;
  inset: 0;
  display: block;
  pointer-events: none;
}
/* 以右下角为基准形态，其余三角通过镜像复用 */
.book-corner.left.bottom .book-corner-inner { transform: scaleX(-1); }
.book-corner.right.top .book-corner-inner { transform: scaleY(-1); }
.book-corner.left.top .book-corner-inner { transform: scale(-1, -1); }
/* 卷起动画：以书角为原点缩放展开，模拟纸角被一点点掀起 */
.book-corner-peel {
  position: absolute;
  inset: 0;
  display: block;
  transform-origin: 100% 100%;
  transform: scale(0.06);
  opacity: 0;
  transition: transform 0.42s cubic-bezier(0.18, 0.72, 0.28, 1), opacity 0.24s ease;
}
.book-corner:hover .book-corner-peel,
.book-corner:focus-visible .book-corner-peel {
  transform: scale(1);
  opacity: 1;
}
/* 卷角投在书页上的斜向折痕阴影，沿 45° 对角线向页内渐隐 */
.book-corner-shadow {
  position: absolute;
  right: 0;
  bottom: 0;
  width: 104px;
  height: 104px;
  background: linear-gradient(135deg,
    transparent 0 28%,
    rgba(15, 23, 42, 0.05) 40%,
    rgba(15, 23, 42, 0.16) 47%,
    rgba(15, 23, 42, 0.26) 50%,
    rgba(15, 23, 42, 0.08) 54%,
    transparent 66%);
}
/* 翻卷起来的三角形纸角：折痕处略灰、角尖受光发白 */
.book-corner-flap {
  position: absolute;
  right: 0;
  bottom: 0;
  width: 104px;
  height: 104px;
  clip-path: polygon(100% 0, 100% 100%, 0 100%);
  background: linear-gradient(135deg,
    #d8d8d3 0%,
    #eaeae5 54%,
    #f7f7f4 72%,
    #ffffff 100%);
}
</style>
