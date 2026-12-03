<template>
  <div class="metrics-grid">
    <!-- CPU 全息监控卡片 -->
    <div class="cyber-metric-card">
      <div class="cyber-card-header">
        <div class="header-title">
          <span class="cyber-dot cyan-pulse"></span>
          <span class="title-text">CPU 动态负载</span>
        </div>
        <span class="cyber-pill">{{ metrics.cpu.cores }} 核心</span>
      </div>
      <div class="cyber-card-body">
        <div class="gauge-box">
          <el-progress
            type="dashboard"
            :percentage="formatPercent(metrics.cpu.usagePercent)"
            :color="getUsageColor(metrics.cpu.usagePercent)"
            :width="128"
            :stroke-width="10"
          />
        </div>
        <div class="cyber-stat-list">
          <div class="cyber-stat-item">
            <span class="stat-k">1分钟负载</span>
            <span class="stat-v">{{ metrics.cpu.load1.toFixed(2) }}</span>
          </div>
          <div class="cyber-stat-item">
            <span class="stat-k">5分钟负载</span>
            <span class="stat-v">{{ metrics.cpu.load5.toFixed(2) }}</span>
          </div>
          <div class="cyber-stat-item">
            <span class="stat-k">15分钟负载</span>
            <span class="stat-v">{{ metrics.cpu.load15.toFixed(2) }}</span>
          </div>
        </div>
      </div>
    </div>

    <!-- 内存全息监控卡片 -->
    <div class="cyber-metric-card">
      <div class="cyber-card-header">
        <div class="header-title">
          <span class="cyber-dot purple-pulse"></span>
          <span class="title-text">内存拓扑状态</span>
        </div>
        <span class="cyber-pill">共 {{ formatBytes(metrics.memory.totalBytes) }}</span>
      </div>
      <div class="cyber-card-body">
        <div class="gauge-box">
          <el-progress
            type="dashboard"
            :percentage="formatPercent(metrics.memory.usagePercent)"
            :color="getUsageColor(metrics.memory.usagePercent)"
            :width="128"
            :stroke-width="10"
          />
        </div>
        <div class="cyber-stat-list">
          <div class="cyber-stat-item">
            <span class="stat-k">已使用内存</span>
            <span class="stat-v" style="color: #0284c7;">{{ formatBytes(metrics.memory.usedBytes) }}</span>
          </div>
          <div class="cyber-stat-item">
            <span class="stat-k">可用物理内存</span>
            <span class="stat-v" style="color: #10b981;">{{ formatBytes(metrics.memory.availBytes) }}</span>
          </div>
          <div class="cyber-stat-item">
            <span class="stat-k">Buffer / Cache</span>
            <span class="stat-v" style="color: #64748b;">{{ formatBytes(metrics.memory.buffersBytes + metrics.memory.cachedBytes) }}</span>
          </div>
        </div>
      </div>
    </div>

    <!-- 物理主磁盘挂载卡片 (已过滤 56+ overlay 虚拟目录) -->
    <div class="cyber-metric-card disk-card">
      <div class="cyber-card-header">
        <div class="header-title">
          <span class="cyber-dot emerald-pulse"></span>
          <span class="title-text">物理磁盘与数据分区</span>
        </div>
        <span class="cyber-pill emerald-pill">{{ metrics.disks.length }} 个主分区</span>
      </div>
      <div class="cyber-disk-list">
        <div v-for="d in metrics.disks" :key="d.mountPoint" class="cyber-disk-row">
          <div class="disk-meta-line">
            <span class="mount-badge">{{ d.mountPoint }}</span>
            <span class="disk-numbers">
              <strong>{{ formatBytes(d.usedBytes) }}</strong> / {{ formatBytes(d.totalBytes) }}
              <span class="pct-badge" :style="{ color: getMetricTextColor(d.usagePercent) }">
                {{ d.usagePercent.toFixed(1) }}%
              </span>
            </span>
          </div>
          <div class="cyber-progress-track">
            <div
              class="cyber-progress-bar"
              :style="{
                width: `${Math.min(100, Math.round(d.usagePercent))}%`,
                backgroundColor: getUsageColor(d.usagePercent)
              }"
            />
          </div>
        </div>
      </div>
    </div>

    <!-- 主机与操作系统运行环境卡片 -->
    <div class="cyber-metric-card sys-card">
      <div class="cyber-card-header">
        <div class="header-title">
          <span class="cyber-dot amber-pulse"></span>
          <span class="title-text">宿主机与运行环境</span>
        </div>
        <span class="cyber-pill">{{ metrics.arch }}</span>
      </div>
      <div class="cyber-sys-list">
        <div class="cyber-sys-row">
          <span class="k">节点主机名</span>
          <span class="v host-code">{{ metrics.hostname || '-' }}</span>
        </div>
        <div class="cyber-sys-row">
          <span class="k">操作系统</span>
          <span class="v">{{ metrics.os || '-' }}</span>
        </div>
        <div class="cyber-sys-row">
          <span class="k">Linux 内核</span>
          <span class="v code-text">{{ metrics.kernel || '-' }}</span>
        </div>
        <div class="cyber-sys-row">
          <span class="k">持续运行</span>
          <span class="v" style="color: #059669; font-weight: 600;">{{ metrics.uptimeStr || '-' }}</span>
        </div>
        <div class="cyber-sys-row">
          <span class="k">Docker 状态</span>
          <div class="v">
            <span class="cyber-tag-success">⚡ {{ metrics.dockerRun }} 运行中</span>
            <span class="cyber-tag-gray">共 {{ metrics.dockerTotal }} 容器</span>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import type { SystemMetrics } from '../api'

defineProps<{
  metrics: SystemMetrics
}>()

const formatPercent = (val: number) => {
  if (isNaN(val)) return 0
  const p = Math.round(val)
  return Math.min(100, Math.max(0, p))
}

const getUsageColor = (val: number) => {
  if (val > 85) return '#f43f5e'
  if (val > 70) return '#f59e0b'
  return '#10b981'
}

const getMetricTextColor = (val: number) => {
  if (val > 85) return '#e11d48'
  if (val > 70) return '#d97706'
  return '#059669'
}

const formatBytes = (bytes: number): string => {
  if (!bytes || bytes <= 0) return '0 B'
  const k = 1024
  const sizes = ['B', 'KB', 'MB', 'GB', 'TB']
  const i = Math.floor(Math.log(bytes) / Math.log(k))
  return parseFloat((bytes / Math.pow(k, i)).toFixed(2)) + ' ' + sizes[i]
}
</script>

<style scoped>
.metrics-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(320px, 1fr));
  gap: 18px;
  margin-bottom: 24px;
}

/* 未来感毛玻璃卡片核心质感 */
.cyber-metric-card {
  background: rgba(255, 255, 255, 0.88);
  backdrop-filter: blur(25px) saturate(180%);
  -webkit-backdrop-filter: blur(25px) saturate(180%);
  border: 1px solid rgba(226, 232, 240, 0.9);
  border-radius: 16px;
  padding: 20px;
  box-shadow: 0 4px 18px rgba(0, 0, 0, 0.03);
  transition: all 0.25s cubic-bezier(0.4, 0, 0.2, 1);
  display: flex;
  flex-direction: column;
}

.cyber-metric-card:hover {
  transform: translateY(-2px);
  border-color: rgba(0, 113, 227, 0.35);
  box-shadow: 0 10px 28px rgba(0, 113, 227, 0.08);
}

.cyber-card-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 16px;
  padding-bottom: 12px;
  border-bottom: 1px solid rgba(0, 0, 0, 0.05);
}

.header-title {
  display: flex;
  align-items: center;
  gap: 8px;
}

.title-text {
  font-weight: 700;
  font-size: 15px;
  color: #0f172a;
}

.cyber-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
}

.cyan-pulse {
  background: #0284c7;
  box-shadow: 0 0 8px rgba(2, 132, 199, 0.7);
}

.purple-pulse {
  background: #8b5cf6;
  box-shadow: 0 0 8px rgba(139, 92, 246, 0.7);
}

.emerald-pulse {
  background: #10b981;
  box-shadow: 0 0 8px rgba(16, 185, 129, 0.7);
}

.amber-pulse {
  background: #f59e0b;
  box-shadow: 0 0 8px rgba(245, 158, 11, 0.7);
}

.cyber-pill {
  font-size: 12px;
  background: rgba(0, 0, 0, 0.04);
  color: #475569;
  padding: 3px 10px;
  border-radius: 14px;
  border: 1px solid rgba(0, 0, 0, 0.06);
  font-weight: 500;
}

.emerald-pill {
  background: rgba(16, 185, 129, 0.1);
  color: #059669;
  border-color: rgba(16, 185, 129, 0.25);
}

.cyber-card-body {
  display: flex;
  align-items: center;
  justify-content: space-around;
  padding: 6px 0;
}

.gauge-box {
  display: flex;
  align-items: center;
  justify-content: center;
}

.cyber-stat-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.cyber-stat-item {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 16px;
  font-size: 13px;
  min-width: 130px;
}

.stat-k {
  color: #64748b;
  font-weight: 500;
}

.stat-v {
  font-weight: 700;
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
}

/* 磁盘挂载区域 */
.cyber-disk-list {
  display: flex;
  flex-direction: column;
  gap: 16px;
  padding: 4px 0;
}

.cyber-disk-row {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.disk-meta-line {
  display: flex;
  justify-content: space-between;
  align-items: center;
  font-size: 13px;
}

.mount-badge {
  font-weight: 700;
  font-size: 14px;
  color: #1e293b;
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
}

.disk-numbers {
  font-size: 12px;
  color: #64748b;
  display: flex;
  align-items: center;
  gap: 6px;
}

.pct-badge {
  font-weight: 700;
  font-size: 13px;
}

.cyber-progress-track {
  height: 7px;
  border-radius: 4px;
  background: #e2e8f0;
  overflow: hidden;
}

.cyber-progress-bar {
  height: 100%;
  border-radius: 4px;
  transition: width 0.4s ease, background-color 0.4s ease;
}

/* 主机信息列表 */
.cyber-sys-list {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.cyber-sys-row {
  display: flex;
  justify-content: space-between;
  align-items: center;
  font-size: 13px;
}

.cyber-sys-row .k {
  color: #64748b;
  font-weight: 500;
}

.cyber-sys-row .v {
  color: #1e293b;
  font-weight: 600;
  text-align: right;
}

.host-code {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  background: #f1f5f9;
  padding: 2px 8px;
  border-radius: 6px;
  font-size: 12px;
}

.code-text {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  font-size: 12px;
  color: #475569;
}

.cyber-tag-success {
  display: inline-flex;
  align-items: center;
  background: rgba(16, 185, 129, 0.12);
  color: #059669;
  padding: 2px 8px;
  border-radius: 10px;
  font-size: 12px;
  font-weight: 600;
}

.cyber-tag-gray {
  display: inline-flex;
  align-items: center;
  background: rgba(0, 0, 0, 0.05);
  color: #64748b;
  padding: 2px 8px;
  border-radius: 10px;
  font-size: 12px;
  margin-left: 6px;
}
</style>
