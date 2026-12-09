<template>
  <section class="panel-section">
    <div class="panel-header ports-header">
      <div>
        <h1 class="panel-title">端口与出入站监控</h1>
        <p class="panel-subtitle">
          实时探测服务器开放监听端口、占用进程/Docker 容器、入站与出站连接流向及防火墙放行策略
        </p>
      </div>
      <div class="header-actions">
        <span v-if="report?.toolUsed" class="tool-badge mono-val">
          采集器: {{ report.toolUsed }}
        </span>
        <span v-if="report?.collectedAt" class="time-badge tabular-nums">
          更新于 {{ formatTime(report.collectedAt) }}
        </span>
        <el-button
          size="small"
          class="apple-btn"
          :loading="loading"
          @click="fetchReport(true)"
        >
          <AppIcon name="refresh" :size="13" style="margin-right: 4px;" />
          刷新端口与连接
        </el-button>
      </div>
    </div>

    <!-- 错误提示条（支持一键重试） -->
    <div v-if="errorMsg && !loading" class="error-banner">
      <div class="error-left">
        <AppIcon name="warning" :size="16" />
        <span>采集端口与出入站状态失败：{{ errorMsg }}</span>
      </div>
      <el-button size="small" type="primary" @click="fetchReport(true)">
        重试采集
      </el-button>
    </div>

    <!-- 顶部 5 项核心指标概览 -->
    <div class="summary-grid">
      <div class="summary-card">
        <div class="summary-label">开启监听端口</div>
        <div class="summary-value tabular-nums">
          <strong>{{ summary.listeningTotal }}</strong>
          <span class="summary-unit">个端口</span>
        </div>
        <div class="summary-sub tabular-nums">
          <span class="sub-warn">公网/全网 {{ summary.publicListening }}</span>
          <span>·</span>
          <span>仅回环 {{ summary.loopbackListening }}</span>
          <template v-if="summary.dockerMappedListening > 0">
            <span>·</span>
            <span>容器映射 {{ summary.dockerMappedListening }}</span>
          </template>
        </div>
      </div>

      <div class="summary-card">
        <div class="summary-label">活跃连接 (ESTABLISHED)</div>
        <div class="summary-value tabular-nums">
          <strong class="accent-text">{{ summary.activeEstablished }}</strong>
          <span class="summary-unit">条会话</span>
        </div>
        <div class="summary-sub tabular-nums">
          <span>入站接入 {{ summary.inboundCount }} 条</span>
          <span v-if="summary.connectionsTruncated" class="sub-muted">· 明细已采样截断</span>
        </div>
      </div>

      <div class="summary-card">
        <div class="summary-label">出站端口去向</div>
        <div class="summary-value tabular-nums">
          <strong>{{ summary.outboundTargetCount }}</strong>
          <span class="summary-unit">组目标</span>
        </div>
        <div class="summary-sub tabular-nums">
          <span>累计 {{ summary.outboundCount }} 条本机主动出站连接</span>
        </div>
      </div>

      <div class="summary-card">
        <div class="summary-label">等待与半关闭连接</div>
        <div class="summary-value tabular-nums">
          <strong :class="{ 'danger-text': summary.closeWaitCount > 20 }">
            {{ summary.timeWaitCount }} / {{ summary.closeWaitCount }}
          </strong>
        </div>
        <div class="summary-sub tabular-nums">
          <span>TIME_WAIT {{ summary.timeWaitCount }}</span>
          <span>·</span>
          <span :class="{ 'danger-text': summary.closeWaitCount > 0 }">
            CLOSE_WAIT {{ summary.closeWaitCount }}
          </span>
        </div>
      </div>

      <div class="summary-card firewall-card" @click="subTab = 'firewall'">
        <div class="summary-label">系统防火墙策略</div>
        <div class="summary-value">
          <span class="fw-engine-pill" :class="firewallBadgeClass">
            {{ firewallEngineLabel }}
          </span>
        </div>
        <div class="summary-sub" :title="report?.firewall?.summary">
          {{ firewallCardDesc }}
        </div>
      </div>
    </div>

    <!-- Socket 状态分布交互条（点击即跳转明细并过滤） -->
    <div v-if="report?.stateCounts && report.stateCounts.length > 0" class="state-strip">
      <span class="state-strip-title">连接状态分布：</span>
      <button
        v-for="sc in report.stateCounts"
        :key="sc.state"
        type="button"
        class="state-pill tabular-nums"
        :class="statePillClass(sc.state)"
        @click="jumpWithStateFilter(sc.state)"
      >
        <span>{{ sc.state }}</span>
        <strong>{{ sc.count }}</strong>
      </button>
    </div>

    <!-- 主功能视图切换与筛选工具栏 -->
    <div class="toolbar-row">
      <div class="subtab-group" role="tablist" aria-label="端口状态视图">
        <button
          type="button"
          class="subtab-btn"
          :class="{ active: subTab === 'listening' }"
          @click="subTab = 'listening'"
        >
          开启与监听端口 ({{ report?.listeningPorts?.length || 0 }})
        </button>
        <button
          type="button"
          class="subtab-btn"
          :class="{ active: subTab === 'inbound' }"
          @click="subTab = 'inbound'"
        >
          入站端口流量 ({{ inboundConnections.length }})
        </button>
        <button
          type="button"
          class="subtab-btn"
          :class="{ active: subTab === 'outbound' }"
          @click="subTab = 'outbound'"
        >
          出站端口流量 ({{ outboundConnections.length }})
        </button>
        <button
          type="button"
          class="subtab-btn"
          :class="{ active: subTab === 'firewall' }"
          @click="subTab = 'firewall'"
        >
          防火墙出入规则
        </button>
      </div>

      <div v-if="subTab !== 'firewall'" class="filter-right">
        <el-input
          v-model="searchQuery"
          size="small"
          clearable
          placeholder="筛选端口 / 进程 / IP / 容器..."
          style="width: 240px;"
        />
      </div>
    </div>

    <!-- 1. 开启与监听端口 -->
    <div v-if="subTab === 'listening'" class="tab-body">
      <div class="chip-bar">
        <button
          v-for="opt in listenFilterOptions"
          :key="opt.key"
          type="button"
          class="chip-btn"
          :class="{ active: listenFilter === opt.key }"
          @click="listenFilter = opt.key"
        >
          {{ opt.label }}
        </button>
      </div>

      <div class="surface-box table-wrap">
        <el-table
          v-loading="loading && !report"
          :data="filteredListeningPorts"
          style="width: 100%;"
          stripe
          :empty-text="loading ? '正在嗅探服务器端口...' : '暂无符合条件的监听端口'"
        >
          <el-table-column prop="port" label="开放端口" width="145" sortable>
            <template #default="{ row }">
              <div class="port-cell">
                <span class="port-num mono-val tabular-nums">:{{ row.port }}</span>
                <span v-if="row.serviceHint" class="hint-tag" :title="row.serviceHint">
                  {{ row.serviceHint }}
                </span>
              </div>
            </template>
          </el-table-column>

          <el-table-column prop="protocol" label="协议" width="90">
            <template #default="{ row }">
              <span class="proto-pill mono-val">{{ row.protocol.toUpperCase() }}</span>
            </template>
          </el-table-column>

          <el-table-column prop="bindAddress" label="绑定与暴露面" min-width="175">
            <template #default="{ row }">
              <div class="bind-cell">
                <span class="mono-val">{{ displayBindIP(row.bindAddress) }}</span>
                <span
                  class="exposure-tag"
                  :class="row.exposure === 'public' ? 'tag-warn' : 'tag-muted'"
                >
                  {{ row.exposure === 'public' ? '全网/局域网监听' : '仅本机回环' }}
                </span>
              </div>
            </template>
          </el-table-column>

          <el-table-column label="占用进程 / Docker 容器" min-width="240">
            <template #default="{ row }">
              <div class="proc-cell">
                <div class="proc-title-row">
                  <span v-if="row.containerName" class="container-badge">
                    容器 · {{ row.containerName }}
                  </span>
                  <span v-if="row.processName" class="proc-name mono-val">
                    {{ row.processName }}
                  </span>
                  <span v-else-if="!row.containerName" class="muted-text">未知进程 (需 root)</span>
                  <span v-if="row.pid" class="pid-pill tabular-nums">PID {{ row.pid }}</span>
                </div>
                <div
                  v-if="row.image"
                  class="proc-cmd mono-val"
                  :title="settingsStore.hideSensitive ? '' : row.image"
                >
                  镜像: {{ settingsStore.maskImage(row.image) }}
                </div>
                <div
                  v-else-if="row.processCommand"
                  class="proc-cmd mono-val"
                  :title="settingsStore.hideSensitive ? '' : row.processCommand"
                >
                  {{ formatCmdDisplay(row.processCommand, row.processName) }}
                </div>
              </div>
            </template>
          </el-table-column>

          <el-table-column label="防火墙出入状态" min-width="190">
            <template #default="{ row }">
              <div class="fw-status-cell" :title="row.firewallNote">
                <span class="fw-dot-pill" :class="`fw-${row.firewallStatus}`">
                  {{ formatFirewallStatusLabel(row.firewallStatus) }}
                </span>
                <span v-if="row.firewallNote" class="fw-note-sub">
                  {{ row.firewallNote }}
                </span>
              </div>
            </template>
          </el-table-column>

          <el-table-column label="入站连接" width="135" sortable sort-by="establishedCount">
            <template #default="{ row }">
              <button
                v-if="row.totalConnCount > 0"
                type="button"
                class="conn-drill-btn tabular-nums"
                title="点击查看接入该端口的来源连接明细"
                @click="drillDownInboundPort(row.port)"
              >
                活跃 {{ row.establishedCount }} / 共 {{ row.totalConnCount }} →
              </button>
              <span v-else class="muted-text tabular-nums">暂无活跃连接</span>
            </template>
          </el-table-column>
        </el-table>
      </div>
    </div>

    <!-- 2. 入站端口流量（外部连入本机） -->
    <div v-else-if="subTab === 'inbound'" class="tab-body">
      <div class="chip-bar">
        <button
          v-for="opt in scopeFilterOptions"
          :key="opt.key"
          type="button"
          class="chip-btn"
          :class="{ active: scopeFilter === opt.key }"
          @click="scopeFilter = opt.key"
        >
          {{ opt.label }}
        </button>

        <el-select
          v-model="connStateFilter"
          size="small"
          clearable
          placeholder="全部 Socket 状态"
          style="width: 170px; margin-left: auto;"
        >
          <el-option label="全部状态" value="" />
          <el-option
            v-for="sc in report?.stateCounts || []"
            :key="sc.state"
            :label="`${sc.state} (${sc.count})`"
            :value="sc.state"
          />
        </el-select>
      </div>

      <div class="surface-box table-wrap">
        <el-table
          v-loading="loading && !report"
          :data="filteredInboundConnections"
          style="width: 100%;"
          stripe
          empty-text="暂无匹配的入站连接"
        >
          <el-table-column label="方向" width="84">
            <template #default>
              <span class="dir-pill dir-in">↓ 入站</span>
            </template>
          </el-table-column>

          <el-table-column prop="localPort" label="本机服务端口" width="175" sortable>
            <template #default="{ row }">
              <div class="port-cell">
                <span class="port-num mono-val tabular-nums">:{{ row.localPort }}</span>
                <span class="proto-mini mono-val">{{ row.protocol.toUpperCase() }}</span>
                <span v-if="row.serviceHint" class="hint-tag">{{ row.serviceHint }}</span>
              </div>
            </template>
          </el-table-column>

          <el-table-column label="来源远端地址:端口" min-width="220">
            <template #default="{ row }">
              <div class="addr-cell">
                <span class="mono-val tabular-nums">
                  {{ displayRemoteAddr(row.remoteAddress) }}:{{ row.remotePort }}
                </span>
                <span class="scope-tag" :class="`scope-${row.scope}`">
                  {{ formatScopeLabel(row.scope) }}
                </span>
              </div>
            </template>
          </el-table-column>

          <el-table-column prop="state" label="连接状态" width="135">
            <template #default="{ row }">
              <span class="state-badge" :class="statePillClass(row.state)">
                {{ row.state }}
              </span>
            </template>
          </el-table-column>

          <el-table-column label="处理进程" min-width="200">
            <template #default="{ row }">
              <div class="proc-title-row">
                <span v-if="row.processName" class="proc-name mono-val">{{ row.processName }}</span>
                <span v-else class="muted-text">-</span>
                <span v-if="row.pid" class="pid-pill tabular-nums">PID {{ row.pid }}</span>
              </div>
            </template>
          </el-table-column>
        </el-table>
      </div>
    </div>

    <!-- 3. 出站端口流量（本机主动连往外部） -->
    <div v-else-if="subTab === 'outbound'" class="tab-body">
      <div class="chip-bar">
        <div class="mode-switch">
          <button
            type="button"
            class="mode-btn"
            :class="{ active: outboundMode === 'agg' }"
            @click="outboundMode = 'agg'"
          >
            按目标端口聚合 ({{ filteredOutboundTargets.length }})
          </button>
          <button
            type="button"
            class="mode-btn"
            :class="{ active: outboundMode === 'raw' }"
            @click="outboundMode = 'raw'"
          >
            实时出站连接明细 ({{ filteredOutboundConnections.length }})
          </button>
        </div>

        <button
          v-for="opt in scopeFilterOptions"
          :key="opt.key"
          type="button"
          class="chip-btn"
          :class="{ active: scopeFilter === opt.key }"
          @click="scopeFilter = opt.key"
        >
          {{ opt.label }}
        </button>

        <el-select
          v-if="outboundMode === 'raw'"
          v-model="connStateFilter"
          size="small"
          clearable
          placeholder="全部 Socket 状态"
          style="width: 170px; margin-left: auto;"
        >
          <el-option label="全部状态" value="" />
          <el-option
            v-for="sc in report?.stateCounts || []"
            :key="sc.state"
            :label="`${sc.state} (${sc.count})`"
            :value="sc.state"
          />
        </el-select>
      </div>

      <!-- 出站汇总表格 -->
      <div v-if="outboundMode === 'agg'" class="surface-box table-wrap">
        <el-table
          v-loading="loading && !report"
          :data="filteredOutboundTargets"
          style="width: 100%;"
          stripe
          empty-text="暂无匹配的出站目标端口"
        >
          <el-table-column label="方向" width="84">
            <template #default>
              <span class="dir-pill dir-out">↑ 出站</span>
            </template>
          </el-table-column>

          <el-table-column prop="remotePort" label="目的端口" width="170" sortable>
            <template #default="{ row }">
              <div class="port-cell">
                <span class="port-num mono-val tabular-nums">:{{ row.remotePort }}</span>
                <span class="proto-mini mono-val">{{ row.protocol.toUpperCase() }}</span>
                <span v-if="row.serviceHint" class="hint-tag">{{ row.serviceHint }}</span>
              </div>
            </template>
          </el-table-column>

          <el-table-column label="目标服务器地址" min-width="210">
            <template #default="{ row }">
              <div class="addr-cell">
                <span class="mono-val tabular-nums">{{ displayRemoteAddr(row.remoteAddress) }}</span>
                <span class="scope-tag" :class="`scope-${row.scope}`">
                  {{ formatScopeLabel(row.scope) }}
                </span>
              </div>
            </template>
          </el-table-column>

          <el-table-column label="发起进程" min-width="180">
            <template #default="{ row }">
              <div class="proc-title-row">
                <span v-if="row.processName" class="proc-name mono-val">{{ row.processName }}</span>
                <span v-else class="muted-text">系统/未归属</span>
                <span v-if="row.pid" class="pid-pill tabular-nums">PID {{ row.pid }}</span>
              </div>
            </template>
          </el-table-column>

          <el-table-column label="连接总数 / 活跃" width="150" sortable sort-by="establishedCount">
            <template #default="{ row }">
              <span class="tabular-nums">
                <strong>{{ row.establishedCount }}</strong> 活跃 / 共 {{ row.totalCount }}
              </span>
            </template>
          </el-table-column>

          <el-table-column prop="statesSummary" label="状态构成" min-width="180">
            <template #default="{ row }">
              <span class="mono-val muted-text">{{ row.statesSummary }}</span>
            </template>
          </el-table-column>
        </el-table>
      </div>

      <!-- 实时出站明细表格 -->
      <div v-else class="surface-box table-wrap">
        <el-table
          v-loading="loading && !report"
          :data="filteredOutboundConnections"
          style="width: 100%;"
          stripe
          empty-text="暂无匹配的出站连接明细"
        >
          <el-table-column label="方向" width="84">
            <template #default>
              <span class="dir-pill dir-out">↑ 出站</span>
            </template>
          </el-table-column>

          <el-table-column label="本机源端口" width="150">
            <template #default="{ row }">
              <span class="mono-val tabular-nums">
                {{ displayBindIP(row.localAddress) }}:{{ row.localPort }}
              </span>
            </template>
          </el-table-column>

          <el-table-column prop="remotePort" label="连接远端目标:端口" min-width="235" sortable>
            <template #default="{ row }">
              <div class="addr-cell">
                <span class="mono-val tabular-nums">
                  <strong>{{ displayRemoteAddr(row.remoteAddress) }}:{{ row.remotePort }}</strong>
                </span>
                <span class="scope-tag" :class="`scope-${row.scope}`">
                  {{ formatScopeLabel(row.scope) }}
                </span>
                <span v-if="row.serviceHint" class="hint-tag">{{ row.serviceHint }}</span>
              </div>
            </template>
          </el-table-column>

          <el-table-column prop="state" label="状态" width="130">
            <template #default="{ row }">
              <span class="state-badge" :class="statePillClass(row.state)">
                {{ row.state }}
              </span>
            </template>
          </el-table-column>

          <el-table-column label="发起进程" min-width="190">
            <template #default="{ row }">
              <div class="proc-title-row">
                <span v-if="row.processName" class="proc-name mono-val">{{ row.processName }}</span>
                <span v-else class="muted-text">-</span>
                <span v-if="row.pid" class="pid-pill tabular-nums">PID {{ row.pid }}</span>
              </div>
            </template>
          </el-table-column>
        </el-table>
      </div>
    </div>

    <!-- 4. 防火墙与出入站策略 -->
    <div v-else class="tab-body">
      <div v-if="report?.firewall" class="fw-overview-card">
        <div class="fw-ov-head">
          <div class="fw-ov-title">
            <span class="fw-engine-pill" :class="firewallBadgeClass">
              {{ firewallEngineLabel }}
            </span>
            <span class="fw-ov-summary">{{ report.firewall.summary }}</span>
          </div>
        </div>

        <div class="fw-policy-grid">
          <div class="fw-policy-box">
            <div class="fw-policy-label">默认入站策略 (Inbound)</div>
            <div class="fw-policy-val">{{ report.firewall.defaultInbound || '未检测到显式默认策略' }}</div>
          </div>
          <div class="fw-policy-box">
            <div class="fw-policy-label">默认出站策略 (Outbound)</div>
            <div class="fw-policy-val">{{ report.firewall.defaultOutbound || '未检测到显式默认策略' }}</div>
          </div>
        </div>

        <div v-if="report.firewall.allowedServices && report.firewall.allowedServices.length > 0" class="fw-services-row">
          <span class="fw-services-label">已放行系统服务：</span>
          <span
            v-for="svc in report.firewall.allowedServices"
            :key="svc"
            class="svc-pill mono-val"
          >
            {{ svc }}
          </span>
        </div>
      </div>

      <div class="fw-tables-grid">
        <div class="surface-box table-wrap">
          <div class="box-title-bar">
            <span>入站放行 / 拦截规则 ({{ report?.firewall?.allowedPorts?.length || 0 }})</span>
          </div>
          <el-table
            :data="report?.firewall?.allowedPorts || []"
            style="width: 100%;"
            stripe
            empty-text="暂无单独配置的入站端口规则（遵循默认入站策略）"
          >
            <el-table-column prop="portSpec" label="端口 / 范围" width="130">
              <template #default="{ row }">
                <span class="port-num mono-val tabular-nums">{{ row.portSpec }}</span>
              </template>
            </el-table-column>
            <el-table-column prop="protocol" label="协议" width="85">
              <template #default="{ row }">
                <span class="proto-pill mono-val">{{ (row.protocol || 'any').toUpperCase() }}</span>
              </template>
            </el-table-column>
            <el-table-column prop="action" label="动作" width="90">
              <template #default="{ row }">
                <span :class="row.action === 'allow' ? 'pill-ok' : 'pill-danger'">
                  {{ row.action === 'allow' ? '放行' : '拦截' }}
                </span>
              </template>
            </el-table-column>
            <el-table-column prop="zoneOrChain" label="Zone / 链" width="120" />
            <el-table-column prop="source" label="来源 / 说明" min-width="140">
              <template #default="{ row }">
                <span class="mono-val">{{ row.source || 'All' }}</span>
              </template>
            </el-table-column>
          </el-table>
        </div>

        <div class="surface-box table-wrap">
          <div class="box-title-bar">
            <span>出站策略规则 ({{ report?.firewall?.outboundRules?.length || 0 }})</span>
          </div>
          <el-table
            :data="report?.firewall?.outboundRules || []"
            style="width: 100%;"
            stripe
            empty-text="未配置额外出站限制（遵循系统默认出站策略）"
          >
            <el-table-column prop="portSpec" label="目的端口" width="130">
              <template #default="{ row }">
                <span class="port-num mono-val tabular-nums">{{ row.portSpec || '全部' }}</span>
              </template>
            </el-table-column>
            <el-table-column prop="protocol" label="协议" width="85">
              <template #default="{ row }">
                <span class="proto-pill mono-val">{{ (row.protocol || 'any').toUpperCase() }}</span>
              </template>
            </el-table-column>
            <el-table-column prop="action" label="动作" width="90">
              <template #default="{ row }">
                <span :class="row.action === 'allow' ? 'pill-ok' : 'pill-danger'">
                  {{ row.action === 'allow' ? '放行' : '拦截' }}
                </span>
              </template>
            </el-table-column>
            <el-table-column prop="zoneOrChain" label="规则链" min-width="120" />
          </el-table>
        </div>
      </div>

      <el-collapse
        v-if="report?.firewall?.rawRules && report.firewall.rawRules.length > 0"
        class="raw-rules-collapse"
      >
        <el-collapse-item :title="`查看防火墙原始规则文本（${report.firewall.rawRules.length} 行）`" name="raw">
          <pre class="raw-rules-pre mono-val">{{ report.firewall.rawRules.join('\n') }}</pre>
        </el-collapse-item>
      </el-collapse>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import {
  getServerPorts,
  ListeningPortItem,
  OutboundTargetAgg,
  PortOverviewReport,
  PortSummaryStats,
  SocketConnItem
} from '../api'
import { useSettingsStore } from '../store/settings'
import AppIcon from './AppIcon.vue'

const props = defineProps<{
  serverId: string
}>()

const emit = defineEmits<{
  (e: 'loaded', stats: PortSummaryStats): void
}>()

const settingsStore = useSettingsStore()

const loading = ref(false)
const errorMsg = ref('')
const report = ref<PortOverviewReport | null>(null)

const subTab = ref<'listening' | 'inbound' | 'outbound' | 'firewall'>('listening')
const listenFilter = ref<'all' | 'public' | 'loopback' | 'docker' | 'connected'>('all')
const scopeFilter = ref<'all' | 'wan' | 'lan' | 'loopback'>('all')
const outboundMode = ref<'agg' | 'raw'>('agg')
const connStateFilter = ref('')
const searchQuery = ref('')

const listenFilterOptions = [
  { key: 'all', label: '全部监听' },
  { key: 'public', label: '公网/全网监听' },
  { key: 'loopback', label: '仅本机回环' },
  { key: 'docker', label: 'Docker 映射' },
  { key: 'connected', label: '已有入站连接' }
] as const

const scopeFilterOptions = [
  { key: 'all', label: '全部网络范围' },
  { key: 'wan', label: '外部公网 (WAN)' },
  { key: 'lan', label: '内网互通 (LAN)' },
  { key: 'loopback', label: '本机回环 (Loopback)' }
] as const

const summary = computed<PortSummaryStats>(() => {
  return (
    report.value?.summary || {
      listeningTotal: 0,
      publicListening: 0,
      loopbackListening: 0,
      dockerMappedListening: 0,
      activeEstablished: 0,
      inboundCount: 0,
      outboundCount: 0,
      outboundTargetCount: 0,
      timeWaitCount: 0,
      closeWaitCount: 0,
      connectionsTruncated: false
    }
  )
})

const parseTerms = (raw: string): string[] =>
  raw
    .trim()
    .toLowerCase()
    .split(/[\s,，]+/)
    .filter(Boolean)

const matchTerms = (fields: Array<string | number | undefined>, terms: string[]): boolean => {
  if (terms.length === 0) return true
  const haystack = fields
    .map((f) => (f === undefined || f === null ? '' : String(f).toLowerCase()))
    .join(' ')
  return terms.every((t) => haystack.includes(t))
}

const filteredListeningPorts = computed<ListeningPortItem[]>(() => {
  let list = report.value?.listeningPorts || []
  switch (listenFilter.value) {
    case 'public':
      list = list.filter((it) => it.exposure === 'public')
      break
    case 'loopback':
      list = list.filter((it) => it.exposure === 'loopback')
      break
    case 'docker':
      list = list.filter((it) => Boolean(it.containerName))
      break
    case 'connected':
      list = list.filter((it) => it.totalConnCount > 0)
      break
  }
  const terms = parseTerms(searchQuery.value)
  if (terms.length > 0) {
    list = list.filter((it) =>
      matchTerms(
        [
          it.port,
          it.protocol,
          it.bindAddress,
          it.processName,
          it.processCommand,
          it.serviceHint,
          it.containerName,
          it.image,
          it.pid
        ],
        terms
      )
    )
  }
  return list
})

const inboundConnections = computed<SocketConnItem[]>(() =>
  (report.value?.connections || []).filter((c) => c.direction === 'inbound')
)

const outboundConnections = computed<SocketConnItem[]>(() =>
  (report.value?.connections || []).filter((c) => c.direction === 'outbound')
)

const filterConnList = (source: SocketConnItem[]): SocketConnItem[] => {
  let list = source
  if (scopeFilter.value !== 'all') {
    list = list.filter((c) => c.scope === scopeFilter.value)
  }
  if (connStateFilter.value) {
    list = list.filter((c) => c.state === connStateFilter.value)
  }
  const terms = parseTerms(searchQuery.value)
  if (terms.length > 0) {
    list = list.filter((c) =>
      matchTerms(
        [
          c.localPort,
          c.remotePort,
          c.localAddress,
          c.remoteAddress,
          c.protocol,
          c.state,
          c.processName,
          c.processCommand,
          c.serviceHint,
          c.pid
        ],
        terms
      )
    )
  }
  return list
}

const filteredInboundConnections = computed(() => filterConnList(inboundConnections.value))
const filteredOutboundConnections = computed(() => filterConnList(outboundConnections.value))

const filteredOutboundTargets = computed<OutboundTargetAgg[]>(() => {
  let list = report.value?.outboundTargets || []
  if (scopeFilter.value !== 'all') {
    list = list.filter((o) => o.scope === scopeFilter.value)
  }
  const terms = parseTerms(searchQuery.value)
  if (terms.length > 0) {
    list = list.filter((o) =>
      matchTerms(
        [o.remotePort, o.remoteAddress, o.protocol, o.processName, o.serviceHint, o.statesSummary, o.pid],
        terms
      )
    )
  }
  return list
})

const firewallEngineLabel = computed(() => {
  const fw = report.value?.firewall
  if (!fw) return '检测中...'
  if (fw.permissionDenied) return `${fw.engine} (权限受限)`
  if (!fw.active) return fw.engine === 'none' ? '未开启本机防火墙' : `${fw.engine} (未启用)`
  return `${fw.engine} 已开启`
})

const firewallBadgeClass = computed(() => {
  const fw = report.value?.firewall
  if (!fw) return 'fw-unknown'
  if (fw.permissionDenied) return 'fw-unknown'
  if (!fw.active) return 'fw-inactive'
  return 'fw-allowed'
})

const firewallCardDesc = computed(() => {
  const fw = report.value?.firewall
  if (!fw) return '等待采集'
  if (fw.permissionDenied) return '非 root 账号，暂不能读取内核防火墙规则'
  if (!fw.active) return '未启用本机防火墙（请结合云安全组核查）'
  return `入站 ${fw.defaultInbound || '默认拦截'} / 出站 ${fw.defaultOutbound || '默认放行'}`
})

const isLoopbackOrWildcard = (addr?: string) => {
  const a = (addr || '').trim()
  return a === '0.0.0.0' || a === '::' || a === '*' || a === '127.0.0.1' || a === '::1' || a === '::ffff:127.0.0.1'
}

const displayBindIP = (addr?: string) => {
  const a = (addr || '').trim()
  if (!a) return '-'
  if (isLoopbackOrWildcard(a)) return a
  return settingsStore.maskNetworkAddr(a)
}

const displayRemoteAddr = (addr?: string) => {
  const a = (addr || '').trim()
  if (!a) return '-'
  if (isLoopbackOrWildcard(a)) return a
  return settingsStore.maskNetworkAddr(a)
}

const formatCmdDisplay = (cmd?: string, proc?: string) => {
  if (!cmd) return ''
  if (settingsStore.hideSensitive) {
    return proc ? `${proc} (已脱敏启动参数)` : '启动参数已脱敏'
  }
  return cmd
}

const formatScopeLabel = (scope: string) => {
  if (scope === 'wan') return '外部公网'
  if (scope === 'lan') return '内网私网'
  return '本机回环'
}

const formatFirewallStatusLabel = (status: string) => {
  switch (status) {
    case 'allowed':
      return '已放行 / 本地'
    case 'blocked':
      return '本机防火墙未放行'
    case 'inactive':
      return '无本机防火墙拦截'
    default:
      return '防火墙权限未知'
  }
}

const statePillClass = (state: string) => {
  if (state === 'ESTABLISHED') return 'st-ok'
  if (state === 'CLOSE_WAIT' || state === 'SYN_RECV') return 'st-danger'
  if (state === 'TIME_WAIT' || state === 'FIN_WAIT1' || state === 'FIN_WAIT2') return 'st-warn'
  return 'st-muted'
}

const formatTime = (iso: string) => {
  const d = new Date(iso)
  if (isNaN(d.getTime())) return iso
  return d.toLocaleTimeString()
}

const drillDownInboundPort = (port: number) => {
  subTab.value = 'inbound'
  scopeFilter.value = 'all'
  connStateFilter.value = ''
  searchQuery.value = String(port)
}

const jumpWithStateFilter = (state: string) => {
  connStateFilter.value = state
  if (subTab.value === 'listening' || subTab.value === 'firewall') {
    subTab.value = 'inbound'
  } else if (subTab.value === 'outbound') {
    outboundMode.value = 'raw'
  }
}

const fetchReport = async (force = false) => {
  if (!props.serverId || loading.value) return
  loading.value = true
  errorMsg.value = ''
  try {
    const res: any = await getServerPorts(props.serverId, force)
    const data: PortOverviewReport | undefined = res?.data
    if (data) {
      report.value = data
      emit('loaded', data.summary)
    }
  } catch (err: any) {
    errorMsg.value = err?.message || '未知网络错误'
  } finally {
    loading.value = false
  }
}

watch(
  () => props.serverId,
  () => {
    report.value = null
    searchQuery.value = ''
    connStateFilter.value = ''
    fetchReport(false)
  }
)

onMounted(() => {
  fetchReport(false)
})

defineExpose({
  refresh: fetchReport
})
</script>

<style scoped>
.panel-section {
  width: 100%;
  max-width: none;
  margin: 0;
}

.panel-header {
  display: flex;
  justify-content: space-between;
  align-items: flex-end;
  margin-bottom: 16px;
}

.panel-title {
  font-size: 19px;
  font-weight: 600;
  color: var(--ink-primary);
  line-height: 1.3;
  margin: 0;
}

.panel-subtitle {
  font-size: 12.5px;
  color: var(--ink-muted);
  margin: 2px 0 0;
}

.table-wrap {
  padding: 6px 10px;
}

.apple-btn {
  height: 30px;
  padding: 0 12px;
  font-size: 12.5px;
}

.ports-header {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  gap: 16px;
  flex-wrap: wrap;
}

.header-actions {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}

.tool-badge,
.time-badge {
  font-size: 12px;
  color: var(--ink-muted);
  background: var(--bg-subtle);
  padding: 4px 10px;
  border-radius: var(--radius-pill);
  border: 1px solid var(--border-hairline);
}

.error-banner {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 12px 16px;
  margin-bottom: 16px;
  border-radius: var(--radius-md);
  background: var(--status-danger-bg);
  border: 1px solid var(--status-danger-border);
  color: var(--status-danger);
  font-size: 13px;
}

.error-left {
  display: flex;
  align-items: center;
  gap: 8px;
}

.summary-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(210px, 1fr));
  gap: 12px;
  margin-bottom: 14px;
}

.summary-card {
  background: var(--bg-surface);
  border: 1px solid var(--border-hairline);
  border-radius: var(--radius-lg);
  padding: 14px 16px;
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.firewall-card {
  cursor: pointer;
  transition: border-color 0.16s ease;
}

.firewall-card:hover {
  border-color: var(--accent-primary);
}

.summary-label {
  font-size: 12px;
  font-weight: 500;
  color: var(--ink-muted);
}

.summary-value {
  font-size: 22px;
  font-weight: 700;
  color: var(--ink-primary);
  display: flex;
  align-items: baseline;
  gap: 6px;
}

.summary-unit {
  font-size: 12px;
  font-weight: 500;
  color: var(--ink-muted);
}

.summary-sub {
  font-size: 11.5px;
  color: var(--ink-secondary);
  display: flex;
  flex-wrap: wrap;
  gap: 5px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.accent-text {
  color: var(--accent-primary);
}

.sub-warn {
  color: var(--status-warn);
  font-weight: 600;
}

.sub-muted,
.muted-text {
  color: var(--ink-muted);
}

.danger-text {
  color: var(--status-danger);
  font-weight: 600;
}

.state-strip {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  padding: 10px 14px;
  margin-bottom: 14px;
  background: var(--bg-surface);
  border: 1px solid var(--border-hairline);
  border-radius: var(--radius-md);
}

.state-strip-title {
  font-size: 12px;
  font-weight: 600;
  color: var(--ink-secondary);
}

.state-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 3px 10px;
  border-radius: var(--radius-pill);
  font-size: 11.5px;
  font-weight: 500;
  border: 1px solid transparent;
  cursor: pointer;
  transition: opacity 0.15s ease;
}

.state-pill:hover {
  opacity: 0.85;
}

.st-ok {
  background: var(--status-ok-bg);
  color: var(--status-ok);
  border-color: var(--status-ok-border);
}

.st-warn {
  background: var(--status-warn-bg);
  color: var(--status-warn);
  border-color: var(--status-warn-border);
}

.st-danger {
  background: var(--status-danger-bg);
  color: var(--status-danger);
  border-color: var(--status-danger-border);
}

.st-muted {
  background: var(--bg-subtle);
  color: var(--ink-secondary);
  border-color: var(--border-hairline);
}

.toolbar-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 12px;
  margin-bottom: 12px;
}

.subtab-group {
  display: inline-flex;
  flex-wrap: wrap;
  padding: 3px;
  border-radius: var(--radius-md);
  background: var(--seg-track-bg);
  border: 1px solid var(--seg-track-border);
  gap: 4px;
}

.subtab-btn {
  border: 1px solid transparent;
  background: transparent;
  color: var(--ink-secondary);
  padding: 6px 12px;
  border-radius: 7px;
  font-size: 12.5px;
  font-weight: 500;
  cursor: pointer;
  transition: all 0.15s ease;
}

.subtab-btn.active {
  background: var(--seg-active-bg);
  color: var(--seg-active-text);
  border-color: var(--seg-active-border);
  box-shadow: var(--seg-active-shadow);
  font-weight: 600;
}

.chip-bar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  margin-bottom: 12px;
}

.chip-btn {
  padding: 5px 12px;
  border-radius: var(--radius-pill);
  border: 1px solid var(--border-hairline);
  background: var(--bg-surface);
  color: var(--ink-secondary);
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  transition: all 0.14s ease;
}

.chip-btn.active {
  background: var(--chip-active-bg);
  border-color: var(--chip-active-border);
  color: var(--chip-active-text);
}

.mode-switch {
  display: inline-flex;
  background: var(--seg-track-bg);
  border: 1px solid var(--seg-track-border);
  border-radius: var(--radius-sm);
  padding: 2px;
  gap: 2px;
}

.mode-btn {
  border: none;
  background: transparent;
  color: var(--ink-secondary);
  padding: 4px 10px;
  border-radius: 5px;
  font-size: 12px;
  cursor: pointer;
}

.mode-btn.active {
  background: var(--seg-active-bg);
  color: var(--seg-active-text);
  font-weight: 600;
}

.surface-box {
  background: var(--bg-surface);
  border: 1px solid var(--border-hairline);
  border-radius: var(--radius-lg);
  overflow: hidden;
}

.port-cell,
.addr-cell {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
}

.port-num {
  font-weight: 700;
  font-size: 13.5px;
  color: var(--ink-primary);
}

.hint-tag {
  font-size: 11px;
  padding: 1px 6px;
  border-radius: 4px;
  background: var(--accent-primary-soft);
  color: var(--accent-primary);
  font-weight: 500;
}

.proto-pill,
.proto-mini {
  font-size: 11px;
  font-weight: 600;
  padding: 1px 6px;
  border-radius: 4px;
  background: var(--bg-subtle);
  color: var(--ink-secondary);
  border: 1px solid var(--border-hairline);
}

.bind-cell {
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.exposure-tag,
.scope-tag {
  display: inline-block;
  width: fit-content;
  font-size: 11px;
  padding: 1px 6px;
  border-radius: 4px;
  font-weight: 500;
}

.tag-warn,
.scope-wan {
  background: var(--status-warn-bg);
  color: var(--status-warn);
}

.tag-muted,
.scope-loopback {
  background: var(--bg-subtle);
  color: var(--ink-muted);
}

.scope-lan {
  background: var(--accent-primary-soft);
  color: var(--accent-primary);
}

.proc-cell {
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.proc-title-row {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
}

.proc-name {
  font-weight: 600;
  color: var(--ink-primary);
  font-size: 12.5px;
}

.container-badge {
  font-size: 11px;
  font-weight: 600;
  padding: 1px 7px;
  border-radius: 4px;
  background: var(--accent-primary-soft);
  color: var(--accent-primary);
}

.pid-pill {
  font-size: 11px;
  color: var(--ink-muted);
  background: var(--bg-subtle);
  padding: 0 5px;
  border-radius: 4px;
}

.proc-cmd {
  font-size: 11px;
  color: var(--ink-muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  max-width: 340px;
}

.fw-status-cell {
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.fw-engine-pill,
.fw-dot-pill {
  display: inline-flex;
  align-items: center;
  width: fit-content;
  font-size: 12px;
  font-weight: 600;
  padding: 2px 9px;
  border-radius: var(--radius-pill);
}

.fw-dot-pill {
  font-size: 11px;
  padding: 1px 7px;
}

.fw-allowed {
  background: var(--status-ok-bg);
  color: var(--status-ok);
  border: 1px solid var(--status-ok-border);
}

.fw-blocked {
  background: var(--status-warn-bg);
  color: var(--status-warn);
  border: 1px solid var(--status-warn-border);
}

.fw-inactive,
.fw-unknown {
  background: var(--bg-subtle);
  color: var(--ink-secondary);
  border: 1px solid var(--border-hairline);
}

.fw-note-sub {
  font-size: 11px;
  color: var(--ink-muted);
}

.conn-drill-btn {
  border: 1px solid var(--border-hairline);
  background: var(--bg-subtle);
  color: var(--accent-primary);
  font-size: 11.5px;
  font-weight: 600;
  padding: 3px 8px;
  border-radius: var(--radius-sm);
  cursor: pointer;
}

.conn-drill-btn:hover {
  border-color: var(--accent-primary);
}

.dir-pill {
  display: inline-flex;
  align-items: center;
  font-size: 11px;
  font-weight: 600;
  padding: 2px 7px;
  border-radius: 4px;
}

.dir-in {
  background: var(--status-ok-bg);
  color: var(--status-ok);
}

.dir-out {
  background: var(--accent-primary-soft);
  color: var(--accent-primary);
}

.state-badge {
  display: inline-block;
  font-size: 11px;
  font-weight: 600;
  padding: 2px 7px;
  border-radius: 4px;
  border: 1px solid transparent;
}

.fw-overview-card {
  background: var(--bg-surface);
  border: 1px solid var(--border-hairline);
  border-radius: var(--radius-lg);
  padding: 16px;
  margin-bottom: 14px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.fw-ov-title {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px;
}

.fw-ov-summary {
  font-size: 13px;
  color: var(--ink-secondary);
}

.fw-policy-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
  gap: 10px;
}

.fw-policy-box {
  background: var(--bg-subtle);
  border: 1px solid var(--border-hairline);
  border-radius: var(--radius-md);
  padding: 10px 14px;
}

.fw-policy-label {
  font-size: 11.5px;
  color: var(--ink-muted);
  margin-bottom: 4px;
}

.fw-policy-val {
  font-size: 13px;
  font-weight: 600;
  color: var(--ink-primary);
}

.fw-services-row {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
}

.fw-services-label {
  font-size: 12px;
  color: var(--ink-secondary);
}

.svc-pill {
  font-size: 11.5px;
  padding: 2px 8px;
  border-radius: var(--radius-pill);
  background: var(--status-ok-bg);
  color: var(--status-ok);
  border: 1px solid var(--status-ok-border);
}

.fw-tables-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(380px, 1fr));
  gap: 14px;
}

.box-title-bar {
  padding: 10px 14px;
  font-size: 13px;
  font-weight: 600;
  color: var(--ink-primary);
  border-bottom: 1px solid var(--border-hairline);
  background: var(--bg-subtle);
}

.pill-ok {
  display: inline-block;
  font-size: 11.5px;
  font-weight: 600;
  padding: 1px 8px;
  border-radius: var(--radius-pill);
  background: var(--status-ok-bg);
  color: var(--status-ok);
}

.pill-danger {
  display: inline-block;
  font-size: 11.5px;
  font-weight: 600;
  padding: 1px 8px;
  border-radius: var(--radius-pill);
  background: var(--status-danger-bg);
  color: var(--status-danger);
}

.raw-rules-collapse {
  margin-top: 14px;
  border-radius: var(--radius-md);
  overflow: hidden;
  border: 1px solid var(--border-hairline);
}

.raw-rules-collapse :deep(.el-collapse-item__header) {
  padding: 0 14px;
  height: 38px;
  font-size: 12.5px;
  font-weight: 600;
  background: var(--bg-subtle);
  color: var(--ink-secondary);
}

.raw-rules-collapse :deep(.el-collapse-item__content) {
  padding: 10px 12px;
  background: var(--bg-surface);
}

.raw-rules-pre {
  margin: 0;
  padding: 12px;
  font-size: 11.5px;
  line-height: 1.55;
  color: var(--ink-secondary);
  background: var(--bg-subtle);
  max-height: 240px;
  overflow: auto;
  white-space: pre-wrap;
}

.mono-val {
  font-family: var(--font-mono);
}

.tabular-nums {
  font-variant-numeric: tabular-nums;
}
</style>
