<template>
  <el-dialog
    v-model="visible"
    width="680px"
    align-center
    destroy-on-close
    :show-close="false"
    class="update-center-dialog"
    @closed="handleDialogClosed"
  >
    <template #header>
      <div class="announce-modal-header">
        <div class="header-left">
          <span class="header-icon">
            <AppIcon name="announcement" :size="18" :stroke-width="1.9" />
          </span>
          <span class="header-title">版本更新公告</span>
          <span class="header-pill pill-current tabular-nums">当前 v{{ currentDisplayVersion }}</span>
          <span class="header-pill pill-total tabular-nums">共 {{ displayReleaseCards.length }} 版</span>
        </div>
        <div class="header-right">
          <el-button
            size="small"
            class="header-check-btn"
            :loading="checking"
            @click="handleCheck(true)"
          >
            {{ checking ? '检查中' : '检查更新' }}
          </el-button>
          <button
            type="button"
            class="header-close-btn"
            aria-label="关闭版本更新公告"
            @click="handleAcknowledge"
          >
            <AppIcon name="close" :size="14" :stroke-width="2" />
          </button>
        </div>
      </div>
    </template>

    <div v-loading="loadingInfo" class="update-body">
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

      <!-- 检查失败提示 -->
      <div v-if="checkError" class="inline-alert inline-alert-error">
        <AppIcon name="warning" :size="16" />
        <div class="alert-text">
          <div class="alert-title">检查更新失败</div>
          <div class="alert-desc">{{ checkError }}</div>
        </div>
        <el-button size="small" :loading="checking" @click="handleCheck(true)">重试</el-button>
      </div>

      <!-- 发现新版本时固定在顶部的热更新操作条 -->
      <div v-else-if="hasAnyUpdate" class="hot-update-bar">
        <div class="hub-info">
          <div class="hub-title">
            发现新版本 v{{ latestUnifiedVersion }}
            <span v-if="primaryPackageSize" class="hub-size tabular-nums">· {{ primaryPackageSize }}</span>
          </div>
          <div class="hub-desc">
            {{ applyingTarget !== '' ? '正在从 GitHub 下载更新包并校验，请耐心等待...' : '自动校验 SHA256 并一次性完成热更新生效' }}
          </div>
        </div>
        <el-button
          type="primary"
          size="small"
          class="hub-action-btn"
          :loading="applyingTarget !== ''"
          :disabled="applyingTarget !== ''"
          @click="handleOneClickUpdate"
        >
          {{ applyingTarget !== '' ? '正在下载更新...' : '一键热更新' }}
        </el-button>
      </div>

      <!-- 已是最新或离线浏览时的轻量运行态信息条 -->
      <div v-else-if="info || checkResult" class="status-strip tabular-nums">
        <div class="status-strip-left">
          <span class="status-dot" />
          <span class="status-text">
            {{ checkResult ? '当前已是最新版本' : '已加载本地全量版本公告' }}
          </span>
          <span v-if="info?.hasWebOverride" class="override-badge">热更新覆盖中</span>
        </div>
        <span class="status-meta mono-text">{{ info?.platform || '-' }}</span>
      </div>

      <!-- 全版本卡片时间线 -->
      <div class="timeline-scroll">
        <article
          v-for="card in displayReleaseCards"
          :key="card.version"
          class="release-timeline-card"
          :class="{
            'is-current': card.isCurrent,
            'is-pending': card.isPendingUpgrade
          }"
        >
          <div class="rtc-head">
            <div class="rtc-head-left">
              <span class="rtc-version tabular-nums">v{{ card.version }}</span>
              <span v-if="card.isPendingUpgrade" class="rtc-badge badge-pending">
                最新版本 · 可热更新
              </span>
              <span v-else-if="card.isCurrent" class="rtc-badge badge-current">
                当前版本
              </span>
            </div>
            <span v-if="card.date" class="rtc-date tabular-nums">{{ formatDateYMD(card.date) }}</span>
          </div>

          <h3 class="rtc-title">{{ card.title }}</h3>

          <ul v-if="card.items.length > 0" class="rtc-list">
            <li v-for="(item, idx) in card.items" :key="idx" class="rtc-item">
              <strong v-if="item.lead" class="rtc-lead">{{ item.lead }}：</strong>
              <span class="rtc-detail">{{ item.detail }}</span>
            </li>
          </ul>
        </article>
      </div>
    </div>

    <template #footer>
      <div class="update-footer">
        <div class="footer-left">
          <span class="footer-note">
            每次发版均会自动记录核心升级与修复明细 · {{ info?.repo || 'Altair-Codes/Monitor' }}
          </span>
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
        </div>
        <el-button type="primary" class="ack-btn" @click="handleAcknowledge">
          知道了
        </el-button>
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
  isBoilerplateReleaseNotes,
  markAnnouncementSeen,
  mergeReleaseHistory,
  parseReleaseCard,
  type ChangelogReleaseEntry,
  type ReleaseCardModel
} from '../utils/changelog'

interface DisplayReleaseCard extends ReleaseCardModel {
  isCurrent: boolean
  isPendingUpgrade: boolean
}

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
    return normalizeVersion(checkResult.value.latestVersion)
  }
  return normalizeVersion(checkResult.value?.latestFrontendVersion || checkResult.value?.latestVersion || '')
})

const currentDisplayVersion = computed(() => {
  return normalizeVersion(
    info.value?.frontendVersion ||
      info.value?.version ||
      checkResult.value?.currentFrontendVersion ||
      checkResult.value?.currentVersion ||
      '1.0.0'
  )
})

const mergedHistory = computed<ChangelogReleaseEntry[]>(() => {
  const remoteList: ChangelogReleaseEntry[] = []
  if (checkResult.value?.recentReleases && checkResult.value.recentReleases.length > 0) {
    remoteList.push(...checkResult.value.recentReleases)
  } else if (checkResult.value?.latestVersion && checkResult.value?.releaseNotes) {
    remoteList.push({
      version: latestUnifiedVersion.value || normalizeVersion(checkResult.value.latestVersion),
      date: checkResult.value.publishedAt,
      notes: checkResult.value.releaseNotes
    })
  }
  return mergeReleaseHistory(remoteList)
})

const displayReleaseCards = computed<DisplayReleaseCard[]>(() => {
  const currVer = currentDisplayVersion.value
  const pendingVer = hasAnyUpdate.value ? latestUnifiedVersion.value : ''
  const list: ChangelogReleaseEntry[] = [...mergedHistory.value]

  if (pendingVer && !list.some((item) => normalizeVersion(item.version) === pendingVer)) {
    const rawRemote = checkResult.value?.releaseNotes || ''
    const notes = !isBoilerplateReleaseNotes(rawRemote)
      ? rawRemote
      : (rawRemote || `### 版本更新\n- 检测到新版本 v${pendingVer}，点击上方「一键热更新」即可升级。`)
    list.unshift({
      version: pendingVer,
      date: checkResult.value?.publishedAt,
      notes
    })
  }

  return list
    .sort((a, b) => compareSemver(b.version, a.version))
    .map((entry) => {
      const card = parseReleaseCard(entry)
      return {
        ...card,
        isCurrent: normalizeVersion(card.version) === currVer,
        isPendingUpgrade: Boolean(pendingVer && normalizeVersion(card.version) === pendingVer)
      }
    })
})

const formatDateYMD = (raw?: string) => {
  const s = (raw || '').trim()
  if (!s) return ''
  const ymd = s.match(/^(\d{4}-\d{2}-\d{2})/)
  if (ymd) return ymd[1]
  const d = new Date(s)
  if (isNaN(d.getTime())) return s
  const y = d.getFullYear()
  const m = String(d.getMonth() + 1).padStart(2, '0')
  const day = String(d.getDate()).padStart(2, '0')
  return `${y}-${m}-${day}`
}

const handleAcknowledge = () => {
  markAnnouncementSeen(currentDisplayVersion.value)
  visible.value = false
}

const handleDialogClosed = () => {
  markAnnouncementSeen(currentDisplayVersion.value)
}

const handleOneClickUpdate = () => {
  if (checkResult.value?.hasCoreUpdate) {
    handleApply('all')
  } else {
    handleApply('frontend')
  }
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
:deep(.update-center-dialog) {
  border-radius: 16px;
  overflow: hidden;
}

.announce-modal-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding-right: 2px;
}

.header-left {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  min-width: 0;
}

.header-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  color: var(--ink-primary);
}

.header-title {
  font-size: 16px;
  font-weight: 700;
  color: var(--ink-primary);
  letter-spacing: -0.01em;
}

.header-pill {
  display: inline-flex;
  align-items: center;
  height: 22px;
  padding: 0 9px;
  border-radius: var(--radius-pill);
  font-size: 11.5px;
  font-weight: 600;
  line-height: 1;
}

.pill-current {
  color: var(--accent-primary);
  background: var(--accent-primary-soft);
  border: 1px solid var(--border-strong);
}

.pill-total {
  color: var(--ink-secondary);
  background: var(--bg-subtle);
  border: 1px solid var(--border-hairline);
}

.header-right {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;
}

.header-check-btn {
  border-radius: 8px;
}

.header-close-btn {
  width: 28px;
  height: 28px;
  border-radius: 8px;
  border: 1px solid var(--border-hairline);
  background: var(--bg-subtle);
  color: var(--ink-secondary);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  transition: all 0.14s ease;
}

.header-close-btn:hover {
  color: var(--ink-primary);
  border-color: var(--border-strong);
  background: var(--bg-hover, var(--bg-surface));
}

.update-body {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.inline-alert {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  padding: 11px 13px;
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

.alert-text {
  flex: 1;
  min-width: 0;
}

.alert-title {
  font-size: 13px;
  font-weight: 600;
}

.alert-desc {
  font-size: 12px;
  margin-top: 2px;
  word-break: break-word;
}

.hot-update-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 11px 14px;
  border-radius: var(--radius-md);
  background: var(--accent-primary-soft);
  border: 1px solid var(--border-strong);
}

.hub-info {
  min-width: 0;
}

.hub-title {
  font-size: 13.5px;
  font-weight: 700;
  color: var(--accent-primary);
}

.hub-size {
  font-weight: 500;
  color: var(--ink-secondary);
}

.hub-desc {
  margin-top: 2px;
  font-size: 12px;
  color: var(--ink-secondary);
}

.hub-action-btn {
  flex-shrink: 0;
  border-radius: 8px;
}

.status-strip {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 7px 12px;
  border-radius: 9px;
  background: var(--bg-subtle);
  border: 1px solid var(--border-hairline);
  font-size: 12px;
}

.status-strip-left {
  display: flex;
  align-items: center;
  gap: 7px;
  min-width: 0;
}

.status-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: var(--status-ok);
  flex-shrink: 0;
}

.status-text {
  color: var(--ink-secondary);
  font-weight: 500;
}

.status-meta {
  color: var(--ink-muted);
  font-size: 11.5px;
}

.override-badge {
  font-size: 11px;
  font-weight: 500;
  color: var(--accent-primary);
  background: var(--accent-primary-soft);
  padding: 1px 7px;
  border-radius: var(--radius-pill);
}

.mono-text {
  font-family: var(--font-mono);
}

.timeline-scroll {
  display: flex;
  flex-direction: column;
  gap: 12px;
  max-height: 54vh;
  overflow-y: auto;
  padding-right: 4px;
}

.release-timeline-card {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 15px 17px;
  border-radius: 13px;
  background: var(--bg-subtle);
  border: 1px solid var(--border-hairline);
}

.release-timeline-card.is-current {
  background: var(--status-ok-bg);
  border-color: var(--status-ok-border);
}

.release-timeline-card.is-pending {
  background: var(--accent-primary-soft);
  border-color: var(--border-strong);
}

.rtc-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
}

.rtc-head-left {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.rtc-version {
  font-size: 13px;
  font-weight: 700;
  color: var(--accent-primary);
}

.release-timeline-card.is-current .rtc-version {
  color: var(--status-ok);
}

.rtc-badge {
  display: inline-flex;
  align-items: center;
  height: 20px;
  padding: 0 8px;
  border-radius: var(--radius-pill);
  font-size: 11px;
  font-weight: 600;
  line-height: 1;
}

.badge-current {
  color: var(--status-ok);
  background: var(--bg-surface);
  border: 1px solid var(--status-ok-border);
}

.badge-pending {
  color: var(--accent-primary);
  background: var(--bg-surface);
  border: 1px solid var(--border-strong);
}

.rtc-date {
  font-family: var(--font-mono);
  font-size: 12px;
  color: var(--ink-muted);
  flex-shrink: 0;
}

.rtc-title {
  margin: 0;
  font-size: 13.5px;
  font-weight: 650;
  line-height: 1.5;
  color: var(--ink-primary);
}

.rtc-list {
  list-style: none;
  margin: 2px 0 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 7px;
}

.rtc-item {
  position: relative;
  padding-left: 13px;
  font-size: 12.5px;
  line-height: 1.6;
  color: var(--ink-secondary);
}

.rtc-item::before {
  content: '';
  position: absolute;
  left: 1px;
  top: 8px;
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: var(--accent-primary);
  opacity: 0.85;
}

.rtc-lead {
  color: var(--ink-primary);
  font-weight: 600;
}

.rtc-detail {
  color: var(--ink-secondary);
}

.update-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  width: 100%;
}

.footer-left {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px;
  min-width: 0;
}

.footer-note {
  font-size: 12px;
  color: var(--ink-muted);
  line-height: 1.4;
}

.ack-btn {
  min-width: 78px;
  border-radius: 9px;
  flex-shrink: 0;
}
</style>
