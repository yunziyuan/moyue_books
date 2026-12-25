// 书籍解析与导航工具（参考 LightRead 的 foliateBook.ts）
// 直接使用 foliate-js 的 makeBook 读取书籍，避免隐藏 <foliate-view> Web Component
// 在旧 WebView 中因 adoptedStyleSheets / iframe 初始化失败导致整本书打不开。

const CFI_RE = /^epubcfi\(/i
const ZIP_DIR_ERROR_RE = /(?:End of central directory|Central directory header) not found/i

export function createNamedFile(blob, filename) {
  // foliate-js 的格式探测对扩展名大小写敏感（.endsWith('.cbz') 等），统一转小写
  const normalized = String(filename || 'book').replace(/\.([a-z0-9]+)$/i, (_, ext) => `.${ext.toLowerCase()}`)
  try {
    return new File([blob], normalized, { type: blob.type || 'application/octet-stream' })
  } catch {
    // 个别旧手机浏览器没有 File 构造器；foliate-js 只需要 size/name/slice/arrayBuffer
    const file = blob instanceof Blob ? blob : new Blob([blob])
    try {
      Object.defineProperty(file, 'name', { value: normalized, configurable: true })
    } catch { /* noop */ }
    return file
  }
}

function readBlobAsArrayBuffer(blob) {
  if (typeof blob.arrayBuffer === 'function') return blob.arrayBuffer()
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(reader.result)
    reader.onerror = () => reject(reader.error || new Error('读取文件失败'))
    reader.readAsArrayBuffer(blob)
  })
}

/**
 * 部分手机文档提供者（Android SAF / WKWebView 文件选择器）对选中的 File
 * 随机读取会失败，表现为 ZIP 目录头找不到。此时读取完整 buffer 做内存副本再试一次；
 * 若文件本身被截断（byteLength !== size）则不掩盖真实损坏，直接抛出原错误。
 */
export async function openBookWithFileFallback(file, openBook) {
  try {
    return await openBook(file)
  } catch (error) {
    const message = error?.message || String(error)
    if (!ZIP_DIR_ERROR_RE.test(message)) throw error
    const buffer = await readBlobAsArrayBuffer(file)
    if (buffer.byteLength !== file.size) throw error
    const copy = createNamedFile(new Blob([buffer], { type: file.type }), file.name)
    return await openBook(copy)
  }
}

// ===== blob: 资源追踪 =====
// foliate-js 的 Loader 把章节与图片/样式等资源都生成 blob: URL 供 <iframe src> 使用。
// 飞牛 iOS 客户端 WKWebView 无法在 iframe / fetch 中使用 blob: URL，导致阅读页正文空白。
// 这里在解析期记录每个 blob: URL 对应的原始内容，阅读器即可直接内联为 srcdoc / data URL，
// 既绕开 blob: 限制，也省去逐资源的 fetch(blob:) 请求（手机端更快）。
const blobSources = new Map()   // blobUrl -> { data, typeP }
const dataUrlCache = new Map()  // blobUrl -> Promise<dataURL|null>
let readyQueue = []
let createObjectURLHooked = false

function hookCreateObjectURL() {
  if (createObjectURLHooked || typeof URL.createObjectURL !== 'function') return
  createObjectURLHooked = true
  const original = URL.createObjectURL.bind(URL)
  URL.createObjectURL = function (obj) {
    const url = original(obj)
    const item = readyQueue.shift()
    if (item) blobSources.set(url, item)
    return url
  }
}

function trackLoaderData(book) {
  const target = book?.transformTarget
  if (!target?.addEventListener) return
  hookCreateObjectURL()
  readyQueue = []
  target.addEventListener('data', (event) => {
    const detail = event.detail
    if (!detail) return
    const typeP = Promise.resolve(detail.type)
    // createURL 在 await data → await type 之后同步调用 createObjectURL；
    // 微任务顺序保证入队顺序与 createObjectURL 调用顺序一致，FIFO 即可一一配对。
    detail.data = Promise.resolve(detail.data).then((data) => {
      readyQueue.push({ data, typeP })
      return data
    })
  })
}

function blobValueToDataUrl(data, typeP) {
  return Promise.resolve(typeP).then((type) => {
    const blob = data instanceof Blob
      ? data
      : new Blob([data], { type: type || 'application/octet-stream' })
    return new Promise((resolve, reject) => {
      const reader = new FileReader()
      reader.onload = () => resolve(reader.result)
      reader.onerror = () => reject(reader.error || new Error('读取资源失败'))
      reader.readAsDataURL(blob)
    })
  })
}

function readBlobText(blob) {
  if (typeof blob.text === 'function') return blob.text()
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(reader.result)
    reader.onerror = () => reject(reader.error || new Error('读取文本失败'))
    reader.readAsText(blob)
  })
}

/** 获取解析器缓存中的原始文本（章节 HTML / CSS），不依赖 fetch(blob:) */
export function getTrackedBlobText(url) {
  const item = blobSources.get(url)
  if (!item) return null
  return Promise.resolve(item.data).then(data =>
    typeof data === 'string' ? data : data instanceof Blob ? readBlobText(data) : null
  )
}

/** 把解析器生成的 blob: URL 转成 data URL；未追踪时返回 null 由调用方回退 fetch */
export function resolveTrackedBlobDataUrl(url) {
  if (dataUrlCache.has(url)) return dataUrlCache.get(url)
  const item = blobSources.get(url)
  if (!item) return null
  const p = blobValueToDataUrl(item.data, item.typeP).catch(() => null)
  dataUrlCache.set(url, p)
  return p
}

/** 统一打开入口：供阅读页解析使用，与 LightRead 的 makeFoliateBook 同源策略 */
export async function makeFoliateBook(file) {
  const { makeBook } = await import('foliate-js/view.js')
  const book = await openBookWithFileFallback(file, makeBook)
  blobSources.clear()
  dataUrlCache.clear()
  trackLoaderData(book)
  return book
}

/**
 * 统一解析 TOC href / CFI → { index, anchor }。
 * EPUB 的 resolveHref 是同步的，AZW3/MOBI 是异步的，必须 await 兼容两种格式。
 * anchor 是把 iframe 的 Document 映射为节点/Range 的函数（无锚点时返回 0）。
 */
export async function resolveNavigation(book, target) {
  if (!book || target == null) return null
  try {
    if (typeof target === 'number') return { index: target }
    if (typeof target === 'object' && typeof target.fraction === 'number') return null
    if (CFI_RE.test(String(target))) {
      return typeof book.resolveCFI === 'function' ? await book.resolveCFI(String(target)) : null
    }
    return typeof book.resolveHref === 'function' ? await book.resolveHref(String(target)) : null
  } catch (e) {
    console.warn('[foliateBook] resolveNavigation failed:', target, e)
    return null
  }
}

/**
 * 异步构建目录锚点列表 [{ index, anchor, label, href }]，供：
 * 1. 目录跳转时精确落到章节内的锚点（而非仅章节开头）
 * 2. 按阅读进度反查当前目录标题（同一 XHTML 含多条目录时不再错位）
 */
export async function buildTocAnchors(book, flatToc) {
  const out = []
  for (const item of flatToc || []) {
    if (!item.href) continue
    const resolved = await resolveNavigation(book, item.href)
    if (resolved && typeof resolved.index === 'number') {
      out.push({
        index: resolved.index,
        anchor: typeof resolved.anchor === 'function' ? resolved.anchor : null,
        label: item.label,
        href: item.href,
      })
    }
  }
  return out.sort((a, b) => a.index - b.index)
}

/**
 * 计算目录锚点在所属章节内的字符位置比例（sectionFraction），
 * 用于阅读进度落入同一章节的多个目录项时反查正确的章节标题。
 * 解析失败时静默跳过，由调用方回退到 section → label 映射。
 */
export async function buildTocFractions(book, anchors) {
  const out = []
  const docCache = new Map()
  for (const a of anchors || []) {
    if (!a.anchor || !book?.sections?.[a.index]) continue
    if (!docCache.has(a.index)) {
      try {
        const doc = await book.sections[a.index].createDocument()
        docCache.set(a.index, { doc, length: doc?.body?.textContent?.length || 0 })
      } catch {
        docCache.set(a.index, null)
      }
    }
    const entry = docCache.get(a.index)
    if (!entry?.length) continue
    try {
      const target = a.anchor(entry.doc)
      if (!target) continue
      const range = entry.doc.createRange()
      range.setStart(entry.doc.body, 0)
      // 跨 iframe 的 Range 与父窗口 Range 不是同一构造器，用特征字段判断
      if (typeof target.startContainer !== 'undefined' && typeof target.startOffset === 'number') {
        range.setEnd(target.startContainer, target.startOffset)
      } else {
        range.setEndBefore(target)
      }
      const sectionFraction = Math.min(1, range.toString().length / entry.length)
      out.push({ index: a.index, sectionFraction, label: a.label })
    } catch { /* 忽略个别格式无法定位的目录项 */ }
  }
  return out
}
