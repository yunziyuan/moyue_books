// 设备分档：手机 / 平板 / 桌面。
// 仅手机（<=768）用移动外壳；平板与桌面统一用侧栏外壳，保持与网页版一致的尺寸和排版。
// 触控大屏标记为 html[data-device="tablet"]，仅用于少量平台相关样式（如弹层限宽）。
import { computed, ref } from 'vue'

export const PHONE_MAX_WIDTH = 768
export const TABLET_MAX_WIDTH = 1024

const hasWindow = () => typeof window !== 'undefined' && !!window.matchMedia

const coarsePointer = () =>
  hasWindow() && window.matchMedia('(pointer: coarse)').matches

function detectType() {
  if (!hasWindow()) return 'desktop'
  const w = window.innerWidth
  if (w <= PHONE_MAX_WIDTH) return 'phone'
  if (w < TABLET_MAX_WIDTH) return 'tablet'
  return 'desktop'
}

const deviceType = ref(detectType())
const isTouchTablet = ref(coarsePointer() && deviceType.value !== 'phone')

if (hasWindow()) {
  const phoneQuery = window.matchMedia(`(max-width: ${PHONE_MAX_WIDTH}px)`)
  const tabletQuery = window.matchMedia(
    `(min-width: ${PHONE_MAX_WIDTH + 1}px) and (max-width: ${TABLET_MAX_WIDTH - 1}px)`
  )
  const onQueryChange = () => {
    deviceType.value = detectType()
    isTouchTablet.value = coarsePointer() && deviceType.value !== 'phone'
  }
  for (const query of [phoneQuery, tabletQuery]) {
    if (query.addEventListener) query.addEventListener('change', onQueryChange)
    else if (query.addListener) query.addListener(onQueryChange)
  }
}

/** 移动外壳：手机和平板竖屏；平板横屏与桌面走侧栏外壳 */
export function useDevice() {
  const isPhone = computed(() => deviceType.value === 'phone')
  const isTabletWidth = computed(() => deviceType.value === 'tablet')
  // 供 CSS 使用的最终分档：触控大屏统一视为平板
  const layoutDevice = computed(() =>
    isPhone.value ? 'phone' : isTabletWidth.value || isTouchTablet.value ? 'tablet' : 'desktop'
  )
  return { deviceType, isPhone, isTabletWidth, isTouchTablet, layoutDevice }
}

// 兼容原有调用方（FoliateReader 等）：手机才强制滚动模式，平板保留分页能力
export function useIsMobile() {
  return computed(() => deviceType.value === 'phone')
}
