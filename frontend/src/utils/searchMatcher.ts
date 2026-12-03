export const MULTI_SEARCH_SPLIT_RE = /[、,，;；|]+/
export const MULTI_SEARCH_DELIMITER_RE = /[、,，;；|]/

/**
 * 解析支持 `、`（及中英文逗号、分号、竖线）分隔的多条件搜索关键词。
 * 保留含空格词组（例如系统名 `CentOS Linux 7`），不做空格切分。
 */
export function parseSearchTerms(raw?: string | null): string[] {
  if (!raw) return []
  const seen = new Set<string>()
  const result: string[] = []
  for (const part of raw.split(MULTI_SEARCH_SPLIT_RE)) {
    const clean = part.trim().toLowerCase()
    if (!clean || seen.has(clean)) continue
    seen.add(clean)
    result.push(clean)
  }
  return result
}

/**
 * 判断一组候选字段中是否至少有一个字段命中任意搜索词（多词 OR 并集匹配）。
 */
export function matchesAnyTerm(
  fields: Array<string | number | undefined | null>,
  terms: string[]
): boolean {
  if (terms.length === 0) return true
  const normalized = fields
    .map(f => (f === undefined || f === null ? '' : String(f).toLowerCase()))
    .filter(Boolean)
  if (normalized.length === 0) return false
  return terms.some(term => normalized.some(val => val.includes(term)))
}
