export interface DesktopWindowBridge {
  platform?: string
  shellVersion?: string
  hasCustomTitlebar?: boolean
  startDrag?: () => Promise<unknown>
  minimizeWindow?: () => Promise<unknown>
  toggleMaximize?: () => Promise<{ ok?: boolean; maximized?: boolean } | unknown>
  closeWindow?: () => Promise<unknown>
  getWindowState?: () => Promise<{ maximized?: boolean; shellVersion?: string } | unknown>
}

export function getDesktopWindowBridge(): DesktopWindowBridge | null {
  if (typeof window === 'undefined') return null
  return ((window as unknown as { __MONITOR_DESKTOP__?: DesktopWindowBridge }).__MONITOR_DESKTOP__) || null
}

const INTERACTIVE_SELECTOR =
  'button, .el-button, input, textarea, select, .el-select, a, .clickable, .el-tag, .el-dropdown, .win-titlebar-controls, [role="button"], .xterm'

function isEdgeResizeHit(e: MouseEvent): boolean {
  if (typeof window === 'undefined') return false
  if ((window as unknown as { __monitorWinMaximized?: boolean }).__monitorWinMaximized) return false
  const edge = 6
  return (
    e.clientX <= edge ||
    e.clientY <= edge ||
    e.clientX >= window.innerWidth - edge ||
    e.clientY >= window.innerHeight - edge
  )
}

export function handleDesktopHeaderMouseDown(e: MouseEvent): void {
  if (e.button !== 0) return
  const target = e.target as HTMLElement | null
  if (target?.closest(INTERACTIVE_SELECTOR)) return

  const w = window as unknown as {
    webkit?: { messageHandlers?: { windowDragHandler?: { postMessage: (msg: string) => void } } }
  }
  if (w.webkit?.messageHandlers?.windowDragHandler) {
    if (e.detail >= 2) return
    w.webkit.messageHandlers.windowDragHandler.postMessage('drag')
    return
  }

  const bridge = getDesktopWindowBridge()
  if (bridge?.hasCustomTitlebar && typeof bridge.startDrag === 'function') {
    if (isEdgeResizeHit(e)) return
    // 第二次连击由 dblclick 负责最大化切换，避免与原生拖拽模态循环抢占鼠标释放事件
    if (e.detail >= 2) return

    const startX = e.clientX
    const startY = e.clientY
    let triggered = false

    const cleanup = () => {
      window.removeEventListener('mousemove', onMove, true)
      window.removeEventListener('mouseup', cleanup, true)
      window.removeEventListener('blur', cleanup)
    }

    const onMove = (moveEv: MouseEvent) => {
      if (triggered) return
      if ((moveEv.buttons & 1) === 0) {
        cleanup()
        return
      }
      const dx = Math.abs(moveEv.clientX - startX)
      const dy = Math.abs(moveEv.clientY - startY)
      if (dx >= 4 || dy >= 4) {
        triggered = true
        cleanup()
        bridge.startDrag?.().catch(() => {
          // 忽略旧版壳或快速释放导致的异常
        })
      }
    }

    window.addEventListener('mousemove', onMove, true)
    window.addEventListener('mouseup', cleanup, true)
    window.addEventListener('blur', cleanup)
  }
}

export function handleDesktopHeaderDblClick(e: MouseEvent): void {
  const target = e.target as HTMLElement | null
  if (target?.closest(INTERACTIVE_SELECTOR)) return

  const w = window as unknown as {
    webkit?: { messageHandlers?: { windowZoomHandler?: { postMessage: (msg: string) => void } } }
  }
  if (w.webkit?.messageHandlers?.windowZoomHandler) {
    w.webkit.messageHandlers.windowZoomHandler.postMessage('zoom')
    return
  }

  const bridge = getDesktopWindowBridge()
  if (bridge?.hasCustomTitlebar && typeof bridge.toggleMaximize === 'function') {
    if (isEdgeResizeHit(e)) return
    bridge.toggleMaximize().catch(() => {
      // 忽略窗口状态切换异常
    })
  }
}
