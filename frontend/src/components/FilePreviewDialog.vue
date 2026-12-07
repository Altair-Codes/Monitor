<template>
  <el-dialog
    v-model="dialogVisible"
    :width="isFullscreen ? '98vw' : 'min(90vw, 1180px)'"
    :fullscreen="isFullscreen"
    top="4vh"
    class="rich-preview-dialog"
    destroy-on-close
    append-to-body
    @closed="handleClosed"
  >
    <template #header>
      <div class="preview-modal-header">
        <div class="header-meta-left">
          <AppIcon :name="headerIconName" :size="17" class="header-fmt-icon" />
          <span class="header-file-name mono-val" :title="title || fileName">{{ fileName || '文件预览' }}</span>
          <span class="format-badge" :class="effectiveBadgeClass">{{ effectiveFormatLabel }}</span>
          <span v-if="sizeHuman" class="meta-chip tabular-nums">{{ sizeHuman }}</span>
          <span v-if="encodingLabel" class="meta-chip">{{ encodingLabel }}</span>
          <span v-if="lineCount > 0 && showCodeControls" class="meta-chip tabular-nums">{{ lineCount }} 行</span>
        </div>

        <div class="header-meta-right">
          <el-input
            v-if="showSearchInput"
            v-model="searchKeyword"
            size="small"
            clearable
            :placeholder="activeMode === 'excel' ? '筛选表格行关键词...' : '搜索并高亮关键词...'"
            style="width: 210px;"
          >
            <template #prefix>
              <AppIcon name="search" :size="13" />
            </template>
          </el-input>

          <el-button
            v-if="showCodeControls"
            size="small"
            class="apple-btn"
            :type="wrapLines ? 'primary' : 'default'"
            plain
            @click="wrapLines = !wrapLines"
          >
            {{ wrapLines ? '自动换行: 开' : '自动换行: 关' }}
          </el-button>

          <el-button
            v-if="canCopyText"
            size="small"
            class="apple-btn"
            @click="copyPreviewContent"
          >
            复制文本
          </el-button>

          <el-button
            size="small"
            class="apple-btn"
            :title="isFullscreen ? '还原弹窗大小' : '全屏查看'"
            @click="isFullscreen = !isFullscreen"
          >
            {{ isFullscreen ? '还原窗口' : '全屏预览' }}
          </el-button>
        </div>
      </div>
    </template>

    <div v-loading="loading" class="preview-stage" :class="{ fullscreen: isFullscreen }">
      <!-- 错误提示 -->
      <div v-if="error" class="preview-state-box is-error">
        <AppIcon name="warning" :size="24" />
        <div class="state-title">无法在线解析预览该文件</div>
        <div class="state-desc">{{ error }}</div>
      </div>

      <!-- 1. LOG 彩色日志视图 -->
      <template v-else-if="activeMode === 'log'">
        <div class="sub-toolbar is-dark">
          <div class="level-filter-pills">
            <button
              type="button"
              class="lvl-pill"
              :class="{ active: logLevelFilter === 'all' }"
              @click="logLevelFilter = 'all'"
            >
              全部 ({{ logStats.total }})
            </button>
            <button
              type="button"
              class="lvl-pill pill-err"
              :class="{ active: logLevelFilter === 'error' }"
              @click="logLevelFilter = 'error'"
            >
              ERROR ({{ logStats.error }})
            </button>
            <button
              type="button"
              class="lvl-pill pill-warn"
              :class="{ active: logLevelFilter === 'warn' }"
              @click="logLevelFilter = 'warn'"
            >
              WARN ({{ logStats.warn }})
            </button>
            <button
              type="button"
              class="lvl-pill pill-info"
              :class="{ active: logLevelFilter === 'info' }"
              @click="logLevelFilter = 'info'"
            >
              INFO ({{ logStats.info }})
            </button>
            <button
              v-if="logStats.debug > 0"
              type="button"
              class="lvl-pill pill-dbg"
              :class="{ active: logLevelFilter === 'debug' }"
              @click="logLevelFilter = 'debug'"
            >
              DEBUG ({{ logStats.debug }})
            </button>
          </div>
          <span v-if="isTruncatedLines" class="trunc-tip">仅渲染前 {{ MAX_RENDER_LINES }} 行（全文请下载查看）</span>
        </div>

        <div class="code-viewer is-dark-theme" :class="{ 'wrap-on': wrapLines }">
          <div v-if="filteredLogLines.length === 0" class="empty-inline">当前筛选条件下无匹配日志行</div>
          <div
            v-for="item in filteredLogLines"
            :key="item.no"
            class="code-line"
            :class="`log-row-${item.level}`"
          >
            <span class="line-no tabular-nums">{{ item.no }}</span>
            <span class="line-code" v-html="item.html"></span>
          </div>
        </div>
      </template>

      <!-- 2. Markdown 富文本 / 源码双模视图 -->
      <template v-else-if="activeMode === 'markdown'">
        <div class="sub-toolbar">
          <div class="mode-switch">
            <button
              type="button"
              class="switch-btn"
              :class="{ active: mdView === 'rendered' }"
              @click="mdView = 'rendered'"
            >
              排版预览
            </button>
            <button
              type="button"
              class="switch-btn"
              :class="{ active: mdView === 'source' }"
              @click="mdView = 'source'"
            >
              源码高亮
            </button>
          </div>
          <span class="sub-hint">已安全转义并支持标题、表格、代码块与任务清单</span>
        </div>

        <div v-if="mdView === 'rendered'" class="markdown-paper">
          <div class="markdown-body" v-html="renderedMarkdownHtml"></div>
        </div>
        <div v-else class="code-viewer is-dark-theme" :class="{ 'wrap-on': wrapLines }">
          <div v-for="item in renderedCodeLines" :key="item.no" class="code-line">
            <span class="line-no tabular-nums">{{ item.no }}</span>
            <span class="line-code" v-html="item.html"></span>
          </div>
        </div>
      </template>

      <!-- 3. XML / SVG / JSON / YAML / 配置 / TXT 彩色高亮视图 -->
      <template v-else-if="activeMode === 'code' || activeMode === 'svg'">
        <div v-if="hasCodeSubToolbar" class="sub-toolbar" :class="{ 'is-dark': useDarkCodeSurface }">
          <div class="sub-toolbar-left">
            <div v-if="formatCategory === 'svg'" class="mode-switch">
              <button
                type="button"
                class="switch-btn"
                :class="{ active: svgView === 'render' }"
                @click="svgView = 'render'"
              >
                图形渲染
              </button>
              <button
                type="button"
                class="switch-btn"
                :class="{ active: svgView === 'source' }"
                @click="svgView = 'source'"
              >
                XML 源码
              </button>
            </div>

            <el-button
              v-if="formatCategory === 'xml' || (formatCategory === 'svg' && svgView === 'source')"
              size="small"
              :type="prettyEnabled ? 'primary' : 'default'"
              plain
              @click="prettyEnabled = !prettyEnabled"
            >
              {{ prettyEnabled ? '恢复原始 XML' : 'XML 自动缩进' }}
            </el-button>

            <el-button
              v-if="formatCategory === 'json'"
              size="small"
              :type="prettyEnabled ? 'primary' : 'default'"
              plain
              @click="prettyEnabled = !prettyEnabled"
            >
              {{ prettyEnabled ? '查看原始 JSON' : 'JSON 格式化' }}
            </el-button>
          </div>
          <span v-if="isTruncatedLines" class="trunc-tip">仅渲染前 {{ MAX_RENDER_LINES }} 行（全文请下载查看）</span>
        </div>

        <div v-if="formatCategory === 'svg' && svgView === 'render' && blobUrl" class="preview-image-wrap">
          <img :src="blobUrl" :alt="fileName" class="preview-image" />
        </div>
        <div
          v-else
          class="code-viewer"
          :class="[useDarkCodeSurface ? 'is-dark-theme' : 'is-light-theme', { 'wrap-on': wrapLines }]"
        >
          <div v-for="item in renderedCodeLines" :key="item.no" class="code-line">
            <span class="line-no tabular-nums">{{ item.no }}</span>
            <span class="line-code" v-html="item.html"></span>
          </div>
        </div>
      </template>

      <!-- 4. Excel / CSV 多工作表表格预览 -->
      <template v-else-if="activeMode === 'excel'">
        <div class="sub-toolbar">
          <div class="sheet-tabs-wrap">
            <button
              v-for="(sh, idx) in excelSheets"
              :key="sh.name + idx"
              type="button"
              class="sheet-tab"
              :class="{ active: activeSheetIndex === idx }"
              @click="activeSheetIndex = idx"
            >
              {{ sh.name || `Sheet${idx + 1}` }}
              <span class="sheet-count tabular-nums">({{ sh.rows.length }}行)</span>
            </button>
          </div>
          <div class="sub-toolbar-right">
            <div v-if="formatCategory === 'csv'" class="mode-switch">
              <button
                type="button"
                class="switch-btn"
                :class="{ active: csvView === 'table' }"
                @click="csvView = 'table'"
              >
                表格视图
              </button>
              <button
                type="button"
                class="switch-btn"
                :class="{ active: csvView === 'raw' }"
                @click="csvView = 'raw'"
              >
                文本源码
              </button>
            </div>
            <span v-if="officeNotice" class="trunc-tip">{{ officeNotice }}</span>
          </div>
        </div>

        <div v-if="formatCategory === 'csv' && csvView === 'raw'" class="code-viewer is-light-theme" :class="{ 'wrap-on': wrapLines }">
          <div v-for="item in renderedCodeLines" :key="item.no" class="code-line">
            <span class="line-no tabular-nums">{{ item.no }}</span>
            <span class="line-code" v-html="item.html"></span>
          </div>
        </div>

        <div v-else-if="activeSheet" class="excel-grid-wrap">
          <div v-if="filteredSheetRows.length === 0" class="empty-inline">该工作表暂无数据或筛选无匹配结果</div>
          <table v-else class="excel-table">
            <thead>
              <tr>
                <th class="excel-corner">#</th>
                <th v-for="colIdx in activeSheetColCount" :key="colIdx" class="excel-col-head tabular-nums">
                  {{ indexToExcelColName(colIdx - 1) }}
                </th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="item in filteredSheetRows"
                :key="item.rowNo"
                :class="{ 'is-header-row': item.rowNo === 1 }"
              >
                <td class="excel-row-no tabular-nums">{{ item.rowNo }}</td>
                <td v-for="colIdx in activeSheetColCount" :key="colIdx" :title="item.cells[colIdx - 1] || ''">
                  <span class="excel-cell-text">{{ item.cells[colIdx - 1] || '' }}</span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </template>

      <!-- 5. Word (.docx / .doc) 文档纸张排版预览 -->
      <template v-else-if="activeMode === 'word'">
        <div class="sub-toolbar">
          <span class="sub-hint">
            {{ officeFormatLabel || 'Word 文档' }} · 共 {{ wordBlocks.length }} 个内容块
            <template v-if="officeParagraphs > 0"> / {{ officeParagraphs }} 段</template>
          </span>
          <span v-if="officeNotice" class="trunc-tip">{{ officeNotice }}</span>
        </div>

        <div class="word-paper-backdrop">
          <div class="word-paper">
            <div v-if="wordBlocks.length === 0" class="empty-inline">文档正文为空</div>
            <template v-for="(blk, idx) in wordBlocks" :key="idx">
              <component
                v-if="blk.type === 'heading'"
                :is="`h${Math.min(Math.max(blk.level || 2, 1), 6)}`"
                class="doc-heading"
                :class="`doc-h${Math.min(Math.max(blk.level || 2, 1), 6)}`"
              >
                <template v-if="blk.runs && blk.runs.length">
                  <span
                    v-for="(r, rIdx) in blk.runs"
                    :key="rIdx"
                    :style="runInlineStyle(r)"
                  >{{ r.text }}</span>
                </template>
                <template v-else>{{ blk.text }}</template>
              </component>

              <div v-else-if="blk.type === 'list_item'" class="doc-list-item">
                <span class="doc-bullet">•</span>
                <span>
                  <template v-if="blk.runs && blk.runs.length">
                    <span
                      v-for="(r, rIdx) in blk.runs"
                      :key="rIdx"
                      :style="runInlineStyle(r)"
                    >{{ r.text }}</span>
                  </template>
                  <template v-else>{{ blk.text }}</template>
                </span>
              </div>

              <div v-else-if="blk.type === 'table' && blk.rows" class="doc-table-wrap">
                <table class="doc-table">
                  <tbody>
                    <tr v-for="(row, rIdx) in blk.rows" :key="rIdx" :class="{ 'is-head': rIdx === 0 }">
                      <td v-for="(cell, cIdx) in row" :key="cIdx">{{ cell }}</td>
                    </tr>
                  </tbody>
                </table>
              </div>

              <p v-else class="doc-paragraph">
                <template v-if="blk.runs && blk.runs.length">
                  <span
                    v-for="(r, rIdx) in blk.runs"
                    :key="rIdx"
                    :style="runInlineStyle(r)"
                  >{{ r.text }}</span>
                </template>
                <template v-else>{{ blk.text }}</template>
              </p>
            </template>
          </div>
        </div>
      </template>

      <!-- 6. 图片预览 -->
      <div v-else-if="activeMode === 'image' && blobUrl" class="preview-image-wrap">
        <img :src="blobUrl" :alt="fileName" class="preview-image" />
      </div>

      <!-- 7. PDF 原生阅读器 -->
      <iframe
        v-else-if="activeMode === 'pdf' && blobUrl"
        :src="blobUrl"
        class="preview-pdf-frame"
        title="PDF 预览"
      />
    </div>

    <template #footer>
      <div class="preview-footer-bar">
        <span class="footer-note">
          {{ textTruncated ? '已截取前 15 万字符做即时预览，下载到本地可查看完整文件内容' : '支持多格式高亮着色、全屏阅读与本地保存' }}
        </span>
        <div class="footer-actions">
          <el-button class="apple-btn" @click="dialogVisible = false">关闭</el-button>
          <el-button
            v-if="showDownload"
            type="primary"
            class="apple-btn primary-btn"
            :loading="downloading"
            @click="emit('download')"
          >
            <AppIcon name="download" :size="13" style="margin-right: 4px;" />
            下载到本地
          </el-button>
        </div>
      </div>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import { ref, computed, watch } from 'vue'
import { ElMessage } from 'element-plus'
import AppIcon from './AppIcon.vue'
import type { OfficeDocBlock, OfficePreviewResult, OfficeSheetData, OfficeTextRun } from '../api'
import {
  classifyLogLevel,
  detectPreviewMeta,
  highlightJsonLine,
  highlightLogLine,
  highlightStructuredTextLine,
  highlightXmlLine,
  indexToExcelColName,
  LogLevelKind,
  parseDelimitedSpreadsheet,
  prettyFormatXml,
  renderMarkdownHtml,
  tryFormatJson
} from '../utils/previewFormatter'

const MAX_RENDER_LINES = 3000

const props = withDefaults(
  defineProps<{
    modelValue: boolean
    title?: string
    fileName?: string
    fileExt?: string
    sizeHuman?: string
    loading?: boolean
    downloading?: boolean
    showDownload?: boolean
    error?: string
    blobUrl?: string
    rawText?: string
    encoding?: string
    textTruncated?: boolean
    officeData?: OfficePreviewResult | null
  }>(),
  {
    title: '',
    fileName: '',
    fileExt: '',
    sizeHuman: '',
    loading: false,
    downloading: false,
    showDownload: true,
    error: '',
    blobUrl: '',
    rawText: '',
    encoding: '',
    textTruncated: false,
    officeData: null
  }
)

const emit = defineEmits<{
  (e: 'update:modelValue', v: boolean): void
  (e: 'download'): void
  (e: 'closed'): void
}>()

const dialogVisible = computed({
  get: () => props.modelValue,
  set: (v: boolean) => emit('update:modelValue', v)
})

const isFullscreen = ref(false)
const searchKeyword = ref('')
const wrapLines = ref(true)
const logLevelFilter = ref<'all' | 'error' | 'warn' | 'info' | 'debug'>('all')
const mdView = ref<'rendered' | 'source'>('rendered')
const svgView = ref<'render' | 'source'>('render')
const csvView = ref<'table' | 'raw'>('table')
const prettyEnabled = ref(true)
const activeSheetIndex = ref(0)

const formatMeta = computed(() => detectPreviewMeta(props.fileName || props.title, props.fileExt))
const formatCategory = computed(() => formatMeta.value.category)

watch(
  () => [props.modelValue, props.fileName, props.officeData],
  () => {
    if (!props.modelValue) return
    searchKeyword.value = ''
    logLevelFilter.value = 'all'
    mdView.value = 'rendered'
    svgView.value = 'render'
    csvView.value = 'table'
    activeSheetIndex.value = 0
    prettyEnabled.value = formatCategory.value === 'json' || formatCategory.value === 'xml'
  }
)

const activeMode = computed<'image' | 'pdf' | 'log' | 'markdown' | 'svg' | 'code' | 'excel' | 'word'>(() => {
  if (props.officeData?.kind === 'excel') return 'excel'
  if (props.officeData?.kind === 'word') return 'word'
  switch (formatCategory.value) {
    case 'image':
      return 'image'
    case 'pdf':
      return 'pdf'
    case 'log':
      return 'log'
    case 'markdown':
      return 'markdown'
    case 'svg':
      return 'svg'
    case 'csv':
    case 'excel':
      return 'excel'
    case 'word':
      return 'word'
    default:
      return 'code'
  }
})

const effectiveFormatLabel = computed(() => props.officeData?.formatLabel || formatMeta.value.label)
const effectiveBadgeClass = computed(() => formatMeta.value.badgeClass)
const encodingLabel = computed(() => {
  if (activeMode.value === 'image' || activeMode.value === 'pdf' || activeMode.value === 'word') return ''
  return props.encoding || ''
})

const headerIconName = computed(() => {
  if (activeMode.value === 'image' || activeMode.value === 'svg') return 'image'
  if (activeMode.value === 'excel') return 'table'
  if (activeMode.value === 'log') return 'activity'
  return 'document'
})

const useDarkCodeSurface = computed(() => {
  if (formatCategory.value === 'txt') return false
  if (formatCategory.value === 'csv' && csvView.value === 'raw') return false
  return true
})

const showCodeControls = computed(() => {
  if (activeMode.value === 'log') return true
  if (activeMode.value === 'code') return true
  if (activeMode.value === 'markdown' && mdView.value === 'source') return true
  if (activeMode.value === 'svg' && svgView.value === 'source') return true
  if (activeMode.value === 'excel' && formatCategory.value === 'csv' && csvView.value === 'raw') return true
  return false
})

const showSearchInput = computed(() => {
  if (props.error) return false
  if (activeMode.value === 'image' || activeMode.value === 'pdf' || activeMode.value === 'word') return false
  if (activeMode.value === 'svg' && svgView.value === 'render') return false
  if (activeMode.value === 'markdown' && mdView.value === 'rendered') return false
  return true
})

const hasCodeSubToolbar = computed(() => {
  return (
    formatCategory.value === 'svg' ||
    formatCategory.value === 'xml' ||
    formatCategory.value === 'json' ||
    isTruncatedLines.value
  )
})

const displayText = computed(() => {
  const base = props.rawText || ''
  if (!base) return ''
  if (prettyEnabled.value && formatCategory.value === 'json') {
    return tryFormatJson(base) || base
  }
  if (prettyEnabled.value && (formatCategory.value === 'xml' || formatCategory.value === 'svg')) {
    return base.length <= 250000 ? prettyFormatXml(base) : base
  }
  return base
})

const allLines = computed(() => {
  if (!displayText.value) return []
  return displayText.value.replace(/\r\n/g, '\n').split('\n')
})

const lineCount = computed(() => allLines.value.length)
const isTruncatedLines = computed(() => allLines.value.length > MAX_RENDER_LINES)

// 1. LOG 处理与级别统计
const parsedLogEntries = computed(() => {
  const lines = allLines.value.slice(0, MAX_RENDER_LINES)
  return lines.map((raw, idx) => ({
    no: idx + 1,
    raw,
    level: classifyLogLevel(raw) as LogLevelKind
  }))
})

const logStats = computed(() => {
  let error = 0
  let warn = 0
  let info = 0
  let debug = 0
  for (const item of parsedLogEntries.value) {
    if (item.level === 'error') error++
    else if (item.level === 'warn') warn++
    else if (item.level === 'info') info++
    else if (item.level === 'debug') debug++
  }
  return { total: parsedLogEntries.value.length, error, warn, info, debug }
})

const filteredLogLines = computed(() => {
  const kw = searchKeyword.value.trim().toLowerCase()
  const filter = logLevelFilter.value
  return parsedLogEntries.value
    .filter(item => {
      if (filter !== 'all' && item.level !== filter) return false
      if (kw && !item.raw.toLowerCase().includes(kw)) return false
      return true
    })
    .map(item => ({
      ...item,
      html: highlightLogLine(item.raw, searchKeyword.value)
    }))
})

// 2. Markdown 渲染
const renderedMarkdownHtml = computed(() => {
  return renderMarkdownHtml(props.rawText || '')
})

// 3. 通用代码/XML/JSON/YAML/TXT 着色行
const renderedCodeLines = computed(() => {
  const lines = allLines.value.slice(0, MAX_RENDER_LINES)
  const kw = searchKeyword.value.trim().toLowerCase()
  const cat = formatCategory.value
  return lines
    .map((raw, idx) => ({ no: idx + 1, raw }))
    .filter(item => (!kw ? true : item.raw.toLowerCase().includes(kw)))
    .map(item => {
      let html = ''
      if (cat === 'xml' || cat === 'svg') {
        html = highlightXmlLine(item.raw, searchKeyword.value)
      } else if (cat === 'json') {
        html = highlightJsonLine(item.raw, searchKeyword.value)
      } else {
        html = highlightStructuredTextLine(item.raw, cat, searchKeyword.value)
      }
      return {
        no: item.no,
        html: html || '&nbsp;'
      }
    })
})

// 4. Excel / CSV 多表数据
const excelSheets = computed<OfficeSheetData[]>(() => {
  if (props.officeData?.kind === 'excel' && props.officeData.sheets) {
    return props.officeData.sheets
  }
  if (formatCategory.value === 'csv' && props.rawText) {
    const ext = (props.fileExt || '').toLowerCase()
    return [parseDelimitedSpreadsheet(props.rawText, ext === '.tsv' ? '\t' : undefined)]
  }
  return []
})

const activeSheet = computed<OfficeSheetData | null>(() => {
  if (excelSheets.value.length === 0) return null
  return excelSheets.value[activeSheetIndex.value] || excelSheets.value[0]
})

const activeSheetColCount = computed(() => {
  if (!activeSheet.value) return 0
  let maxCols = activeSheet.value.totalCols || 0
  for (const r of activeSheet.value.rows) {
    if (r.length > maxCols) maxCols = r.length
  }
  return Math.max(maxCols, 1)
})

const filteredSheetRows = computed(() => {
  if (!activeSheet.value) return []
  const kw = searchKeyword.value.trim().toLowerCase()
  return activeSheet.value.rows
    .map((cells, idx) => ({ rowNo: idx + 1, cells }))
    .filter(item => {
      if (!kw) return true
      return item.cells.some(c => (c || '').toLowerCase().includes(kw))
    })
})

// 5. Word 文档结构
const wordBlocks = computed<OfficeDocBlock[]>(() => props.officeData?.blocks || [])
const officeParagraphs = computed(() => props.officeData?.paragraphs || 0)
const officeFormatLabel = computed(() => props.officeData?.formatLabel || '')
const officeNotice = computed(() => props.officeData?.notice || (activeSheet.value?.truncated ? '工作表较大，已截断部分行列显示' : ''))

const runInlineStyle = (r: OfficeTextRun) => {
  const style: Record<string, string> = {}
  if (r.bold) style.fontWeight = '700'
  if (r.italic) style.fontStyle = 'italic'
  const decors: string[] = []
  if (r.underline) decors.push('underline')
  if (r.strike) decors.push('line-through')
  if (decors.length > 0) style.textDecoration = decors.join(' ')
  if (r.color) style.color = r.color
  return style
}

const canCopyText = computed(() => {
  if (props.error || props.loading) return false
  if (activeMode.value === 'word') return wordBlocks.value.length > 0
  return Boolean(displayText.value)
})

const copyPreviewContent = async () => {
  let textToCopy = displayText.value
  if (activeMode.value === 'word') {
    textToCopy = wordBlocks.value
      .map(b => (b.type === 'table' && b.rows ? b.rows.map(r => r.join('\t')).join('\n') : b.text || ''))
      .filter(Boolean)
      .join('\n\n')
  }
  if (!textToCopy) return
  try {
    await navigator.clipboard.writeText(textToCopy)
    ElMessage.success('已复制预览内容到剪贴板')
  } catch {
    ElMessage.warning('复制失败，请手动选中复制')
  }
}

const handleClosed = () => {
  isFullscreen.value = false
  emit('closed')
}
</script>

<style scoped>
.preview-modal-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
  padding-right: 26px;
}

.header-meta-left {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
  flex-wrap: wrap;
}

.header-fmt-icon {
  color: var(--accent-primary);
}

.header-file-name {
  font-size: 14px;
  font-weight: 600;
  color: var(--ink-primary);
  max-width: 380px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.format-badge {
  font-size: 11px;
  font-weight: 600;
  padding: 2px 8px;
  border-radius: 6px;
  flex-shrink: 0;
}

.fmt-log {
  background: rgba(14, 165, 233, 0.14);
  color: #0284c7;
}
.fmt-md {
  background: rgba(99, 102, 241, 0.14);
  color: #4f46e5;
}
.fmt-xml {
  background: rgba(245, 158, 11, 0.15);
  color: #b45309;
}
.fmt-json,
.fmt-yaml,
.fmt-conf,
.fmt-shell,
.fmt-sql {
  background: rgba(168, 85, 247, 0.13);
  color: #7e22ce;
}
.fmt-excel {
  background: rgba(16, 185, 129, 0.15);
  color: #047857;
}
.fmt-word {
  background: rgba(37, 99, 235, 0.14);
  color: #1d4ed8;
}
.fmt-pdf {
  background: rgba(239, 68, 68, 0.14);
  color: #dc2626;
}
.fmt-txt,
.fmt-img {
  background: var(--bg-subtle);
  color: var(--ink-secondary);
}

.meta-chip {
  font-size: 11.5px;
  color: var(--ink-muted);
  background: var(--bg-subtle);
  padding: 2px 7px;
  border-radius: 5px;
}

.header-meta-right {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.preview-stage {
  display: flex;
  flex-direction: column;
  height: 70vh;
  min-height: 440px;
  border: 1px solid var(--border-hairline);
  border-radius: var(--radius-md);
  overflow: hidden;
  background: var(--bg-surface);
}

.preview-stage.fullscreen {
  height: calc(100vh - 150px);
}

.sub-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
  padding: 8px 12px;
  background: var(--bg-subtle);
  border-bottom: 1px solid var(--border-hairline);
  flex-shrink: 0;
}

.sub-toolbar.is-dark {
  background: #1a2232;
  border-bottom-color: #283247;
  color: #cbd5e1;
}

.sub-toolbar-left,
.sub-toolbar-right {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.sub-hint {
  font-size: 12px;
  color: var(--ink-muted);
}

.trunc-tip {
  font-size: 11.5px;
  color: #d97706;
}

.level-filter-pills {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.lvl-pill {
  border: 1px solid rgba(148, 163, 184, 0.28);
  background: rgba(255, 255, 255, 0.06);
  color: #cbd5e1;
  font-size: 11.5px;
  font-weight: 600;
  padding: 3px 9px;
  border-radius: 999px;
  cursor: pointer;
  transition: all 0.14s ease;
}

.lvl-pill:hover {
  background: rgba(255, 255, 255, 0.12);
}

.lvl-pill.active {
  background: #3b82f6;
  border-color: #3b82f6;
  color: #ffffff;
}

.lvl-pill.pill-err.active {
  background: #ef4444;
  border-color: #ef4444;
}

.lvl-pill.pill-warn.active {
  background: #f59e0b;
  border-color: #f59e0b;
  color: #111827;
}

.lvl-pill.pill-info.active {
  background: #0ea5e9;
  border-color: #0ea5e9;
}

.lvl-pill.pill-dbg.active {
  background: #8b5cf6;
  border-color: #8b5cf6;
}

.mode-switch {
  display: inline-flex;
  padding: 2px;
  border-radius: 7px;
  background: var(--bg-surface);
  border: 1px solid var(--border-hairline);
}

.switch-btn {
  border: none;
  background: transparent;
  color: var(--ink-secondary);
  font-size: 12px;
  font-weight: 500;
  padding: 4px 10px;
  border-radius: 5px;
  cursor: pointer;
}

.switch-btn.active {
  background: var(--accent-primary);
  color: #ffffff;
  font-weight: 600;
}

/* 代码 & 日志行区 */
.code-viewer {
  flex: 1;
  overflow: auto;
  padding: 8px 0;
  font-family: 'SF Mono', Menlo, Monaco, Consolas, 'Courier New', monospace;
  font-size: 12.5px;
  line-height: 1.62;
}

.code-viewer.is-dark-theme {
  background: #111722;
  color: #e2e8f0;
}

.code-viewer.is-light-theme {
  background: var(--bg-surface);
  color: var(--ink-primary);
}

.code-line {
  display: flex;
  align-items: flex-start;
  padding: 1px 14px 1px 0;
  min-width: max-content;
}

.code-viewer.wrap-on .code-line {
  min-width: 0;
}

.code-viewer.is-dark-theme .code-line:hover {
  background: rgba(148, 163, 184, 0.08);
}

.code-viewer.is-light-theme .code-line:hover {
  background: rgba(15, 23, 42, 0.035);
}

.code-line.log-row-error {
  background: rgba(239, 68, 68, 0.12);
}

.code-line.log-row-warn {
  background: rgba(245, 158, 11, 0.09);
}

.line-no {
  width: 54px;
  padding-right: 12px;
  text-align: right;
  user-select: none;
  flex-shrink: 0;
  font-size: 11.5px;
  opacity: 0.45;
}

.line-code {
  flex: 1;
  white-space: pre;
}

.code-viewer.wrap-on .line-code {
  white-space: pre-wrap;
  word-break: break-word;
}

/* 暗色主题词法 Token 配色 */
.is-dark-theme :deep(.tok-time) { color: #94a3b8; }
.is-dark-theme :deep(.tok-class) { color: #5eead4; }
.is-dark-theme :deep(.tok-lvl-err) {
  color: #fecaca;
  background: rgba(239, 68, 68, 0.34);
  padding: 0 5px;
  border-radius: 4px;
  font-weight: 700;
}
.is-dark-theme :deep(.tok-lvl-warn) {
  color: #fde68a;
  background: rgba(245, 158, 11, 0.28);
  padding: 0 5px;
  border-radius: 4px;
  font-weight: 700;
}
.is-dark-theme :deep(.tok-lvl-info) {
  color: #7dd3fc;
  background: rgba(14, 165, 233, 0.24);
  padding: 0 5px;
  border-radius: 4px;
  font-weight: 700;
}
.is-dark-theme :deep(.tok-lvl-dbg) {
  color: #c4b5fd;
  background: rgba(139, 92, 246, 0.22);
  padding: 0 5px;
  border-radius: 4px;
  font-weight: 600;
}
.is-dark-theme :deep(.tok-bracket) { color: #93c5fd; }
.is-dark-theme :deep(.tok-stack) { color: #fca5a5; opacity: 0.9; }
.is-dark-theme :deep(.tok-url) { color: #38bdf8; text-decoration: underline; }
.is-dark-theme :deep(.tok-str) { color: #86efac; }
.is-dark-theme :deep(.tok-key) { color: #7dd3fc; font-weight: 600; }
.is-dark-theme :deep(.tok-attr) { color: #c4b5fd; }
.is-dark-theme :deep(.tok-tag) { color: #60a5fa; font-weight: 600; }
.is-dark-theme :deep(.tok-pi) { color: #f472b6; }
.is-dark-theme :deep(.tok-cdata) { color: #fcd34d; }
.is-dark-theme :deep(.tok-kw) { color: #c084fc; font-weight: 600; }
.is-dark-theme :deep(.tok-num) { color: #fdba74; }
.is-dark-theme :deep(.tok-var) { color: #f9a8d4; }
.is-dark-theme :deep(.tok-comment) { color: #64748b; font-style: italic; }
.is-dark-theme :deep(.tok-section) { color: #38bdf8; font-weight: 700; }
.is-dark-theme :deep(.tok-punct) { color: #94a3b8; }

/* 浅色/自适应阅读主题（如 TXT / CSV源码）Token 配色 */
.is-light-theme :deep(.tok-time) { color: #0284c7; }
.is-light-theme :deep(.tok-bracket) { color: #4f46e5; font-weight: 600; }
.is-light-theme :deep(.tok-url) { color: #0284c7; text-decoration: underline; }
.is-light-theme :deep(.tok-str) { color: #15803d; }
.is-light-theme :deep(.tok-key) { color: #1d4ed8; font-weight: 600; }
.is-light-theme :deep(.tok-kw) { color: #7e22ce; font-weight: 600; }
.is-light-theme :deep(.tok-num) { color: #c2410c; }
.is-light-theme :deep(.tok-var) { color: #be185d; }
.is-light-theme :deep(.tok-comment) { color: #64748b; font-style: italic; }
.is-light-theme :deep(.tok-section) { color: #0f766e; font-weight: 700; }
.is-light-theme :deep(.tok-punct) { color: #64748b; }

:global(html.dark) .is-light-theme :deep(.tok-time) { color: #38bdf8; }
:global(html.dark) .is-light-theme :deep(.tok-bracket) { color: #93c5fd; }
:global(html.dark) .is-light-theme :deep(.tok-url) { color: #38bdf8; }
:global(html.dark) .is-light-theme :deep(.tok-str) { color: #86efac; }
:global(html.dark) .is-light-theme :deep(.tok-key) { color: #7dd3fc; }
:global(html.dark) .is-light-theme :deep(.tok-kw) { color: #c4b5fd; }
:global(html.dark) .is-light-theme :deep(.tok-num) { color: #fdba74; }
:global(html.dark) .is-light-theme :deep(.tok-var) { color: #f9a8d4; }
:global(html.dark) .is-light-theme :deep(.tok-comment) { color: #94a3b8; }
:global(html.dark) .is-light-theme :deep(.tok-section) { color: #5eead4; }
:global(html.dark) .is-light-theme :deep(.tok-punct) { color: #94a3b8; }

:deep(.preview-mark) {
  background: #fde047;
  color: #111827;
  padding: 0 2px;
  border-radius: 2px;
}

/* Markdown 排版视窗 */
.markdown-paper {
  flex: 1;
  overflow: auto;
  padding: 24px 32px;
  background: var(--bg-surface);
}

.markdown-body {
  max-width: 900px;
  margin: 0 auto;
  color: var(--ink-primary);
  font-size: 14px;
  line-height: 1.72;
}

.markdown-body :deep(.md-h) {
  margin: 18px 0 10px;
  font-weight: 700;
  color: var(--ink-primary);
}
.markdown-body :deep(.md-h1) { font-size: 24px; padding-bottom: 6px; border-bottom: 1px solid var(--border-hairline); }
.markdown-body :deep(.md-h2) { font-size: 20px; padding-bottom: 5px; border-bottom: 1px solid var(--border-hairline); }
.markdown-body :deep(.md-h3) { font-size: 17px; }
.markdown-body :deep(.md-p) { margin: 8px 0; }
.markdown-body :deep(.md-ul),
.markdown-body :deep(.md-ol) { padding-left: 22px; margin: 8px 0; }
.markdown-body :deep(.md-task-li) { list-style: none; display: flex; align-items: center; gap: 8px; margin-left: -18px; }
.markdown-body :deep(.md-task-box) {
  width: 15px;
  height: 15px;
  border-radius: 4px;
  border: 1.5px solid var(--border-strong);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  font-size: 11px;
}
.markdown-body :deep(.md-task-box.checked) {
  background: var(--accent-primary);
  border-color: var(--accent-primary);
  color: #ffffff;
}
.markdown-body :deep(.md-quote) {
  margin: 10px 0;
  padding: 8px 14px;
  border-left: 4px solid var(--accent-primary);
  background: var(--bg-subtle);
  color: var(--ink-secondary);
  border-radius: 0 6px 6px 0;
}
.markdown-body :deep(.md-inline-code) {
  background: var(--bg-subtle);
  color: #e11d48;
  padding: 1px 6px;
  border-radius: 4px;
  font-family: 'SF Mono', Menlo, Consolas, monospace;
  font-size: 12.5px;
}
:global(html.dark) .markdown-body :deep(.md-inline-code) {
  color: #f472b6;
}
.markdown-body :deep(.md-code-wrap) {
  margin: 12px 0;
  border-radius: 8px;
  overflow: hidden;
  background: #0f172a;
}
.markdown-body :deep(.md-code-lang) {
  padding: 4px 12px;
  font-size: 11px;
  color: #94a3b8;
  background: #1e293b;
  text-transform: uppercase;
}
.markdown-body :deep(.md-code-block) {
  margin: 0;
  padding: 12px 14px;
  overflow-x: auto;
  color: #e2e8f0;
  font-family: 'SF Mono', Menlo, Consolas, monospace;
  font-size: 12.5px;
  line-height: 1.55;
}
.markdown-body :deep(.md-table-scroll) {
  overflow-x: auto;
  margin: 12px 0;
}
.markdown-body :deep(.md-table) {
  width: 100%;
  border-collapse: collapse;
  font-size: 13px;
}
.markdown-body :deep(.md-table th),
.markdown-body :deep(.md-table td) {
  border: 1px solid var(--border-strong);
  padding: 7px 11px;
  text-align: left;
}
.markdown-body :deep(.md-table th) {
  background: var(--bg-subtle);
  font-weight: 600;
}
.markdown-body :deep(.md-hr) {
  border: none;
  border-top: 1px solid var(--border-hairline);
  margin: 18px 0;
}
.markdown-body :deep(a) {
  color: var(--accent-primary);
  text-decoration: none;
}
.markdown-body :deep(a:hover) {
  text-decoration: underline;
}

/* Excel Sheet 多工作表预览 */
.sheet-tabs-wrap {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.sheet-tab {
  border: 1px solid var(--border-hairline);
  background: var(--bg-surface);
  color: var(--ink-secondary);
  font-size: 12px;
  padding: 4px 10px;
  border-radius: 6px;
  cursor: pointer;
}

.sheet-tab.active {
  background: rgba(16, 185, 129, 0.14);
  border-color: #10b981;
  color: #047857;
  font-weight: 600;
}

.sheet-count {
  font-size: 11px;
  opacity: 0.75;
}

.excel-grid-wrap {
  flex: 1;
  overflow: auto;
  background: var(--bg-surface);
}

.excel-table {
  border-collapse: separate;
  border-spacing: 0;
  width: max-content;
  min-width: 100%;
  font-size: 12.5px;
  color: var(--ink-primary);
}

.excel-table th,
.excel-table td {
  border-right: 1px solid var(--border-hairline);
  border-bottom: 1px solid var(--border-hairline);
  padding: 6px 10px;
  max-width: 340px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.excel-table thead th {
  position: sticky;
  top: 0;
  z-index: 3;
  background: var(--bg-subtle);
  color: var(--ink-secondary);
  font-weight: 600;
  text-align: center;
}

.excel-corner {
  left: 0;
  z-index: 4 !important;
  width: 48px;
}

.excel-row-no {
  position: sticky;
  left: 0;
  z-index: 2;
  background: var(--bg-subtle);
  color: var(--ink-muted);
  text-align: center;
  width: 48px;
  font-size: 11.5px;
}

.excel-table tbody tr.is-header-row td:not(.excel-row-no) {
  background: rgba(16, 185, 129, 0.08);
  font-weight: 600;
  color: var(--ink-primary);
}

.excel-table tbody tr:hover td:not(.excel-row-no) {
  background: var(--accent-primary-soft);
}

/* Word 纸张排版预览 */
.word-paper-backdrop {
  flex: 1;
  overflow: auto;
  background: var(--bg-subtle);
  padding: 24px;
}

.word-paper {
  max-width: 860px;
  margin: 0 auto;
  background: var(--bg-surface);
  border: 1px solid var(--border-hairline);
  border-radius: 10px;
  padding: 32px 40px;
  box-shadow: var(--shadow-card);
  color: var(--ink-primary);
  line-height: 1.75;
}

.doc-heading {
  margin: 18px 0 10px;
  color: var(--ink-primary);
  font-weight: 700;
}
.doc-h1 { font-size: 22px; border-bottom: 1px solid var(--border-hairline); padding-bottom: 6px; }
.doc-h2 { font-size: 18px; }
.doc-h3 { font-size: 15.5px; }

.doc-paragraph {
  margin: 8px 0;
  font-size: 14px;
  white-space: pre-wrap;
}

.doc-list-item {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  margin: 5px 0 5px 12px;
  font-size: 14px;
}

.doc-bullet {
  color: var(--accent-primary);
  font-weight: 700;
}

.doc-table-wrap {
  overflow-x: auto;
  margin: 14px 0;
}

.doc-table {
  width: 100%;
  border-collapse: collapse;
  font-size: 13px;
}

.doc-table td {
  border: 1px solid var(--border-strong);
  padding: 7px 10px;
  white-space: pre-wrap;
}

.doc-table tr.is-head td {
  background: var(--bg-subtle);
  font-weight: 600;
}

/* 图片 & PDF & 错误态 */
.preview-image-wrap {
  flex: 1;
  display: flex;
  justify-content: center;
  align-items: center;
  padding: 20px;
  overflow: auto;
  background: repeating-conic-gradient(var(--bg-surface) 0% 25%, var(--bg-subtle) 0% 50%) 50% / 20px 20px;
}

.preview-image {
  max-width: 100%;
  max-height: 100%;
  object-fit: contain;
  border-radius: 6px;
  box-shadow: 0 4px 16px rgba(15, 23, 42, 0.12);
}

.preview-pdf-frame {
  flex: 1;
  width: 100%;
  height: 100%;
  border: none;
  background: #525659;
}

.preview-state-box {
  flex: 1;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 10px;
  padding: 36px;
  text-align: center;
  color: var(--ink-secondary);
}

.preview-state-box.is-error {
  color: var(--status-danger, #dc2626);
}

.state-title {
  font-size: 15px;
  font-weight: 600;
}

.state-desc {
  font-size: 13px;
  color: var(--ink-secondary);
  max-width: 520px;
}

.empty-inline {
  padding: 36px;
  text-align: center;
  color: #64748b;
  font-size: 13px;
}

.preview-footer-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}

.footer-note {
  font-size: 12px;
  color: var(--ink-muted);
}

.footer-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}
</style>
