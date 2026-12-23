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

        <template v-else>
          <div class="option-row">
            <div class="option-label">传输口令</div>
            <div class="option-control passphrase-col">
              <div class="passphrase-inputs">
                <el-input
                  v-model="exportPassphrase"
                  type="password"
                  show-password
                  autocomplete="new-password"
                  placeholder="设置传输加密口令（推荐 · 使用 PBKDF2-SHA256 + AES-256-GCM 加密）"
                />
                <el-input
                  v-if="exportPassphrase.trim().length > 0"
                  v-model="exportPassphraseConfirm"
                  type="password"
                  show-password
                  autocomplete="new-password"
                  placeholder="再次输入口令以确认无误"
                />
              </div>
              <div class="passphrase-hint">
                设置口令后，导出的 .json 文件对主机 IP、账号、SSH 密码及私钥全量加密；新设备导入时输入相同口令即可还原。
              </div>
              <el-checkbox
                v-if="exportPassphrase.trim().length === 0"
                v-model="allowPlaintextExport"
                class="plaintext-confirm-check"
              >
                未设置加密口令：我已知晓导出文件将包含明文凭据，仅用于可信离线迁移
              </el-checkbox>
            </div>
          </div>

          <el-alert
            :type="exportPassphrase.trim().length > 0 ? 'info' : 'warning'"
            :closable="false"
            show-icon
            :title="exportPassphrase.trim().length > 0
              ? '已启用端到端传输口令加密：即使导出文件被他人获取，在无口令情况下也无法还原主机地址与 SSH 凭据。'
              : '强烈建议设置传输加密口令；若坚持明文导出，切勿上传网盘或通过聊天软件明文发送。'"
          />
        </template>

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
        <span class="sum-chip" :class="exportSecurityChipClass">
          <AppIcon name="shield" :size="13" />
          {{ exportSecurityChipText }}
        </span>
      </div>

      <el-collapse v-model="activePreviewCollapse" @change="handlePreviewCollapseChange">
        <el-collapse-item title="预览生成的标准配置文件 (JSON Schema v2)" name="preview">
          <div class="preview-toolbar">
            <span class="muted-txt" v-if="exportValidationError">{{ exportValidationError }}</span>
            <span class="muted-txt" v-else-if="!generatedExportJson">点击右侧按钮或展开时由本机加密后端按需生成 JSON 预览</span>
            <span class="muted-txt" v-else>已按当前安全策略由本机后端生成</span>
            <el-button size="small" :loading="exportLoading" :disabled="Boolean(exportValidationError)" @click="refreshExportPreview">
              {{ generatedExportJson ? '刷新预览' : '生成预览' }}
            </el-button>
          </div>
          <el-input
            :model-value="generatedExportJson"
            type="textarea"
            :rows="10"
            readonly
            placeholder="尚未生成 JSON 预览..."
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
        @dragenter.prevent.stop="handleDragEnter"
        @dragover.prevent.stop="handleDragOver"
        @dragleave.prevent.stop="handleDragLeave"
        @drop.prevent.stop="handleFileDrop"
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
        v-if="importEnvelopeMeta.error"
        type="error"
        :closable="false"
        show-icon
        :title="importEnvelopeMeta.error"
      />

      <!-- 加密备份文件输入口令解锁区 -->
      <div v-else-if="importEnvelopeMeta.status === 'encrypted'" class="unlock-card">
        <div class="unlock-head">
          <AppIcon name="shield" :size="15" />
          <span>
            检测到已加密迁移备份{{ importEnvelopeMeta.serverCount ? `（内含 ${importEnvelopeMeta.serverCount} 台主机）` : '' }}，请输入导出时设置的传输口令解锁预览
          </span>
        </div>
        <div class="unlock-row">
          <el-input
            v-model="importPassphrase"
            type="password"
            show-password
            autocomplete="off"
            placeholder="请输入导出时设置的传输加密口令..."
            @keyup.enter="requestImportPreview"
          />
          <el-button
            type="primary"
            class="apple-btn primary-btn"
            :loading="importPreviewLoading"
            :disabled="!importPassphrase.trim()"
            @click="requestImportPreview"
          >
            解密并预览
          </el-button>
        </div>
      </div>

      <el-alert
        v-if="importPreviewError"
        type="error"
        :closable="false"
        show-icon
        :title="importPreviewError"
      />

      <!-- 解析后预览清单 -->
      <div v-if="previewRows.length > 0" class="preview-wrap">
        <div class="preview-header tabular-nums">
          <span>待导入主机预览（共 {{ previewRows.length }} 台：预计新增 {{ previewStats.added }} 台，更新已有 {{ previewStats.updated }} 台）</span>
          <el-checkbox v-if="importPreviewSettings" v-model="applySettingsOnImport">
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
              <span class="mono-val tabular-nums">{{ settingsStore.maskHost(row.host || '', row.port || 22) }}</span>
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
          <el-button
            class="apple-btn"
            :loading="exportLoading"
            :disabled="Boolean(exportValidationError)"
            @click="handleCopyExport"
          >
            复制 JSON
          </el-button>
          <el-button
            type="primary"
            class="apple-btn primary-btn"
            :loading="exportLoading"
            :disabled="Boolean(exportValidationError)"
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
            :disabled="!canConfirmImport"
            @click="handleExecuteImport"
          >
            确认导入 ({{ previewRows.length }} 台)
          </el-button>
        </template>
      </div>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import { ref, computed, watch, onBeforeUnmount } from 'vue'
import { ElMessage } from 'element-plus'
import {
  exportServersConfig,
  previewImportServers,
  importServers,
  ImportPreviewServerItem,
  ServerItem
} from '../api'
import { useServerStore } from '../store/server'
import { useSettingsStore, GlobalSettingsState } from '../store/settings'
import { downloadTextContent } from '../utils/localDownload'
import {
  hasFileDragPayload,
  readNativeDroppedTextFile,
  subscribeNativeFileDrop
} from '../utils/localUpload'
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
const exportPassphrase = ref('')
const exportPassphraseConfirm = ref('')
const allowPlaintextExport = ref(false)
const exportLoading = ref(false)
const generatedExportJson = ref('')
const activePreviewCollapse = ref<string[]>([])

// 导入控制状态
const importInputSource = ref<'file' | 'paste'>('file')
const importStrategy = ref<'merge' | 'replace'>('merge')
const rawImportText = ref('')
const uploadedFileName = ref('')
const isDragOver = ref(false)
let importDragDepth = 0
let unsubscribeImportNativeDrop: (() => void) | null = null
const fileInputRef = ref<HTMLInputElement | null>(null)
const applySettingsOnImport = ref(true)
const importing = ref(false)
const importPassphrase = ref('')
const importPreviewLoading = ref(false)
const importPreviewError = ref('')
const previewRows = ref<ImportPreviewServerItem[]>([])
const importPreviewSettings = ref<Partial<GlobalSettingsState> | null>(null)
const importPreviewStats = ref({ added: 0, updated: 0 })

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

const resetTransientSensitiveState = () => {
  exportPassphrase.value = ''
  exportPassphraseConfirm.value = ''
  allowPlaintextExport.value = false
  generatedExportJson.value = ''
  activePreviewCollapse.value = []
  importPassphrase.value = ''
  importPreviewError.value = ''
  previewRows.value = []
  importPreviewSettings.value = null
  importPreviewStats.value = { added: 0, updated: 0 }
}

watch(
  () => props.modelValue,
  (visible) => {
    resetTransientSensitiveState()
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
    } else {
      rawImportText.value = ''
      uploadedFileName.value = ''
    }
  }
)

watch(exportSecurityMode, () => {
  exportPassphrase.value = ''
  exportPassphraseConfirm.value = ''
  allowPlaintextExport.value = false
  generatedExportJson.value = ''
})

watch(
  [
    exportSecurityMode,
    exportMaskHost,
    exportAllGroups,
    exportSelectedGroups,
    exportIncludeSettings,
    exportPassphrase,
    exportPassphraseConfirm,
    allowPlaintextExport
  ],
  () => {
    generatedExportJson.value = ''
    if (activePreviewCollapse.value.includes('preview') && exportSecurityMode.value === 'safe') {
      refreshExportPreview()
    }
  },
  { deep: true }
)

const exportTargetServers = computed(() => {
  const source = serverStore.servers
  if (exportAllGroups.value) return source
  return source.filter((s) => exportSelectedGroups.value.includes(resolveGroupLabel(s)))
})

const exportGroupCount = computed(() => {
  const set = new Set<string>()
  for (const s of exportTargetServers.value) {
    set.add(resolveGroupLabel(s))
  }
  return set.size
})

const exportValidationError = computed(() => {
  if (exportTargetServers.value.length === 0) {
    return '请至少选择 1 台待导出的主机'
  }
  if (exportSecurityMode.value === 'full') {
    const pass = exportPassphrase.value
    if (pass.trim().length > 0) {
      if (pass !== exportPassphraseConfirm.value) {
        return '两次输入的传输加密口令不一致'
      }
    } else if (!allowPlaintextExport.value) {
      return '请设置传输加密口令，或勾选确认明文导出风险'
    }
  }
  return ''
})

const exportSecurityChipClass = computed(() => {
  if (exportSecurityMode.value === 'safe') return 'ok'
  return exportPassphrase.value.trim().length > 0 ? 'ok' : 'warn'
})

const exportSecurityChipText = computed(() => {
  if (exportSecurityMode.value === 'safe') return '已安全剔除密码与私钥'
  if (exportPassphrase.value.trim().length > 0) return '口令已保护 (AES-256-GCM)'
  return '含明文凭据（需谨慎保管）'
})

const buildExportRequestPayload = () => {
  const payload: Parameters<typeof exportServersConfig>[0] = {
    mode: exportSecurityMode.value,
    maskHost: exportSecurityMode.value === 'safe' && exportMaskHost.value,
    includeSettings: exportIncludeSettings.value
  }
  if (!exportAllGroups.value) {
    payload.serverIds = exportTargetServers.value.map((s) => s.id)
  }
  if (exportIncludeSettings.value) {
    payload.settings = {
      hideSensitive: settingsStore.hideSensitive,
      groupByCategory: settingsStore.groupByCategory,
      dashboardViewMode: settingsStore.dashboardViewMode,
      themeMode: settingsStore.themeMode,
      themePreset: settingsStore.themePreset,
      darkPresetId: settingsStore.darkPresetId,
      lightPresetId: settingsStore.lightPresetId
    }
  }
  if (exportSecurityMode.value === 'full') {
    if (exportPassphrase.value.trim().length > 0) {
      payload.passphrase = exportPassphrase.value
    } else {
      payload.allowPlaintext = allowPlaintextExport.value
    }
  }
  return payload
}

const ensureExportJson = async (): Promise<string | null> => {
  if (exportValidationError.value) {
    ElMessage.warning(exportValidationError.value)
    return null
  }
  exportLoading.value = true
  try {
    const res: any = await exportServersConfig(buildExportRequestPayload())
    const jsonText = String(res.json || '')
    generatedExportJson.value = jsonText
    return jsonText
  } catch (err: any) {
    ElMessage.error(`生成导出配置失败: ${err.message}`)
    return null
  } finally {
    exportLoading.value = false
  }
}

const refreshExportPreview = async () => {
  if (exportValidationError.value) return
  await ensureExportJson()
}

const handlePreviewCollapseChange = (names: any) => {
  const list = Array.isArray(names) ? names : []
  if (list.includes('preview') && !generatedExportJson.value && !exportValidationError.value) {
    refreshExportPreview()
  }
}

const handleCopyExport = async () => {
  const jsonText = await ensureExportJson()
  if (!jsonText) return
  await navigator.clipboard.writeText(jsonText)
  ElMessage.success(
    exportSecurityMode.value === 'full' && exportPassphrase.value.trim().length > 0
      ? '已复制口令加密配置 JSON 到剪贴板'
      : '配置 JSON 已复制到剪贴板'
  )
}

const handleDownloadExport = async () => {
  const jsonText = await ensureExportJson()
  if (!jsonText) return
  const suffix =
    exportSecurityMode.value === 'full'
      ? exportPassphrase.value.trim().length > 0
        ? 'full-encrypted'
        : 'full'
      : 'safe'
  const fileName = `monitor-servers-${suffix}-${new Date().toISOString().slice(0, 10)}.json`
  try {
    await downloadTextContent(fileName, jsonText, 'application/json;charset=utf-8')
  } catch (err: any) {
    ElMessage.error(`导出保存失败: ${err?.message || err}`)
  }
}

// ---- 导入解析与解密预览逻辑 ----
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

const handleDragEnter = (e: DragEvent) => {
  if (!hasFileDragPayload(e.dataTransfer)) return
  importDragDepth++
  isDragOver.value = true
}

const handleDragOver = (e: DragEvent) => {
  if (!hasFileDragPayload(e.dataTransfer)) return
  if (e.dataTransfer) {
    e.dataTransfer.dropEffect = 'copy'
  }
  isDragOver.value = true
}

const handleDragLeave = () => {
  importDragDepth = Math.max(0, importDragDepth - 1)
  if (importDragDepth === 0) {
    isDragOver.value = false
  }
}

const handleFileDrop = (e: DragEvent) => {
  importDragDepth = 0
  isDragOver.value = false
  const file = e.dataTransfer?.files?.[0]
  if (file) readFileContent(file)
}

const cleanupImportNativeDrop = () => {
  importDragDepth = 0
  isDragOver.value = false
  if (unsubscribeImportNativeDrop) {
    unsubscribeImportNativeDrop()
    unsubscribeImportNativeDrop = null
  }
}

watch(
  () => props.modelValue && activeTab.value === 'import' && importInputSource.value === 'file',
  (active) => {
    cleanupImportNativeDrop()
    if (!active) return
    unsubscribeImportNativeDrop = subscribeNativeFileDrop({
      onDragState: (state) => {
        if (state === 'enter') {
          isDragOver.value = true
        } else {
          importDragDepth = 0
          isDragOver.value = false
        }
      },
      onDrop: async (items) => {
        importDragDepth = 0
        isDragOver.value = false
        const target = items.find(i => !i.isDir && i.id)
        if (!target) {
          ElMessage.warning('请拖入 .json 配置文件，不支持直接拖入文件夹')
          return
        }
        try {
          const data = await readNativeDroppedTextFile(target.id)
          uploadedFileName.value = data.name
          rawImportText.value = data.content
        } catch (err: any) {
          ElMessage.error(err?.message || '读取拖入文件失败')
        }
      }
    })
  },
  { immediate: true }
)

onBeforeUnmount(() => {
  cleanupImportNativeDrop()
})

const importEnvelopeMeta = computed<{
  status: 'empty' | 'syntax_error' | 'encrypted' | 'plain' | 'invalid_structure'
  serverCount: number
  error: string
}>(() => {
  const txt = rawImportText.value.trim()
  if (!txt) {
    return { status: 'empty', serverCount: 0, error: '' }
  }
  try {
    const parsed = JSON.parse(txt)
    if (Array.isArray(parsed)) {
      return { status: 'plain', serverCount: parsed.length, error: '' }
    }
    if (parsed && typeof parsed === 'object') {
      if (parsed.encryption && typeof parsed.encryption === 'object') {
        return {
          status: 'encrypted',
          serverCount: Number(parsed.serverCount || 0),
          error: ''
        }
      }
      if (Array.isArray(parsed.servers)) {
        return { status: 'plain', serverCount: parsed.servers.length, error: '' }
      }
    }
    return {
      status: 'invalid_structure',
      serverCount: 0,
      error: 'JSON 结构不支持：须为服务器数组，或包含 servers / encryption 的配置对象'
    }
  } catch (err: any) {
    return {
      status: 'syntax_error',
      serverCount: 0,
      error: `JSON 语法解析失败: ${err.message}`
    }
  }
})

const requestImportPreview = async () => {
  if (importEnvelopeMeta.value.status === 'empty' || Boolean(importEnvelopeMeta.value.error)) {
    return
  }
  importPreviewLoading.value = true
  importPreviewError.value = ''
  try {
    const res: any = await previewImportServers({
      rawJson: rawImportText.value,
      passphrase: importPassphrase.value || undefined
    })
    if (res.needsPassphrase) {
      previewRows.value = []
      importPreviewSettings.value = null
      importPreviewStats.value = { added: 0, updated: 0 }
      return
    }
    previewRows.value = Array.isArray(res.servers) ? res.servers : []
    importPreviewSettings.value =
      res.settings && typeof res.settings === 'object' ? res.settings : null
    importPreviewStats.value = {
      added: Number(res.added || 0),
      updated: Number(res.updated || 0)
    }
  } catch (err: any) {
    previewRows.value = []
    importPreviewSettings.value = null
    importPreviewStats.value = { added: 0, updated: 0 }
    importPreviewError.value = err?.message || '解析或解密失败'
  } finally {
    importPreviewLoading.value = false
  }
}

watch(rawImportText, () => {
  importPassphrase.value = ''
  importPreviewError.value = ''
  previewRows.value = []
  importPreviewSettings.value = null
  importPreviewStats.value = { added: 0, updated: 0 }
  if (importEnvelopeMeta.value.status === 'plain') {
    requestImportPreview()
  }
})

const previewStats = computed(() => importPreviewStats.value)

const canConfirmImport = computed(() => {
  return (
    previewRows.value.length > 0 &&
    !importEnvelopeMeta.value.error &&
    !importPreviewError.value
  )
})

const handleExecuteImport = async () => {
  if (!canConfirmImport.value) return
  importing.value = true
  try {
    const res: any = await importServers({
      mode: importStrategy.value,
      rawJson: rawImportText.value,
      passphrase: importPassphrase.value || undefined
    })
    if (importPreviewSettings.value && applySettingsOnImport.value) {
      settingsStore.applyImportedSettings(importPreviewSettings.value)
    }
    ElMessage.success(res.message || '配置导入成功')
    importPassphrase.value = ''
    rawImportText.value = ''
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

.upload-dropzone .drop-icon,
.upload-dropzone .drop-title,
.upload-dropzone .drop-desc {
  pointer-events: none;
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

.passphrase-col {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.passphrase-inputs {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.passphrase-hint {
  font-size: 11.5px;
  color: var(--ink-muted);
  line-height: 1.45;
}

.plaintext-confirm-check {
  margin-top: 2px;
  color: var(--status-warn);
}

.preview-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 8px;
}

.unlock-card {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 14px 16px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-subtle);
  background: var(--bg-subtle);
}

.unlock-head {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 13px;
  font-weight: 600;
  color: var(--ink-primary);
}

.unlock-row {
  display: flex;
  align-items: center;
  gap: 10px;
}
</style>
