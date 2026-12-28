<template>
  <div class="metrics-grid">
    <!-- CPU 动态负载 -->
    <section class="apple-metric-card">
      <div class="card-header">
        <div class="header-title">
          <span class="title-icon icon-blue">
            <AppIcon name="cpu" :size="15" />
          </span>
          <span class="title-text">CPU 动态负载</span>
        </div>
        <span class="meta-pill tabular-nums">{{ metrics.cpu.cores }} 核心</span>
      </div>
      <div class="card-body">
        <div class="gauge-box">
          <el-progress
            type="dashboard"
            :percentage="formatPercent(metrics.cpu.usagePercent)"
            :color="getUsageColor(metrics.cpu.usagePercent)"
            :width="124"
            :stroke-width="9"
          />
        </div>
        <div class="stat-list">
          <div class="stat-item">
            <span class="stat-k">1 分钟负载</span>
            <span class="stat-v tabular-nums">{{ metrics.cpu.load1.toFixed(2) }}</span>
          </div>
          <div class="stat-item">
            <span class="stat-k">5 分钟负载</span>
            <span class="stat-v tabular-nums">{{ metrics.cpu.load5.toFixed(2) }}</span>
          </div>
          <div class="stat-item">
            <span class="stat-k">15 分钟负载</span>
            <span class="stat-v tabular-nums">{{ metrics.cpu.load15.toFixed(2) }}</span>
          </div>
        </div>
      </div>
    </section>

    <!-- 内存拓扑状态 -->
    <section class="apple-metric-card">
      <div class="card-header">
        <div class="header-title">
          <span class="title-icon icon-blue">
            <AppIcon name="memory" :size="15" />
          </span>
          <span class="title-text">内存拓扑状态</span>
        </div>
        <span class="meta-pill tabular-nums">共 {{ formatBytes(metrics.memory.totalBytes) }}</span>
      </div>
      <div class="card-body">
        <div class="gauge-box">
          <el-progress
            type="dashboard"
            :percentage="formatPercent(metrics.memory.usagePercent)"
            :color="getUsageColor(metrics.memory.usagePercent)"
            :width="124"
            :stroke-width="9"
          />
        </div>
        <div class="stat-list">
          <div class="stat-item">
            <span class="stat-k">已使用内存</span>
            <span class="stat-v tabular-nums accent-text">{{ formatBytes(metrics.memory.usedBytes) }}</span>
          </div>
          <div class="stat-item">
            <span class="stat-k">可用物理内存</span>
            <span class="stat-v tabular-nums ok-text">{{ formatBytes(metrics.memory.availBytes) }}</span>
          </div>
          <div class="stat-item">
            <span class="stat-k">Buffer / Cache</span>
            <span class="stat-v tabular-nums muted-text">{{ formatBytes(metrics.memory.buffersBytes + metrics.memory.cachedBytes) }}</span>
          </div>
        </div>
      </div>
    </section>

    <!-- 物理磁盘与数据分区 -->
    <section class="apple-metric-card">
      <div class="card-header">
        <div class="header-title">
          <span class="title-icon icon-ok">
            <AppIcon name="disk" :size="15" />
          </span>
          <span class="title-text">物理磁盘与数据分区</span>
        </div>
        <span class="meta-pill meta-pill-ok tabular-nums">{{ metrics.disks.length }} 个主分区</span>
      </div>
      <div class="disk-list">
        <div
          v-for="d in metrics.disks"
          :key="d.mountPoint"
          class="disk-row"
          :title="formatDiskTooltip(d)"
        >
          <div class="disk-meta-line">
            <div class="mount-head">
              <span class="mount-badge">{{ d.mountPoint }}</span>
              <span v-if="d.fsType" class="fs-type-pill">{{ d.fsType }}</span>
            </div>
            <span class="disk-numbers tabular-nums">
              <strong>{{ formatBytes(d.usedBytes) }}</strong> / {{ formatBytes(d.totalBytes) }}
              <span class="pct-badge" :style="{ color: getMetricTextColor(d.usagePercent) }">
                {{ d.usagePercent.toFixed(1) }}%
              </span>
            </span>
          </div>
          <div class="progress-track">
            <div
              class="progress-bar"
              :style="{
                width: `${Math.min(100, Math.round(d.usagePercent))}%`,
                backgroundColor: getUsageColor(d.usagePercent)
              }"
            />
          </div>
          <div class="disk-sub-line tabular-nums">
            <span class="disk-fs-name">{{ d.filesystem }}</span>
            <span
              class="disk-avail-text"
              :class="{ 'disk-avail-danger': d.availBytes <= 0 || d.usagePercent >= 95 }"
            >
              {{ d.availBytes <= 0 ? '可用 0 B（空间已满）' : `可用 ${formatBytes(d.availBytes)}` }}
            </span>
          </div>
        </div>
      </div>
    </section>

    <!-- 宿主机与运行环境 -->
    <section class="apple-metric-card">
      <div class="card-header">
        <div class="header-title">
          <span class="title-icon icon-neutral">
            <AppIcon name="server" :size="15" />
          </span>
          <span class="title-text">宿主机与运行环境</span>
        </div>
        <span class="meta-pill mono-text">{{ metrics.arch }}</span>
      </div>
      <div class="sys-list">
        <div class="sys-row">
          <span class="k">节点主机名</span>
          <span class="v host-code">{{ metrics.hostname || '-' }}</span>
        </div>
        <div class="sys-row">
          <span class="k">操作系统</span>
          <span class="v">{{ metrics.os || '-' }}</span>
        </div>
        <div class="sys-row">
          <span class="k">Linux 内核</span>
          <span class="v code-text">{{ metrics.kernel || '-' }}</span>
        </div>
        <div class="sys-row">
          <span class="k">持续运行</span>
          <span class="v ok-text tabular-nums">{{ metrics.uptimeStr || '-' }}</span>
        </div>
        <div class="sys-row">
          <span class="k">Docker 概览</span>
          <div class="v docker-summary-pills tabular-nums">
            <span class="tag-ok">{{ metrics.dockerRun }} 运行中</span>
            <span class="tag-gray">共 {{ metrics.dockerTotal }} 容器</span>
            <span v-if="(metrics.dockerImages ?? 0) > 0" class="tag-blue">{{ metrics.dockerImages }} 镜像</span>
          </div>
        </div>
      </div>
    </section>

    <!-- CPU 各核心实时载荷矩阵 -->
    <section
      v-if="metrics.cpu.perCore && metrics.cpu.perCore.length > 0"
      class="apple-metric-card per-core-card"
    >
      <div class="card-header">
        <div class="header-title">
          <span class="title-icon icon-blue">
            <AppIcon name="cpu" :size="15" />
          </span>
          <span class="title-text">CPU 各核心实时载荷</span>
        </div>
        <div class="core-summary-pills tabular-nums">
          <span class="meta-pill">共 {{ metrics.cpu.perCore.length }} 逻辑核心</span>
          <span
            v-if="peakCore"
            class="meta-pill"
            :style="{ color: getMetricTextColor(peakCore.usagePercent) }"
          >
            峰值 {{ peakCore.label }} ({{ peakCore.usagePercent.toFixed(1) }}%)
          </span>
          <span class="meta-pill">均值 {{ avgCoreUsage.toFixed(1) }}%</span>
        </div>
      </div>

      <div class="core-matrix-grid">
        <div
          v-for="core in metrics.cpu.perCore"
          :key="core.core"
          class="core-tile"
          :class="{ 'is-hot': core.usagePercent >= 85 }"
          :title="`${core.label}: 总占用 ${core.usagePercent.toFixed(1)}% · 用户态 ${core.userPercent.toFixed(1)}% · 内核态 ${core.systemPercent.toFixed(1)}% · I/O等待 ${core.iowaitPercent.toFixed(1)}%`"
        >
          <div class="core-tile-head tabular-nums">
            <span class="core-label">{{ core.label }}</span>
            <span class="core-pct" :style="{ color: getMetricTextColor(core.usagePercent) }">
              {{ core.usagePercent.toFixed(1) }}%
            </span>
          </div>
          <div class="core-track">
            <div
              class="core-bar"
              :style="{
                width: `${Math.min(100, Math.max(2, Math.round(core.usagePercent)))}%`,
                backgroundColor: getUsageColor(core.usagePercent)
              }"
            />
          </div>
          <div class="core-breakdown tabular-nums">
            <span>用 {{ core.userPercent.toFixed(0) }}%</span>
            <span>· 核 {{ core.systemPercent.toFixed(0) }}%</span>
            <span v-if="core.iowaitPercent >= 1">· IO {{ core.iowaitPercent.toFixed(0) }}%</span>
          </div>
        </div>
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { SystemMetrics } from '../api'
import AppIcon from './AppIcon.vue'

const props = defineProps<{
  metrics: SystemMetrics
}>()

const peakCore = computed(() => {
  const list = props.metrics?.cpu?.perCore
  if (!list || list.length === 0) return null
  return list.reduce((best, item) => (item.usagePercent > best.usagePercent ? item : best), list[0])
})

const avgCoreUsage = computed(() => {
  const list = props.metrics?.cpu?.perCore
  if (!list || list.length === 0) return 0
  return list.reduce((sum, item) => sum + item.usagePercent, 0) / list.length
})

const formatPercent = (val: number) => {
  if (isNaN(val)) return 0
  const p = Math.round(val)
  return Math.min(100, Math.max(0, p))
}

const getUsageColor = (val: number) => {
  if (val > 85) return '#cf222e'
  if (val > 70) return '#b45309'
  return '#1f883d'
}

const getMetricTextColor = (val: number) => {
  if (val > 85) return 'var(--status-danger)'
  if (val > 70) return 'var(--status-warn)'
  return 'var(--status-ok)'
}

const formatBytes = (bytes: number): string => {
  if (!bytes || bytes <= 0) return '0 B'
  const k = 1024
  const sizes = ['B', 'KB', 'MB', 'GB', 'TB']
  const i = Math.floor(Math.log(bytes) / Math.log(k))
  return parseFloat((bytes / Math.pow(k, i)).toFixed(2)) + ' ' + sizes[i]
}

const formatDiskTooltip = (d: SystemMetrics['disks'][number]): string => {
  const reserved = Math.max(0, (d.totalBytes || 0) - (d.usedBytes || 0) - (d.availBytes || 0))
  const parts = [
    `设备: ${d.filesystem}${d.fsType ? ` (${d.fsType})` : ''}`,
    `挂载点: ${d.mountPoint}`,
    `已用: ${formatBytes(d.usedBytes)} / 总计: ${formatBytes(d.totalBytes)}`,
    `可用: ${formatBytes(d.availBytes)}`
  ]
  if (reserved > 10 * 1024 * 1024) {
    parts.push(`系统保留空间: 约 ${formatBytes(reserved)}（使用率按 Linux df 实际可写空间计算）`)
  }
  return parts.join('\n')
}
</script>

<style scoped>
.metrics-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(340px, 1fr));
  gap: 16px;
  margin-bottom: 20px;
}

.apple-metric-card {
  background: var(--bg-surface);
  border: 1px solid var(--border-hairline);
  border-radius: var(--radius-lg);
  padding: 18px 20px;
  box-shadow: var(--shadow-card);
  display: flex;
  flex-direction: column;
  transition: border-color 0.16s ease, box-shadow 0.16s ease;
}

.apple-metric-card:hover {
  border-color: var(--border-strong);
  box-shadow: var(--shadow-hover);
}

.card-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 16px;
  padding-bottom: 12px;
  border-bottom: 1px solid var(--border-hairline);
}

.header-title {
  display: flex;
  align-items: center;
  gap: 8px;
}

.title-icon {
  width: 26px;
  height: 26px;
  border-radius: 7px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
}

.icon-blue {
  background: var(--accent-primary-soft);
  color: var(--accent-primary);
}

.icon-ok {
  background: var(--status-ok-bg);
  color: var(--status-ok);
}

.icon-neutral {
  background: var(--bg-subtle);
  color: var(--ink-secondary);
}

.title-text {
  font-weight: 600;
  font-size: 14.5px;
  color: var(--ink-primary);
}

.meta-pill {
  font-size: 12px;
  background: var(--bg-subtle);
  color: var(--ink-secondary);
  padding: 2px 10px;
  border-radius: var(--radius-pill);
  font-weight: 500;
}

.meta-pill-ok {
  background: var(--status-ok-bg);
  color: var(--status-ok);
}

.mono-text {
  font-family: var(--font-mono);
}

.card-body {
  display: flex;
  align-items: center;
  justify-content: space-around;
  padding: 4px 0;
  gap: 16px;
}

.gauge-box {
  display: flex;
  align-items: center;
  justify-content: center;
}

.stat-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
  flex: 1;
  max-width: 210px;
}

.stat-item {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
  font-size: 13px;
}

.stat-k {
  color: var(--ink-muted);
}

.stat-v {
  font-weight: 600;
  color: var(--ink-primary);
  font-family: var(--font-mono);
}

.accent-text {
  color: var(--accent-primary);
}

.ok-text {
  color: var(--status-ok);
}

.muted-text {
  color: var(--ink-secondary);
}

.disk-list {
  display: flex;
  flex-direction: column;
  gap: 12px;
  max-height: 196px;
  overflow-y: auto;
  padding-right: 2px;
}

.disk-row {
  display: flex;
  flex-direction: column;
  gap: 5px;
}

.disk-meta-line {
  display: flex;
  justify-content: space-between;
  align-items: center;
  font-size: 13px;
  gap: 8px;
}

.mount-head {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}

.mount-badge {
  font-weight: 600;
  font-size: 13px;
  color: var(--ink-primary);
  font-family: var(--font-mono);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.fs-type-pill {
  font-size: 10.5px;
  font-family: var(--font-mono);
  color: var(--ink-muted);
  background: var(--bg-subtle);
  border: 1px solid var(--border-hairline);
  border-radius: 4px;
  padding: 0 5px;
  line-height: 1.5;
  flex-shrink: 0;
}

.disk-numbers {
  font-size: 12px;
  color: var(--ink-muted);
  display: flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
}

.disk-sub-line {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 8px;
  font-size: 11px;
  color: var(--ink-muted);
}

.disk-fs-name {
  font-family: var(--font-mono);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.disk-avail-text {
  flex-shrink: 0;
  color: var(--ink-secondary);
}

.disk-avail-danger {
  color: var(--status-danger);
  font-weight: 600;
}

.pct-badge {
  font-weight: 600;
  font-size: 12.5px;
}

.progress-track {
  height: 6px;
  border-radius: 999px;
  background: var(--bg-subtle);
  overflow: hidden;
}

.progress-bar {
  height: 100%;
  border-radius: 999px;
  transition: width 0.35s ease, background-color 0.35s ease;
}

.sys-list {
  display: flex;
  flex-direction: column;
  gap: 11px;
}

.sys-row {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
  font-size: 13px;
}

.sys-row .k {
  color: var(--ink-muted);
  flex-shrink: 0;
}

.sys-row .v {
  color: var(--ink-primary);
  font-weight: 500;
  text-align: right;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
}

.host-code {
  font-family: var(--font-mono);
  background: var(--bg-subtle);
  padding: 2px 8px;
  border-radius: var(--radius-sm);
  font-size: 12px;
}

.code-text {
  font-family: var(--font-mono);
  font-size: 12px;
  color: var(--ink-secondary);
}

.docker-summary-pills {
  display: inline-flex;
  align-items: center;
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: 6px;
}

.tag-ok,
.tag-gray,
.tag-blue {
  display: inline-flex;
  align-items: center;
  padding: 2px 8px;
  border-radius: var(--radius-pill);
  font-size: 11.5px;
  font-weight: 600;
}

.tag-ok {
  background: var(--status-ok-bg);
  color: var(--status-ok);
}

.tag-gray {
  background: var(--bg-subtle);
  color: var(--ink-secondary);
}

.tag-blue {
  background: var(--accent-primary-soft);
  color: var(--accent-primary);
}

.per-core-card {
  grid-column: 1 / -1;
}

.core-summary-pills {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}

.core-matrix-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(168px, 1fr));
  gap: 10px;
}

.core-tile {
  padding: 10px 12px;
  border-radius: var(--radius-md);
  background: var(--bg-subtle);
  border: 1px solid var(--border-hairline);
  display: flex;
  flex-direction: column;
  gap: 7px;
  transition: border-color 0.2s ease, background-color 0.2s ease;
}

.core-tile.is-hot {
  border-color: rgba(207, 34, 46, 0.38);
  background: rgba(207, 34, 46, 0.04);
}

.core-tile-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 8px;
}

.core-label {
  font-family: var(--font-mono);
  font-size: 12px;
  font-weight: 600;
  color: var(--ink-secondary);
}

.core-pct {
  font-family: var(--font-mono);
  font-size: 13px;
  font-weight: 700;
}

.core-track {
  height: 6px;
  border-radius: 999px;
  background: var(--bg-surface);
  overflow: hidden;
}

.core-bar {
  height: 100%;
  border-radius: 999px;
  transition: width 0.35s ease, background-color 0.35s ease;
}

.core-breakdown {
  display: flex;
  align-items: center;
  gap: 4px;
  font-size: 11px;
  color: var(--ink-muted);
  white-space: nowrap;
}
</style>
