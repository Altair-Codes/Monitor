export interface ThemeTransitionOptions {
  /**
   * 仅当实际解析主题（light <-> dark）发生变化时才播放动画；
   * 设为 false 可在初始化或显式跳过动效时直接同步应用。
   */
  animate?: boolean
}

type ViewTransitionLike = {
  ready: Promise<void>
  finished: Promise<void>
  skipTransition?: () => void
}

const SWEEP_DURATION_MS = 600
const FALLBACK_DURATION_MS = 520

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

function runFallbackBlurSweep(applyFn: () => void): void {
  cleanupFallbackSweep()
  if (typeof document === 'undefined' || !document.body) {
    applyFn()
    return
  }

  const sweep = document.createElement('div')
  sweep.className = 'theme-blur-sweep'
  sweep.setAttribute('aria-hidden', 'true')
  document.body.appendChild(sweep)
  activeFallbackEl = sweep

  // 触发首帧布局后再切主题并启动对角线高斯模糊波带动画
  void sweep.offsetHeight
  sweep.classList.add('is-running')
  applyFn()

  fallbackTimer = window.setTimeout(() => {
    fallbackTimer = null
    if (activeFallbackEl === sweep) {
      sweep.remove()
      activeFallbackEl = null
    }
  }, FALLBACK_DURATION_MS + 40)
}

/**
 * 统一从左上角高斯模糊过渡到右下角的主题切换编排器：
 * - 优先使用 View Transitions API，配合 135° 对角线宽羽化遮罩与柔焦高斯模糊实现左上角率先显影并扫向右下角；
 * - 连续快速点击时自动中止未完成的旧过渡，避免残影叠层；
 * - 不支持 View Transitions 的旧内核（如较早版本 macOS WKWebView）降级为对角线高斯模糊波带动画。
 */
export function runThemeTransition(applyFn: () => void, options: ThemeTransitionOptions = {}): void {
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
    runFallbackBlurSweep(applyFn)
    return
  }

  const root = document.documentElement
  let transition: ViewTransitionLike
  try {
    transition = doc.startViewTransition(() => {
      // 冻结局部 CSS transition，确保 new(root) 快照立即捕获完整的目标主题色
      root.classList.add('theme-transition-freeze')
      applyFn()
      void root.offsetHeight
    })
  } catch {
    clearFreezeClass()
    runFallbackBlurSweep(applyFn)
    return
  }

  activeTransition = transition

  // 兜底定时器：防止极端情况下 ready 未触发导致 freeze 类残留
  const safetyClearTimer = window.setTimeout(() => {
    clearFreezeClass()
  }, SWEEP_DURATION_MS + 120)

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
        activeTransition = null
      }
    })
}
