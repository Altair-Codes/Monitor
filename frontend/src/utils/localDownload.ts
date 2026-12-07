import { reactive, h } from 'vue'
import { ElButton, ElMessage, ElNotification } from 'element-plus'
import { getNetworkMode } from '../api/client'
import {
  ContainerLogSourceType,
  LocalPickResult,
  LocalPreferencesStatus,
  LocalSaveResult,
  TransferTask,
  batchDownloadServerFiles,
  downloadContainerHostLogToLocal,
  downloadContainerLogsToLocal,
  fetchAttachmentBlob,
  fetchAttachmentDirZipBlob,
  fetchContainerHostLogBlob,
  fetchContainerLogsBlob,
  fetchServerFileBlob,
  getLocalPreferences,
  pickLocalDirectory,
  pickLocalSavePath,
  revealLocalPath,
  saveLocalContent,
  updateLocalPreferences
} from '../api'
import {
  findMatchingTransferTask,
  formatBytesHuman,
  onTransferCompleted,
  resumeTransferTask,
  startTransferTask,
  syncTransfersOnce,
  transferState
} from './transferStore'

interface MonitorDesktopBridge {
  platform?: string
  hasNativeDialog?: boolean
  pickSavePath?: (opts: { suggestedName: string; initialDir?: string }) => Promise<LocalPickResult>
  pickDirectory?: (opts: { initialDir?: string; prompt?: string }) => Promise<LocalPickResult>
  revealInFinder?: (path: string) => Promise<unknown>
}

export interface LocalDownloadState {
  loaded: boolean
  supported: boolean
  downloadDir: string
  downloadDirExists: boolean
  lastDownloadDir: string
  systemDownloadsDir: string
  os: string
}

export const localDownloadState = reactive<LocalDownloadState>({
  loaded: false,
  supported: false,
  downloadDir: '',
  downloadDirExists: false,
  lastDownloadDir: '',
  systemDownloadsDir: '',
  os: ''
})

function getDesktopBridge(): MonitorDesktopBridge | null {
  const w = window as unknown as { __MONITOR_DESKTOP__?: MonitorDesktopBridge }
  return w.__MONITOR_DESKTOP__ || null
}

function applyPrefsStatus(status?: LocalPreferencesStatus, supported = true) {
  localDownloadState.loaded = true
  localDownloadState.supported = supported
  if (!supported || !status) {
    localDownloadState.downloadDir = ''
    localDownloadState.downloadDirExists = false
    localDownloadState.lastDownloadDir = ''
    localDownloadState.systemDownloadsDir = ''
    localDownloadState.os = ''
    return
  }
  localDownloadState.downloadDir = status.downloadDir || ''
  localDownloadState.downloadDirExists = Boolean(status.downloadDirExists)
  localDownloadState.lastDownloadDir = status.lastDownloadDir || ''
  localDownloadState.systemDownloadsDir = status.systemDownloadsDir || ''
  localDownloadState.os = status.os || ''
}

export async function refreshLocalDownloadPrefs(): Promise<LocalDownloadState> {
  if (getNetworkMode() === 'server') {
    applyPrefsStatus(undefined, false)
    return localDownloadState
  }
  try {
    const resp = await getLocalPreferences()
    applyPrefsStatus(resp.data, Boolean(resp.supported))
  } catch {
    applyPrefsStatus(undefined, false)
  }
  return localDownloadState
}

export async function setDefaultDownloadDir(dir: string): Promise<LocalDownloadState> {
  const resp = await updateLocalPreferences(dir)
  applyPrefsStatus(resp.data, Boolean(resp.supported))
  return localDownloadState
}

export async function clearDefaultDownloadDir(): Promise<LocalDownloadState> {
  return setDefaultDownloadDir('')
}

export async function revealSavedPath(targetPath: string): Promise<void> {
  const cleaned = (targetPath || '').trim()
  if (!cleaned) return
  const desktop = getDesktopBridge()
  if (desktop?.hasNativeDialog && typeof desktop.revealInFinder === 'function') {
    await desktop.revealInFinder(cleaned)
    return
  }
  await revealLocalPath(cleaned)
}

async function pickSavePathNative(suggestedName: string, initialDir?: string): Promise<LocalPickResult> {
  const desktop = getDesktopBridge()
  if (desktop?.hasNativeDialog && typeof desktop.pickSavePath === 'function') {
    return desktop.pickSavePath({ suggestedName, initialDir })
  }
  const resp = await pickLocalSavePath({ suggestedName, initialDir })
  return resp.data
}

async function pickDirectoryNative(initialDir?: string, prompt?: string): Promise<LocalPickResult> {
  const desktop = getDesktopBridge()
  if (desktop?.hasNativeDialog && typeof desktop.pickDirectory === 'function') {
    return desktop.pickDirectory({ initialDir, prompt })
  }
  const resp = await pickLocalDirectory({ initialDir, prompt })
  return resp.data
}

export async function chooseDefaultDownloadDir(): Promise<string | null> {
  await refreshLocalDownloadPrefs()
  if (!localDownloadState.supported) {
    ElMessage.warning('当前处于远程服务端网络模式，无法设置本机下载目录')
    return null
  }
  const initialDir =
    (localDownloadState.downloadDirExists ? localDownloadState.downloadDir : '') ||
    localDownloadState.lastDownloadDir ||
    localDownloadState.systemDownloadsDir ||
    undefined

  const picked = await pickDirectoryNative(initialDir, '选择默认下载保存目录')
  if (picked.cancelled || !picked.path) {
    return null
  }
  await setDefaultDownloadDir(picked.path)
  ElMessage.success(`已设置默认下载目录: ${localDownloadState.downloadDir}`)
  return localDownloadState.downloadDir
}

type DownloadTargetResolution =
  | { mode: 'browser' }
  | { mode: 'cancelled' }
  | { mode: 'local'; saveDir?: string; savePath?: string }

async function resolveLocalSaveTarget(suggestedName: string): Promise<DownloadTargetResolution> {
  await refreshLocalDownloadPrefs()
  if (!localDownloadState.supported) {
    return { mode: 'browser' }
  }

  if (localDownloadState.downloadDir && localDownloadState.downloadDirExists) {
    return { mode: 'local', saveDir: localDownloadState.downloadDir }
  }

  if (localDownloadState.downloadDir && !localDownloadState.downloadDirExists) {
    ElMessage.warning('原默认下载目录在本机已不存在，请重新选择本次保存位置')
  }

  const initialDir = localDownloadState.lastDownloadDir || localDownloadState.systemDownloadsDir || undefined
  const picked = await pickSavePathNative(suggestedName, initialDir)
  if (picked.cancelled || !picked.path) {
    return { mode: 'cancelled' }
  }
  return { mode: 'local', savePath: picked.path }
}

function triggerBrowserBlobDownload(blob: Blob, fileName: string) {
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = fileName
  document.body.appendChild(a)
  a.click()
  document.body.removeChild(a)
  setTimeout(() => URL.revokeObjectURL(url), 1500)
}

function getRevealLabel(): string {
  const desktop = getDesktopBridge()
  if (desktop?.platform === 'macos' || localDownloadState.os === 'darwin') {
    return '在访达中显示'
  }
  return '打开所在目录'
}

export function notifyLocalDownloadSuccess(result: LocalSaveResult, title = '文件已保存到本机') {
  const hasDefaultDir = Boolean(localDownloadState.downloadDir && localDownloadState.downloadDirExists)
  const handle = ElNotification({
    type: 'success',
    title,
    duration: 7000,
    message: h('div', { style: 'display:flex;flex-direction:column;gap:8px;margin-top:4px;' }, [
      h('div', { style: 'font-size:13px;color:var(--ink-primary);font-weight:500;' }, `${result.fileName} (${result.sizeHuman})`),
      h(
        'div',
        {
          style:
            'font-size:12px;color:var(--ink-muted);font-family:var(--font-mono);word-break:break-all;background:var(--bg-subtle);padding:6px 8px;border-radius:6px;'
        },
        result.savedPath
      ),
      h('div', { style: 'display:flex;gap:8px;flex-wrap:wrap;margin-top:2px;' }, [
        h(
          ElButton,
          {
            size: 'small',
            type: 'primary',
            plain: true,
            onClick: async () => {
              try {
                await revealSavedPath(result.savedPath)
              } catch (err: any) {
                ElMessage.error(`打开目录失败: ${err?.message || err}`)
              }
            }
          },
          () => getRevealLabel()
        ),
        !hasDefaultDir && result.dir
          ? h(
              ElButton,
              {
                size: 'small',
                onClick: async () => {
                  try {
                    await setDefaultDownloadDir(result.dir)
                    ElMessage.success(`已设为默认下载目录: ${result.dir}`)
                    handle.close()
                  } catch (err: any) {
                    ElMessage.error(`设置默认目录失败: ${err?.message || err}`)
                  }
                }
              },
              () => '将此目录设为默认'
            )
          : null
      ])
    ])
  })
}

onTransferCompleted((task: TransferTask) => {
  void refreshLocalDownloadPrefs()
  const title =
    task.kind === 'batch_zip' || task.kind === 'attachment_dir_zip'
      ? 'ZIP 压缩包已保存到本机'
      : task.kind === 'attachment'
        ? '附件已保存到本机'
        : '文件已保存到本机'
  notifyLocalDownloadSuccess(
    {
      savedPath: task.targetPath,
      dir: task.targetDir,
      fileName: task.fileName,
      size: task.totalBytes,
      sizeHuman: formatBytesHuman(task.totalBytes)
    },
    title
  )
})

function formatArchiveTimestamp(): string {
  const now = new Date()
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${now.getFullYear()}${pad(now.getMonth() + 1)}${pad(now.getDate())}-${pad(now.getHours())}${pad(now.getMinutes())}${pad(now.getSeconds())}`
}

async function tryResumeExistingOrStart(
  criteria: Parameters<typeof findMatchingTransferTask>[0],
  suggestedName: string
): Promise<'resumed' | 'running' | 'browser' | 'cancelled' | { savePath?: string; saveDir?: string }> {
  await syncTransfersOnce()
  const existing = findMatchingTransferTask(criteria)
  if (existing) {
    if (existing.status === 'running') {
      transferState.panelExpanded = true
      ElMessage.info(`「${existing.fileName}」正在分段下载中`)
      return 'running'
    }
    if (existing.resumable && (existing.status === 'paused' || existing.status === 'failed')) {
      await resumeTransferTask(existing.id)
      ElMessage.success(`检测到未完成断点，已继续下载「${existing.fileName}」`)
      return 'resumed'
    }
  }

  const target = await resolveLocalSaveTarget(suggestedName)
  if (target.mode === 'browser') return 'browser'
  if (target.mode === 'cancelled') return 'cancelled'
  return { savePath: target.savePath, saveDir: target.saveDir }
}

export async function downloadServerFile(
  serverId: string,
  remotePath: string,
  fallbackName: string
): Promise<void> {
  const nameHint = fallbackName || remotePath.split('/').pop() || 'download'
  const decision = await tryResumeExistingOrStart(
    { serverId, kind: 'file', path: remotePath },
    nameHint
  )
  if (decision === 'resumed' || decision === 'running' || decision === 'cancelled') return

  if (decision !== 'browser') {
    const res = await startTransferTask({
      serverId,
      kind: 'file',
      path: remotePath,
      savePath: decision.savePath,
      saveDir: decision.saveDir
    })
    ElMessage.success(
      res.resumed
        ? `已恢复断点下载: ${res.task.fileName}`
        : `已开始分段下载: ${res.task.fileName}`
    )
    return
  }

  const { blob, filename } = await fetchServerFileBlob(serverId, remotePath, false)
  triggerBrowserBlobDownload(blob, filename || nameHint)
  ElMessage.success(`已触发浏览器下载: ${filename || nameHint}（保存于浏览器默认下载目录）`)
}

export async function downloadBatchServerFiles(
  serverId: string,
  baseDir: string,
  names: string[],
  suggestedName?: string
): Promise<void> {
  const defaultZipName =
    suggestedName ||
    (names.length === 1 && names[0] ? `${names[0]}.zip` : `files-${formatArchiveTimestamp()}.zip`)
  const decision = await tryResumeExistingOrStart(
    { serverId, kind: 'batch_zip', baseDir, names },
    defaultZipName
  )
  if (decision === 'resumed' || decision === 'running' || decision === 'cancelled') return

  if (decision !== 'browser') {
    const res = await startTransferTask({
      serverId,
      kind: 'batch_zip',
      baseDir,
      names,
      savePath: decision.savePath,
      saveDir: decision.saveDir
    })
    ElMessage.success(
      res.resumed
        ? `已恢复断点打包下载: ${res.task.fileName}`
        : `已开始分段拉取并打包 ZIP: ${res.task.fileName}`
    )
    return
  }

  const { blob, filename } = await batchDownloadServerFiles(serverId, baseDir, names)
  triggerBrowserBlobDownload(blob, filename || defaultZipName)
  ElMessage.success(`已触发浏览器下载 ${names.length} 项 (${filename || defaultZipName})，保存于浏览器默认下载目录`)
}

export async function downloadAttachmentDirectory(
  serverId: string,
  rootPath: string,
  dirPath: string,
  dirName: string
): Promise<void> {
  const cleanName = (dirName || dirPath.split('/').filter(Boolean).pop() || 'archive').trim()
  const suggested = `${cleanName}.zip`
  const decision = await tryResumeExistingOrStart(
    { serverId, kind: 'attachment_dir_zip', root: rootPath, path: dirPath },
    suggested
  )
  if (decision === 'resumed' || decision === 'running' || decision === 'cancelled') return

  if (decision !== 'browser') {
    const res = await startTransferTask({
      serverId,
      kind: 'attachment_dir_zip',
      root: rootPath,
      path: dirPath,
      savePath: decision.savePath,
      saveDir: decision.saveDir
    })
    ElMessage.success(
      res.resumed
        ? `已恢复断点打包下载: ${res.task.fileName}`
        : `已开始分段拉取并打包 ZIP: ${res.task.fileName}`
    )
    return
  }

  const { blob, filename } = await fetchAttachmentDirZipBlob(serverId, rootPath, dirPath)
  triggerBrowserBlobDownload(blob, filename || suggested)
  ElMessage.success(`已触发浏览器下载: ${filename || suggested}（保存于浏览器默认下载目录）`)
}

export async function downloadAttachmentFile(
  serverId: string,
  rootPath: string,
  remotePath: string,
  fallbackName: string
): Promise<void> {
  const nameHint = fallbackName || remotePath.split('/').pop() || 'attachment'
  const decision = await tryResumeExistingOrStart(
    { serverId, kind: 'attachment', root: rootPath, path: remotePath },
    nameHint
  )
  if (decision === 'resumed' || decision === 'running' || decision === 'cancelled') return

  if (decision !== 'browser') {
    const res = await startTransferTask({
      serverId,
      kind: 'attachment',
      root: rootPath,
      path: remotePath,
      savePath: decision.savePath,
      saveDir: decision.saveDir
    })
    ElMessage.success(
      res.resumed
        ? `已恢复断点下载附件: ${res.task.fileName}`
        : `已开始分段下载附件: ${res.task.fileName}`
    )
    return
  }

  const { blob, filename } = await fetchAttachmentBlob(serverId, rootPath, remotePath, false)
  triggerBrowserBlobDownload(blob, filename || nameHint)
  ElMessage.success(`已触发浏览器下载: ${filename || nameHint}（保存于浏览器默认下载目录）`)
}

export async function downloadTextContent(
  fileName: string,
  content: string,
  mimeType = 'application/json;charset=utf-8'
): Promise<void> {
  const target = await resolveLocalSaveTarget(fileName)
  if (target.mode === 'cancelled') return

  if (target.mode === 'local') {
    const resp = await saveLocalContent({
      fileName,
      content,
      savePath: target.savePath,
      saveDir: target.saveDir
    })
    await refreshLocalDownloadPrefs()
    notifyLocalDownloadSuccess(resp.data, '文件已保存到本机')
    return
  }

  const blob = new Blob([content], { type: mimeType })
  triggerBrowserBlobDownload(blob, fileName)
  ElMessage.success(`已触发浏览器下载: ${fileName}（保存于浏览器默认下载目录）`)
}

async function saveStreamWithLocalOrBrowser(opts: {
  suggestedName: string
  runLocal: (target: { savePath?: string; saveDir?: string }) => Promise<{ data: LocalSaveResult }>
  runBlob: () => Promise<{ blob: Blob; filename: string }>
  successTitle?: string
}): Promise<void> {
  const target = await resolveLocalSaveTarget(opts.suggestedName)
  if (target.mode === 'cancelled') return

  if (target.mode === 'local') {
    const resp = await opts.runLocal({
      savePath: target.savePath,
      saveDir: target.saveDir
    })
    await refreshLocalDownloadPrefs()
    notifyLocalDownloadSuccess(resp.data, opts.successTitle || '日志已保存到本机')
    return
  }

  const { blob, filename } = await opts.runBlob()
  triggerBrowserBlobDownload(blob, filename || opts.suggestedName)
  ElMessage.success(`已触发浏览器下载: ${filename || opts.suggestedName}（保存于浏览器默认下载目录）`)
}

export async function downloadContainerStdoutLogs(
  serverId: string,
  containerId: string,
  containerName: string,
  opts: { tail?: number; since?: string; gzip?: boolean } = {}
): Promise<void> {
  const cleanName = (containerName || containerId || 'container').replace(/^\//, '').replace(/[^a-zA-Z0-9._-]/g, '_')
  const stamp = formatArchiveTimestamp()
  const ext = opts.gzip ? 'log.gz' : 'log'
  const suggestedName = `${cleanName}-stdout-${stamp}.${ext}`

  await saveStreamWithLocalOrBrowser({
    suggestedName,
    successTitle: '容器标准输出日志已保存',
    runLocal: (target) =>
      downloadContainerLogsToLocal(serverId, containerId, {
        tail: opts.tail,
        since: opts.since,
        gzip: opts.gzip,
        fileName: suggestedName,
        savePath: target.savePath,
        saveDir: target.saveDir
      }),
    runBlob: () =>
      fetchContainerLogsBlob(serverId, containerId, {
        tail: opts.tail,
        since: opts.since,
        gzip: opts.gzip,
        fileName: suggestedName
      })
  })
}

export async function downloadContainerAssociatedLog(
  serverId: string,
  containerId: string,
  containerName: string,
  file: {
    sourceType: ContainerLogSourceType
    hostPath?: string
    containerPath?: string
    name: string
  },
  opts: { tail?: number; gzip?: boolean } = {}
): Promise<void> {
  const cleanContainer = (containerName || containerId || 'container').replace(/^\//, '').replace(/[^a-zA-Z0-9._-]/g, '_')
  const baseName = file.name || (file.hostPath || file.containerPath || 'container.log').split('/').pop() || 'container.log'
  const suffixTail = opts.tail && opts.tail > 0 ? `-tail${opts.tail}` : ''
  const lower = baseName.toLowerCase()
  const extGz = opts.gzip && !lower.endsWith('.gz') && !lower.endsWith('.zip') ? '.gz' : ''
  const suggestedName = `${cleanContainer}_${baseName}${suffixTail}${extGz}`

  // 完整宿主机文件走 4GB 分段断点续传队列（支持后台并发与全局进度面板）
  if ((file.sourceType === 'host_mount' || file.sourceType === 'docker_json') && file.hostPath && !opts.tail && !opts.gzip) {
    await downloadServerFile(serverId, file.hostPath, suggestedName)
    return
  }

  const targetPath = file.sourceType === 'container_internal' ? (file.containerPath || '') : (file.hostPath || file.containerPath || '')
  await saveStreamWithLocalOrBrowser({
    suggestedName,
    successTitle: '容器关联日志文件已保存',
    runLocal: (target) =>
      downloadContainerHostLogToLocal(serverId, containerId, {
        sourceType: file.sourceType,
        path: targetPath,
        tail: opts.tail,
        gzip: opts.gzip,
        fileName: suggestedName,
        savePath: target.savePath,
        saveDir: target.saveDir
      }),
    runBlob: () =>
      fetchContainerHostLogBlob(serverId, containerId, {
        sourceType: file.sourceType,
        path: targetPath,
        tail: opts.tail,
        gzip: opts.gzip,
        fileName: suggestedName
      })
  })
}
