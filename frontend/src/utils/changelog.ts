import rawChangelog from '../../../CHANGELOG.md?raw'

export interface ChangelogReleaseEntry {
  version: string
  date?: string
  notes: string
}

export type ReleaseNoteKind = 'feat' | 'fix' | 'perf' | 'security' | 'other'

export interface ReleaseNoteItem {
  lead: string
  detail: string
  kind: ReleaseNoteKind
}

export interface ReleaseNoteSection {
  heading: string
  kind: ReleaseNoteKind
  items: ReleaseNoteItem[]
}

const SECTION_HEADING_RE = /^##\s+\[?v?(\d+\.\d+\.\d+(?:[-+][^\s\]]+)?)\]?(?:\s*\(([^)]+)\))?\s*$/

export function normalizeVer(v?: string): string {
  return (v || '').trim().replace(/^v/i, '')
}

export function compareSemverStr(a?: string, b?: string): number {
  const pa = normalizeVer(a)
    .split(/[.-]/)
    .slice(0, 3)
    .map((x) => parseInt(x, 10) || 0)
  const pb = normalizeVer(b)
    .split(/[.-]/)
    .slice(0, 3)
    .map((x) => parseInt(x, 10) || 0)
  for (let i = 0; i < 3; i++) {
    const va = pa[i] || 0
    const vb = pb[i] || 0
    if (va > vb) return 1
    if (va < vb) return -1
  }
  return 0
}

export function isBoilerplateReleaseNotes(notes?: string): boolean {
  const txt = (notes || '').trim()
  if (!txt) return true
  return /^Multi-Server Monitor\s+v?\d+\.\d+\.\d+\s+自动构建发布/.test(txt)
}

export function parseChangelogMarkdown(markdown: string): ChangelogReleaseEntry[] {
  const entries: ChangelogReleaseEntry[] = []
  let currentVer: string | null = null
  let currentDate = ''
  let buf: string[] = []

  const flush = () => {
    if (!currentVer) return
    const lines = [...buf]
    while (lines.length > 0 && (!lines[0].trim() || lines[0].trim() === '---')) {
      lines.shift()
    }
    while (lines.length > 0 && (!lines[lines.length - 1].trim() || lines[lines.length - 1].trim() === '---')) {
      lines.pop()
    }
    const notes = lines.join('\n').trim()
    if (notes) {
      entries.push({
        version: currentVer,
        date: currentDate || undefined,
        notes
      })
    }
    currentVer = null
    currentDate = ''
    buf = []
  }

  for (const line of markdown.split(/\r?\n/)) {
    const match = line.trim().match(SECTION_HEADING_RE)
    if (match) {
      flush()
      currentVer = normalizeVer(match[1])
      currentDate = (match[2] || '').trim()
      continue
    }
    if (currentVer !== null) {
      buf.push(line)
    }
  }
  flush()

  return entries
}

const embeddedChangelogEntries: ChangelogReleaseEntry[] = parseChangelogMarkdown(rawChangelog || '')

export function getEmbeddedChangelogEntries(): ChangelogReleaseEntry[] {
  return embeddedChangelogEntries
}

export function findEmbeddedRelease(version?: string): ChangelogReleaseEntry | null {
  const target = normalizeVer(version)
  if (!target) return null
  return embeddedChangelogEntries.find((item) => normalizeVer(item.version) === target) || null
}

function classifyHeadingKind(heading: string): ReleaseNoteKind {
  const h = heading.toLowerCase()
  if (h.includes('安全')) return 'security'
  if (h.includes('新增') || h.includes('新功能') || h.includes('新特性')) return 'feat'
  if (h.includes('修复') || h.includes('fix')) return 'fix'
  if (h.includes('性能') || h.includes('优化') || h.includes('改进')) return 'perf'
  return 'other'
}

function splitBulletLeadAndDetail(rawLine: string): { lead: string; detail: string } {
  const cleaned = rawLine.replace(/^[-*•]\s+/, '').trim()
  const boldMatch = cleaned.match(/^\*\*(.+?)\*\*[：:]\s*(.+)$/)
  if (boldMatch) {
    return {
      lead: boldMatch[1].trim(),
      detail: boldMatch[2].trim()
    }
  }
  const plainColon = cleaned.match(/^([^：:]{2,22})[：:]\s*(.+)$/)
  if (plainColon) {
    return {
      lead: plainColon[1].trim(),
      detail: plainColon[2].trim()
    }
  }
  return {
    lead: '',
    detail: cleaned.replace(/\*\*/g, '')
  }
}

export function parseReleaseBlocks(notes?: string): ReleaseNoteSection[] {
  const raw = (notes || '').trim()
  if (!raw) return []

  const sections: ReleaseNoteSection[] = []
  let current: ReleaseNoteSection = {
    heading: '更新说明',
    kind: 'other',
    items: []
  }

  const pushCurrentIfNotEmpty = () => {
    if (current.items.length > 0) {
      sections.push(current)
    }
  }

  for (const rawLine of raw.split(/\r?\n/)) {
    const line = rawLine.trim()
    if (!line || line === '---') continue

    const subMatch = line.match(/^#{2,4}\s+(.+)$/)
    if (subMatch) {
      pushCurrentIfNotEmpty()
      const heading = subMatch[1].trim()
      current = {
        heading,
        kind: classifyHeadingKind(heading),
        items: []
      }
      continue
    }

    const { lead, detail } = splitBulletLeadAndDetail(line)
    if (!lead && !detail) continue
    current.items.push({
      lead,
      detail,
      kind: current.kind
    })
  }
  pushCurrentIfNotEmpty()

  return sections
}

export function mergeReleaseHistory(
  remoteRecent?: ChangelogReleaseEntry[]
): ChangelogReleaseEntry[] {
  const byVer = new Map<string, ChangelogReleaseEntry>()

  for (const item of embeddedChangelogEntries) {
    const key = normalizeVer(item.version)
    if (key) {
      byVer.set(key, {
        version: key,
        date: item.date,
        notes: item.notes
      })
    }
  }

  for (const item of remoteRecent || []) {
    const key = normalizeVer(item.version)
    if (!key) continue
    if (isBoilerplateReleaseNotes(item.notes) && byVer.has(key)) {
      continue
    }
    if (item.notes && item.notes.trim()) {
      byVer.set(key, {
        version: key,
        date: item.date || byVer.get(key)?.date,
        notes: item.notes.trim()
      })
    }
  }

  return Array.from(byVer.values()).sort((a, b) => compareSemverStr(b.version, a.version))
}
