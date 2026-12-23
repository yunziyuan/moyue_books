<template>
  <div ref="rootEl" class="book-spread-root" :style="{ '--page-w': pageWidth + 'px', '--page-h': pageHeight + 'px' }">
    <div class="book-pages">
      <template v-if="docUrl">
        <div class="book-cover-frame" />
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
import { ref, onMounted, onBeforeUnmount, watch, nextTick } from 'vue'
import { Loading } from '@element-plus/icons-vue'
import { PageFlip } from 'page-flip'

const props = defineProps({
  sections: { type: Array, required: true },
  fontCss: { type: String, default: '' },
  initialIndex: { type: Number, default: 0 },
  initialFraction: { type: Number, default: 0 },
  annotations: { type: Array, default: () => [] },
})

const emit = defineEmits(['progress', 'ready', 'selection', 'selection-clear', 'annotation-click'])

const GAP = 0   // 双栏之间不留空隙，只用一条中线分隔
const OUTER = 16
const FLIP_MS = 800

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

const loading = ref(true)
const error = ref('')
const docUrl = ref('')
const pageWidth = ref(400)
const pageHeight = ref(600)
const pageCount = ref(1)
const page = ref(0)
const flipping = ref(false)

let loadedFrames = 0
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
let stFlip = null
let stFlipHost = null
let stFlipPages = []
let stFlipFinish = null

// 把所有章节正文合并到同一份文档：书页按整本书连续排版，左右页自然衔接
async function buildDocument() {
  loading.value = true
  error.value = ''
  loadedFrames = 0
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
  pageWidth.value = Math.floor(usable / 2)
  pageHeight.value = Math.max(320, el.clientHeight - OUTER * 2)
}

function pageCss() {
  const w = pageWidth.value
  const h = pageHeight.value
  return `
    html {
      margin: 0 !important; padding: 0 !important;
      height: 100% !important; overflow: hidden !important;
    }
    body {
      margin: 0 !important;
      padding: 20px 0 42px !important;
      width: ${w}px !important;
      height: ${h}px !important;
      column-width: ${w}px !important;
      column-gap: 0 !important;
      column-fill: auto !important;
      overflow-x: auto !important;
      overflow-y: hidden !important;
      scrollbar-width: none !important;
    }
    body::-webkit-scrollbar { display: none !important; }
    .book-section { padding: 0 32px; box-sizing: border-box; }
    ${ANN_CSS}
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
    initStFlip()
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

// StPageFlip 只负责 4 张空白书页的卷曲、折叠和阴影；真正正文仍在底层两个 iframe 中滚动。
function initStFlip() {
  if (stFlip || !rootEl.value || pageWidth.value <= 0 || pageHeight.value <= 0) return
  const host = document.createElement('div')
  host.className = 'book-stflip-host'
  stFlipPages = Array.from({ length: 4 }, () => {
    const el = document.createElement('div')
    el.className = 'book-stflip-page'
    return el
  })
  host.append(...stFlipPages)
  rootEl.value.appendChild(host)
  stFlipHost = host

  stFlip = new PageFlip(host, {
    width: pageWidth.value,
    height: pageHeight.value,
    size: 'stretch',
    minWidth: pageWidth.value,
    maxWidth: pageWidth.value,
    minHeight: pageHeight.value,
    maxHeight: pageHeight.value,
    autoSize: false,
    usePortrait: false,
    showCover: false,
    flippingTime: FLIP_MS,
    drawShadow: true,
    maxShadowOpacity: 0.5,
    useMouseEvents: false,
    showPageCorners: false,
    disableFlipByClick: true,
    startPage: 0,
    startZIndex: 10,
  })
  stFlip.on('changeState', e => {
    if (e.data === 'read' && stFlipFinish) stFlipFinish()
  })
  stFlip.loadFromHTML(stFlipPages)
}

function updateStFlipSize() {
  if (!stFlip) return
  const setting = stFlip.getSettings()
  setting.width = setting.minWidth = setting.maxWidth = pageWidth.value
  setting.height = setting.minHeight = setting.maxHeight = pageHeight.value
  stFlip.update()
}

function runStFlip(next) {
  initStFlip()
  if (!stFlip || !stFlipHost) return Promise.resolve()
  return new Promise(resolve => {
    let done = false
    const finish = () => {
      if (done) return
      done = true
      clearTimeout(timer)
      stFlipFinish = null
      resolve()
    }
    const timer = setTimeout(finish, FLIP_MS + 500)
    stFlipFinish = finish
    try {
      // 4 页构成两个可翻的跨页：下一页从第 1 跨页向前翻，上一页从第 2 跨页向后翻。
      stFlip.turnToPage(next ? 0 : 1)
      stFlipPages[next ? 2 : 1].classList.add('is-flipping-page')
      stFlipHost.style.visibility = 'visible'
      if (next) stFlip.flipNext('bottom')
      else stFlip.flipPrev('bottom')
    } catch { finish() }
  })
}

function cleanupStFlip() {
  stFlipPages.forEach(el => el.classList.remove('is-flipping-page'))
  if (stFlipHost) stFlipHost.style.visibility = 'hidden'
  stFlipFinish = null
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

  // 翻页纸下方先备好目标页：下一组先换右栏，上一组先换左栏
  applyPage(next ? rightFrame.value : leftFrame.value, next ? targetRight : targetLeft)

  const reduceMotion = window.matchMedia?.('(prefers-reduced-motion: reduce)').matches
  if (!reduceMotion) await runStFlip(next)
  if (!rootEl.value) return

  applyPage(next ? leftFrame.value : rightFrame.value, next ? targetLeft : targetRight)
  page.value = targetLeft
  flipping.value = false
  cleanupStFlip()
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
  applyAnnotationToFrame(leftFrame.value, ann)
  applyAnnotationToFrame(rightFrame.value, ann)
  measurePages(true)
  return true
}
function removeAnnotation(id) {
  for (const frame of [leftFrame.value, rightFrame.value]) {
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
  // 字号、行距和字体只更新两个 style 节点，不再重新抓取、解析并加载整本书。
  updateFontCss(leftFrame.value)
  updateFontCss(rightFrame.value)
  if (!loading.value) measurePages(true)
})

watch(() => props.annotations, () => {
  if (loading.value) return
  applyAllAnnotations(leftFrame.value)
  applyAllAnnotations(rightFrame.value)
  measurePages(true)
}, { deep: true })

onMounted(async () => {
  measureGeometry()
  // 兜底：任何异常导致 load 事件缺失时也不能一直停在"正在排版书页"
  loadGuardTimer = setTimeout(() => {
    if (!rootEl.value || !loading.value) return
    const doc = leftFrame.value?.contentDocument
    if (doc?.body?.querySelector?.('.book-section')) {
      injectPageCss(leftFrame.value)
      injectPageCss(rightFrame.value)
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
        updateStFlipSize()
        injectPageCss(leftFrame.value)
        injectPageCss(rightFrame.value)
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
  cleanupStFlip()
  if (stFlip) {
    const render = stFlip.getRender()
    const draw = render.render.bind(render)
    stFlip.destroy()
    // 库的渲染循环不会自行停止，销毁后令其空转，不再访问已移除的 DOM。
    render.render = () => { if (stFlip) draw(performance.now()) }
    stFlip = null
    stFlipHost = null
    stFlipPages = []
  }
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
/* 整本摊开书籍的浅色外框与柔和投影 */
.book-cover-frame {
  position: absolute;
  left: calc(50% - var(--page-w) - 12px);
  top: 4px;
  width: calc(var(--page-w) * 2 + 24px);
  height: calc(var(--page-h) + 24px);
  border-radius: 14px;
  background: color-mix(in srgb, var(--cr-paper, #fdfaf3) 92%, #d4d4d8);
  box-shadow: 0 8px 24px rgba(15, 23, 42, 0.16), 0 2px 6px rgba(15, 23, 42, 0.08),
    inset 0 0 0 1px rgba(15, 23, 42, 0.06);
  pointer-events: none;
}
.book-page {
  position: relative;
  z-index: 1;
  width: var(--page-w);
  height: var(--page-h);
  border: 0;
  background: var(--cr-paper, #fdfaf3);
  display: block;
  flex: 0 0 auto;
  contain: layout paint;
  box-shadow: 0 2px 8px rgba(15, 23, 42, 0.06);
}
.book-page.left { border-radius: 10px 0 0 10px; }
.book-page.right { border-radius: 0 10px 10px 0; }
.book-page.hidden { visibility: hidden; }
/* 书脊凹槽：两侧渐变 + 中线 */
.book-spine {
  position: absolute;
  left: calc(50% - 18px);
  top: 16px;
  width: 36px;
  height: var(--page-h);
  background: linear-gradient(
    90deg,
    transparent 0%,
    rgba(0, 0, 0, 0.03) 22%,
    rgba(0, 0, 0, 0.10) 44%,
    rgba(0, 0, 0, 0.18) 50%,
    rgba(0, 0, 0, 0.10) 56%,
    rgba(0, 0, 0, 0.03) 78%,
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
  background: rgba(0, 0, 0, 0.16);
}
.book-page-num {
  position: absolute;
  bottom: 30px;
  z-index: 4;
  color: color-mix(in srgb, var(--el-text-color-primary, #1f2937) 52%, transparent);
  font-size: 11px;
  line-height: 1;
  pointer-events: none;
}
.book-page-num.left { left: calc(50% - var(--page-w) + 24px); }
.book-page-num.right { right: calc(50% - var(--page-w) + 24px); }
.book-end-page {
  position: absolute;
  left: 50%;
  width: var(--page-w);
  text-align: center;
  top: 50%;
  transform: translateY(-50%);
  color: #94a3b8;
  font-size: 13px;
  letter-spacing: 4px;
  z-index: 4;
  pointer-events: none;
}
:deep(.book-stflip-host) {
  position: absolute;
  left: calc(50% - var(--page-w));
  top: 16px;
  width: calc(var(--page-w) * 2);
  height: var(--page-h);
  z-index: 8;
  visibility: hidden;
  pointer-events: none;
}
:deep(.book-stflip-host .stf__wrapper) {
  position: absolute;
  inset: 0;
  padding-bottom: 0 !important;
}
:deep(.book-stflip-host .stf__block) {
  position: absolute;
  inset: 0;
  perspective: 2200px;
}
/* 静态页与底层页透明，直接透出 iframe 正文；仅翻动的那一张显示纸张与纹理。 */
:deep(.book-stflip-host .stf__item) {
  background: transparent !important;
  box-shadow: none !important;
}
:deep(.book-stflip-host .stf__item.is-flipping-page) {
  background: var(--cr-paper, #fdfaf3) !important;
  background-image: repeating-linear-gradient(
    to bottom,
    transparent 0,
    transparent 27px,
    rgba(120, 120, 120, 0.06) 28px,
    transparent 29px
  );
  box-shadow: 0 1px 12px rgba(0, 0, 0, 0.2) !important;
}
</style>
