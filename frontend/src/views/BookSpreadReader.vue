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
                :src="docUrl"
                sandbox="allow-same-origin"
                scrolling="no"
                @load="onTurnFrameLoad"
              />
              <div class="turn-face-shade" />
            </div>
            <div class="turn-face back">
              <iframe
                ref="turnBackFrame"
                class="turn-iframe"
                :src="docUrl"
                sandbox="allow-same-origin"
                scrolling="no"
                @load="onTurnFrameLoad"
              />
              <div class="turn-face-shade" />
            </div>
          </div>
          <div class="turn-inner-shadow" />
        </div>
        <span class="book-page-num left">{{ page + 1 }}</span>
        <span v-if="page + 1 < pageCount" class="book-page-num right">{{ page + 2 }}</span>
        <div v-if="page + 1 >= pageCount" class="book-end-page">完</div>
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
const TURN_MS = 1350   // 对标 turn.js steve-jobs 示例的 1500ms 慢速立体翻页
const MAX_STACK = 14   // 书口最大厚度（px）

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

// 把所有章节正文合并到同一份文档：书页按整本书连续排版，左右页自然衔接
async function buildDocument() {
  loading.value = true
  error.value = ''
  loadedFrames = 0
  turnLoadedFrames = 0
  pendingTurnCols = null
  cachedSectionStarts = null
  framePageState = new WeakMap()

  try {
    const sectionStyles = []
    const bodies = await Promise.all(props.sections.map(async (sec, i) => {
      const src = await sec.load()
      const html = await fetch(src).then(r => r.text())
      const doc = new DOMParser().parseFromString(html, 'text/html')
      const styles = Array.from(doc.querySelectorAll('style'))
        .map(s => s.textContent || '')
        .filter(Boolean)
        .join('\n')
      if (styles) sectionStyles.push(styles)
      return `<div class="book-section" data-index="${i}">${doc.body?.innerHTML || ''}</div>`
    }))

    const html = `<!doctype html><html><head><meta charset="utf-8"><style id="__book_font_style">${props.fontCss}</style><style>${sectionStyles.join('\n')}</style></head><body>${bodies.join('')}</body></html>`
    if (currentUrl) URL.revokeObjectURL(currentUrl)
    currentUrl = URL.createObjectURL(new Blob([html], { type: 'text/html' }))
    docUrl.value = currentUrl
  } catch (e) {
    console.warn('[BookSpreadReader] build document failed', e)
    error.value = '书页排版失败，请重试'
    loading.value = false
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
    /* 纸质书排版：段首缩进、引文斜体、题注弱化 */
    p, li, dd, div:not(:has(div, p, ul, ol, table, blockquote, h1, h2, h3, h4, h5, h6)) {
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

function findTextRange(root, text, matchIndex = 0) {
  if (!text) return null
  const walker = root.ownerDocument.createTreeWalker(root, NodeFilter.SHOW_TEXT)
  const nodes = []
  let node, full = ''
  while ((node = walker.nextNode())) {
    nodes.push({ node, start: full.length })
    full += node.textContent
  }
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

function applyPage(frame, target, force = false) {
  const doc = frame?.contentDocument
  if (!doc?.body) return
  const max = Math.max(0, pageCount.value - 1)
  const p = Math.min(max, Math.max(0, target))
  const width = pageWidth.value
  const previous = framePageState.get(frame)
  if (!force && previous?.doc === doc && previous.page === p && previous.width === width) return
  doc.body.scrollLeft = p * width
  framePageState.set(frame, { doc, page: p, width })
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
  let index = 0
  let fraction = ratio
  if (starts) {
    for (let i = 0; i < starts.length; i++) {
      if (starts[i] <= page.value) index = i
    }
    const next = starts[index + 1] ?? (pageCount.value + 1)
    fraction = Math.max(0, Math.min(1, (page.value - starts[index]) / Math.max(1, next - starts[index])))
  } else {
    const raw = Math.min(total, ratio * total)
    index = Math.min(total - 1, Math.floor(raw))
    fraction = Math.max(0, Math.min(1, raw - index))
  }
  lastProgress = { index, fraction, totalFraction: ratio }
  emit('progress', lastProgress)
}

function cancelMeasure() {
  measureGeneration++
  cancelAnimationFrame(measureRaf)
  cancelAnimationFrame(measureRafNested)
  measureRaf = 0
  measureRafNested = 0
}

function measurePages(preserveRatio = false) {
  const doc = leftFrame.value?.contentDocument
  if (!doc?.body) return
  cancelMeasure()
  const generation = measureGeneration
  const oldRatio = pageCount.value > 1 ? page.value / (pageCount.value - 1) : 0
  cachedSectionStarts = null
  const run = () => {
    if (generation !== measureGeneration || doc !== leftFrame.value?.contentDocument) return
    // 所有布局读取集中在同一帧，后续翻页只消费缓存，不再触碰全书几何信息。
    const sw = doc.body.scrollWidth || pageWidth.value
    pageCount.value = Math.max(1, Math.round(sw / pageWidth.value))
    const starts = measureSectionStarts(doc)
    const total = props.sections.length || 1
    let ratio = preserveRatio ? oldRatio : null
    if (ratio == null) {
      const idx = Math.min(total - 1, Math.max(0, props.initialIndex || 0))
      const start = starts?.[idx] ?? Math.round((idx / total) * (pageCount.value - 1))
      const end = starts?.[idx + 1] ?? pageCount.value
      const span = Math.max(1, end - start)
      ratio = (start + (props.initialFraction || 0) * (span - 1)) / Math.max(1, pageCount.value - 1)
    }
    ratio = Math.min(1, Math.max(0, ratio))
    page.value = Math.min(pageCount.value - 1, Math.round(ratio * (pageCount.value - 1)))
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
    updateFontCss(frame)
    injectPageCss(frame)
    applyAllAnnotations(frame)
    bindDocEvents(frame)
    applyPage(frame, side === 'left' ? page.value : page.value + 1)
    loadedFrames++
    if (loadedFrames >= 2) {
      clearTimeout(loadGuardTimer)
      // 先把恢复出的锚点同步给外壳，避免测量完成前的 0% 覆盖本地进度
      emit('progress', lastProgress)
      measurePages()
      loading.value = false
      emit('ready')
    }
  })
}

function onTurnFrameLoad() {
  nextTick(() => {
    for (const frame of [turnFrontFrame.value, turnBackFrame.value]) {
      updateFontCss(frame)
      injectPageCss(frame)
      applyAllAnnotations(frame)
    }
    turnLoadedFrames++
    if (pendingTurnCols) {
      applyPage(turnFrontFrame.value, pendingTurnCols.front, true)
      applyPage(turnBackFrame.value, pendingTurnCols.back, true)
    }
  })
}

// 对标 turn.js steve-jobs 的立体翻页：书叶绕书脊 3D 旋转，正反面显示真实书页，
// 折痕明暗、内阴影与书叶投影随旋转角度实时变化（对应 turn.js 的 inner/outer-gradient 与 elevation）。
function setTurnVars(angle, fold) {
  const host = turnHost.value
  if (!host) return
  // 超过 90° 后显式切换正反面，避免 Safari 对 iframe 的 backface-visibility 处理不一致
  const pastHalf = Math.abs(angle) >= 90
  const frontFace = turnFrontFrame.value?.parentElement
  const backFace = turnBackFrame.value?.parentElement
  if (frontFace) frontFace.style.visibility = pastHalf ? 'hidden' : 'visible'
  if (backFace) backFace.style.visibility = pastHalf ? 'visible' : 'hidden'
  host.style.setProperty('--turn-angle', angle + 'deg')
  host.style.setProperty('--fold', fold.toFixed(3))
  host.style.setProperty('--shade-front', (0.04 + 0.30 * fold).toFixed(3))
  host.style.setProperty('--shade-back', (0.04 + 0.26 * fold).toFixed(3))
  host.style.setProperty('--shade-inner', (0.36 * fold).toFixed(3))
  host.style.setProperty('--shade-cast', (0.06 + 0.20 * fold).toFixed(3))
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
  applyPage(turnFrontFrame.value, frontCol, true)
  applyPage(turnBackFrame.value, backCol, true)
  // 书叶下方的静态页先备好"被掀起后露出"的那一栏
  applyPage(next ? rightFrame.value : leftFrame.value, next ? targetRight : targetLeft)

  turnNext.value = next
  setTurnVars(0, 0)
  await nextTick()
  const reduceMotion = window.matchMedia?.('(prefers-reduced-motion: reduce)').matches
  if (!reduceMotion && turnLoadedFrames >= 2) {
    turnActive.value = true
    await runTurnAnimation(next)
  } else if (!reduceMotion) {
    // 极少数情况下翻页 iframe 尚未 load 完：等一帧再显示，避免闪出空白书叶
    await new Promise(r => setTimeout(r, 120))
    if (turnLoadedFrames >= 2) {
      applyPage(turnFrontFrame.value, frontCol, true)
      applyPage(turnBackFrame.value, backCol, true)
      turnActive.value = true
      await runTurnAnimation(next)
    }
  }
  if (!rootEl.value) return

  applyPage(next ? leftFrame.value : rightFrame.value, next ? targetLeft : targetRight)
  page.value = targetLeft
  flipping.value = false
  cleanupTurn()
  emitProgress()

  const queued = queuedFlipDirection
  queuedFlipDirection = 0
  if (queued) requestAnimationFrame(() => { if (rootEl.value) pageFlip(queued) })
}

function goToPage(target) {
  if (loading.value || !pageCount.value) return
  const max = pageCount.value - 1
  page.value = Math.min(max, Math.max(0, target))
  applyPages()
  emitProgress()
}
function scrollToSection(index, opts = {}) {
  const total = props.sections.length || 1
  const starts = sectionStartPages()
  const target = starts?.[index] ?? Math.round((index / total) * (pageCount.value - 1))
  goToPage(target)
}
function scrollToFraction(fraction) {
  goToPage(Math.round((fraction || 0) * (pageCount.value - 1)))
}

// 以下接口与 ScrollContinuousReader 对齐，供外壳的目录/进度/朗读逻辑统一调用
function getProgress() { return lastProgress }
function setCursor() {}
function clearSentenceHighlight() {}
function resetSentenceSearch() {}
function scrollHighlightedIntoView() {}
function highlightSentence() {}
async function loadSection() {}
function isSectionLoaded() { return true }
function getSectionText(index) {
  const doc = leftFrame.value?.contentDocument
  return doc?.querySelector(`.book-section[data-index="${index}"]`)?.innerText || ''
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
    doc?.querySelectorAll(`.fr-ann[data-id="${id}"]`).forEach(el => el.replaceWith(...el.childNodes))
  }
  measurePages(true)
}
function scrollToAnnotation() {}

function updateFontCss(frame) {
  const doc = frame?.contentDocument
  if (!doc?.head) return
  let style = doc.getElementById('__book_font_style')
  if (!style) {
    style = doc.createElement('style')
    style.id = '__book_font_style'
    doc.head.insertBefore(style, doc.head.firstChild)
  }
  style.textContent = props.fontCss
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
      for (const frame of [leftFrame.value, rightFrame.value, turnFrontFrame.value, turnBackFrame.value]) {
        injectPageCss(frame)
      }
      measurePages()
      loading.value = false
      emit('ready')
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
  clearTimeout(resizeTimer)
  clearTimeout(loadGuardTimer)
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
  --shade-cast: 0.06;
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
  will-change: transform;
  z-index: 2;
}
.book-turn-host.is-next .turn-leaf { left: var(--page-w); transform-origin: 0 50%; }
.book-turn-host.is-prev .turn-leaf { left: 0; transform-origin: 100% 50%; }
.turn-face {
  position: absolute;
  inset: 0;
  overflow: hidden;
  background: var(--book-paper, var(--cr-paper, #fdfaf3));
  backface-visibility: hidden;
  -webkit-backface-visibility: hidden;
  box-shadow: 0 8px 28px rgba(0, 0, 0, var(--shade-cast));
}
.turn-face.back { transform: rotateY(180deg); }
.turn-iframe {
  width: 100%;
  height: 100%;
  border: 0;
  display: block;
  background: var(--book-paper, var(--cr-paper, #fdfaf3));
}
.turn-face-shade {
  position: absolute;
  inset: 0;
  pointer-events: none;
}
/* 折痕明暗随角度移动：靠近书脊一侧渐暗，中段带纸面弯曲高光 */
.book-turn-host.is-next .turn-face.front .turn-face-shade {
  background: linear-gradient(
    90deg,
    rgba(0, 0, 0, var(--shade-front)) 0%,
    rgba(255, 255, 255, calc(var(--fold) * 0.20)) 42%,
    rgba(0, 0, 0, 0) 82%
  );
}
.book-turn-host.is-prev .turn-face.front .turn-face-shade {
  background: linear-gradient(
    270deg,
    rgba(0, 0, 0, var(--shade-front)) 0%,
    rgba(255, 255, 255, calc(var(--fold) * 0.20)) 42%,
    rgba(0, 0, 0, 0) 82%
  );
}
.book-turn-host.is-next .turn-face.back .turn-face-shade {
  background: linear-gradient(270deg, rgba(0, 0, 0, var(--shade-back)) 0%, rgba(0, 0, 0, 0) 72%);
}
.book-turn-host.is-prev .turn-face.back .turn-face-shade {
  background: linear-gradient(90deg, rgba(0, 0, 0, var(--shade-back)) 0%, rgba(0, 0, 0, 0) 72%);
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
  background: linear-gradient(90deg, rgba(0, 0, 0, var(--shade-inner)) 0%, rgba(0, 0, 0, 0) 100%);
}
.book-turn-host.is-prev .turn-inner-shadow {
  right: var(--page-w);
  background: linear-gradient(270deg, rgba(0, 0, 0, var(--shade-inner)) 0%, rgba(0, 0, 0, 0) 100%);
}
</style>
