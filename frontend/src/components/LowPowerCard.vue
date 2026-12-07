<template>
  <section class="low-power-card" aria-label="低占用事件驱动状态">
    <div class="lp-main">
      <div class="lp-head">
        <div class="lp-title-row">
          <AppIcon name="shield-bolt" :size="16" class="lp-icon" />
          <span class="lp-title">低占用事件驱动</span>
        </div>

        <el-tooltip placement="top" :content="breakdownTooltip">
          <span
            class="lp-budget-pill tabular-nums"
            :class="isWithinBudget ? 'is-ok' : 'is-warn'"
          >
            {{ totalMBText }} · 预算 &lt; 100 MB
          </span>
        </el-tooltip>
      </div>

      <p class="lp-desc tabular-nums">
        {{
          isHiddenPaused
            ? '后台休眠中（无活动轮询，空闲 0% CPU）'
            : '隐藏窗口自动停轮询（空闲 0% CPU），SSH 90s 自动释放'
        }}；关闭/切离页面自动释放可重建缓存（当前 SSH {{ activeSshConns }} 条 · 已节流 {{ savedServerCalls }} 次）。版本：v{{ version }}
      </p>
    </div>

    <div class="lp-actions">
      <button
        type="button"
        class="lp-recheck-btn"
        :disabled="checking"
        title="立即触发 Go 内存整理、回收空闲 SSH 连接并实测最新内存占用"
        @click="handleRecheck"
      >
        <AppIcon name="refresh" :size="13" :class="{ spinning: checking }" />
        <span>{{ checking ? '整理检测中...' : '重新检测' }}</span>
      </button>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, onBeforeUnmount } from 'vue'
import { ElMessage } from 'element-plus'
import AppIcon from './AppIcon.vue'
import { useLowPowerRuntime } from '../composables/useLowPowerRuntime'

const props = defineProps<{
  displayVersion?: string
}>()

const {
  runtimeStats,
  checking,
  isHiddenPaused,
  totalMBText,
  coreMBText,
  shellMBText,
  heapMBText,
  isWithinBudget,
  activeSshConns,
  savedServerCalls,
  version: backendVersion,
  mountSubscriber,
  unmountSubscriber,
  refreshRuntimeStats
} = useLowPowerRuntime()

const version = computed(() => props.displayVersion || backendVersion.value)

const breakdownTooltip = computed(() => {
  const parts = [`Go 核心: ${coreMBText.value}`, `Go 堆: ${heapMBText.value}`]
  if (shellMBText.value !== '0.0 MB') {
    parts.unshift(`桌面外壳: ${shellMBText.value}`)
  }
  const reaped = runtimeStats.value?.sshPool?.reapedConnections ?? 0
  parts.push(`已自动回收空闲 SSH: ${reaped} 次`)
  return parts.join(' | ')
})

const handleRecheck = async () => {
  await refreshRuntimeStats(true)
  const released = runtimeStats.value?.releasedConnections ?? 0
  if (released > 0) {
    ElMessage.success(`已释放缓存并回收 ${released} 条空闲 SSH 连接，当前占用 ${totalMBText.value}`)
  } else {
    ElMessage.success(`已完成低占用检测与内存整理，当前占用 ${totalMBText.value}`)
  }
}

onMounted(() => {
  mountSubscriber(true)
})

onBeforeUnmount(() => {
  unmountSubscriber()
})
</script>

<style scoped>
.low-power-card {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding: 14px 18px;
  margin-bottom: 16px;
  background: var(--bg-surface);
  border: 1px solid var(--border-hairline);
  border-radius: var(--radius-lg);
  box-shadow: var(--shadow-card);
}

.lp-main {
  flex: 1;
  min-width: 0;
}

.lp-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}

.lp-title-row {
  display: inline-flex;
  align-items: center;
  gap: 8px;
}

.lp-icon {
  color: var(--ink-secondary);
}

.lp-title {
  font-size: 14.5px;
  font-weight: 600;
  color: var(--ink-primary);
  letter-spacing: -0.01em;
}

.lp-budget-pill {
  display: inline-flex;
  align-items: center;
  padding: 2px 10px;
  border-radius: var(--radius-pill);
  font-size: 11.5px;
  font-weight: 600;
  cursor: default;
}

.lp-budget-pill.is-ok {
  background: var(--status-ok-bg);
  color: var(--status-ok);
  border: 1px solid var(--status-ok-border);
}

.lp-budget-pill.is-warn {
  background: var(--status-warn-bg);
  color: var(--status-warn);
  border: 1px solid var(--status-warn-border);
}

.lp-desc {
  margin-top: 6px;
  font-size: 12.5px;
  color: var(--ink-muted);
  line-height: 1.5;
}

.lp-actions {
  flex-shrink: 0;
  display: flex;
  align-items: center;
}

.lp-recheck-btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 30px;
  padding: 0 12px;
  border-radius: var(--radius-pill);
  border: 1px solid var(--border-strong);
  background: var(--bg-surface);
  color: var(--ink-primary);
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  transition: all 0.16s ease;
  white-space: nowrap;
}

.lp-recheck-btn:hover:not(:disabled) {
  background: var(--bg-subtle);
  border-color: var(--accent-primary);
  color: var(--accent-primary);
}

.lp-recheck-btn:disabled {
  opacity: 0.65;
  cursor: wait;
}

.spinning {
  animation: lp-spin 0.8s linear infinite;
}

@keyframes lp-spin {
  to {
    transform: rotate(360deg);
  }
}

@media (max-width: 760px) {
  .low-power-card {
    flex-direction: column;
    align-items: stretch;
  }

  .lp-actions {
    justify-content: flex-end;
  }
}
</style>
