import { reactive } from 'vue'
import {
  StartTransferPayload,
  TransferTask,
  clearCompletedTransfers,
  deleteTransfer,
  listTransfers,
  pauseTransfer,
  resumeTransfer,
  startTransfer
} from '../api'
import { getNetworkMode } from '../api/client'

export interface TransferStoreState {
  supported: boolean
  loaded: boolean
  tasks: TransferTask[]
  panelExpanded: boolean
  polling: boolean
}

export const transferState = reactive<TransferStoreState>({
  supported: false,
  loaded: false,
  tasks: [],
  panelExpanded: false,
  polling: false
})

type CompletedListener = (task: TransferTask) => void

let pollTimer: number | null = null
let mutationSeq = 0
const knownStatuses = new Map<string, string>()
const completedListeners = new Set<CompletedListener>()

export function onTransferCompleted(listener: CompletedListener): () => void {
  completedListeners.add(listener)
  return () => {
    completedListeners.delete(listener)
  }
}

function applyTaskList(list: TransferTask[], seqSnapshot: number) {
  if (seqSnapshot !== mutationSeq) {
    return
  }
  const nextKnown = new Map<string, string>()
  for (const t of list) {
    const prev = knownStatuses.get(t.id)
    if (prev && prev !== 'completed' && t.status === 'completed') {
      for (const fn of completedListeners) {
        try {
          fn(t)
        } catch {
          // 忽略监听异常
        }
      }
    }
    nextKnown.set(t.id, t.status)
  }
  knownStatuses.clear()
  for (const [k, v] of nextKnown.entries()) {
    knownStatuses.set(k, v)
  }
  transferState.tasks = list
}

function scheduleNextPoll() {
  const hasRunning = transferState.tasks.some(t => t.status === 'running')
  if (!hasRunning || !transferState.supported) {
    stopPolling()
    return
  }
  if (pollTimer !== null) return
  transferState.polling = true
  pollTimer = window.setTimeout(async () => {
    pollTimer = null
    await syncTransfersOnce()
    scheduleNextPoll()
  }, 600)
}

function stopPolling() {
  if (pollTimer !== null) {
    clearTimeout(pollTimer)
    pollTimer = null
  }
  transferState.polling = false
}

export async function syncTransfersOnce(): Promise<TransferTask[]> {
  if (getNetworkMode() === 'server') {
    transferState.supported = false
    transferState.loaded = true
    transferState.tasks = []
    stopPolling()
    return []
  }
  const seqAtStart = mutationSeq
  try {
    const resp = await listTransfers()
    transferState.supported = Boolean(resp.supported)
    transferState.loaded = true
    if (resp.supported) {
      applyTaskList(Array.isArray(resp.data) ? resp.data : [], seqAtStart)
      scheduleNextPoll()
    } else {
      transferState.tasks = []
      stopPolling()
    }
  } catch {
    transferState.loaded = true
  }
  return transferState.tasks
}

function upsertTaskLocally(task: TransferTask) {
  mutationSeq++
  const prev = knownStatuses.get(task.id)
  if (!prev) {
    knownStatuses.set(task.id, task.status)
  }
  const idx = transferState.tasks.findIndex(t => t.id === task.id)
  if (idx >= 0) {
    transferState.tasks.splice(idx, 1, task)
  } else {
    transferState.tasks.unshift(task)
  }
  scheduleNextPoll()
}

export async function startTransferTask(payload: StartTransferPayload): Promise<{ task: TransferTask; resumed: boolean }> {
  const resp = await startTransfer(payload)
  upsertTaskLocally(resp.data)
  transferState.panelExpanded = true
  return { task: resp.data, resumed: Boolean(resp.resumed) }
}

export async function pauseTransferTask(taskId: string): Promise<TransferTask> {
  const resp = await pauseTransfer(taskId)
  upsertTaskLocally(resp.data)
  return resp.data
}

export async function resumeTransferTask(taskId: string): Promise<TransferTask> {
  const resp = await resumeTransfer(taskId)
  upsertTaskLocally(resp.data)
  transferState.panelExpanded = true
  return resp.data
}

export async function deleteTransferTask(taskId: string): Promise<void> {
  mutationSeq++
  knownStatuses.delete(taskId)
  transferState.tasks = transferState.tasks.filter(t => t.id !== taskId)
  await deleteTransfer(taskId)
  await syncTransfersOnce()
}

export async function clearCompletedTransferTasks(): Promise<void> {
  mutationSeq++
  for (const t of transferState.tasks) {
    if (t.status === 'completed') {
      knownStatuses.delete(t.id)
    }
  }
  transferState.tasks = transferState.tasks.filter(t => t.status !== 'completed')
  await clearCompletedTransfers()
  await syncTransfersOnce()
}

function sameStringList(a?: string[], b?: string[]): boolean {
  const sa = [...(a || [])].sort()
  const sb = [...(b || [])].sort()
  if (sa.length !== sb.length) return false
  return sa.every((v, idx) => v === sb[idx])
}

export function findMatchingTransferTask(criteria: {
  serverId: string
  kind: TransferTask['kind']
  path?: string
  root?: string
  baseDir?: string
  names?: string[]
}): TransferTask | undefined {
  return transferState.tasks.find(t => {
    if (t.status === 'completed') return false
    if (t.serverId !== criteria.serverId || t.kind !== criteria.kind) return false
    if (criteria.kind === 'file') {
      return t.remotePath === criteria.path
    }
    if (criteria.kind === 'attachment' || criteria.kind === 'attachment_dir_zip') {
      return t.remotePath === criteria.path && (!criteria.root || !t.remoteRoot || t.remoteRoot === criteria.root)
    }
    if (criteria.kind === 'batch_zip') {
      return t.remoteBaseDir === criteria.baseDir && sameStringList(t.remoteNames, criteria.names)
    }
    return false
  })
}

export function formatBytesHuman(bytes: number): string {
  const safe = Math.max(0, bytes || 0)
  const kb = 1024
  const mb = 1024 * kb
  const gb = 1024 * mb
  if (safe >= gb) return `${(safe / gb).toFixed(2)} GB`
  if (safe >= mb) return `${(safe / mb).toFixed(2)} MB`
  if (safe >= kb) return `${(safe / kb).toFixed(1)} KB`
  return `${Math.round(safe)} B`
}

export function formatSpeedHuman(bytesPerSec: number): string {
  if (!bytesPerSec || bytesPerSec <= 0) return ''
  return `${formatBytesHuman(bytesPerSec)}/s`
}

export function formatEtaHuman(seconds: number): string {
  if (!seconds || seconds <= 0) return ''
  const s = Math.round(seconds)
  const h = Math.floor(s / 3600)
  const m = Math.floor((s % 3600) / 60)
  const sec = s % 60
  const pad = (n: number) => String(n).padStart(2, '0')
  if (h > 0) return `剩余 ${h}:${pad(m)}:${pad(sec)}`
  return `剩余 ${pad(m)}:${pad(sec)}`
}
