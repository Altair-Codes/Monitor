/**
 * 将可见子集中的拖动重排精确映射回全量服务器 ID 列表的对应槽位。
 * 这样在按搜索词、状态或分组筛选状态下拖动排序时，不会打乱或丢失被筛选隐藏的其它主机。
 */
export function reorderSubsetIds(
  allIds: string[],
  visibleIds: string[],
  fromId: string,
  toId: string
): string[] | null {
  if (!fromId || !toId || fromId === toId) return null

  const fromVisIdx = visibleIds.indexOf(fromId)
  const toVisIdx = visibleIds.indexOf(toId)
  if (fromVisIdx < 0 || toVisIdx < 0) return null

  const nextVisible = [...visibleIds]
  const [moved] = nextVisible.splice(fromVisIdx, 1)
  nextVisible.splice(toVisIdx, 0, moved)

  const visibleSet = new Set(visibleIds)
  let ptr = 0
  return allIds.map((id) => {
    if (!visibleSet.has(id)) return id
    const replacement = nextVisible[ptr++]
    return replacement ?? id
  })
}

/**
 * 拖动整组区块调整分组顺序：保留每个分组内部原有顺序，仅调整各分组之间在全量序列中的先后次序。
 */
export function reorderGroupSections<T extends { id: string }>(
  allServers: T[],
  resolveGroup: (s: T) => string,
  fromGroup: string,
  toGroup: string
): string[] | null {
  if (!fromGroup || !toGroup || fromGroup === toGroup) return null

  const groupOrder: string[] = []
  const groupBuckets = new Map<string, string[]>()

  for (const srv of allServers) {
    const g = resolveGroup(srv)
    let bucket = groupBuckets.get(g)
    if (!bucket) {
      bucket = []
      groupBuckets.set(g, bucket)
      groupOrder.push(g)
    }
    bucket.push(srv.id)
  }

  const fromIdx = groupOrder.indexOf(fromGroup)
  const toIdx = groupOrder.indexOf(toGroup)
  if (fromIdx < 0 || toIdx < 0) return null

  const nextGroupOrder = [...groupOrder]
  const [movedGroup] = nextGroupOrder.splice(fromIdx, 1)
  nextGroupOrder.splice(toIdx, 0, movedGroup)

  return nextGroupOrder.flatMap((g) => groupBuckets.get(g) || [])
}
