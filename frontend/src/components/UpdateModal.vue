<template>
  <el-dialog
    v-model="visible"
    title="版本与热更新中心"
    width="620px"
    destroy-on-close
    class="update-center-dialog"
  >
    <div v-loading="loadingInfo" class="update-body">
      <!-- 当前运行版本摘要（统一单行版本标识） -->
      <div class="version-summary-grid">
        <div class="summary-cell">
          <span class="cell-label">当前版本</span>
          <span class="cell-val tabular-nums">
            v{{ info?.frontendVersion || info?.version || '1.0.0' }}
            <span v-if="info?.hasWebOverride" class="override-badge">热更新覆盖中</span>
          </span>
        </div>
        <div class="summary-cell">
          <span class="cell-label">运行平台</span>
          <span class="cell-val mono-text">{{ info?.platform || '-' }}</span>
        </div>
        <div class="summary-cell">
          <span class="cell-label">发布源</span>
          <span class="cell-val mono-text">{{ info?.repo || 'Altair-Codes/Monitor' }}</span>
        </div>
      </div>

      <!-- Windows 桌面外壳版本落后提示（热更新无法替换 Monitor.exe） -->
      <div v-if="winShellOutdatedText" class="inline-alert inline-alert-warn">
        <AppIcon name="warning" :size="16" />
        <div class="alert-text">
          <div class="alert-title">Windows 桌面外壳需安装包覆盖升级</div>
          <div class="alert-desc">
            {{ winShellOutdatedText }}
            <a
              class="shell-dl-link"
              href="https://github.com/Altair-Codes/Monitor/releases/latest"
              target="_blank"
              rel="noopener noreferrer"
            >
              前往 Releases 下载 Monitor-Setup-windows-amd64.exe
            </a>
          </div>
        </div>
      </div>

      <!-- 检查状态提示区 -->
      <div v-if="checkError" class="inline-alert inline-alert-error">
        <AppIcon name="warning" :size="16" />
        <div class="alert-text">
          <div class="alert-title">检查更新失败</div>
          <div class="alert-desc">{{ checkError }}</div>
        </div>
        <el-button size="small" :loading="checking" @click="handleCheck(true)">重试</el-button>
      </div>

      <div v-else-if="checkResult" class="release-card">
        <div class="release-head">
          <div class="release-title-group">
            <span class="release-badge" :class="hasAnyUpdate ? 'badge-new' : 'badge-latest'">
              {{ hasAnyUpdate ? `发现新版本 v${latestUnifiedVersion}` : `当前已是最新版本 v${currentDisplayVersion}` }}
            </span>
            <span v-if="checkResult.publishedAt" class="release-time tabular-nums">
              {{ formatTime(checkResult.publishedAt) }}
            </span>
          </div>
          <el-button size="small" :loading="checking" @click="handleCheck(true)">重新检测</el-button>
        </div>

        <!-- 版本升级公告（发现更新时展示新版本更新内容，已最新时展示当前版本更新说明） -->
        <div v-if="primaryAnnouncement" class="announcement-box" :class="{ 'is-upgrade': hasAnyUpdate }">
          <div class="announcement-header">
            <span class="announcement-title">
              {{ hasAnyUpdate ? `v${primaryAnnouncement.version} 升级公告 · 本次更新内容` : `v${primaryAnnouncement.version} 版本更新公告` }}
            </span>
            <span v-if="primaryAnnouncement.date" class="announcement-date tabular-nums">
              {{ formatTime(primaryAnnouncement.date) }}
            </span>
          </div>

          <div class="announcement-sections">
            <div
              v-for="(sec, sIdx) in primarySections"
              :key="`${sec.heading}-${sIdx}`"
              class="note-section"
            >
              <div class="note-section-heading">
                <span class="note-kind-pill" :class="`kind-${sec.kind}`">{{ sec.heading }}</span>
              </div>
              <ul class="note-list">
                <li v-for="(item, iIdx) in sec.items" :key="iIdx" class="note-list-item">
                  <strong v-if="item.lead" class="note-lead">{{ item.lead }}：</strong>
                  <span class="note-detail">{{ item.detail }}</span>
                </li>
              </ul>
            </div>
          </div>

          <div v-if="hasAnyUpdate && intermediateReleases.length > 0" class="intermediate-wrap">
            <div class="intermediate-title">
              跨越升级同步包含以下前置版本改动（{{ intermediateReleases.length }} 个版本）：
            </div>
            <div
              v-for="rel in intermediateReleases"
              :key="rel.version"
              class="intermediate-item"
            >
              <div class="intermediate-ver-row">
                <span class="ver-mini-pill tabular-nums">v{{ rel.version }}</span>
                <span v-if="rel.date" class="announcement-date tabular-nums">{{ formatTime(rel.date) }}</span>
              </div>
              <ul class="note-list compact">
                <template v-for="(sec, secIdx) in parseReleaseBlocks(rel.notes)" :key="secIdx">
                  <li v-for="(item, itemIdx) in sec.items" :key="`${secIdx}-${itemIdx}`" class="note-list-item">
                    <strong v-if="item.lead" class="note-lead">{{ item.lead }}：</strong>
                    <span class="note-detail">{{ item.detail }}</span>
                  </li>
                </template>
              </ul>
            </div>
          </div>
        </div>

        <!-- 统一的一键热更新动作区（不区分核心/前端） -->
        <div v-if="hasAnyUpdate" class="tracks-box">
          <div class="track-row track-row-primary">
            <div class="track-info">
              <div class="track-title">立即升级至 v{{ latestUnifiedVersion }}</div>
              <div class="track-desc">
                <template v-if="applyingTarget !== ''">
                  正在从 GitHub 下载更新包并校验，请耐心等待...
                </template>
                <template v-else>
                  自动校验 SHA256 并一次性完成热更新生效
                </template>
                <span v-if="primaryPackageSize">
                  · {{ primaryPackageSize }}
                </span>
              </div>
            </div>
            <el-button
              type="primary"
              size="small"
              :loading="applyingTarget !== ''"
              :disabled="applyingTarget !== ''"
              @click="handleOneClickUpdate"
            >
              {{ applyingTarget !== '' ? '正在下载更新...' : '一键热更新' }}
            </el-button>
          </div>
        </div>
      </div>

      <div v-else class="check-prompt-box">
        <div class="prompt-text">
          {{ checking ? '正在自动检查 GitHub Releases 最新版本...' : '点击下方按钮从 GitHub Releases 检查最新版本。' }}
        </div>
        <el-button type="primary" :loading="checking" @click="handleCheck(true)">
          <AppIcon name="update" :size="15" style="margin-right: 6px;" />
          {{ checking ? '正在检查...' : '立即检查更新' }}
        </el-button>
      </div>

      <!-- 本地当前版本兜底公告（检查前或离线状态下依然可见本次更新内容） -->
      <div v-if="!checkResult && currentEmbeddedRelease" class="announcement-box">
        <div class="announcement-header">
          <span class="announcement-title">v{{ currentEmbeddedRelease.version }} 版本更新公告</span>
          <span v-if="currentEmbeddedRelease.date" class="announcement-date tabular-nums">
            {{ formatTime(currentEmbeddedRelease.date) }}
          </span>
        </div>
        <div class="announcement-sections">
          <div
            v-for="(sec, sIdx) in parseReleaseBlocks(currentEmbeddedRelease.notes)"
            :key="`local-${sec.heading}-${sIdx}`"
            class="note-section"
          >
            <div class="note-section-heading">
              <span class="note-kind-pill" :class="`kind-${sec.kind}`">{{ sec.heading }}</span>
            </div>
            <ul class="note-list">
              <li v-for="(item, iIdx) in sec.items" :key="iIdx" class="note-list-item">
                <strong v-if="item.lead" class="note-lead">{{ item.lead }}：</strong>
                <span class="note-detail">{{ item.detail }}</span>
              </li>
            </ul>
          </div>
        </div>
      </div>

      <!-- 往期版本更新记录折叠查看 -->
      <el-collapse v-if="pastReleases.length > 0" class="history-collapse">
        <el-collapse-item :title="`往期版本更新记录（近 ${pastReleases.length} 个版本）`" name="history">
          <div class="history-list">
            <div v-for="rel in pastReleases" :key="rel.version" class="history-entry">
              <div class="history-entry-head">
                <span class="ver-mini-pill tabular-nums">v{{ rel.version }}</span>
                <span v-if="rel.date" class="announcement-date tabular-nums">{{ formatTime(rel.date) }}</span>
                <span
                  v-if="normalizeVersion(rel.version) === normalizeVersion(currentDisplayVersion)"
                  class="current-tag"
                >
                  当前运行
                </span>
              </div>
              <ul class="note-list compact">
                <template v-for="(sec, sIdx) in parseReleaseBlocks(rel.notes)" :key="sIdx">
                  <li v-for="(item, iIdx) in sec.items" :key="`${sIdx}-${iIdx}`" class="note-list-item">
                    <strong v-if="item.lead" class="note-lead">{{ item.lead }}：</strong>
                    <span class="note-detail">{{ item.detail }}</span>
                  </li>
                </template>
              </ul>
            </div>
          </div>
        </el-collapse-item>
      </el-collapse>
    </div>

    <template #footer>
      <div class="update-footer">
        <el-button
          v-if="info?.hasWebOverride"
          size="small"
          type="warning"
          plain
          :loading="rollingBack"
          @click="handleRollback"
        >
          回退至内置前端
        </el-button>
        <div class="footer-right">
          <el-button @click="visible = false">关闭</el-button>
          <el-button v-if="!checkResult && !checkError" type="primary" :loading="checking" @click="handleCheck(true)">检查更新</el-button>
        </div>
      </div>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import { ref, computed, watch } from 'vue'
import { ElMessage } from 'element-plus'
import AppIcon from './AppIcon.vue'
import {
  getUpdateInfo,
  checkUpdate,
  applyUpdate,
  rollbackFrontendUpdate,
  checkHealth,
  type UpdateInfo,
  type UpdateCheckResult,
  type UpdateApplyResult
} from '../api'
import {
  findEmbeddedRelease,
  isBoilerplateReleaseNotes,
  mergeReleaseHistory,
  parseReleaseBlocks,
  type ChangelogReleaseEntry
} from '../utils/changelog'

const props = defineProps<{
  modelValue: boolean
}>()

const emit = defineEmits<{
  'update:modelValue': [val: boolean]
  'updated': []
}>()

const visible = computed({
  get: () => props.modelValue,
  set: (v) => emit('update:modelValue', v)
})

const loadingInfo = ref(false)
const checking = ref(false)
const applyingTarget = ref<'' | 'all' | 'frontend' | 'core'>('')
const rollingBack = ref(false)

const info = ref<UpdateInfo | null>(null)
const checkResult = ref<UpdateCheckResult | null>(null)
const checkError = ref('')

const normalizeVersion = (v?: string) => (v || '').trim().replace(/^v/i, '')

const compareSemver = (a?: string, b?: string) => {
  const pa = normalizeVersion(a).split(/[.-]/).slice(0, 3).map((x) => parseInt(x, 10) || 0)
  const pb = normalizeVersion(b).split(/[.-]/).slice(0, 3).map((x) => parseInt(x, 10) || 0)
  for (let i = 0; i < 3; i++) {
    const va = pa[i] || 0
    const vb = pb[i] || 0
    if (va > vb) return 1
    if (va < vb) return -1
  }
  return 0
}

const hasAnyUpdate = computed(() => {
  return Boolean(checkResult.value?.hasCoreUpdate || checkResult.value?.hasFrontendUpdate)
})

const winShellOutdatedText = computed(() => {
  if (typeof window === 'undefined') return ''
  const desktop = (window as unknown as {
    __MONITOR_DESKTOP__?: { platform?: string; shellVersion?: string; hasCustomTitlebar?: boolean }
  }).__MONITOR_DESKTOP__
  if (desktop?.platform !== 'windows') return ''
  const coreVer = info.value?.version || ''
  const shellVer = (desktop.shellVersion || '').trim()
  if (!shellVer || shellVer === 'dev' || !desktop.hasCustomTitlebar) {
    return '当前 Monitor.exe 为旧版桌面外壳（热更新仅更新前端与核心服务），请运行最新版安装程序同步一体化深色顶栏。'
  }
  if (coreVer && compareSemver(shellVer, coreVer) < 0) {
    return `当前桌面外壳版本 v${normalizeVersion(shellVer)} 低于核心版本 v${normalizeVersion(coreVer)}，热更新不会替换 Monitor.exe，建议重新运行安装程序。`
  }
  return ''
})

const hasSeparateFrontendPatch = computed(() => {
  if (!checkResult.value?.hasFrontendUpdate || !checkResult.value?.latestVersion) return false
  return compareSemver(checkResult.value.latestFrontendVersion, checkResult.value.latestVersion) > 0
})

const formatSize = (bytes: number) => {
  if (!bytes) return ''
  const mb = bytes / (1024 * 1024)
  if (mb >= 1) return `${mb.toFixed(1)} MB`
  return `${Math.round(bytes / 1024)} KB`
}

const primaryPackageSize = computed(() => {
  if (checkResult.value?.hasCoreUpdate) {
    const coreBytes = checkResult.value?.coreAsset?.size || 0
    const feBytes = hasSeparateFrontendPatch.value ? (checkResult.value?.frontendAsset?.size || 0) : 0
    return formatSize(coreBytes + feBytes)
  }
  return formatSize(checkResult.value?.frontendAsset?.size || 0)
})

const latestUnifiedVersion = computed(() => {
  if (checkResult.value?.hasCoreUpdate) {
    return checkResult.value.latestVersion
  }
  return checkResult.value?.latestFrontendVersion || checkResult.value?.latestVersion || ''
})

const currentDisplayVersion = computed(() => {
  return normalizeVersion(info.value?.frontendVersion || info.value?.version || checkResult.value?.currentFrontendVersion || checkResult.value?.currentVersion || '1.0.0')
})

const mergedHistory = computed<ChangelogReleaseEntry[]>(() => {
  const remoteList: ChangelogReleaseEntry[] = []
  if (checkResult.value?.recentReleases && checkResult.value.recentReleases.length > 0) {
    remoteList.push(...checkResult.value.recentReleases)
  } else if (checkResult.value?.latestVersion && checkResult.value?.releaseNotes) {
    remoteList.push({
      version: normalizeVersion(latestUnifiedVersion.value || checkResult.value.latestVersion),
      date: checkResult.value.publishedAt,
      notes: checkResult.value.releaseNotes
    })
  }
  return mergeReleaseHistory(remoteList)
})

const currentEmbeddedRelease = computed<ChangelogReleaseEntry | null>(() => {
  const found = findEmbeddedRelease(currentDisplayVersion.value)
  if (found) return found
  return mergedHistory.value[0] || null
})

const primaryAnnouncement = computed<ChangelogReleaseEntry | null>(() => {
  if (!checkResult.value) return currentEmbeddedRelease.value

  if (hasAnyUpdate.value) {
    const targetVer = normalizeVersion(latestUnifiedVersion.value || checkResult.value.latestVersion)
    const rawRemote = checkResult.value.releaseNotes
    const fromHistory = mergedHistory.value.find((r) => normalizeVersion(r.version) === targetVer)
    const notes = !isBoilerplateReleaseNotes(rawRemote)
      ? rawRemote
      : (fromHistory?.notes || rawRemote || '')
    if (!notes.trim()) return null
    return {
      version: targetVer,
      date: checkResult.value.publishedAt || fromHistory?.date,
      notes
    }
  }

  const currVer = currentDisplayVersion.value
  const fromHistory = mergedHistory.value.find((r) => normalizeVersion(r.version) === currVer)
  const rawRemote = checkResult.value.releaseNotes
  const remoteMatchesCurrent = normalizeVersion(checkResult.value.latestVersion) === currVer
  const notes =
    (remoteMatchesCurrent && !isBoilerplateReleaseNotes(rawRemote) ? rawRemote : '') ||
    fromHistory?.notes ||
    (!isBoilerplateReleaseNotes(rawRemote) ? rawRemote : '') ||
    ''
  if (!notes.trim()) return null
  return {
    version: currVer,
    date: fromHistory?.date || (remoteMatchesCurrent ? checkResult.value.publishedAt : undefined),
    notes
  }
})

const primarySections = computed(() => parseReleaseBlocks(primaryAnnouncement.value?.notes))

const intermediateReleases = computed<ChangelogReleaseEntry[]>(() => {
  if (!hasAnyUpdate.value) return []
  const currVer = currentDisplayVersion.value
  const targetVer = normalizeVersion(primaryAnnouncement.value?.version || latestUnifiedVersion.value)
  return mergedHistory.value.filter((item) => {
    const ver = normalizeVerSafe(item.version)
    return compareSemver(ver, currVer) > 0 && compareSemver(ver, targetVer) < 0
  })
})

const normalizeVerSafe = (v: string) => normalizeVersion(v)

const pastReleases = computed<ChangelogReleaseEntry[]>(() => {
  const primaryVer = normalizeVersion(primaryAnnouncement.value?.version || '')
  return mergedHistory.value
    .filter((item) => normalizeVersion(item.version) !== primaryVer)
    .slice(0, 6)
})

const handleOneClickUpdate = () => {
  if (checkResult.value?.hasCoreUpdate) {
    handleApply('all')
  } else {
    handleApply('frontend')
  }
}

const formatTime = (iso: string) => {
  const d = new Date(iso)
  if (isNaN(d.getTime())) return iso
  return d.toLocaleDateString()
}

const loadInfo = async () => {
  loadingInfo.value = true
  try {
    const res: any = await getUpdateInfo()
    info.value = res.data || null
  } catch (err: any) {
    checkError.value = err.message
  } finally {
    loadingInfo.value = false
  }
}

const handleCheck = async (manual = true) => {
  checking.value = true
  checkError.value = ''
  try {
    const res: any = await checkUpdate()
    checkResult.value = res.data || null
    if (manual && !hasAnyUpdate.value) {
      ElMessage.success('当前已是最新版本')
    }
  } catch (err: any) {
    checkError.value = err.message || '无法连接 GitHub Releases'
  } finally {
    checking.value = false
  }
}

const waitForCoreRestartAndReload = async (expectedVersion: string) => {
  const targetVer = normalizeVersion(expectedVersion)
  // 留出超过后端 350ms 退出延迟的窗口，防止首轮就打到尚未退出的旧进程
  await new Promise((r) => setTimeout(r, 700))

  let sawDisconnect = false
  for (let i = 0; i < 45; i++) {
    try {
      const h: any = await checkHealth()
      if (h && h.status === 'ok') {
        const runningVer = normalizeVersion(h.version)
        if ((targetVer && runningVer === targetVer) || sawDisconnect) {
          window.location.reload()
          return
        }
      }
    } catch (_) {
      sawDisconnect = true
    }
    await new Promise((r) => setTimeout(r, 350))
  }
  ElMessage.warning('核心重启耗时较长，请稍后手动刷新页面')
}

const handleApply = async (target: 'all' | 'frontend' | 'core') => {
  applyingTarget.value = target
  const targetCoreVer = checkResult.value?.latestVersion || ''
  try {
    let res: any
    try {
      res = await applyUpdate(target)
    } catch (err: any) {
      // 兼容尚未支持 target="all" 的旧版核心（core 包已内嵌最新前端）
      if (target === 'all' && err?.response?.status === 400) {
        res = await applyUpdate('core')
      } else {
        throw err
      }
    }
    const data: UpdateApplyResult = res.data
    ElMessage.success(data.message)
    emit('updated')
    if (data.restartRequired) {
      await waitForCoreRestartAndReload(data.newVersion || targetCoreVer)
    } else {
      setTimeout(() => window.location.reload(), 450)
    }
  } catch (err: any) {
    ElMessage.error(`更新失败: ${err.message}`)
  } finally {
    applyingTarget.value = ''
  }
}

const handleRollback = async () => {
  rollingBack.value = true
  try {
    await rollbackFrontendUpdate()
    ElMessage.success('已回退至出厂内置前端，即将刷新')
    setTimeout(() => window.location.reload(), 450)
  } catch (err: any) {
    ElMessage.error(`回退失败: ${err.message}`)
  } finally {
    rollingBack.value = false
  }
}

watch(
  () => props.modelValue,
  (open) => {
    if (open) {
      checkError.value = ''
      loadInfo()
      handleCheck(false)
    }
  }
)
</script>

<style scoped>
.update-body {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.version-summary-grid {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 10px;
  padding: 14px;
  background: var(--bg-subtle);
  border-radius: var(--radius-md);
}

.summary-cell {
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.cell-label {
  font-size: 12px;
  color: var(--ink-muted);
}

.cell-val {
  font-size: 14px;
  font-weight: 600;
  color: var(--ink-primary);
  display: flex;
  align-items: center;
  gap: 6px;
}

.mono-text {
  font-family: var(--font-mono);
  font-size: 12.5px;
  font-weight: 500;
}

.override-badge {
  font-size: 11px;
  font-weight: 500;
  color: var(--accent-primary);
  background: var(--accent-primary-soft);
  padding: 1px 7px;
  border-radius: var(--radius-pill);
}

.inline-alert {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  padding: 12px 14px;
  border-radius: var(--radius-md);
}

.inline-alert-error {
  background: var(--status-danger-bg);
  color: var(--status-danger);
  border: 1px solid var(--status-danger-border);
}

.inline-alert-warn {
  background: var(--status-warn-bg);
  color: var(--status-warn);
  border: 1px solid var(--status-warn-border);
}

.shell-dl-link {
  display: inline-block;
  margin-left: 6px;
  color: var(--accent-primary);
  font-weight: 600;
  text-decoration: underline;
}

.alert-title {
  font-size: 13px;
  font-weight: 600;
}

.alert-desc {
  font-size: 12.5px;
  margin-top: 2px;
  word-break: break-all;
}

.release-card {
  border: 1px solid var(--border-hairline);
  border-radius: var(--radius-md);
  padding: 14px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.release-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
}

.release-title-group {
  display: flex;
  align-items: center;
  gap: 8px;
}

.release-badge {
  font-size: 12px;
  font-weight: 600;
  padding: 3px 10px;
  border-radius: var(--radius-pill);
}

.badge-new {
  background: var(--accent-primary-soft);
  color: var(--accent-primary);
}

.badge-latest {
  background: var(--status-ok-bg);
  color: var(--status-ok);
}

.release-time {
  font-size: 12px;
  color: var(--ink-muted);
}

.release-notes {
  font-size: 13px;
  line-height: 1.6;
  color: var(--ink-secondary);
  background: var(--bg-subtle);
  padding: 10px 12px;
  border-radius: var(--radius-sm);
  white-space: pre-wrap;
  max-height: 160px;
  overflow-y: auto;
}

.announcement-box {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 12px 14px;
  background: var(--bg-subtle);
  border: 1px solid var(--border-hairline);
  border-radius: var(--radius-md);
}

.announcement-box.is-upgrade {
  border-color: rgba(59, 130, 246, 0.34);
  background: linear-gradient(180deg, var(--accent-primary-soft) 0%, var(--bg-subtle) 100%);
}

.announcement-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.announcement-title {
  font-size: 13px;
  font-weight: 600;
  color: var(--ink-primary);
}

.announcement-date {
  font-size: 11.5px;
  color: var(--ink-muted);
}

.announcement-sections {
  display: flex;
  flex-direction: column;
  gap: 10px;
  max-height: 220px;
  overflow-y: auto;
  padding-right: 4px;
}

.note-section {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.note-section-heading {
  display: flex;
  align-items: center;
}

.note-kind-pill {
  display: inline-flex;
  align-items: center;
  font-size: 11px;
  font-weight: 600;
  padding: 1px 8px;
  border-radius: var(--radius-pill);
  background: var(--bg-surface);
  color: var(--ink-secondary);
  border: 1px solid var(--border-hairline);
}

.note-kind-pill.kind-feat {
  color: var(--accent-primary);
  background: var(--accent-primary-soft);
  border-color: rgba(59, 130, 246, 0.32);
}

.note-kind-pill.kind-security {
  color: var(--status-warn);
  background: var(--status-warn-bg);
  border-color: var(--status-warn-border);
}

.note-kind-pill.kind-fix,
.note-kind-pill.kind-perf {
  color: var(--status-ok);
  background: var(--status-ok-bg);
  border-color: var(--status-ok-border);
}

.note-list {
  list-style: none;
  display: flex;
  flex-direction: column;
  gap: 5px;
  padding-left: 2px;
}

.note-list.compact {
  gap: 3px;
}

.note-list-item {
  position: relative;
  padding-left: 12px;
  font-size: 12.5px;
  line-height: 1.55;
  color: var(--ink-secondary);
}

.note-list-item::before {
  content: '';
  position: absolute;
  left: 2px;
  top: 7.5px;
  width: 4px;
  height: 4px;
  border-radius: 50%;
  background: var(--accent-primary);
  opacity: 0.78;
}

.note-lead {
  color: var(--ink-primary);
  font-weight: 600;
}

.note-detail {
  color: var(--ink-secondary);
}

.intermediate-wrap {
  margin-top: 2px;
  padding-top: 10px;
  border-top: 1px dashed var(--border-hairline);
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.intermediate-title {
  font-size: 12px;
  font-weight: 600;
  color: var(--ink-secondary);
}

.intermediate-item {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.intermediate-ver-row {
  display: flex;
  align-items: center;
  gap: 8px;
}

.ver-mini-pill {
  font-size: 11px;
  font-weight: 600;
  padding: 1px 7px;
  border-radius: var(--radius-pill);
  background: var(--bg-surface);
  border: 1px solid var(--border-hairline);
  color: var(--ink-primary);
}

.current-tag {
  font-size: 10.5px;
  font-weight: 600;
  padding: 1px 7px;
  border-radius: var(--radius-pill);
  background: var(--status-ok-bg);
  color: var(--status-ok);
}

.history-collapse {
  border-radius: var(--radius-md);
  overflow: hidden;
  border: 1px solid var(--border-hairline);
}

.history-collapse :deep(.el-collapse-item__header) {
  padding: 0 12px;
  height: 38px;
  font-size: 12.5px;
  font-weight: 600;
  background: var(--bg-subtle);
  color: var(--ink-secondary);
}

.history-collapse :deep(.el-collapse-item__content) {
  padding: 10px 12px 12px;
}

.history-list {
  display: flex;
  flex-direction: column;
  gap: 12px;
  max-height: 200px;
  overflow-y: auto;
  padding-right: 4px;
}

.history-entry {
  display: flex;
  flex-direction: column;
  gap: 5px;
  padding-bottom: 10px;
  border-bottom: 1px dashed var(--border-hairline);
}

.history-entry:last-child {
  padding-bottom: 0;
  border-bottom: none;
}

.history-entry-head {
  display: flex;
  align-items: center;
  gap: 8px;
}

.tracks-box {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.track-row {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
  padding: 10px 12px;
  background: var(--bg-subtle);
  border-radius: var(--radius-sm);
}

.track-row-primary {
  border: 1px solid var(--accent-primary-soft);
  background: var(--bg-subtle);
}

.track-title {
  font-size: 13px;
  font-weight: 600;
  color: var(--ink-primary);
}

.track-desc {
  font-size: 12px;
  color: var(--ink-muted);
  margin-top: 2px;
}

.check-prompt-box {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 12px;
  padding: 24px 16px;
  background: var(--bg-subtle);
  border-radius: var(--radius-md);
  text-align: center;
}

.prompt-text {
  font-size: 13px;
  color: var(--ink-secondary);
}

.update-footer {
  display: flex;
  justify-content: space-between;
  align-items: center;
  width: 100%;
}

.footer-right {
  display: flex;
  gap: 8px;
  margin-left: auto;
}
</style>
