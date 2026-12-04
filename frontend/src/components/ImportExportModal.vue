<template>
  <el-dialog
    v-model="dialogVisible"
    title="服务器配置导入与导出中心"
    width="760px"
    top="6vh"
    destroy-on-close
    append-to-body
  >
    <!-- 模式切换标签 -->
    <div class="ie-tabs">
      <button
        type="button"
        class="ie-tab"
        :class="{ active: activeTab === 'export' }"
        @click="activeTab = 'export'"
      >
        <AppIcon name="download" :size="14" />
        <span>导出配置备份</span>
      </button>
      <button
        type="button"
        class="ie-tab"
        :class="{ active: activeTab === 'import' }"
        @click="activeTab = 'import'"
      >
        <AppIcon name="upload" :size="14" />
        <span>导入恢复配置</span>
      </button>
    </div>

    <!-- 1. 导出面板 -->
    <div v-show="activeTab === 'export'" class="ie-body">
      <div class="option-card">
        <div class="option-row">
          <div class="option-label">安全策略</div>
          <div class="option-control">
            <el-radio-group v-model="exportSecurityMode" size="small">
              <el-radio-button label="safe">脱敏安全导出（不含密码与私钥 · 推荐）</el-radio-button>
              <el-radio-button label="full">完整迁移导出（含 SSH 密码与私钥）</el-radio-button>
            </el-radio-group>
          </div>
        </div>

        <div v-if="exportSecurityMode === 'safe'" class="option-row">
          <div class="option-label">额外保护</div>
          <div class="option-control">
            <el-checkbox v-model="exportMaskHost">
              同时脱敏主机 IP 地址（仅导出名称、分组、标签与备份结构模板）
            </el-checkbox>
          </div>
        </div>

        <el-alert
          v-else
          type="warning"
          :closable="false"
          show-icon
          title="完整导出包含目标服务器明文 SSH 密码或私钥，仅用于个人设备之间迁移恢复，切勿上传网盘或公开分享。"
        />

        <div class="option-row">
          <div class="option-label">分组范围</div>
          <div class="option-control group-checks">
            <el-checkbox
              v-model="exportAllGroups"
              @change="handleExportAllGroupsChange"
            >
              全部主机 ({{ serverStore.servers.length }})
            </el-checkbox>
            <el-checkbox-group
              v-if="!exportAllGroups"
              v-model="exportSelectedGroups"
              style="display: inline-flex; flex-wrap: wrap; gap: 10px; margin-left: 8px;"
            >
              <el-checkbox v-for="g in availableGroups" :key="g" :label="g">{{ g }}</el-checkbox>
            </el-checkbox-group>
          </div>
        </div>

        <div class="option-row">
          <div class="option-label">全局偏好</div>
          <div class="option-control">
            <el-checkbox v-model="exportIncludeSettings">
              同时附带当前全局设置（大盘视图模式、按分组归类、隐藏敏感信息开关）
            </el-checkbox>
          </div>
        </div>
      </div>

      <div class="summary-bar tabular-nums">
        <span class="sum-chip">
          <AppIcon name="server" :size="13" />
          即将导出 <strong>{{ exportTargetServers.length }}</strong> 台主机
        </span>
        <span class="sum-chip">
          <AppIcon name="folder" :size="13" />
          涉及 <strong>{{ exportGroupCount }}</strong> 个分组
        </span>
        <span class="sum-chip" :class="exportSecurityMode === 'full' ? 'warn' : 'ok'">
          <AppIcon name="shield" :size="13" />
          {{ exportSecurityMode === 'full' ? '包含完整凭据' : '已安全剔除密码与私钥' }}
        </span>
      </div>

      <el-collapse>
        <el-collapse-item title="预览生成的标准配置文件 (JSON Schema v2)" name="preview">
          <el-input
            :model-value="generatedExportJson"
            type="textarea"
            :rows="10"
            readonly
            class="mono-textarea"
          />
        </el-collapse-item>
      </el-collapse>
    </div>

    <!-- 2. 导入面板 -->
    <div v-show="activeTab === 'import'" class="ie-body">
      <div class="import-mode-bar">
        <div class="input-src-switch">
          <el-radio-group v-model="importInputSource" size="small">
            <el-radio-button label="file">选择 / 拖拽 .json 文件</el-radio-button>
            <el-radio-button label="paste">直接粘贴 JSON 文本</el-radio-button>
          </el-radio-group>
        </div>

        <el-radio-group v-model="importStrategy" size="small">
          <el-radio label="merge">智能合并（增量更新并保留本机已存凭据）</el-radio>
          <el-radio label="replace">完全覆盖替换</el-radio>
        </el-radio-group>
      </div>

      <el-alert
        v-if="importStrategy === 'replace'"
        type="error"
        :closable="false"
        show-icon
        title="警告：选择「完全覆盖替换」将清空未出现在本次导入文件中的现有受控主机配置。"
      />

      <div
        v-if="importInputSource === 'file'"
        class="upload-dropzone"
        @click="triggerFilePicker"
        @dragover.prevent="isDragOver = true"
        @dragleave.prevent="isDragOver = false"
        @drop.prevent="handleFileDrop"
        :class="{ dragover: isDragOver }"
      >
        <input
          ref="fileInputRef"
          type="file"
          accept=".json,application/json"
          style="display: none;"
          @change="handleFileSelected"
        />
        <AppIcon name="upload" :size="24" class="drop-icon" />
        <div class="drop-title">
          {{ uploadedFileName ? `已读取文件：${uploadedFileName}` : '点击选择或将 .json 配置文件拖拽到此处' }}
        </div>
        <div class="drop-desc">支持新版分组结构配置文件及旧版纯数组 JSON 格式</div>
      </div>

      <div v-else>
        <el-input
          v-model="rawImportText"
          type="textarea"
          :rows="7"
          placeholder="粘贴导出的 JSON 配置（支持数组 [...] 或新版带 schemaVersion 的对象）..."
          class="mono-textarea"
        />
      </div>

      <el-alert
        v-if="parseResult.error"
        type="error"
        :closable="false"
        show-icon
        :title="parseResult.error"
      />

      <!-- 解析后预览清单 -->
      <div v-if="parseResult.servers.length > 0" class="preview-wrap">
        <div class="preview-header tabular-nums">
          <span>待导入主机预览（共 {{ parseResult.servers.length }} 台：预计新增 {{ previewStats.added }} 台，更新已有 {{ previewStats.updated }} 台）</span>
          <el-checkbox v-if="parseResult.settings" v-model="applySettingsOnImport">
            同步应用文件中的全局偏好设置
          </el-checkbox>
        </div>

        <el-table :data="previewRows" size="small" max-height="240" stripe style="width: 100%;">
          <el-table-column prop="name" label="服务器名称" min-width="145" show-overflow-tooltip />
          <el-table-column label="分组 / 标签" min-width="135">
            <template #default="{ row }">
              <div class="preview-tags">
                <span v-if="row.group" class="pill-group">{{ row.group }}</span>
                <span v-for="t in (row.tags || []).slice(0, 2)" :key="t" class="pill-tag">{{ t }}</span>
                <span v-if="!row.group && !(row.tags && row.tags.length)" class="muted-txt">未分组</span>
              </div>
            </template>
          </el-table-column>
          <el-table-column label="主机地址" min-width="140">
            <template #default="{ row }">
              <span class="mono-val tabular-nums">{{ settingsStore.maskHost(row.host, row.port || 22) }}</span>
            </template>
          </el-table-column>
          <el-table-column label="认证凭据" width="118">
            <template #default="{ row }">
              <span v-if="row.hasCreds" class="pill-ok">含完整凭据</span>
              <span v-else class="pill-gray">{{ row.exists ? '沿用本机凭据' : '未含密码' }}</span>
            </template>
          </el-table-column>
          <el-table-column label="动作" width="84">
            <template #default="{ row }">
              <span :class="row.exists ? 'pill-info' : 'pill-ok'">{{ row.exists ? '更新' : '新增' }}</span>
            </template>
          </el-table-column>
        </el-table>
      </div>
    </div>

    <template #footer>
      <div class="dialog-footer">
        <el-button class="apple-btn" @click="dialogVisible = false">关闭</el-button>

        <template v-if="activeTab === 'export'">
          <el-button class="apple-btn" :loading="fullExportLoading" @click="handleCopyExport">
            复制 JSON
          </el-button>
          <el-button
            type="primary"
            class="apple-btn primary-btn"
            :loading="fullExportLoading"
            :disabled="exportTargetServers.length === 0"
            @click="handleDownloadExport"
          >
            下载 .json 配置文件
          </el-button>
        </template>

        <template v-else>
          <el-button
            type="primary"
            class="apple-btn primary-btn"
            :loading="importing"
            :disabled="parseResult.servers.length === 0 || Boolean(parseResult.error)"
            @click="handleExecuteImport"
          >
            确认导入 ({{ parseResult.servers.length }} 台)
          </el-button>
        </template>
      </div>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import { ref, computed, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { getServers, importServers, ServerItem } from '../api'
import { useServerStore } from '../store/server'
import { useSettingsStore, GlobalSettingsState } from '../store/settings'
import AppIcon from './AppIcon.vue'

const props = defineProps<{
  modelValue: boolean
  initialTab?: 'export' | 'import'
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', val: boolean): void
  (e: 'imported'): void
}>()

const dialogVisible = computed({
  get: () => props.modelValue,
  set: (v) => emit('update:modelValue', v)
})

const serverStore = useServerStore()
const settingsStore = useSettingsStore()

const activeTab = ref<'export' | 'import'>('export')

// 导出控制状态
const exportSecurityMode = ref<'safe' | 'full'>('safe')
const exportMaskHost = ref(false)
const exportAllGroups = ref(true)
const exportSelectedGroups = ref<string[]>([])
const exportIncludeSettings = ref(true)
const fullExportServers = ref<ServerItem[]>([])
const fullExportLoading = ref(false)

// 导入控制状态
const importInputSource = ref<'file' | 'paste'>('file')
const importStrategy = ref<'merge' | 'replace'>('merge')
const rawImportText = ref('')
const uploadedFileName = ref('')
const isDragOver = ref(false)
const fileInputRef = ref<HTMLInputElement | null>(null)
const applySettingsOnImport = ref(true)
const importing = ref(false)

const resolveGroupLabel = (s: Partial<ServerItem>) => {
  return s.group?.trim() || s.tags?.[0]?.trim() || '未分组'
}

const availableGroups = computed(() => {
  const set = new Set<string>()
  for (const s of serverStore.servers) {
    set.add(resolveGroupLabel(s))
  }
  return Array.from(set).sort((a, b) => {
    if (a === '未分组') return 1
    if (b === '未分组') return -1
    return a.localeCompare(b, 'zh-CN')
  })
})

const handleExportAllGroupsChange = (val: any) => {
  if (!val && exportSelectedGroups.value.length === 0) {
    exportSelectedGroups.value = [...availableGroups.value]
  }
}

const fetchFullServersIfNeeded = async () => {
  if (exportSecurityMode.value !== 'full') return
  fullExportLoading.value = true
  try {
    const res: any = await getServers(false)
    const list: ServerItem[] = res.data || []
    fullExportServers.value = list.map((s) => {
      const local = serverStore.localCredentials[s.id]
      return {
        ...s,
        password: s.password || local?.password || '',
        privateKey: s.privateKey || local?.privateKey || '',
        passphrase: s.passphrase || local?.passphrase || ''
      }
    })
  } catch {
    fullExportServers.value = serverStore.servers.map((s) => ({
      ...s,
      password: s.password || serverStore.localCredentials[s.id]?.password || '',
      privateKey: s.privateKey || serverStore.localCredentials[s.id]?.privateKey || '',
      passphrase: s.passphrase || serverStore.localCredentials[s.id]?.passphrase || ''
    }))
  } finally {
    fullExportLoading.value = false
  }
}

watch(exportSecurityMode, (mode) => {
  if (mode === 'full') {
    fetchFullServersIfNeeded()
  }
})

watch(
  () => props.modelValue,
  (visible) => {
    if (visible) {
      activeTab.value = props.initialTab || 'export'
      exportSecurityMode.value = 'safe'
      exportMaskHost.value = false
      exportAllGroups.value = true
      exportSelectedGroups.value = [...availableGroups.value]
      rawImportText.value = ''
      uploadedFileName.value = ''
      importStrategy.value = 'merge'
      applySettingsOnImport.value = true
    }
  }
)

const exportTargetServers = computed(() => {
  const source = exportSecurityMode.value === 'full' && fullExportServers.value.length > 0
    ? fullExportServers.value
    : serverStore.servers

  const filtered = exportAllGroups.value
    ? source
    : source.filter((s) => exportSelectedGroups.value.includes(resolveGroupLabel(s)))

  return filtered.map((s) => {
    const item: Record<string, any> = {
      id: s.id,
      name: s.name,
      host: exportSecurityMode.value === 'safe' && exportMaskHost.value ? '0.0.0.0' : s.host,
      port: s.port || 22,
      user: s.user || 'root',
      authType: s.authType || 'password',
      group: s.group || '',
      tags: s.tags || [],
      backupPaths: s.backupPaths || [],
      backupCommand: s.backupCommand || '',
      attachmentPaths: s.attachmentPaths || [],
      sortOrder: s.sortOrder || 0
    }
    if (exportSecurityMode.value === 'full') {
      if (s.password) item.password = s.password
      if (s.privateKey) item.privateKey = s.privateKey
      if (s.passphrase) item.passphrase = s.passphrase
    }
    return item
  })
})

const exportGroupCount = computed(() => {
  const set = new Set<string>()
  for (const s of exportTargetServers.value) {
    set.add(resolveGroupLabel(s))
  }
  return set.size
})

const generatedExportJson = computed(() => {
  const payload: Record<string, any> = {
    schemaVersion: 2,
    exportedAt: new Date().toISOString(),
    securityMode: exportSecurityMode.value,
    servers: exportTargetServers.value
  }
  if (exportIncludeSettings.value) {
    payload.settings = {
      hideSensitive: settingsStore.hideSensitive,
      groupByCategory: settingsStore.groupByCategory,
      dashboardViewMode: settingsStore.dashboardViewMode
    }
  }
  return JSON.stringify(payload, null, 2)
})

const handleCopyExport = async () => {
  if (exportSecurityMode.value === 'full' && fullExportServers.value.length === 0) {
    await fetchFullServersIfNeeded()
  }
  await navigator.clipboard.writeText(generatedExportJson.value)
  ElMessage.success('配置 JSON 已复制到剪贴板')
}

const handleDownloadExport = async () => {
  if (exportSecurityMode.value === 'full' && fullExportServers.value.length === 0) {
    await fetchFullServersIfNeeded()
  }
  const blob = new Blob([generatedExportJson.value], { type: 'application/json;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  const suffix = exportSecurityMode.value === 'full' ? 'full' : 'safe'
  a.href = url
  a.download = `monitor-servers-${suffix}-${new Date().toISOString().slice(0, 10)}.json`
  a.click()
  URL.revokeObjectURL(url)
  ElMessage.success('配置文件已下载到本地')
}

// ---- 导入解析逻辑 ----
const triggerFilePicker = () => {
  fileInputRef.value?.click()
}

const readFileContent = (file: File) => {
  uploadedFileName.value = file.name
  const reader = new FileReader()
  reader.onload = () => {
    rawImportText.value = String(reader.result || '')
  }
  reader.onerror = () => {
    ElMessage.error('读取文件失败')
  }
  reader.readAsText(file, 'utf-8')
}

const handleFileSelected = (e: Event) => {
  const input = e.target as HTMLInputElement
  const file = input.files?.[0]
  if (file) readFileContent(file)
  input.value = ''
}

const handleFileDrop = (e: DragEvent) => {
  isDragOver.value = false
  const file = e.dataTransfer?.files?.[0]
  if (file) readFileContent(file)
}

const parseResult = computed<{
  servers: Partial<ServerItem>[]
  settings: Partial<GlobalSettingsState> | null
  error: string
}>(() => {
  const txt = rawImportText.value.trim()
  if (!txt) {
    return { servers: [], settings: null, error: '' }
  }
  try {
    const parsed = JSON.parse(txt)
    if (Array.isArray(parsed)) {
      return { servers: parsed, settings: null, error: '' }
    }
    if (parsed && typeof parsed === 'object' && Array.isArray(parsed.servers)) {
      return {
        servers: parsed.servers,
        settings: parsed.settings && typeof parsed.settings === 'object' ? parsed.settings : null,
        error: ''
      }
    }
    return { servers: [], settings: null, error: 'JSON 结构不支持：须为服务器数组，或包含 servers 数组的配置对象' }
  } catch (err: any) {
    return { servers: [], settings: null, error: `JSON 语法解析失败: ${err.message}` }
  }
})

const findMatchingExistingServer = (candidate: Partial<ServerItem>) => {
  if (candidate.id) {
    const byId = serverStore.servers.find((s) => s.id === candidate.id)
    if (byId) return byId
  }
  return serverStore.servers.find(
    (s) =>
      s.host === candidate.host &&
      (s.port || 22) === (candidate.port || 22) &&
      (s.user || 'root') === (candidate.user || 'root') &&
      s.name === candidate.name
  )
}

const previewRows = computed(() => {
  return parseResult.value.servers.map((s) => {
    const matched = findMatchingExistingServer(s)
    return {
      ...s,
      exists: Boolean(matched),
      hasCreds: Boolean(s.password || s.privateKey)
    }
  })
})

const previewStats = computed(() => {
  let added = 0
  let updated = 0
  for (const row of previewRows.value) {
    if (row.exists) updated++
    else added++
  }
  return { added, updated }
})

const handleExecuteImport = async () => {
  if (parseResult.value.servers.length === 0) return
  importing.value = true
  try {
    const res: any = await importServers({
      mode: importStrategy.value,
      servers: parseResult.value.servers
    })
    if (parseResult.value.settings && applySettingsOnImport.value) {
      settingsStore.applyImportedSettings(parseResult.value.settings)
    }
    ElMessage.success(res.message || '配置导入成功')
    dialogVisible.value = false
    emit('imported')
  } catch (err: any) {
    ElMessage.error(`导入失败: ${err.message}`)
  } finally {
    importing.value = false
  }
}
</script>

<style scoped>
.ie-tabs {
  display: inline-flex;
  background: var(--bg-subtle);
  padding: 3px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-hairline);
  margin-bottom: 14px;
  gap: 4px;
}

.ie-tab {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 6px 14px;
  border: none;
  border-radius: 7px;
  background: transparent;
  color: var(--ink-secondary);
  font-size: 13px;
  font-weight: 500;
  cursor: pointer;
  transition: all 0.14s ease;
}

.ie-tab.active {
  background: var(--bg-surface);
  color: var(--ink-primary);
  font-weight: 600;
  box-shadow: 0 1px 2px rgba(0, 0, 0, 0.08);
}

.ie-body {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.option-card {
  background: var(--bg-subtle);
  border: 1px solid var(--border-hairline);
  border-radius: var(--radius-md);
  padding: 14px 16px;
  display: flex;
  flex-direction: column;
  gap: 11px;
}

.option-row {
  display: flex;
  align-items: flex-start;
  gap: 14px;
}

.option-label {
  width: 72px;
  flex-shrink: 0;
  font-size: 12.5px;
  font-weight: 600;
  color: var(--ink-secondary);
  padding-top: 3px;
}

.option-control {
  flex: 1;
  font-size: 13px;
}

.summary-bar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}

.sum-chip {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 4px 11px;
  border-radius: var(--radius-pill);
  background: var(--bg-subtle);
  color: var(--ink-secondary);
  font-size: 12px;
}

.sum-chip.ok {
  background: var(--status-ok-bg);
  color: var(--status-ok);
}

.sum-chip.warn {
  background: var(--status-warn-bg);
  color: var(--status-warn);
}

.import-mode-bar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px;
}

.upload-dropzone {
  border: 1.5px dashed var(--border-strong);
  border-radius: var(--radius-md);
  background: var(--bg-subtle);
  padding: 24px 16px;
  text-align: center;
  cursor: pointer;
  transition: all 0.16s ease;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 6px;
}

.upload-dropzone:hover,
.upload-dropzone.dragover {
  border-color: var(--accent-primary);
  background: var(--accent-primary-soft);
}

.drop-icon {
  color: var(--accent-primary);
}

.drop-title {
  font-size: 13.5px;
  font-weight: 600;
  color: var(--ink-primary);
}

.drop-desc {
  font-size: 12px;
  color: var(--ink-muted);
}

.preview-wrap {
  border: 1px solid var(--border-hairline);
  border-radius: var(--radius-md);
  padding: 10px 12px;
  background: var(--bg-surface);
}

.preview-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
  font-size: 12.5px;
  font-weight: 600;
  color: var(--ink-primary);
  margin-bottom: 8px;
}

.preview-tags {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 4px;
}

.pill-group {
  display: inline-block;
  padding: 1px 7px;
  border-radius: var(--radius-pill);
  background: var(--accent-primary-soft);
  color: var(--accent-primary);
  font-size: 11px;
  font-weight: 600;
}

.pill-tag {
  display: inline-block;
  padding: 1px 6px;
  border-radius: var(--radius-pill);
  background: var(--bg-subtle);
  color: var(--ink-secondary);
  font-size: 11px;
}

.pill-ok {
  display: inline-block;
  padding: 1px 7px;
  border-radius: var(--radius-pill);
  background: var(--status-ok-bg);
  color: var(--status-ok);
  font-size: 11px;
  font-weight: 600;
}

.pill-info {
  display: inline-block;
  padding: 1px 7px;
  border-radius: var(--radius-pill);
  background: var(--accent-primary-soft);
  color: var(--accent-primary);
  font-size: 11px;
  font-weight: 600;
}

.pill-gray {
  display: inline-block;
  padding: 1px 7px;
  border-radius: var(--radius-pill);
  background: var(--bg-subtle);
  color: var(--ink-secondary);
  font-size: 11px;
}

.muted-txt {
  color: var(--ink-muted);
  font-size: 11.5px;
}

.mono-val {
  font-family: var(--font-mono);
  font-size: 12px;
}

.mono-textarea :deep(textarea) {
  font-family: var(--font-mono);
  font-size: 12px;
}
</style>
