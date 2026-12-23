import {
  pickLocalFiles,
  releasePickedLocalFiles,
  uploadPickedServerFile,
  uploadServerFile
} from '../api'

export interface UploadQueueEntry {
  id: string
  name: string
  size: number
  file?: File
  nativeDropId?: string
  pickedToken?: string
  status: 'pending' | 'uploading' | 'done' | 'error'
  error?: string
}

export interface NativeDroppedFileItem {
  id: string
  name: string
  size: number
  isDir: boolean
}

interface DesktopFileBridge {
  platform?: string
  hasNativeFileOpen?: boolean
  hasNativeFileDrop?: boolean
  setFileDropActive?: (active: boolean) => Promise<unknown>
  uploadDroppedFile?: (opts: {
    id: string
    serverId: string
    dir: string
    overwrite: boolean
  }) => Promise<{ message: string; path: string; size: number }>
  readDroppedTextFile?: (id: string) => Promise<{ name: string; content: string }>
  releaseDroppedFiles?: (ids: string[], all?: boolean) => Promise<unknown>
}

interface NativeDropSubscriber {
  onDragState?: (state: 'enter' | 'leave') => void
  onDrop: (items: NativeDroppedFileItem[]) => void
}

let entrySeq = 1
const nextEntryId = () => `up_${Date.now()}_${entrySeq++}`

const getDesktopFileBridge = (): DesktopFileBridge | null => {
  if (typeof window === 'undefined') return null
  return ((window as unknown as { __MONITOR_DESKTOP__?: DesktopFileBridge }).__MONITOR_DESKTOP__) || null
}

const nativeDropStack: NativeDropSubscriber[] = []
let nativeListenersAttached = false

const handleNativeDragEvent = (ev: Event) => {
  const top = nativeDropStack[nativeDropStack.length - 1]
  if (!top) return
  const detail = (ev as CustomEvent<{ state?: string }>).detail
  const state = detail?.state === 'enter' ? 'enter' : 'leave'
  top.onDragState?.(state)
}

const handleNativeDropEvent = (ev: Event) => {
  const top = nativeDropStack[nativeDropStack.length - 1]
  if (!top) return
  const detail = (ev as CustomEvent<{ items?: NativeDroppedFileItem[] }>).detail
  const items = Array.isArray(detail?.items) ? detail.items : []
  if (items.length > 0) {
    top.onDrop(items)
  }
}

const syncNativeFileDropState = () => {
  const bridge = getDesktopFileBridge()
  if (bridge?.hasNativeFileDrop && typeof bridge.setFileDropActive === 'function') {
    bridge.setFileDropActive(nativeDropStack.length > 0).catch(() => {})
  }
}

export const subscribeNativeFileDrop = (subscriber: NativeDropSubscriber): (() => void) => {
  if (typeof window === 'undefined') return () => {}
  if (!nativeListenersAttached) {
    window.addEventListener('monitor-native-file-drag', handleNativeDragEvent as EventListener)
    window.addEventListener('monitor-native-file-drop', handleNativeDropEvent as EventListener)
    nativeListenersAttached = true
  }
  nativeDropStack.push(subscriber)
  syncNativeFileDropState()

  let unsubscribed = false
  return () => {
    if (unsubscribed) return
    unsubscribed = true
    const idx = nativeDropStack.indexOf(subscriber)
    if (idx !== -1) {
      nativeDropStack.splice(idx, 1)
    }
    syncNativeFileDropState()
    if (nativeDropStack.length === 0 && nativeListenersAttached) {
      window.removeEventListener('monitor-native-file-drag', handleNativeDragEvent as EventListener)
      window.removeEventListener('monitor-native-file-drop', handleNativeDropEvent as EventListener)
      nativeListenersAttached = false
    }
  }
}

export const hasFileDragPayload = (dt: DataTransfer | null | undefined): boolean => {
  if (!dt) return false
  const types = Array.from(dt.types || [])
  return types.includes('Files')
}

export const extractDroppedFiles = (
  dt: DataTransfer | null | undefined
): { files: File[]; skippedDirs: string[] } => {
  const files: File[] = []
  const skippedDirs: string[] = []
  if (!dt) return { files, skippedDirs }

  const items = dt.items ? Array.from(dt.items) : []
  if (items.length > 0) {
    for (const item of items) {
      if (item.kind !== 'file') continue
      const entry = (item as DataTransferItem & {
        webkitGetAsEntry?: () => { isDirectory?: boolean; name?: string } | null
      }).webkitGetAsEntry?.()
      if (entry?.isDirectory) {
        skippedDirs.push(entry.name || '文件夹')
        continue
      }
      const f = item.getAsFile()
      if (f) {
        files.push(f)
      }
    }
  }

  if (files.length === 0 && skippedDirs.length === 0 && dt.files && dt.files.length > 0) {
    files.push(...Array.from(dt.files))
  }
  return { files, skippedDirs }
}

export const createFileQueueEntries = (files: File[]): UploadQueueEntry[] =>
  files.map((file) => ({
    id: nextEntryId(),
    name: file.name,
    size: file.size,
    file,
    status: 'pending'
  }))

export const splitNativeDroppedItems = (
  items: NativeDroppedFileItem[]
): { entries: UploadQueueEntry[]; skippedDirs: string[] } => {
  const entries: UploadQueueEntry[] = []
  const skippedDirs: string[] = []
  for (const item of items) {
    if (item.isDir) {
      skippedDirs.push(item.name || '文件夹')
      continue
    }
    if (!item.id) continue
    entries.push({
      id: nextEntryId(),
      name: item.name,
      size: item.size || 0,
      nativeDropId: item.id,
      status: 'pending'
    })
  }
  return { entries, skippedDirs }
}

export const openLocalFilePicker = async (
  inputEl: HTMLInputElement | null,
  opts?: { multiple?: boolean; prompt?: string; initialDir?: string }
): Promise<{ entries: UploadQueueEntry[]; cancelled: boolean; usedNativePicker: boolean }> => {
  const bridge = getDesktopFileBridge()
  const shouldUseBackendFallback = bridge?.platform === 'macos' && !bridge?.hasNativeFileOpen

  if (shouldUseBackendFallback) {
    try {
      const resp = await pickLocalFiles({
        initialDir: opts?.initialDir,
        prompt: opts?.prompt,
        multiple: opts?.multiple !== false
      })
      const data = resp?.data
      if (!data || data.cancelled || !Array.isArray(data.files) || data.files.length === 0) {
        return { entries: [], cancelled: true, usedNativePicker: true }
      }
      const entries: UploadQueueEntry[] = data.files.map((meta) => ({
        id: nextEntryId(),
        name: meta.name,
        size: meta.size || 0,
        pickedToken: meta.token,
        status: 'pending'
      }))
      return { entries, cancelled: false, usedNativePicker: true }
    } catch {
      // 后端兜底不可用时（例如远端模式或异常），优雅回落原生 input[type=file]
      inputEl?.click()
      return { entries: [], cancelled: false, usedNativePicker: false }
    }
  }

  inputEl?.click()
  return { entries: [], cancelled: false, usedNativePicker: false }
}

export const uploadQueueEntry = async (
  serverId: string,
  destDir: string,
  entry: UploadQueueEntry,
  overwrite: boolean
): Promise<{ message: string; path: string; size: number }> => {
  if (entry.nativeDropId) {
    const bridge = getDesktopFileBridge()
    if (!bridge || typeof bridge.uploadDroppedFile !== 'function') {
      throw new Error('桌面外壳暂不支持上传拖入文件，请使用点击选择文件')
    }
    return bridge.uploadDroppedFile({
      id: entry.nativeDropId,
      serverId,
      dir: destDir,
      overwrite
    })
  }
  if (entry.pickedToken) {
    return uploadPickedServerFile(serverId, {
      token: entry.pickedToken,
      dir: destDir,
      overwrite
    })
  }
  if (entry.file) {
    return uploadServerFile(serverId, destDir, entry.file, overwrite)
  }
  throw new Error('待上传文件数据已失效，请重新选择')
}

export const releaseUploadQueueResources = (entries: UploadQueueEntry[]) => {
  if (!entries || entries.length === 0) return
  const nativeIds: string[] = []
  const pickedTokens: string[] = []
  for (const item of entries) {
    if (item.status === 'done') continue
    if (item.nativeDropId) nativeIds.push(item.nativeDropId)
    if (item.pickedToken) pickedTokens.push(item.pickedToken)
  }
  if (nativeIds.length > 0) {
    const bridge = getDesktopFileBridge()
    if (typeof bridge?.releaseDroppedFiles === 'function') {
      bridge.releaseDroppedFiles(nativeIds).catch(() => {})
    }
  }
  if (pickedTokens.length > 0) {
    releasePickedLocalFiles(pickedTokens).catch(() => {})
  }
}

export const readNativeDroppedTextFile = async (
  id: string
): Promise<{ name: string; content: string }> => {
  const bridge = getDesktopFileBridge()
  if (!bridge || typeof bridge.readDroppedTextFile !== 'function') {
    throw new Error('当前环境不支持读取原生拖入文件')
  }
  return bridge.readDroppedTextFile(id)
}

export const formatLocalBytes = (bytes: number): string => {
  if (!Number.isFinite(bytes) || bytes < 0) return '0 B'
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
  if (bytes < 1024 * 1024 * 1024) return `${(bytes / 1024 / 1024).toFixed(2)} MB`
  return `${(bytes / 1024 / 1024 / 1024).toFixed(2)} GB`
}

export const copyTextToClipboard = async (text: string): Promise<void> => {
  if (typeof navigator !== 'undefined' && navigator.clipboard?.writeText) {
    try {
      await navigator.clipboard.writeText(text)
      return
    } catch {
      // 回落到 execCommand 兼容 WKWebView / 非 HTTPS 环境
    }
  }
  if (typeof document === 'undefined') {
    throw new Error('当前环境不支持剪贴板写入')
  }
  const textarea = document.createElement('textarea')
  textarea.value = text
  textarea.setAttribute('readonly', 'true')
  textarea.style.position = 'fixed'
  textarea.style.top = '-9999px'
  textarea.style.left = '-9999px'
  textarea.style.opacity = '0'
  document.body.appendChild(textarea)
  textarea.select()
  textarea.setSelectionRange(0, textarea.value.length)
  const ok = document.execCommand('copy')
  document.body.removeChild(textarea)
  if (!ok) {
    throw new Error('写入剪贴板失败')
  }
}
