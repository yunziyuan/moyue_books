// 旧版 WebView 兼容层（Android WebView / WKWebView / 部分国产手机浏览器）
// 参考 LightRead 的 polyfills 思路：只补齐缺失能力，不覆盖原生实现。
// foliate-js 依赖 adoptedStyleSheets、Object.groupBy / Map.groupBy，
// zip.js 读取 EPUB 依赖 ReadableStream 异步迭代，缺任一项都会导致阅读页解析失败。

function define(target, name, value) {
  Object.defineProperty(target, name, {
    configurable: true,
    writable: true,
    enumerable: false,
    value,
  })
}

function toLength(value) {
  const n = Math.trunc(Number(value)) || 0
  return n <= 0 ? 0 : Math.min(n, Number.MAX_SAFE_INTEGER)
}

function toObject(value, method) {
  if (value == null) throw new TypeError(`${method} called on null or undefined`)
  return Object(value)
}

const typedArrayProto =
  typeof Int8Array !== 'undefined' ? Object.getPrototypeOf(Int8Array.prototype) : null

// ===== at / findLast / findLastIndex（Chrome 92~97 / Safari 15.4）=====
function at(index) {
  const o = toObject(this, 'at')
  const len = toLength(o.length)
  let k = Math.trunc(Number(index)) || 0
  if (k < 0) k += len
  return k < 0 || k >= len ? undefined : o[k]
}

for (const proto of [Array.prototype, typedArrayProto]) {
  if (proto && typeof proto.at !== 'function') define(proto, 'at', at)
}
if (typeof String.prototype.at !== 'function') {
  define(String.prototype, 'at', function (index) {
    return at.call(String(toObject(this, 'String.prototype.at')), index)
  })
}

function findLastIndex(predicate, thisArg) {
  const o = toObject(this, 'findLastIndex')
  if (typeof predicate !== 'function') throw new TypeError('findLastIndex predicate must be a function')
  for (let i = toLength(o.length) - 1; i >= 0; i--) {
    if (predicate.call(thisArg, o[i], i, o)) return i
  }
  return -1
}

function findLast(predicate, thisArg) {
  const o = toObject(this, 'findLast')
  if (typeof predicate !== 'function') throw new TypeError('findLast predicate must be a function')
  for (let i = toLength(o.length) - 1; i >= 0; i--) {
    const value = o[i]
    if (predicate.call(thisArg, value, i, o)) return value
  }
  return undefined
}

for (const proto of [Array.prototype, typedArrayProto]) {
  if (!proto) continue
  if (typeof proto.findLast !== 'function') define(proto, 'findLast', findLast)
  if (typeof proto.findLastIndex !== 'function') define(proto, 'findLastIndex', findLastIndex)
}

// ===== structuredClone（Chrome 98 / Safari 15.4）=====
function dataCloneError(message) {
  return typeof DOMException === 'function'
    ? new DOMException(message, 'DataCloneError')
    : new TypeError(message)
}

function cloneStructured(value, seen) {
  if (typeof value === 'function' || typeof value === 'symbol') {
    throw dataCloneError(`${typeof value} could not be cloned`)
  }
  if (value === null || typeof value !== 'object') return value
  if (seen.has(value)) return seen.get(value)
  if (typeof Node !== 'undefined' && value instanceof Node) {
    throw dataCloneError('Node could not be cloned')
  }
  // 平台对象无法真正深拷贝，原样返回引用
  if (typeof Blob !== 'undefined' && value instanceof Blob) return value
  if (typeof ImageBitmap !== 'undefined' && value instanceof ImageBitmap) return value
  if (typeof FileList !== 'undefined' && value instanceof FileList) return value

  if (value instanceof Date) return new Date(value.getTime())
  if (value instanceof RegExp) return new RegExp(value.source, value.flags)
  if (value instanceof Boolean || value instanceof Number || value instanceof String || value instanceof BigInt) {
    return Object(value.valueOf())
  }
  if (value instanceof ArrayBuffer) return value.slice(0)

  if (value instanceof Map) {
    const out = new Map()
    seen.set(value, out)
    for (const [k, v] of value) out.set(cloneStructured(k, seen), cloneStructured(v, seen))
    return out
  }
  if (value instanceof Set) {
    const out = new Set()
    seen.set(value, out)
    for (const v of value) out.add(cloneStructured(v, seen))
    return out
  }
  if (ArrayBuffer.isView(value)) {
    const buffer = cloneStructured(value.buffer, seen)
    if (typeof DataView !== 'undefined' && value instanceof DataView) {
      return new DataView(buffer, value.byteOffset, value.byteLength)
    }
    const Ctor = value.constructor
    return new Ctor(buffer, value.byteOffset, value.length)
  }
  if (value instanceof Error) {
    const Ctor = {
      EvalError, RangeError, ReferenceError, SyntaxError, TypeError, URIError,
    }[value.name] || Error
    const out = new Ctor(value.message)
    if (typeof value.stack === 'string') out.stack = value.stack
    seen.set(value, out)
    return out
  }

  const out = Array.isArray(value) ? new Array(value.length) : {}
  seen.set(value, out)
  for (const key of Object.keys(value)) out[key] = cloneStructured(value[key], seen)
  return out
}

if (typeof globalThis.structuredClone !== 'function') {
  define(globalThis, 'structuredClone', function structuredClone(value, options) {
    if (options?.transfer?.length) {
      throw dataCloneError('structuredClone transfer is not supported by this WebView')
    }
    return cloneStructured(value, new Map())
  })
}

// ===== AbortSignal.timeout / throwIfAborted（Chrome 100~103 / Safari 15.4~16）=====
if (
  typeof AbortSignal !== 'undefined' &&
  typeof AbortController === 'function' &&
  typeof AbortSignal.timeout !== 'function'
) {
  define(AbortSignal, 'timeout', function timeout(ms) {
    const delay = Number(ms)
    if (!Number.isFinite(delay) || delay < 0) {
      throw new TypeError('AbortSignal.timeout expects a non-negative number')
    }
    const controller = new AbortController()
    setTimeout(() => {
      const reason = typeof DOMException === 'function'
        ? new DOMException('signal timed out', 'TimeoutError')
        : undefined
      controller.abort(reason)
    }, delay)
    return controller.signal
  })
}

if (typeof AbortSignal !== 'undefined' && typeof AbortSignal.prototype.throwIfAborted !== 'function') {
  define(AbortSignal.prototype, 'throwIfAborted', function throwIfAborted() {
    if (!this.aborted) return
    const reason = this.reason
    if (reason !== undefined) throw reason
    if (typeof DOMException === 'function') {
      throw new DOMException('signal is aborted without reason', 'AbortError')
    }
    throw Object.assign(new Error('signal is aborted without reason'), { name: 'AbortError' })
  })
}

// ===== crypto.randomUUID（非安全上下文 WebView 可能缺失）=====
if (globalThis.crypto && typeof globalThis.crypto.getRandomValues === 'function' && typeof globalThis.crypto.randomUUID !== 'function') {
  const c = globalThis.crypto
  const hex = []
  for (let i = 0; i < 256; i++) hex.push((i + 0x100).toString(16).slice(1))
  define(c, 'randomUUID', function randomUUID() {
    const b = c.getRandomValues(new Uint8Array(16))
    b[6] = (b[6] & 0x0f) | 0x40
    b[8] = (b[8] & 0x3f) | 0x80
    let s = ''
    for (let i = 0; i < 16; i++) {
      s += (i === 4 || i === 6 || i === 8 || i === 10 ? '-' : '') + hex[b[i]]
    }
    return s
  })
}

// ===== navigator.clipboard.writeText（非安全上下文兜底）=====
if (typeof navigator !== 'undefined' && typeof document !== 'undefined' && !navigator.clipboard) {
  Object.defineProperty(navigator, 'clipboard', {
    configurable: true,
    value: {
      writeText(text) {
        return new Promise((resolve, reject) => {
          const area = document.createElement('textarea')
          area.value = String(text)
          area.setAttribute('readonly', '')
          area.style.cssText = 'position:fixed;top:0;left:0;width:1px;height:1px;opacity:0;pointer-events:none'
          const selection = document.getSelection()
          const previous = selection && selection.rangeCount ? selection.getRangeAt(0) : null
          const active = document.activeElement
          document.body.appendChild(area)
          area.select()
          let ok = false
          try { ok = document.execCommand('copy') } catch { ok = false }
          area.remove()
          if (previous && selection) {
            selection.removeAllRanges()
            selection.addRange(previous)
          }
          active?.focus?.()
          if (ok) resolve()
          else reject(typeof DOMException === 'function'
            ? new DOMException('Clipboard is not available', 'NotAllowedError')
            : new Error('Clipboard is not available'))
        })
      },
    },
  })
}

// ===== CSSStyleSheet() + adoptedStyleSheets（Chrome 73 / Safari 16.4）=====
// foliate-view 自定义元素使用构造样式表注入阅读器样式；旧 WKWebView / Android WebView
// 缺失该能力时会在 v.open() 阶段直接抛错，导致整本书打不开。
if (
  typeof document !== 'undefined' &&
  typeof ShadowRoot !== 'undefined' &&
  typeof CSSStyleSheet === 'function' &&
  typeof MutationObserver === 'function'
) {
  const canConstruct = () => {
    try {
      const sheet = new CSSStyleSheet()
      return typeof sheet.replaceSync === 'function' &&
        'adoptedStyleSheets' in ShadowRoot.prototype &&
        'adoptedStyleSheets' in Document.prototype
    } catch {
      return false
    }
  }

  if (!canConstruct()) {
    const Native = CSSStyleSheet
    const texts = new WeakMap()
    const nodes = new WeakMap()
    const adopted = new WeakMap()
    const notAllowed = (message) => typeof DOMException === 'function'
      ? new DOMException(message, 'NotAllowedError')
      : new TypeError(message)

    function LegacySheet() {
      if (!new.target) throw new TypeError("Failed to construct 'CSSStyleSheet': Please use the 'new' operator")
      const sheet = Object.create(Native.prototype)
      texts.set(sheet, '')
      nodes.set(sheet, new Set())
      return sheet
    }
    LegacySheet.prototype = Native.prototype
    Object.defineProperty(LegacySheet, 'name', { configurable: true, value: 'CSSStyleSheet' })

    function replaceSync(text) {
      if (!texts.has(this)) throw notAllowed('Can only replace constructed stylesheets')
      const css = String(text)
      texts.set(this, css)
      for (const style of nodes.get(this)) style.textContent = css
    }
    define(Native.prototype, 'replaceSync', replaceSync)
    define(Native.prototype, 'replace', function replace(text) {
      try {
        replaceSync.call(this, text)
        return Promise.resolve(this)
      } catch (e) {
        return Promise.reject(e)
      }
    })

    const container = (owner) => owner instanceof Document
      ? owner.head ?? owner.documentElement
      : owner

    const descriptor = {
      configurable: true,
      enumerable: false,
      get() {
        return adopted.get(this)?.sheets.slice() ?? []
      },
      set(value) {
        const sheets = Array.from(value)
        for (const sheet of sheets) {
          if (!texts.has(sheet)) throw notAllowed("Can't adopt non-constructed stylesheets")
        }
        const owner = this
        let state = adopted.get(owner)
        if (!state) {
          state = { sheets: [], styles: [] }
          adopted.set(owner, state)
          new MutationObserver(() => {
            const current = adopted.get(owner)
            const parent = container(owner)
            if (current?.styles.some((style) => style.parentNode !== parent)) {
              parent.append(...current.styles)
            }
          }).observe(container(owner), { childList: true })
        }
        state.sheets.forEach((sheet, i) => nodes.get(sheet)?.delete(state.styles[i]))
        state.styles.forEach((style) => style.remove())
        state.sheets = sheets
        state.styles = sheets.map((sheet) => {
          const style = document.createElement('style')
          style.textContent = texts.get(sheet)
          nodes.get(sheet).add(style)
          return style
        })
        container(owner).append(...state.styles)
      },
    }
    Object.defineProperty(ShadowRoot.prototype, 'adoptedStyleSheets', descriptor)
    Object.defineProperty(Document.prototype, 'adoptedStyleSheets', descriptor)
    define(globalThis, 'CSSStyleSheet', LegacySheet)
  }
}

// ===== Object.groupBy / Map.groupBy（ES2024，foliate-js 依赖）=====
if (typeof Object.groupBy !== 'function') {
  Object.defineProperty(Object, 'groupBy', {
    value(items, callbackfn) {
      if (items == null) throw new TypeError('Object.groupBy called on null or undefined')
      if (typeof callbackfn !== 'function') throw new TypeError('Object.groupBy callback must be a function')
      const groups = Object.create(null)
      let index = 0
      for (const item of items) {
        const key = Reflect.ownKeys({ [callbackfn(item, index++)]: null })[0]
        if (Object.prototype.hasOwnProperty.call(groups, key)) groups[key].push(item)
        else groups[key] = [item]
      }
      return groups
    },
    writable: true,
    configurable: true,
    enumerable: false,
  })
}

if (typeof Map.groupBy !== 'function') {
  Object.defineProperty(Map, 'groupBy', {
    value(items, callbackfn) {
      if (items == null) throw new TypeError('Map.groupBy called on null or undefined')
      if (typeof callbackfn !== 'function') throw new TypeError('Map.groupBy callback must be a function')
      const groups = new Map()
      let index = 0
      for (const item of items) {
        const key = callbackfn(item, index++)
        const normalizedKey = key === -0 ? 0 : key
        if (groups.has(normalizedKey)) groups.get(normalizedKey).push(item)
        else groups.set(normalizedKey, [item])
      }
      return groups
    },
    writable: true,
    configurable: true,
    enumerable: false,
  })
}

// ===== Blob.prototype.arrayBuffer（旧 WebView 缺失，foliate-js 的 isZip 依赖）=====
if (typeof Blob !== 'undefined' && typeof Blob.prototype.arrayBuffer !== 'function') {
  define(Blob.prototype, 'arrayBuffer', function arrayBuffer() {
    return new Promise((resolve, reject) => {
      const reader = new FileReader()
      reader.onload = () => resolve(reader.result)
      reader.onerror = () => reject(reader.error || new Error('读取 Blob 失败'))
      reader.readAsArrayBuffer(this)
    })
  })
}

// ===== ReadableStream 异步迭代器（WKWebView 缺失，zip.js 依赖 for await）=====
const rsProto = typeof ReadableStream !== 'undefined' ? ReadableStream.prototype : null
if (rsProto && !rsProto[Symbol.asyncIterator]) {
  if (!rsProto.values) {
    rsProto.values = function values({ preventCancel = false } = {}) {
      const reader = this.getReader()
      return {
        async next() {
          try {
            const result = await reader.read()
            if (result.done) reader.releaseLock()
            return result
          } catch (e) {
            reader.releaseLock()
            throw e
          }
        },
        async return(value) {
          if (preventCancel) reader.releaseLock()
          else {
            const cancel = reader.cancel(value)
            reader.releaseLock()
            await cancel
          }
          return { done: true, value }
        },
        [Symbol.asyncIterator]() { return this },
      }
    }
  }
  define(rsProto, Symbol.asyncIterator, function () { return this.values() })
}
