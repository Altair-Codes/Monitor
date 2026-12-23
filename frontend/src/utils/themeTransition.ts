export type ThemeTransitionDirection = 'to-dark' | 'to-light' | 'preset-swap'

export interface ThemeTransitionOptions {
  /**
   * 仅当实际解析主题（light <-> dark 或预设主题）发生变化时才播放动画；
   * 设为 false 可在初始化或显式跳过动效时直接同步应用。
   */
  animate?: boolean
  /**
   * 过渡方向：
   * - to-dark（默认）：从左上角椭圆慢速侵蚀扩散至右下角
   * - to-light：暗夜椭圆从右下角反向退潮收回至左上角
   * - preset-swap：同极性主题切换时的快速 480ms 椭圆扫过
   */
  direction?: ThemeTransitionDirection
}

type ViewTransitionLike = {
  ready: Promise<void>
  finished: Promise<void>
  skipTransition?: () => void
}

const SWEEP_DURATION_MS = 1200
const FALLBACK_DURATION_MS = 1050
const PRESET_SWAP_DURATION_MS = 480
const PRESET_SWAP_FALLBACK_DURATION_MS = 460

let activeTransition: ViewTransitionLike | null = null
let activeFallbackEl: HTMLElement | null = null
let fallbackTimer: number | null = null

function prefersReducedMotion(): boolean {
  if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') {
    return false
  }
  return window.matchMedia('(prefers-reduced-motion: reduce)').matches
}

function clearFreezeClass(): void {
  if (typeof document !== 'undefined' && document.documentElement) {
    document.documentElement.classList.remove('theme-transition-freeze')
  }
}

function clearTransitionDirection(): void {
  if (typeof document !== 'undefined' && document.documentElement) {
    delete document.documentElement.dataset.themeTransition
  }
}

function cleanupFallbackSweep(): void {
  if (fallbackTimer !== null && typeof window !== 'undefined') {
    window.clearTimeout(fallbackTimer)
    fallbackTimer = null
  }
  if (activeFallbackEl) {
    activeFallbackEl.remove()
    activeFallbackEl = null
  }
}

function runFallbackBlurSweep(applyFn: () => void, direction: ThemeTransitionDirection): void {
  cleanupFallbackSweep()
  clearTransitionDirection()
  if (typeof document === 'undefined' || !document.body) {
    applyFn()
    return
  }

  const sweep = document.createElement('div')
  sweep.className = 'theme-blur-sweep'
  sweep.dataset.themeTransition = direction
  sweep.setAttribute('aria-hidden', 'true')
  document.body.appendChild(sweep)
  activeFallbackEl = sweep

  // 触发首帧布局后再切主题并启动椭圆形柔焦波带动画
  void sweep.offsetHeight
  sweep.classList.add('is-running')
  applyFn()

  const fallbackDuration = direction === 'preset-swap' ? PRESET_SWAP_FALLBACK_DURATION_MS : FALLBACK_DURATION_MS
  fallbackTimer = window.setTimeout(() => {
    fallbackTimer = null
    if (activeFallbackEl === sweep) {
      sweep.remove()
      activeFallbackEl = null
    }
  }, fallbackDuration + 60)
}

/**
 * 双向椭圆形慢速侵蚀与退潮的主题切换编排器：
 * - 白日 -> 夜晚 (to-dark)：夜晚视图置顶，以左上角 (0% 0%) 为焦点沿宽羽化椭圆弧缓慢侵蚀扩散至右下角（约 1200ms）；
 * - 夜晚 -> 白日 (to-light)：白日视图铺底，旧夜晚视图置顶从右下角沿同一椭圆弧缓慢退潮收缩回左上角；
 * - 连续快速点击时自动中止未完成的旧过渡并清理状态标记；
 * - 不支持 View Transitions 的旧内核降级为双向椭圆柔焦波带动画。
 */
export function runThemeTransition(applyFn: () => void, options: ThemeTransitionOptions = {}): void {
  const direction: ThemeTransitionDirection = options.direction || 'to-dark'
  const shouldAnimate = options.animate !== false && !prefersReducedMotion()

  if (!shouldAnimate || typeof document === 'undefined') {
    if (activeTransition?.skipTransition) {
      try {
        activeTransition.skipTransition()
      } catch {
        // 忽略已结束过渡的中止异常
      }
      activeTransition = null
    }
    cleanupFallbackSweep()
    clearFreezeClass()
    clearTransitionDirection()
    applyFn()
    return
  }

  if (activeTransition?.skipTransition) {
    try {
      activeTransition.skipTransition()
    } catch {
      // 忽略已结束过渡的中止异常
    }
    activeTransition = null
  }
  cleanupFallbackSweep()

  const doc = document as Document & {
    startViewTransition?: (updateCallback: () => void | Promise<void>) => ViewTransitionLike
  }

  if (typeof doc.startViewTransition !== 'function') {
    runFallbackBlurSweep(applyFn, direction)
    return
  }

  const root = document.documentElement
  root.dataset.themeTransition = direction

  let transition: ViewTransitionLike
  try {
    transition = doc.startViewTransition(() => {
      // 冻结局部 CSS transition，确保目标主题截帧一次性完整生效
      root.classList.add('theme-transition-freeze')
      applyFn()
      void root.offsetHeight
    })
  } catch {
    clearFreezeClass()
    clearTransitionDirection()
    runFallbackBlurSweep(applyFn, direction)
    return
  }

  activeTransition = transition

  // 兜底定时器：防止极端情况下动画钩子未触发导致类名或方向属性残留
  const isPresetSwap = direction === 'preset-swap'
  const safetyDelay = isPresetSwap ? PRESET_SWAP_DURATION_MS + 120 : SWEEP_DURATION_MS + 180
  const safetyClearTimer = window.setTimeout(() => {
    clearFreezeClass()
    if (activeTransition === transition) {
      clearTransitionDirection()
    }
  }, safetyDelay)

  transition.ready
    .then(() => {
      clearFreezeClass()
    })
    .catch(() => {
      clearFreezeClass()
    })

  transition.finished
    .catch(() => {
      // 忽略主动 skipTransition 导致的 AbortError
    })
    .finally(() => {
      window.clearTimeout(safetyClearTimer)
      clearFreezeClass()
      if (activeTransition === transition) {
        clearTransitionDirection()
        activeTransition = null
      }
    })
}
