import type { OfficePreviewResult, OfficeSheetData } from '../api'
import { parseOfficePreviewBlob } from '../api'

export type PreviewCategory =
  | 'image'
  | 'pdf'
  | 'log'
  | 'markdown'
  | 'xml'
  | 'svg'
  | 'json'
  | 'yaml'
  | 'config'
  | 'shell'
  | 'sql'
  | 'csv'
  | 'excel'
  | 'word'
  | 'txt'

export type LogLevelKind = 'error' | 'warn' | 'info' | 'debug' | 'normal'

export interface PreviewFormatMeta {
  category: PreviewCategory
  label: string
  badgeClass: string
  isDarkSurface: boolean
}

export const PREVIEW_IMAGE_EXTS = new Set(['.jpg', '.jpeg', '.png', '.gif', '.webp', '.svg', '.bmp', '.ico'])
export const PREVIEW_PDF_EXTS = new Set(['.pdf'])
export const PREVIEW_EXCEL_EXTS = new Set(['.xlsx', '.xls'])
export const PREVIEW_WORD_EXTS = new Set(['.docx', '.doc'])
export const PREVIEW_TEXT_EXTS = new Set([
  '.txt',
  '.text',
  '.log',
  '.md',
  '.markdown',
  '.xml',
  '.xsd',
  '.pom',
  '.xhtml',
  '.html',
  '.htm',
  '.json',
  '.yml',
  '.yaml',
  '.csv',
  '.tsv',
  '.conf',
  '.ini',
  '.properties',
  '.sh',
  '.bash',
  '.zsh',
  '.env',
  '.sql',
  '.toml'
])

export function resolveFileExt(fileName: string, explicitExt?: string): string {
  const raw = (explicitExt || '').trim().toLowerCase()
  if (raw) return raw.startsWith('.') ? raw : `.${raw}`
  const name = (fileName || '').trim().toLowerCase()
  const idx = name.lastIndexOf('.')
  return idx >= 0 ? name.slice(idx) : ''
}

export function isPreviewableExtension(fileName: string, explicitExt?: string): boolean {
  const ext = resolveFileExt(fileName, explicitExt)
  return (
    PREVIEW_IMAGE_EXTS.has(ext) ||
    PREVIEW_PDF_EXTS.has(ext) ||
    PREVIEW_EXCEL_EXTS.has(ext) ||
    PREVIEW_WORD_EXTS.has(ext) ||
    PREVIEW_TEXT_EXTS.has(ext)
  )
}

export function detectPreviewMeta(fileName: string, explicitExt?: string): PreviewFormatMeta {
  const ext = resolveFileExt(fileName, explicitExt)
  switch (ext) {
    case '.log':
      return { category: 'log', label: 'LOG 日志', badgeClass: 'fmt-log', isDarkSurface: true }
    case '.md':
    case '.markdown':
      return { category: 'markdown', label: 'Markdown', badgeClass: 'fmt-md', isDarkSurface: false }
    case '.svg':
      return { category: 'svg', label: 'SVG / XML', badgeClass: 'fmt-xml', isDarkSurface: false }
    case '.xml':
    case '.xsd':
    case '.pom':
    case '.xhtml':
    case '.html':
    case '.htm':
      return { category: 'xml', label: `${ext.slice(1).toUpperCase()} 标签文档`, badgeClass: 'fmt-xml', isDarkSurface: true }
    case '.json':
      return { category: 'json', label: 'JSON 数据', badgeClass: 'fmt-json', isDarkSurface: true }
    case '.yml':
    case '.yaml':
      return { category: 'yaml', label: 'YAML 配置', badgeClass: 'fmt-yaml', isDarkSurface: true }
    case '.conf':
    case '.ini':
    case '.properties':
    case '.env':
    case '.toml':
      return { category: 'config', label: `${ext.slice(1).toUpperCase()} 配置`, badgeClass: 'fmt-conf', isDarkSurface: true }
    case '.sh':
    case '.bash':
    case '.zsh':
      return { category: 'shell', label: 'Shell 脚本', badgeClass: 'fmt-shell', isDarkSurface: true }
    case '.sql':
      return { category: 'sql', label: 'SQL 脚本', badgeClass: 'fmt-sql', isDarkSurface: true }
    case '.csv':
    case '.tsv':
      return { category: 'csv', label: `${ext.slice(1).toUpperCase()} 表格`, badgeClass: 'fmt-excel', isDarkSurface: false }
    case '.xlsx':
    case '.xls':
      return { category: 'excel', label: `Excel (${ext})`, badgeClass: 'fmt-excel', isDarkSurface: false }
    case '.docx':
    case '.doc':
      return { category: 'word', label: `Word (${ext})`, badgeClass: 'fmt-word', isDarkSurface: false }
    case '.pdf':
      return { category: 'pdf', label: 'PDF 文档', badgeClass: 'fmt-pdf', isDarkSurface: false }
    case '.jpg':
    case '.jpeg':
    case '.png':
    case '.gif':
    case '.webp':
    case '.bmp':
    case '.ico':
      return { category: 'image', label: '图片预览', badgeClass: 'fmt-img', isDarkSurface: false }
    default:
      return { category: 'txt', label: ext === '.txt' || ext === '.text' ? 'TXT 文本' : '纯文本', badgeClass: 'fmt-txt', isDarkSurface: false }
  }
}

export async function decodeBlobTextSmart(blob: Blob): Promise<{ text: string; encoding: string }> {
  const buf = await blob.arrayBuffer()
  const bytes = new Uint8Array(buf)
  if (bytes.length >= 2 && bytes[0] === 0xff && bytes[1] === 0xfe) {
    return { text: new TextDecoder('utf-16le').decode(bytes.subarray(2)), encoding: 'UTF-16LE' }
  }
  if (bytes.length >= 2 && bytes[0] === 0xfe && bytes[1] === 0xff) {
    return { text: new TextDecoder('utf-16be').decode(bytes.subarray(2)), encoding: 'UTF-16BE' }
  }
  try {
    const utf8 = new TextDecoder('utf-8', { fatal: true }).decode(bytes)
    return { text: utf8.replace(/^\uFEFF/, ''), encoding: 'UTF-8' }
  } catch {
    try {
      const gbk = new TextDecoder('gb18030', { fatal: false }).decode(bytes)
      return { text: gbk.replace(/^\uFEFF/, ''), encoding: 'GB18030/GBK' }
    } catch {
      return { text: new TextDecoder('utf-8', { fatal: false }).decode(bytes), encoding: 'UTF-8 (容错)' }
    }
  }
}

export function escapeHtml(str: string): string {
  return str
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#039;')
}

function applyKeywordHighlight(escapedHtml: string, searchKw?: string): string {
  const kw = (searchKw || '').trim()
  if (!kw) return escapedHtml
  const escapedRe = escapeHtml(kw).replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
  if (!escapedRe) return escapedHtml
  // 仅在标签文本节点高亮，避免破坏已包裹的 <span class="..."> 属性
  return escapedHtml.replace(/(<[^>]+>)|([^<]+)/g, (full, tag, text) => {
    if (tag) return tag
    if (!text) return full
    return text.replace(new RegExp(`(${escapedRe})`, 'gi'), '<mark class="preview-mark">$1</mark>')
  })
}

export function classifyLogLevel(line: string): LogLevelKind {
  if (/^\s*(?:at\s+|Caused by:|\.{3}\s+\d+\s+more)/.test(line)) {
    return 'error'
  }
  if (/\b(ERROR|FATAL|SEVERE|CRITICAL|Exception)\b/i.test(line)) return 'error'
  if (/\b(WARN|WARNING)\b/i.test(line)) return 'warn'
  if (/\bINFO\b/i.test(line)) return 'info'
  if (/\b(DEBUG|TRACE)\b/i.test(line)) return 'debug'
  return 'normal'
}

// 单遍正则词法着色工具，避免多次 replace 误命中 <span class="...">
function tokenizeLine(raw: string, pattern: RegExp, renderMatch: (m: RegExpExecArray) => string): string {
  let out = ''
  let lastIdx = 0
  let m: RegExpExecArray | null
  pattern.lastIndex = 0
  while ((m = pattern.exec(raw)) !== null) {
    if (m.index > lastIdx) {
      out += escapeHtml(raw.slice(lastIdx, m.index))
    }
    if (m[0].length === 0) {
      pattern.lastIndex++
      continue
    }
    out += renderMatch(m)
    lastIdx = pattern.lastIndex
  }
  if (lastIdx < raw.length) {
    out += escapeHtml(raw.slice(lastIdx))
  }
  return out
}

const LOG_TOKEN_RE =
  /(\[?\b\d{4}[-/.]\d{2}[-/.]\d{2}[T\s]\d{2}:\d{2}:\d{2}(?:[.,]\d+)?(?:Z|[+-]\d{2}:?\d{2})?\]?)|(\b(?:ERROR|FATAL|SEVERE|CRITICAL|WARN|WARNING|INFO|DEBUG|TRACE)\b)|(\[[^\]\r\n]{1,64}\])|(\b(?:[a-z][a-z0-9_]*\.){2,}[A-Z][A-Za-z0-9_$]*\b)|(https?:\/\/[^\s"'<>]+)|("(?:\\.|[^"\\\r\n])*"|'(?:\\.|[^'\\\r\n])*')|(\b[A-Za-z_][A-Za-z0-9_.-]{1,36}=)|(\b\d{1,3}(?:\.\d{1,3}){3}(?::\d+)?\b)|(\b(?:GET|POST|PUT|DELETE|PATCH|HEAD|OPTIONS)\b|\b[45]\d{2}\b|\b20\d\b)/g

export function highlightLogLine(raw: string, searchKw?: string): string {
  if (/^\s*(?:at\s+|Caused by:|\.{3}\s+\d+\s+more)/.test(raw)) {
    return applyKeywordHighlight(`<span class="tok-stack">${escapeHtml(raw)}</span>`, searchKw)
  }
  const html = tokenizeLine(raw, LOG_TOKEN_RE, (m) => {
    const [full, ts, lvl, bracket, pkgClass, url, str, kv, ip, http] = m
    const esc = escapeHtml(full)
    if (ts) return `<span class="tok-time">${esc}</span>`
    if (lvl) {
      const up = lvl.toUpperCase()
      if (up === 'ERROR' || up === 'FATAL' || up === 'SEVERE' || up === 'CRITICAL') {
        return `<span class="tok-lvl-err">${esc}</span>`
      }
      if (up === 'WARN' || up === 'WARNING') {
        return `<span class="tok-lvl-warn">${esc}</span>`
      }
      if (up === 'INFO') {
        return `<span class="tok-lvl-info">${esc}</span>`
      }
      return `<span class="tok-lvl-dbg">${esc}</span>`
    }
    if (bracket) return `<span class="tok-bracket">${esc}</span>`
    if (pkgClass) return `<span class="tok-class">${esc}</span>`
    if (url) return `<span class="tok-url">${esc}</span>`
    if (str) return `<span class="tok-str">${esc}</span>`
    if (kv) return `<span class="tok-key">${esc}</span>`
    if (ip) return `<span class="tok-num">${esc}</span>`
    if (http) {
      if (/^[5]/.test(http)) return `<span class="tok-lvl-err">${esc}</span>`
      if (/^[4]/.test(http)) return `<span class="tok-lvl-warn">${esc}</span>`
      if (/^20/.test(http)) return `<span class="tok-str">${esc}</span>`
      return `<span class="tok-kw">${esc}</span>`
    }
    return esc
  })
  return applyKeywordHighlight(html, searchKw)
}

const XML_ATTR_RE = /([\w:-]+)(\s*=\s*)("[^"]*"|'[^']*')/g
const XML_TOKEN_RE = /(<!--[\s\S]*?-->)|(<!\[CDATA\[[\s\S]*?\]\]>)|(<\?[\s\S]*?\?>)|(<\/?[\w:-]+(?:\s+[\w:-]+(?:\s*=\s*(?:"[^"]*"|'[^']*'))?)*\s*\/?>)/g

function renderXmlTagHtml(tagText: string): string {
  const m = tagText.match(/^(<\/?)([\w:-]+)([\s\S]*?)(\s*\/?>)$/)
  if (!m) return `<span class="tok-tag">${escapeHtml(tagText)}</span>`
  const [, open, name, attrs, close] = m
  const attrsHtml = attrs
    ? tokenizeLine(attrs, XML_ATTR_RE, (am) => {
        const [, attrName, eq, attrVal] = am
        return `<span class="tok-attr">${escapeHtml(attrName)}</span><span class="tok-punct">${escapeHtml(eq)}</span><span class="tok-str">${escapeHtml(attrVal)}</span>`
      })
    : ''
  return `<span class="tok-punct">${escapeHtml(open)}</span><span class="tok-tag">${escapeHtml(name)}</span>${attrsHtml}<span class="tok-punct">${escapeHtml(close)}</span>`
}

export function highlightXmlLine(raw: string, searchKw?: string): string {
  const html = tokenizeLine(raw, XML_TOKEN_RE, (m) => {
    const [full, comment, cdata, pi, tag] = m
    if (comment) return `<span class="tok-comment">${escapeHtml(full)}</span>`
    if (cdata) return `<span class="tok-cdata">${escapeHtml(full)}</span>`
    if (pi) return `<span class="tok-pi">${escapeHtml(full)}</span>`
    if (tag) return renderXmlTagHtml(full)
    return escapeHtml(full)
  })
  return applyKeywordHighlight(html, searchKw)
}

export function prettyFormatXml(xml: string): string {
  const cleaned = xml
    .replace(/>\s+</g, '><')
    .trim()
  if (!cleaned) return xml
  const tokens = cleaned.replace(/(>)(<)(\/*)/g, '$1\n$2$3').split('\n')
  let indent = 0
  const lines: string[] = []
  for (let i = 0; i < tokens.length; i++) {
    const node = tokens[i]
    const isClosing = /^<\/[\w:-]+>/.test(node)
    const isSelfClosing = /\/>$/.test(node) || /^<\?/.test(node) || /^<!/.test(node)
    const isOpenOnly = /^<[\w:-]+[^>]*[^/]>$/.test(node)

    // 合并 <tag>短文本</tag> 为单行展示更直观
    if (
      isOpenOnly &&
      i + 2 < tokens.length &&
      !/^</.test(tokens[i + 1]) &&
      tokens[i + 2].startsWith('</') &&
      tokens[i + 1].length < 120
    ) {
      lines.push(`${'  '.repeat(indent)}${node}${tokens[i + 1]}${tokens[i + 2]}`)
      i += 2
      continue
    }

    if (isClosing) {
      indent = Math.max(0, indent - 1)
    }
    lines.push(`${'  '.repeat(indent)}${node}`)
    if (isOpenOnly && !isClosing && !isSelfClosing) {
      indent++
    }
  }
  return lines.join('\n')
}

const JSON_TOKEN_RE = /("(?:\\.|[^"\\])*")(\s*:)?|\b(true|false|null)\b|(-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?)|([{}\[\],:])/g

export function highlightJsonLine(raw: string, searchKw?: string): string {
  const html = tokenizeLine(raw, JSON_TOKEN_RE, (m) => {
    const [full, str, colon, kw, num, punct] = m
    if (str && colon) {
      return `<span class="tok-key">${escapeHtml(str)}</span><span class="tok-punct">${escapeHtml(colon)}</span>`
    }
    if (str) return `<span class="tok-str">${escapeHtml(full)}</span>`
    if (kw) return `<span class="tok-kw">${escapeHtml(full)}</span>`
    if (num) return `<span class="tok-num">${escapeHtml(full)}</span>`
    if (punct) return `<span class="tok-punct">${escapeHtml(full)}</span>`
    return escapeHtml(full)
  })
  return applyKeywordHighlight(html, searchKw)
}

export function tryFormatJson(raw: string): string | null {
  try {
    const parsed = JSON.parse(raw)
    return JSON.stringify(parsed, null, 2)
  } catch {
    return null
  }
}

const GENERAL_TEXT_TOKEN_RE =
  /(#[^\r\n]*|\/\/[^\r\n]*)|(\[(?:[^\]\r\n]{1,64})\])|(https?:\/\/[^\s"'<>]+)|("(?:\\.|[^"\\\r\n])*"|'(?:\\.|[^'\\\r\n])*')|(\$\{[^}]+\}|\$[A-Za-z_][A-Za-z0-9_]*)|(\b\d{4}[-/.]\d{2}[-/.]\d{2}(?:[T\s]\d{2}:\d{2}:\d{2}(?:[.,]\d+)?)?\b)|(\b(?:SELECT|FROM|WHERE|JOIN|LEFT|RIGHT|INNER|INSERT|INTO|UPDATE|SET|DELETE|CREATE|ALTER|DROP|TABLE|ORDER|BY|GROUP|HAVING|LIMIT|AND|OR|NOT|NULL|TRUE|FALSE|true|false|null|export|echo|if|then|else|elif|fi|for|in|do|done|case|esac|while|function|local|return)\b)|(\b\d+(?:\.\d+)?\b)/gi

export function highlightStructuredTextLine(
  raw: string,
  category: PreviewCategory,
  searchKw?: string
): string {
  // 处理 Markdown 源码视图
  if (category === 'markdown') {
    const mdTrim = raw.trimStart()
    let html = ''
    if (/^#{1,6}\s/.test(mdTrim)) {
      html = `<span class="tok-section">${escapeHtml(raw)}</span>`
    } else if (/^```/.test(mdTrim)) {
      html = `<span class="tok-pi">${escapeHtml(raw)}</span>`
    } else if (/^>\s/.test(mdTrim)) {
      html = `<span class="tok-comment">${escapeHtml(raw)}</span>`
    } else {
      html = tokenizeLine(raw, /(`[^`]+`)|(\*\*[^*]+\*\*)|(\[[^\]]+\]\([^)]+\))/g, (m) => {
        const [full, code, bold, link] = m
        if (code) return `<span class="tok-str">${escapeHtml(full)}</span>`
        if (bold) return `<span class="tok-kw">${escapeHtml(full)}</span>`
        if (link) return `<span class="tok-url">${escapeHtml(full)}</span>`
        return escapeHtml(full)
      })
    }
    return applyKeywordHighlight(html, searchKw)
  }

  // 整行注释或 section 头部优先判定
  const trimmed = raw.trim()
  if (
    trimmed.startsWith('#') ||
    trimmed.startsWith('//') ||
    (category === 'sql' && trimmed.startsWith('--')) ||
    (category === 'config' && trimmed.startsWith(';'))
  ) {
    return applyKeywordHighlight(`<span class="tok-comment">${escapeHtml(raw)}</span>`, searchKw)
  }
  if (/^\[[^\]]+\]$/.test(trimmed) || /^={3,}|^-{3,}/.test(trimmed)) {
    return applyKeywordHighlight(`<span class="tok-section">${escapeHtml(raw)}</span>`, searchKw)
  }

  // YAML / CONF / PROPERTIES / ENV / TXT 键值对前导 Key 高亮
  if (category === 'yaml' || category === 'config' || category === 'txt') {
    const kvMatch = raw.match(/^(\s*(?:-\s+)?)([A-Za-z0-9_.\-/]{1,64})(\s*[:=]\s*)(.*)$/)
    if (kvMatch && !/^https?$/i.test(kvMatch[2])) {
      const [, indent, key, sep, rest] = kvMatch
      const restHtml = tokenizeLine(rest, GENERAL_TEXT_TOKEN_RE, renderGeneralToken)
      const combined = `<span class="tok-punct">${escapeHtml(indent)}</span><span class="tok-key">${escapeHtml(key)}</span><span class="tok-punct">${escapeHtml(sep)}</span>${restHtml}`
      return applyKeywordHighlight(combined, searchKw)
    }
  }

  const html = tokenizeLine(raw, GENERAL_TEXT_TOKEN_RE, renderGeneralToken)
  return applyKeywordHighlight(html, searchKw)
}

function renderGeneralToken(m: RegExpExecArray): string {
  const [full, comment, section, url, str, envVar, ts, kw, num] = m
  const esc = escapeHtml(full)
  if (comment) return `<span class="tok-comment">${esc}</span>`
  if (section) return `<span class="tok-bracket">${esc}</span>`
  if (url) return `<span class="tok-url">${esc}</span>`
  if (str) return `<span class="tok-str">${esc}</span>`
  if (envVar) return `<span class="tok-var">${esc}</span>`
  if (ts) return `<span class="tok-time">${esc}</span>`
  if (kw) return `<span class="tok-kw">${esc}</span>`
  if (num) return `<span class="tok-num">${esc}</span>`
  return esc
}

// ---------- XSS 安全的 Markdown 渲染器 ----------

function sanitizeSafeUrl(url: string): string {
  const u = url.trim()
  if (/^(https?:\/\/|mailto:|#|\/)/i.test(u)) {
    return escapeHtml(u)
  }
  return '#'
}

function renderInlineMarkdown(raw: string): string {
  const codes: string[] = []
  const withPlaceholders = raw.replace(/`([^`]+)`/g, (_m, code) => {
    const idx = codes.length
    codes.push(`<code class="md-inline-code">${escapeHtml(code)}</code>`)
    return `\u0000CODE${idx}\u0000`
  })

  let html = escapeHtml(withPlaceholders)
  html = html.replace(/!\[([^\]]*)\]\(([^)]+)\)/g, (_m, alt, url) => {
    return `<span class="md-img-badge">[图片: ${alt || sanitizeSafeUrl(url)}]</span>`
  })
  html = html.replace(/\[([^\]]+)\]\(([^)]+)\)/g, (_m, label, url) => {
    const safeUrl = sanitizeSafeUrl(url)
    return `<a href="${safeUrl}" target="_blank" rel="noopener noreferrer">${label}</a>`
  })
  html = html.replace(/\*\*([^*]+)\*\*/g, '<strong>$1</strong>')
  html = html.replace(/__([^_]+)__/g, '<strong>$1</strong>')
  html = html.replace(/~~([^~]+)~~/g, '<del>$1</del>')
  html = html.replace(/(^|[^*])\*([^*\n]+)\*(?!\*)/g, '$1<em>$2</em>')
  html = html.replace(/\u0000CODE(\d+)\u0000/g, (_m, idx) => codes[Number(idx)] || '')
  return html
}

export function renderMarkdownHtml(md: string): string {
  const lines = md.replace(/\r\n/g, '\n').split('\n')
  const out: string[] = []
  let i = 0

  while (i < lines.length) {
    const line = lines[i]
    const trimmed = line.trim()

    if (!trimmed) {
      i++
      continue
    }

    // 1. 围栏代码块
    const fence = trimmed.match(/^```([\w-]*)$/)
    if (fence) {
      const lang = fence[1] || 'code'
      const codeLines: string[] = []
      i++
      while (i < lines.length && !lines[i].trim().startsWith('```')) {
        codeLines.push(lines[i])
        i++
      }
      if (i < lines.length) i++
      out.push(
        `<div class="md-code-wrap"><div class="md-code-lang">${escapeHtml(lang)}</div><pre class="md-code-block"><code>${escapeHtml(codeLines.join('\n'))}</code></pre></div>`
      )
      continue
    }

    // 2. 分隔线
    if (/^(-{3,}|\*{3,}|_{3,})$/.test(trimmed)) {
      out.push('<hr class="md-hr" />')
      i++
      continue
    }

    // 3. 标题 H1..H6
    const h = trimmed.match(/^(#{1,6})\s+(.+?)\s*#*$/)
    if (h) {
      const lvl = h[1].length
      out.push(`<h${lvl} class="md-h md-h${lvl}">${renderInlineMarkdown(h[2])}</h${lvl}>`)
      i++
      continue
    }

    // 4. 表格
    if (
      line.includes('|') &&
      i + 1 < lines.length &&
      /^\s*\|?\s*:?-{2,}:?\s*(\|\s*:?-{2,}:?\s*)+\|?\s*$/.test(lines[i + 1])
    ) {
      const splitCells = (rowStr: string) =>
        rowStr
          .trim()
          .replace(/^\|/, '')
          .replace(/\|$/, '')
          .split('|')
          .map(c => c.trim())
      const headers = splitCells(line)
      i += 2
      const bodyRows: string[][] = []
      while (i < lines.length && lines[i].includes('|') && lines[i].trim() !== '') {
        bodyRows.push(splitCells(lines[i]))
        i++
      }
      const thead = `<thead><tr>${headers.map(c => `<th>${renderInlineMarkdown(c)}</th>`).join('')}</tr></thead>`
      const tbody = `<tbody>${bodyRows
        .map(r => `<tr>${headers.map((_, idx) => `<td>${renderInlineMarkdown(r[idx] || '')}</td>`).join('')}</tr>`)
        .join('')}</tbody>`
      out.push(`<div class="md-table-scroll"><table class="md-table">${thead}${tbody}</table></div>`)
      continue
    }

    // 5. 引用块
    if (trimmed.startsWith('>')) {
      const quotes: string[] = []
      while (i < lines.length && lines[i].trim().startsWith('>')) {
        quotes.push(lines[i].trim().replace(/^>\s?/, ''))
        i++
      }
      out.push(`<blockquote class="md-quote">${quotes.map(q => `<p>${renderInlineMarkdown(q)}</p>`).join('')}</blockquote>`)
      continue
    }

    // 6. 无序 / 任务列表
    if (/^\s*[-*+]\s+/.test(line)) {
      const items: string[] = []
      while (i < lines.length && /^\s*[-*+]\s+/.test(lines[i])) {
        const body = lines[i].replace(/^\s*[-*+]\s+/, '')
        const task = body.match(/^\[( |x|X)\]\s+(.*)$/)
        if (task) {
          const checked = task[1].toLowerCase() === 'x'
          items.push(
            `<li class="md-task-li"><span class="md-task-box ${checked ? 'checked' : ''}">${checked ? '✓' : ''}</span><span>${renderInlineMarkdown(task[2])}</span></li>`
          )
        } else {
          items.push(`<li>${renderInlineMarkdown(body)}</li>`)
        }
        i++
      }
      out.push(`<ul class="md-ul">${items.join('')}</ul>`)
      continue
    }

    // 7. 有序列表
    if (/^\s*\d+\.\s+/.test(line)) {
      const items: string[] = []
      while (i < lines.length && /^\s*\d+\.\s+/.test(lines[i])) {
        items.push(`<li>${renderInlineMarkdown(lines[i].replace(/^\s*\d+\.\s+/, ''))}</li>`)
        i++
      }
      out.push(`<ol class="md-ol">${items.join('')}</ol>`)
      continue
    }

    // 8. 普通段落（合并相邻非特殊行）
    const paraLines: string[] = []
    while (i < lines.length) {
      const cur = lines[i]
      const ct = cur.trim()
      if (
        !ct ||
        /^#{1,6}\s/.test(ct) ||
        /^```/.test(ct) ||
        /^>/.test(ct) ||
        /^\s*[-*+]\s+/.test(cur) ||
        /^\s*\d+\.\s+/.test(cur) ||
        /^(-{3,}|\*{3,}|_{3,})$/.test(ct)
      ) {
        break
      }
      paraLines.push(ct)
      i++
    }
    out.push(`<p class="md-p">${paraLines.map(renderInlineMarkdown).join('<br />')}</p>`)
  }

  return out.join('\n')
}

// ---------- CSV / TSV 解析 ----------

export function parseDelimitedSpreadsheet(text: string, forcedDelimiter?: string): OfficeSheetData {
  const clean = text.replace(/^\uFEFF/, '')
  let delim = forcedDelimiter || ','
  if (!forcedDelimiter) {
    const firstLine = clean.split(/\r?\n/, 1)[0] || ''
    if (firstLine.includes('\t') && !firstLine.includes(',')) {
      delim = '\t'
    } else if (firstLine.includes(';') && !firstLine.includes(',')) {
      delim = ';'
    }
  }

  const rows: string[][] = []
  let row: string[] = []
  let field = ''
  let inQuotes = false
  let maxCols = 0
  let totalRows = 0
  let truncated = false
  const MAX_ROWS = 2000

  for (let i = 0; i < clean.length; i++) {
    const ch = clean[i]
    if (inQuotes) {
      if (ch === '"') {
        if (clean[i + 1] === '"') {
          field += '"'
          i++
        } else {
          inQuotes = false
        }
      } else {
        field += ch
      }
      continue
    }

    if (ch === '"') {
      inQuotes = true
    } else if (ch === delim) {
      row.push(field)
      field = ''
    } else if (ch === '\r' || ch === '\n') {
      if (ch === '\r' && clean[i + 1] === '\n') i++
      row.push(field)
      field = ''
      totalRows++
      if (rows.length < MAX_ROWS) {
        if (row.length > maxCols) maxCols = row.length
        rows.push(row)
      } else {
        truncated = true
      }
      row = []
    } else {
      field += ch
    }
  }

  if (field.length > 0 || row.length > 0) {
    row.push(field)
    totalRows++
    if (rows.length < MAX_ROWS) {
      if (row.length > maxCols) maxCols = row.length
      rows.push(row)
    } else {
      truncated = true
    }
  }

  const padded = rows.map(r => {
    if (r.length >= maxCols) return r
    return [...r, ...Array(maxCols - r.length).fill('')]
  })

  return {
    name: delim === '\t' ? 'TSV 数据' : 'CSV 数据',
    rows: padded,
    totalRows,
    totalCols: maxCols,
    truncated
  }
}

export function indexToExcelColName(idx: number): string {
  let n = idx + 1
  let out = ''
  while (n > 0) {
    const rem = (n - 1) % 26
    out = String.fromCharCode(65 + rem) + out
    n = Math.floor((n - 1) / 26)
  }
  return out
}

export interface LoadedPreviewPayload {
  blobUrl: string
  rawText: string
  encoding: string
  textTruncated: boolean
  officeData: OfficePreviewResult | null
}

const MAX_PREVIEW_TEXT_CHARS = 150000

export async function loadPreviewPayload(
  fileName: string,
  fileExt: string | undefined,
  blob: Blob
): Promise<LoadedPreviewPayload> {
  const meta = detectPreviewMeta(fileName, fileExt)

  if (meta.category === 'image' || meta.category === 'pdf') {
    const typedBlob =
      meta.category === 'pdf' && blob.type !== 'application/pdf'
        ? new Blob([blob], { type: 'application/pdf' })
        : blob
    return {
      blobUrl: URL.createObjectURL(typedBlob),
      rawText: '',
      encoding: '',
      textTruncated: false,
      officeData: null
    }
  }

  if (meta.category === 'svg') {
    const svgBlob = blob.type.includes('svg') ? blob : new Blob([blob], { type: 'image/svg+xml' })
    const decoded = await decodeBlobTextSmart(blob)
    const isLong = decoded.text.length > MAX_PREVIEW_TEXT_CHARS
    return {
      blobUrl: URL.createObjectURL(svgBlob),
      rawText: isLong ? decoded.text.slice(0, MAX_PREVIEW_TEXT_CHARS) : decoded.text,
      encoding: decoded.encoding,
      textTruncated: isLong,
      officeData: null
    }
  }

  if (meta.category === 'excel' || meta.category === 'word') {
    const res = await parseOfficePreviewBlob(fileName, blob)
    return {
      blobUrl: '',
      rawText: '',
      encoding: '',
      textTruncated: Boolean(res.data?.truncated),
      officeData: res.data || null
    }
  }

  const decoded = await decodeBlobTextSmart(blob)
  const isLong = decoded.text.length > MAX_PREVIEW_TEXT_CHARS
  return {
    blobUrl: '',
    rawText: isLong ? decoded.text.slice(0, MAX_PREVIEW_TEXT_CHARS) : decoded.text,
    encoding: decoded.encoding,
    textTruncated: isLong,
    officeData: null
  }
}
