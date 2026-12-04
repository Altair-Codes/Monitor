<template>
  <el-dialog
    v-model="visible"
    title="版本与热更新中心"
    width="560px"
    destroy-on-close
    class="update-center-dialog"
  >
    <div v-loading="loadingInfo" class="update-body">
      <!-- 当前运行版本摘要 -->
      <div class="version-summary-grid">
        <div class="summary-cell">
          <span class="cell-label">核心引擎版本</span>
          <span class="cell-val tabular-nums">v{{ info?.version || '1.0.0' }}</span>
        </div>
        <div class="summary-cell">
          <span class="cell-label">前端界面版本</span>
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
              {{ hasAnyUpdate ? `发现新版本 v${checkResult.latestVersion}` : '当前已是最新版本' }}
            </span>
            <span v-if="checkResult.publishedAt" class="release-time tabular-nums">
              {{ formatTime(checkResult.publishedAt) }}
            </span>
          </div>
          <el-button size="small" :loading="checking" @click="handleCheck(true)">重新检测</el-button>
        </div>

        <div v-if="checkResult.releaseNotes" class="release-notes">
          {{ checkResult.releaseNotes }}
        </div>

        <!-- 一站式主更新动作区 -->
        <div v-if="hasAnyUpdate" class="tracks-box">
          <div v-if="checkResult.hasCoreUpdate" class="track-row track-row-primary">
            <div class="track-info">
              <div class="track-title">一键更新至 v{{ checkResult.latestVersion }}</div>
              <div class="track-desc">
                <template v-if="hasSeparateFrontendPatch">
                  下载核心引擎与最新前端界面补丁并校验 SHA256，自动热重启一次生效
                </template>
                <template v-else>
                  下载核心引擎（已内嵌最新前端界面）并校验 SHA256，自动热重启一次生效
                </template>
                <span v-if="primaryPackageSize">
                  · {{ primaryPackageSize }}
                </span>
              </div>
            </div>
            <el-button
              type="primary"
              size="small"
              :loading="applyingTarget === 'all'"
              :disabled="applyingTarget !== ''"
              @click="handleApply('all')"
            >
              一键更新
            </el-button>
          </div>

          <div v-else-if="checkResult.hasFrontendUpdate" class="track-row track-row-primary">
            <div class="track-info">
              <div class="track-title">前端界面热更新（v{{ checkResult.latestFrontendVersion }}）</div>
              <div class="track-desc">
                下载静态资源包并校验 SHA256，免重启应用秒级刷新生效
                <span v-if="checkResult.frontendAsset?.size">
                  · {{ formatSize(checkResult.frontendAsset.size) }}
                </span>
              </div>
            </div>
            <el-button
              type="primary"
              size="small"
              :loading="applyingTarget === 'frontend'"
              :disabled="applyingTarget !== ''"
              @click="handleApply('frontend')"
            >
              一键秒级热更新
            </el-button>
          </div>

          <details v-if="checkResult.hasCoreUpdate && checkResult.hasFrontendUpdate" class="advanced-tracks">
            <summary class="advanced-summary">高级选项：分项单独更新</summary>
            <div class="advanced-list">
              <div class="track-row">
                <div class="track-info">
                  <div class="track-title">仅热更新前端界面（v{{ checkResult.latestFrontendVersion }}）</div>
                  <div class="track-desc">
                    仅覆盖静态资源包，免重启快速生效
                    <span v-if="checkResult.frontendAsset?.size">
                      · {{ formatSize(checkResult.frontendAsset.size) }}
                    </span>
                  </div>
                </div>
                <el-button
                  size="small"
                  :loading="applyingTarget === 'frontend'"
                  :disabled="applyingTarget !== ''"
                  @click="handleApply('frontend')"
                >
                  仅更前端
                </el-button>
              </div>
              <div class="track-row">
                <div class="track-info">
                  <div class="track-title">仅更新核心引擎（v{{ checkResult.latestVersion }}）</div>
                  <div class="track-desc">
                    下载 {{ checkResult.platform }} 核心并原子替换，自动热重启生效
                    <span v-if="checkResult.coreAsset?.size">
                      · {{ formatSize(checkResult.coreAsset.size) }}
                    </span>
                  </div>
                </div>
                <el-button
                  size="small"
                  :loading="applyingTarget === 'core'"
                  :disabled="applyingTarget !== ''"
                  @click="handleApply('core')"
                >
                  仅更核心
                </el-button>
              </div>
            </div>
          </details>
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
          <el-button v-if="!checkResult" type="primary" :loading="checking" @click="handleCheck(true)">检查更新</el-button>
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
  const coreBytes = checkResult.value?.coreAsset?.size || 0
  const feBytes = hasSeparateFrontendPatch.value ? (checkResult.value?.frontendAsset?.size || 0) : 0
  return formatSize(coreBytes + feBytes)
})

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
  grid-template-columns: repeat(2, 1fr);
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

.advanced-tracks {
  margin-top: 2px;
}

.advanced-summary {
  font-size: 12px;
  color: var(--ink-muted);
  cursor: pointer;
  user-select: none;
  padding: 2px 0;
}

.advanced-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
  margin-top: 8px;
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
