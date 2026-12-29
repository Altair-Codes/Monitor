<template>
  <div class="detail-shell">
    <!-- 顶部 macOS 原生通栏导航 -->
    <header class="detail-topbar" @mousedown="handleHeaderMouseDown" @dblclick="handleHeaderDblClick">
      <div class="topbar-left min-w-0-safe">
        <el-button class="apple-btn" :icon="ArrowLeft" @click="goBack">返回大盘</el-button>
        <span class="divider">/</span>
        <span class="server-title">{{ currentServer?.name || '服务器详情' }}</span>
        <span v-if="currentServer?.group" class="os-pill">{{ currentServer.group }}</span>
        <span class="host-pill tabular-nums">{{ settingsStore.maskHost(currentServer?.host, currentServer?.port) }}</span>
        <span v-if="metrics" class="os-pill server-os-pill">{{ metrics.os }}</span>
      </div>

      <div class="topbar-right">
        <!-- 非“系统与性能监控”页签下悬浮显示实时遥测胶囊；切回监控总览时科技感高斯模糊隐退 -->
        <Transition name="hud-glass">
          <button
            v-if="metrics && activeTab !== 'metrics'"
            type="button"
            class="topbar-hud-pill tabular-nums"
            title="点击切换到系统与性能监控视图"
            @click="activeTab = 'metrics'"
          >
            <span class="hud-item">
              <span class="hud-dot" :class="getHudToneClass(metrics.cpu.usagePercent)"></span>
              <span class="hud-k">CPU</span>
              <span class="hud-v">{{ Math.round(metrics.cpu.usagePercent) }}%</span>
            </span>
            <span class="hud-sep"></span>
            <span
              class="hud-item"
              :title="`内存 ${formatHudBytes(metrics.memory.usedBytes)} / ${formatHudBytes(metrics.memory.totalBytes)}`"
            >
              <span class="hud-dot" :class="getHudToneClass(metrics.memory.usagePercent)"></span>
              <span class="hud-k">内存</span>
              <span class="hud-v">{{ Math.round(metrics.memory.usagePercent) }}%</span>
            </span>
            <span class="hud-sep hud-uptime-part"></span>
            <span class="hud-item hud-uptime-part" :title="`持续运行: ${metrics.uptimeStr || '-'}`">
              <span class="hud-k">运行</span>
              <span class="hud-v hud-uptime-val">{{ metrics.uptimeStr || '-' }}</span>
            </span>
          </button>
        </Transition>

        <ThemeModeSwitch />

        <button
          type="button"
          class="privacy-pill"
          :class="{ active: settingsStore.hideSensitive }"
          :title="settingsStore.hideSensitive ? '已开启全局隐藏敏感信息（点击恢复明文显示）' : '开启全局隐藏敏感信息（隐藏 IP / 仓库 / 路径 / 子网）'"
          @click="settingsStore.toggleHideSensitive()"
        >
          <AppIcon :name="settingsStore.hideSensitive ? 'eye-off' : 'eye'" :size="13" />
          <span>{{ settingsStore.hideSensitive ? '已隐藏敏感信息' : '隐藏敏感信息' }}</span>
        </button>

        <button
          type="button"
          class="version-pill tabular-nums"
          title="查看版本更新公告与一键热更新"
          @click="showUpdateModal = true"
        >
          <AppIcon name="update" :size="13" />
          <span>v{{ appVersion }}</span>
          <span v-if="hasAvailableUpdate" class="update-dot"></span>
        </button>

        <el-select v-model="refreshInterval" size="small" style="width: 132px;" @change="setupPolling">
          <el-option label="5 秒自动刷新" :value="5" />
          <el-option label="10 秒自动刷新" :value="10" />
          <el-option label="15 秒自动刷新" :value="15" />
          <el-option label="30 秒自动刷新" :value="30" />
          <el-option label="关闭自动刷新" :value="0" />
        </el-select>

        <el-button class="apple-btn" size="small" :loading="loading" :icon="Refresh" @click="refreshAllData">
          刷新数据
        </el-button>
        <DesktopWindowControls />
      </div>
    </header>

    <!-- 主体布局：左侧原生侧边栏 + 右侧工作区 -->
    <div class="workspace-body">
      <aside class="apple-sidebar" aria-label="功能导航">
        <div class="sidebar-group-title">基础监控</div>
        <button
          type="button"
          class="nav-item"
          :class="{ active: activeTab === 'metrics' }"
          @click="activeTab = 'metrics'"
        >
          <AppIcon name="activity" :size="16" />
          <span class="nav-label">系统与性能监控</span>
        </button>

        <button
          type="button"
          class="nav-item"
          :class="{ active: activeTab === 'ports' }"
          @click="activeTab = 'ports'"
        >
          <AppIcon name="ports" :size="16" />
          <span class="nav-label">端口与出入站</span>
          <span v-if="portsListeningCount > 0" class="nav-badge tabular-nums">
            {{ portsListeningCount }}
          </span>
        </button>

        <div class="sidebar-group-title">容器与服务</div>
        <button
          type="button"
          class="nav-item"
          :class="{ active: activeTab === 'containers' }"
          @click="activeTab = 'containers'"
        >
          <AppIcon name="container" :size="16" />
          <span class="nav-label">{{ isDockerInstalled ? 'Docker 容器管理' : 'Docker (未安装)' }}</span>
          <span v-if="isDockerInstalled && (containers.length > 0 || (metrics?.dockerTotal || 0) > 0)" class="nav-badge tabular-nums">
            {{ containers.length || metrics?.dockerTotal }}
          </span>
        </button>

        <button
          type="button"
          class="nav-item"
          :class="{ active: activeTab === 'images' }"
          @click="activeTab = 'images'"
        >
          <AppIcon name="image" :size="16" />
          <span class="nav-label">Docker 镜像仓库</span>
          <span v-if="totalImageCount > 0" class="nav-badge tabular-nums">
            {{ totalImageCount }}
          </span>
        </button>

        <button
          type="button"
          class="nav-item"
          :class="{ active: activeTab === 'compose' }"
          @click="activeTab = 'compose'"
        >
          <AppIcon name="layers" :size="16" />
          <span class="nav-label">Compose 编排栈</span>
          <span v-if="composeStacks.length > 0" class="nav-badge tabular-nums">
            {{ composeStacks.length }}
          </span>
        </button>

        <button
          type="button"
          class="nav-item"
          :class="{ active: activeTab === 'volumes' }"
          @click="activeTab = 'volumes'"
        >
          <AppIcon name="volume" :size="16" />
          <span class="nav-label">数据卷管理</span>
          <span v-if="volumes.length > 0" class="nav-badge tabular-nums">
            {{ volumes.length }}
          </span>
        </button>

        <button
          type="button"
          class="nav-item"
          :class="{ active: activeTab === 'networks' }"
          @click="activeTab = 'networks'"
        >
          <AppIcon name="network" :size="16" />
          <span class="nav-label">网络管理</span>
          <span v-if="networks.length > 0" class="nav-badge tabular-nums">
            {{ networks.length }}
          </span>
        </button>

        <button
          type="button"
          class="nav-item"
          :class="{ active: activeTab === 'middlewares' }"
          @click="activeTab = 'middlewares'"
        >
          <AppIcon name="radar" :size="16" />
          <span class="nav-label">中间件与数据库</span>
          <span v-if="middlewares.length > 0" class="nav-badge tabular-nums">
            {{ middlewares.length }}
          </span>
        </button>

        <button
          type="button"
          class="nav-item"
          :class="{ active: activeTab === 'appstore' }"
          @click="activeTab = 'appstore'"
        >
          <AppIcon name="store" :size="16" />
          <span class="nav-label">应用商店</span>
        </button>

        <button
          type="button"
          class="nav-item"
          :class="{ active: activeTab === 'jenkins' }"
          @click="activeTab = 'jenkins'"
        >
          <AppIcon name="jenkins" :size="16" />
          <span class="nav-label">Jenkins 构建</span>
          <span v-if="detectedJenkinsService" class="nav-badge nav-badge-terminal-live">
            已检测
          </span>
        </button>

        <div class="sidebar-group-title">运维与终端</div>
        <button
          type="button"
          class="nav-item"
          :class="{ active: activeTab === 'backups' }"
          @click="activeTab = 'backups'"
        >
          <AppIcon name="backup" :size="16" />
          <span class="nav-label">备份文件监控</span>
        </button>

        <button
          type="button"
          class="nav-item"
          :class="{ active: activeTab === 'attachments' }"
          @click="activeTab = 'attachments'"
        >
          <AppIcon name="folder" :size="16" />
          <span class="nav-label">附件存储</span>
          <span v-if="currentServer?.attachmentPaths?.length" class="nav-badge tabular-nums">
            {{ currentServer.attachmentPaths.length }}
          </span>
        </button>

        <button
          type="button"
          class="nav-item"
          :class="{ active: activeTab === 'files' }"
          @click="activeTab = 'files'"
        >
          <AppIcon name="document" :size="16" />
          <span class="nav-label">文件管理</span>
        </button>

        <button
          type="button"
          class="nav-item"
          :class="{ active: activeTab === 'terminal' }"
          @click="activeTab = 'terminal'"
        >
          <AppIcon name="terminal" :size="16" />
          <span class="nav-label">Web SSH 终端</span>
          <span
            v-if="activeTab !== 'terminal' && terminalSessionState.connected && terminalSessionState.bgRemainingSeconds > 0"
            class="nav-badge nav-badge-terminal-live tabular-nums"
            :title="`SSH 会话后台保留中，${formatCountdown(terminalSessionState.bgRemainingSeconds)} 后将自动断开`"
          >
            {{ formatCountdown(terminalSessionState.bgRemainingSeconds) }}
          </span>
          <span
            v-else-if="activeTab !== 'terminal' && terminalSessionState.bgTimeoutClosed"
            class="nav-badge nav-badge-terminal-timeout"
            :title="`离开终端超过 ${terminalSessionState.bgTimeoutMinutes} 分钟，会话已自动关闭`"
          >
            已超时
          </span>
        </button>
      </aside>

      <!-- 右侧内容面板 -->
      <main
        ref="workspaceMainRef"
        class="workspace-main no-native-scrollbar"
        :class="{ 'is-terminal-mode': activeTab === 'terminal' }"
        @scroll.passive="updateBackToTopState"
      >
        <!-- 1. 系统与性能监控 -->
        <section v-show="activeTab === 'metrics'" class="panel-section">
          <div class="panel-header">
            <div>
              <h1 class="panel-title">系统与性能监控</h1>
              <p class="panel-subtitle">实时采集主机 CPU、内存、物理磁盘挂载与 Docker 概要</p>
            </div>
          </div>

          <div class="panel-scroll-body">
            <div v-if="metricsLoading && !metrics" class="surface-box">
              <el-skeleton :rows="6" animated />
            </div>
            <div v-else-if="metrics">
              <MetricCard :metrics="metrics" />
            </div>
            <div v-else class="empty-panel-box">
              <el-empty description="暂无法获取该服务器系统指标，请检查网络或 SSH 连通性">
                <el-button type="primary" size="small" @click="fetchMetrics">重试采集</el-button>
              </el-empty>
            </div>
          </div>
        </section>

        <!-- 2. Docker 容器管理 -->
        <section v-show="activeTab === 'containers'" class="panel-section">
          <div class="panel-header">
            <div>
              <h1 class="panel-title">Docker 容器管理</h1>
              <p class="panel-subtitle">容器运行态监控、实时遥测与对应镜像版本联动</p>
            </div>
          </div>

          <div v-if="!isDockerInstalled" class="no-docker-card">
            <div class="no-docker-icon">
              <AppIcon name="container" :size="36" />
            </div>
            <div class="no-docker-title">该服务器未检测到 Docker 环境</div>
            <div class="no-docker-desc">当前服务器为原生宿主机部署，无需管理容器。您可以前往应用商店通过双重确认安装 Docker 引擎，或查看宿主机服务探测结果。</div>
            <div style="display: flex; align-items: center; gap: 8px; flex-wrap: wrap; justify-content: center;">
              <el-button type="primary" size="small" class="apple-btn primary-btn" @click="openAppStoreInstallApp('docker')">
                前往应用商店安装 Docker
              </el-button>
              <el-button size="small" class="apple-btn" @click="activeTab = 'middlewares'">
                前往查看中间件雷达
              </el-button>
            </div>
          </div>

          <div v-else class="panel-flex-body">
            <div class="action-bar">
              <div class="filter-chips">
                <button
                  type="button"
                  class="chip-btn tabular-nums"
                  :class="{ active: filterStatus === 'all' }"
                  @click="filterStatus = 'all'"
                >
                  全部 ({{ containers.length }})
                </button>
                <button
                  type="button"
                  class="chip-btn tabular-nums"
                  :class="{ active: filterStatus === 'running' }"
                  @click="filterStatus = 'running'"
                >
                  <span class="mini-dot ok"></span> 运行中 ({{ runningContainerCount }})
                </button>
                <button
                  type="button"
                  class="chip-btn tabular-nums"
                  :class="{ active: filterStatus === 'stopped' }"
                  @click="filterStatus = 'stopped'"
                >
                  <span class="mini-dot muted"></span> 已停止 ({{ stoppedContainerCount }})
                </button>
                <button
                  type="button"
                  class="chip-btn chip-images tabular-nums"
                  title="查看并管理该服务器上的所有本地 Docker 镜像"
                  @click="activeTab = 'images'"
                >
                  <AppIcon name="image" :size="13" />
                  镜像 ({{ totalImageCount }})
                </button>
              </div>

              <div class="center-search">
                <SearchHistoryInput
                  v-model="containerSearch"
                  history-key="containers"
                  placeholder="搜索容器或镜像，多个用「、」分隔..."
                />
              </div>

              <div class="view-controls">
                <div
                  class="telemetry-switch-box"
                  :title="autoTelemetry ? '已开启后台异步实时指标注入' : '已暂停实时指标获取以降低目标机负载'"
                >
                  <span class="telemetry-dot" :class="{ active: telemetryLoading }"></span>
                  <span class="telemetry-text">实时遥测</span>
                  <el-switch v-model="autoTelemetry" size="small" @change="handleTelemetryToggle" />
                </div>

                <div class="segmented-control">
                  <button
                    type="button"
                    class="seg-btn"
                    :class="{ active: containerViewMode === 'matrix' }"
                    title="矩阵卡片视图"
                    @click="containerViewMode = 'matrix'"
                  >
                    <AppIcon name="grid" :size="13" /> 矩阵
                  </button>
                  <button
                    type="button"
                    class="seg-btn"
                    :class="{ active: containerViewMode === 'table' }"
                    title="紧凑数据表格"
                    @click="containerViewMode = 'table'"
                  >
                    <AppIcon name="table" :size="13" /> 表格
                  </button>
                </div>

                <el-button
                  size="small"
                  type="primary"
                  class="apple-btn primary-btn"
                  @click="openCreateContainerModal()"
                >
                  + 新建容器
                </el-button>

                <el-button
                  size="small"
                  class="apple-btn"
                  :icon="Refresh"
                  :loading="containersLoading"
                  @click="fetchContainers(true)"
                >
                  刷新
                </el-button>
              </div>
            </div>

            <!-- 批量容器运维操作栏 -->
            <div v-if="selectedContainerIds.length > 0" class="batch-action-bar tabular-nums">
              <div class="batch-left">
                <span class="batch-count">已选中 <strong>{{ selectedContainerIds.length }}</strong> 个容器</span>
                <el-button size="small" link type="primary" @click="selectAllFilteredContainers">全选当前列表</el-button>
                <el-button size="small" link @click="clearContainerSelection">清空选择</el-button>
              </div>
              <div class="batch-right">
                <el-button size="small" type="success" plain @click="triggerBatchContainers('start')">批量启动</el-button>
                <el-button size="small" type="warning" plain @click="triggerBatchContainers('restart')">批量重启</el-button>
                <el-button size="small" type="danger" plain @click="triggerBatchContainers('stop')">批量停止</el-button>
              </div>
            </div>

            <div v-if="containersLoading && containers.length === 0" class="surface-box">
              <el-skeleton :rows="6" animated />
            </div>

            <div v-else-if="filteredContainers.length === 0" class="empty-panel-box">
              <el-empty description="没有匹配的容器记录" />
            </div>

            <!-- 矩阵视图 -->
            <div v-else-if="containerViewMode === 'matrix'" class="panel-scroll-body">
              <div class="container-grid">
              <article
                v-for="c in filteredContainers"
                :key="c.id"
                class="container-card"
                :class="{ stopped: c.state !== 'running', selected: isContainerSelected(c.id) }"
              >
                <div class="c-card-header">
                  <div class="c-title-box min-w-0-safe">
                    <el-checkbox
                      :model-value="isContainerSelected(c.id)"
                      size="small"
                      @change="(checked: any) => toggleContainerSelection(c.id, Boolean(checked))"
                      @click.stop
                    />
                    <span class="c-status-dot" :class="c.state === 'running' ? 'ok' : 'muted'"></span>
                    <span class="c-name" :title="c.names">{{ c.names }}</span>
                  </div>
                  <span class="state-pill" :class="c.state === 'running' ? 'ok' : 'muted'">
                    {{ c.state }}
                  </span>
                </div>

                <!-- 扁平轻底色元数据块 -->
                <div class="c-meta-section">
                  <div
                    class="meta-row"
                    :title="settingsStore.hideSensitive ? '已开启隐私保护（点击前往镜像仓库查看）' : `${c.image}（点击前往镜像仓库查看）`"
                  >
                    <span class="meta-lbl">镜像</span>
                    <span class="meta-val image-val image-link" @click="jumpToContainerImage(c.image)">
                      {{ settingsStore.maskImage(c.image) }}
                    </span>
                  </div>
                  <div
                    v-if="getContainerImageSummary(c).exactImage || getContainerImageSummary(c).repoImageCount > 0"
                    class="meta-row image-ref-row"
                  >
                    <span class="meta-lbl"></span>
                    <button type="button" class="image-ref-chip tabular-nums" @click="jumpToContainerImage(c.image)">
                      <AppIcon name="image" :size="12" />
                      <template v-if="getContainerImageSummary(c).exactImage">
                        <span>{{ getContainerImageSummary(c).exactImage?.size }}</span>
                      </template>
                      <template v-if="getContainerImageSummary(c).repoImageCount > 0">
                        <span>{{ getContainerImageSummary(c).exactImage ? '· ' : '' }}同仓库 {{ getContainerImageSummary(c).repoImageCount }} 个镜像</span>
                      </template>
                      <span class="ref-arrow">查看</span>
                    </button>
                  </div>
                  <div class="meta-row">
                    <span class="meta-lbl">端口</span>
                    <span class="meta-val mono-val">{{ settingsStore.maskPorts(c.ports) }}</span>
                  </div>
                  <div class="meta-row">
                    <span class="meta-lbl">时效</span>
                    <span class="meta-val">{{ formatDockerRelativeTime(c.runningFor || c.status) }}</span>
                  </div>
                </div>

                <!-- 实时遥测条 -->
                <div class="c-telemetry">
                  <div class="tel-item">
                    <div class="tel-lbl">
                      <span>CPU</span>
                      <span class="tel-val tabular-nums" :class="{ accent: Boolean(c.cpuPerc) }">{{ c.cpuPerc || '-' }}</span>
                    </div>
                    <div class="tel-track">
                      <div class="tel-fill cpu" :style="{ width: parsePercentStr(c.cpuPerc) }" />
                    </div>
                  </div>
                  <div class="tel-item">
                    <div class="tel-lbl">
                      <span>内存</span>
                      <span class="tel-val tabular-nums" :class="{ ok: Boolean(c.memUsage) }">{{ c.memUsage || '-' }}</span>
                    </div>
                    <div class="tel-track">
                      <div class="tel-fill mem" :style="{ width: parsePercentStr(c.memPerc) }" />
                    </div>
                  </div>
                </div>

                <!-- 操作按钮 -->
                <div class="c-card-footer">
                  <div class="btn-group-left">
                    <el-button
                      v-if="c.state !== 'running'"
                      size="small"
                      type="success"
                      plain
                      @click="triggerContainerAction('start', c)"
                    >
                      启动
                    </el-button>
                    <el-button
                      v-if="c.state === 'running'"
                      size="small"
                      type="warning"
                      plain
                      @click="triggerContainerAction('restart', c)"
                    >
                      重启
                    </el-button>
                    <el-button
                      v-if="c.state === 'running'"
                      size="small"
                      plain
                      @click="triggerContainerAction('stop', c)"
                    >
                      停止
                    </el-button>
                    <el-button
                      size="small"
                      type="primary"
                      plain
                      @click="openLogs(c)"
                    >
                      日志
                    </el-button>
                    <el-button
                      v-if="c.state === 'running'"
                      size="small"
                      plain
                      @click="openContainerExec(c)"
                    >
                      终端
                    </el-button>
                    <el-button
                      size="small"
                      plain
                      @click="openContainerInspect(c)"
                    >
                      详情
                    </el-button>
                  </div>
                  <el-button
                    size="small"
                    type="danger"
                    plain
                    @click="triggerContainerAction('delete', c)"
                  >
                    删除
                  </el-button>
                </div>
              </article>
              </div>
            </div>

            <!-- 表格视图 -->
            <div v-else class="surface-box table-wrap panel-table-wrap">
              <el-table
                ref="containerTableRef"
                :data="filteredContainers"
                height="100%"
                style="width: 100%;"
                stripe
                row-key="id"
                @selection-change="handleContainerTableSelection"
              >
                <el-table-column type="selection" width="44" />
                <el-table-column prop="names" label="容器名称" min-width="155" show-overflow-tooltip>
                  <template #default="{ row }">
                    <span class="container-name-text">{{ row.names }}</span>
                  </template>
                </el-table-column>
                <el-table-column prop="image" label="镜像" min-width="220" show-overflow-tooltip>
                  <template #default="{ row }">
                    <div class="table-image-cell">
                      <span class="image-link mono-val" @click="jumpToContainerImage(row.image)">{{ settingsStore.maskImage(row.image) }}</span>
                      <span
                        v-if="getContainerImageSummary(row).repoImageCount > 0"
                        class="table-image-badge tabular-nums"
                        @click="jumpToContainerImage(row.image)"
                      >
                        {{ getContainerImageSummary(row).repoImageCount }} 镜像
                      </span>
                    </div>
                  </template>
                </el-table-column>
                <el-table-column prop="state" label="状态" width="96">
                  <template #default="{ row }">
                    <span class="state-pill" :class="row.state === 'running' ? 'ok' : 'muted'">
                      {{ row.state }}
                    </span>
                  </template>
                </el-table-column>
                <el-table-column prop="cpuPerc" label="CPU" width="84">
                  <template #default="{ row }">
                    <span class="tabular-nums" style="font-weight: 600; color: var(--accent-primary);">{{ row.cpuPerc || '-' }}</span>
                  </template>
                </el-table-column>
                <el-table-column prop="memUsage" label="内存占用" min-width="136" show-overflow-tooltip>
                  <template #default="{ row }">
                    <span class="tabular-nums">{{ row.memUsage || '-' }}</span>
                  </template>
                </el-table-column>
                <el-table-column prop="ports" label="端口映射" min-width="155" show-overflow-tooltip>
                  <template #default="{ row }">
                    <span class="mono-val">{{ settingsStore.maskPorts(row.ports) }}</span>
                  </template>
                </el-table-column>
                <el-table-column prop="runningFor" label="运行时间" width="120" show-overflow-tooltip>
                  <template #default="{ row }">
                    <span>{{ formatDockerRelativeTime(row.runningFor || row.status) }}</span>
                  </template>
                </el-table-column>
                <el-table-column label="运维操作" width="356" fixed="right">
                  <template #default="{ row }">
                    <div class="action-buttons">
                      <el-button
                        v-if="row.state !== 'running'"
                        size="small"
                        type="success"
                        plain
                        @click="triggerContainerAction('start', row)"
                      >
                        启动
                      </el-button>
                      <el-button
                        v-if="row.state === 'running'"
                        size="small"
                        type="warning"
                        plain
                        @click="triggerContainerAction('restart', row)"
                      >
                        重启
                      </el-button>
                      <el-button
                        v-if="row.state === 'running'"
                        size="small"
                        plain
                        @click="triggerContainerAction('stop', row)"
                      >
                        停止
                      </el-button>
                      <el-button size="small" type="primary" plain @click="openLogs(row)">
                        日志
                      </el-button>
                      <el-button
                        size="small"
                        plain
                        :disabled="row.state !== 'running'"
                        @click="openContainerExec(row)"
                      >
                        终端
                      </el-button>
                      <el-button size="small" plain @click="openContainerInspect(row)">
                        详情
                      </el-button>
                      <el-button size="small" type="danger" plain @click="triggerContainerAction('delete', row)">
                        删除
                      </el-button>
                    </div>
                  </template>
                </el-table-column>
              </el-table>
            </div>
          </div>
        </section>

        <!-- 3. Docker 镜像仓库 -->
        <section v-show="activeTab === 'images'" class="panel-section">
          <div class="panel-header">
            <div>
              <h1 class="panel-title">Docker 镜像仓库</h1>
              <p class="panel-subtitle">查看本地全部镜像、智能标注版本血缘，支持拉取、部署、回滚与安全清理</p>
            </div>
          </div>

          <div class="action-bar">
            <div class="filter-chips">
              <button
                type="button"
                class="chip-btn tabular-nums"
                :class="{ active: imageUsageFilter === 'all' }"
                @click="imageUsageFilter = 'all'"
              >
                全部镜像 ({{ images.length }})
              </button>
              <button
                type="button"
                class="chip-btn tabular-nums"
                :class="{ active: imageUsageFilter === 'used' }"
                @click="imageUsageFilter = 'used'"
              >
                <span class="mini-dot ok"></span> 使用中 ({{ usedImagesCount }})
              </button>
              <button
                type="button"
                class="chip-btn tabular-nums"
                :class="{ active: imageUsageFilter === 'unused' }"
                @click="imageUsageFilter = 'unused'"
              >
                <span class="mini-dot muted"></span> 未使用 ({{ unusedImagesCount }})
              </button>
            </div>

            <div class="center-search">
              <SearchHistoryInput
                v-model="imageSearch"
                history-key="images"
                placeholder="搜索镜像、标签或 ID（回车自动刷新服务器镜像），多个用「、」分隔..."
                @search="() => syncServerImagesForQuery(true)"
              />
            </div>

            <div class="view-controls">
              <el-button size="small" type="primary" class="apple-btn primary-btn" @click="openPullImageModal">
                拉取镜像
              </el-button>
              <el-button size="small" type="warning" plain @click="openSmartPruneModal">
                一键清理旧镜像
              </el-button>
              <el-button size="small" type="danger" plain @click="triggerPruneImages">
                清理悬空镜像
              </el-button>
              <el-button size="small" class="apple-btn" :icon="Refresh" :loading="imagesLoading" @click="refreshImagesAndContainers(true)">
                刷新镜像
              </el-button>
            </div>
          </div>

          <div class="surface-box table-wrap panel-table-wrap">
            <el-table
              :data="filteredImages"
              height="100%"
              v-loading="imagesLoading"
              style="width: 100%;"
              stripe
              :default-sort="{ prop: 'createdAt', order: 'descending' }"
              :row-class-name="getImageRowClass"
            >
              <el-table-column prop="repository" label="镜像仓库" min-width="230" sortable show-overflow-tooltip>
                <template #default="{ row }">
                  <span class="mono-val">{{ settingsStore.maskRepo(row.repository) }}</span>
                </template>
              </el-table-column>
              <el-table-column
                prop="tag"
                label="标签 (Tag)"
                min-width="200"
                sortable
                :sort-method="sortImageTag"
                show-overflow-tooltip
              >
                <template #default="{ row }">
                  <div class="tag-cell-box">
                    <span class="mono-val">{{ row.tag }}</span>
                    <span
                      v-if="imageLineageMap.get(getImageKey(row))"
                      class="lineage-badge"
                      :class="`lineage-${imageLineageMap.get(getImageKey(row))?.kind}`"
                    >
                      {{ imageLineageMap.get(getImageKey(row))?.label }}
                    </span>
                  </div>
                </template>
              </el-table-column>
              <el-table-column label="关联容器" min-width="180">
                <template #default="{ row }">
                  <div v-if="(imageContainersMap.get(getImageKey(row)) || []).length > 0" class="image-containers-cell">
                    <span
                      v-for="cname in (imageContainersMap.get(getImageKey(row)) || []).slice(0, 2)"
                      :key="cname"
                      class="pill-ok"
                      :title="cname"
                    >
                      {{ cname }}
                    </span>
                    <span
                      v-if="(imageContainersMap.get(getImageKey(row)) || []).length > 2"
                      class="pill-gray tabular-nums"
                      :title="(imageContainersMap.get(getImageKey(row)) || []).join(', ')"
                    >
                      +{{ (imageContainersMap.get(getImageKey(row)) || []).length - 2 }}
                    </span>
                  </div>
                  <span v-else class="font-muted">未使用</span>
                </template>
              </el-table-column>
              <el-table-column prop="id" label="Image ID" width="120">
                <template #default="{ row }">
                  <span class="mono-val">{{ row.id }}</span>
                </template>
              </el-table-column>
              <el-table-column prop="size" label="大小" width="108" sortable :sort-method="sortImageSize">
                <template #default="{ row }">
                  <span class="tabular-nums">{{ row.size }}</span>
                </template>
              </el-table-column>
              <el-table-column prop="createdAt" label="创建时间" min-width="160" sortable :sort-method="sortImageCreatedAt">
                <template #default="{ row }">
                  <div class="time-cell">
                    <span class="time-rel">{{ formatDockerRelativeTime(row.createdSince) }}</span>
                    <span v-if="formatDockerDateTime(row.createdAt)" class="time-abs tabular-nums">
                      {{ formatDockerDateTime(row.createdAt) }}
                    </span>
                  </div>
                </template>
              </el-table-column>
              <el-table-column label="操作" width="360" fixed="right">
                <template #default="{ row }">
                  <div class="action-buttons">
                    <el-button
                      v-if="(imageContainersMap.get(getImageKey(row)) || []).length === 1"
                      size="small"
                      type="primary"
                      plain
                      @click="openLogsForImageContainer((imageContainersMap.get(getImageKey(row)) || [])[0])"
                    >
                      日志
                    </el-button>
                    <el-dropdown
                      v-else-if="(imageContainersMap.get(getImageKey(row)) || []).length > 1"
                      trigger="click"
                      @command="openLogsForImageContainer"
                    >
                      <el-button size="small" type="primary" plain>
                        日志 ▾
                      </el-button>
                      <template #dropdown>
                        <el-dropdown-menu>
                          <el-dropdown-item
                            v-for="cname in (imageContainersMap.get(getImageKey(row)) || [])"
                            :key="cname"
                            :command="cname"
                          >
                            {{ cname }}
                          </el-dropdown-item>
                        </el-dropdown-menu>
                      </template>
                    </el-dropdown>
                    <el-button
                      v-if="getRollbackTargetsForImage(row).length > 0"
                      size="small"
                      :type="imageLineageMap.get(getImageKey(row))?.kind === 'recommended' ? 'primary' : 'warning'"
                      :plain="imageLineageMap.get(getImageKey(row))?.kind !== 'recommended'"
                      @click="openRollbackModal(row)"
                    >
                      还原此镜像
                    </el-button>
                    <el-button
                      v-if="row.repository && row.repository !== '<none>' && row.tag && row.tag !== '<none>'"
                      size="small"
                      type="success"
                      plain
                      @click="openCreateContainerModal(getImageTargetRef(row))"
                    >
                      部署
                    </el-button>
                    <el-button size="small" type="primary" plain @click="openSaveImageModal(row)">
                      导出
                    </el-button>
                    <el-button
                      size="small"
                      type="danger"
                      plain
                      :disabled="isImageInUse(row)"
                      :title="isImageInUse(row) ? `正被容器 [${(imageContainersMap.get(getImageKey(row)) || []).join(', ')}] 使用，禁止删除` : '删除该未使用镜像'"
                      @click="triggerDeleteImage(row)"
                    >
                      删除
                    </el-button>
                  </div>
                </template>
              </el-table-column>
            </el-table>
          </div>
        </section>

        <!-- 3.2 Compose 编排栈管理 -->
        <section v-show="activeTab === 'compose'" class="panel-section">
          <div class="panel-header">
            <div>
              <h1 class="panel-title">Compose 编排栈</h1>
              <p class="panel-subtitle">按 Docker Compose 项目自动聚合服务容器组，支持项目级启停、重启与日志直达</p>
            </div>
          </div>

          <div v-if="!isDockerInstalled" class="no-docker-card">
            <div class="no-docker-icon"><AppIcon name="layers" :size="36" /></div>
            <div class="no-docker-title">该服务器未检测到 Docker 环境</div>
            <div class="no-docker-desc">安装 Docker CE + Compose v2 后即可管理 Compose 编排栈。</div>
            <el-button type="primary" size="small" class="apple-btn primary-btn" @click="openAppStoreInstallApp('docker')">
              前往应用商店安装 Docker
            </el-button>
          </div>

          <template v-else>
            <div class="action-bar">
              <div class="filter-chips">
                <button
                  type="button"
                  class="chip-btn tabular-nums"
                  :class="{ active: composeStatusFilter === 'all' }"
                  @click="composeStatusFilter = 'all'"
                >
                  全部项目 ({{ composeStacks.length }})
                </button>
                <button
                  type="button"
                  class="chip-btn tabular-nums"
                  :class="{ active: composeStatusFilter === 'running' }"
                  @click="composeStatusFilter = 'running'"
                >
                  <span class="mini-dot ok"></span> 全部运行 ({{ composeRunningCount }})
                </button>
                <button
                  type="button"
                  class="chip-btn tabular-nums"
                  :class="{ active: composeStatusFilter === 'partial' }"
                  @click="composeStatusFilter = 'partial'"
                >
                  部分运行 ({{ composePartialCount }})
                </button>
                <button
                  type="button"
                  class="chip-btn tabular-nums"
                  :class="{ active: composeStatusFilter === 'stopped' }"
                  @click="composeStatusFilter = 'stopped'"
                >
                  已停止 ({{ composeStoppedCount }})
                </button>
              </div>

              <div class="center-search">
                <SearchHistoryInput v-model="composeSearch" history-key="compose" placeholder="搜索 Compose 项目名或服务..." />
              </div>

              <div class="view-controls">
                <el-button size="small" class="apple-btn" :icon="Refresh" :loading="composeLoading" @click="fetchComposeStacks">
                  刷新编排栈
                </el-button>
              </div>
            </div>

            <div v-if="composeLoading && composeStacks.length === 0" class="surface-box">
              <el-skeleton :rows="5" animated />
            </div>

            <div v-else-if="filteredComposeStacks.length === 0" class="empty-panel-box">
              <el-empty description="未检测到由 Docker Compose 编排管理的容器项目" />
            </div>

            <div v-else class="panel-scroll-body">
              <div class="compose-stack-list">
              <article v-for="stack in filteredComposeStacks" :key="stack.project" class="compose-card">
                <div class="compose-card-header">
                  <div class="compose-title-group min-w-0-safe">
                    <AppIcon name="layers" :size="18" class="compose-icon" />
                    <h2 class="compose-name">{{ stack.project }}</h2>
                    <span
                      class="state-pill tabular-nums"
                      :class="stack.status === 'running' ? 'ok' : (stack.status === 'partial' ? 'warn' : 'muted')"
                    >
                      {{ stack.status === 'running' ? '全部运行中' : (stack.status === 'partial' ? '部分运行' : '已停止') }}
                      ({{ stack.runningServices }}/{{ stack.totalServices }})
                    </span>
                  </div>

                  <div class="compose-actions">
                    <el-button
                      size="small"
                      type="success"
                      plain
                      :disabled="stack.runningServices === stack.totalServices"
                      @click="triggerComposeAction(stack, 'start')"
                    >
                      全部启动
                    </el-button>
                    <el-button size="small" type="warning" plain @click="triggerComposeAction(stack, 'restart')">
                      全部重启
                    </el-button>
                    <el-button
                      size="small"
                      type="danger"
                      plain
                      :disabled="stack.runningServices === 0"
                      @click="triggerComposeAction(stack, 'stop')"
                    >
                      全部停止
                    </el-button>
                  </div>
                </div>

                <div v-if="stack.workingDir || stack.configFiles" class="compose-paths mono-val">
                  <span v-if="stack.workingDir">目录: {{ settingsStore.maskPath(stack.workingDir) }}</span>
                  <span v-if="stack.configFiles">配置: {{ settingsStore.maskPath(stack.configFiles) }}</span>
                </div>

                <el-table :data="stack.services" size="small" stripe style="width: 100%; margin-top: 10px;">
                  <el-table-column prop="service" label="服务名" width="150">
                    <template #default="{ row }">
                      <span class="mono-val" style="font-weight: 600;">{{ row.service || '-' }}</span>
                    </template>
                  </el-table-column>
                  <el-table-column prop="name" label="容器实例" min-width="170" show-overflow-tooltip>
                    <template #default="{ row }">
                      <span class="mono-val">{{ row.name }}</span>
                    </template>
                  </el-table-column>
                  <el-table-column prop="image" label="镜像" min-width="210" show-overflow-tooltip>
                    <template #default="{ row }">
                      <span class="image-link mono-val" @click="jumpToContainerImage(row.image)">{{ settingsStore.maskImage(row.image) }}</span>
                    </template>
                  </el-table-column>
                  <el-table-column prop="state" label="状态" width="96">
                    <template #default="{ row }">
                      <span class="state-pill" :class="row.state === 'running' ? 'ok' : 'muted'">{{ row.state }}</span>
                    </template>
                  </el-table-column>
                  <el-table-column label="快捷操作" width="200" fixed="right">
                    <template #default="{ row }">
                      <div class="action-buttons">
                        <el-button size="small" type="primary" plain @click="openLogsById(row.id, row.name)">日志</el-button>
                        <el-button
                          size="small"
                          plain
                          :disabled="row.state !== 'running'"
                          @click="openExecById(row.id, row.name)"
                        >
                          终端
                        </el-button>
                        <el-button size="small" plain @click="openInspectById(row.id, row.name)">详情</el-button>
                      </div>
                    </template>
                  </el-table-column>
                </el-table>
              </article>
              </div>
            </div>
          </template>
        </section>

        <!-- 3.3 数据卷管理 (Volumes) -->
        <section v-show="activeTab === 'volumes'" class="panel-section">
          <div class="panel-header">
            <div>
              <h1 class="panel-title">数据卷管理 (Volumes)</h1>
              <p class="panel-subtitle">检查持久化存储卷挂载归属，禁止删除正在挂载的数据卷并强制双重确认清理</p>
            </div>
          </div>

          <div v-if="!isDockerInstalled" class="no-docker-card">
            <div class="no-docker-icon"><AppIcon name="volume" :size="36" /></div>
            <div class="no-docker-title">该服务器未检测到 Docker 环境</div>
            <div class="no-docker-desc">安装 Docker 引擎后即可查看并安全清理持久化数据卷。</div>
            <el-button type="primary" size="small" class="apple-btn primary-btn" @click="openAppStoreInstallApp('docker')">
              前往应用商店安装 Docker
            </el-button>
          </div>

          <template v-else>
            <div class="action-bar">
              <div class="filter-chips">
                <button
                  type="button"
                  class="chip-btn tabular-nums"
                  :class="{ active: volumeFilter === 'all' }"
                  @click="volumeFilter = 'all'"
                >
                  全部数据卷 ({{ volumes.length }})
                </button>
                <button
                  type="button"
                  class="chip-btn tabular-nums"
                  :class="{ active: volumeFilter === 'used' }"
                  @click="volumeFilter = 'used'"
                >
                  <span class="mini-dot ok"></span> 使用中 ({{ usedVolumeCount }})
                </button>
                <button
                  type="button"
                  class="chip-btn tabular-nums"
                  :class="{ active: volumeFilter === 'unused' }"
                  @click="volumeFilter = 'unused'"
                >
                  <span class="mini-dot muted"></span> 未使用 ({{ unusedVolumeCount }})
                </button>
              </div>

              <div class="center-search">
                <SearchHistoryInput v-model="volumeSearch" history-key="volumes" placeholder="搜索卷名称或挂载路径..." />
              </div>

              <div class="view-controls">
                <el-button size="small" type="danger" plain :disabled="unusedVolumeCount === 0" @click="triggerPruneVolumes">
                  清理未使用卷
                </el-button>
                <el-button size="small" class="apple-btn" :icon="Refresh" :loading="volumesLoading" @click="fetchVolumes">
                  刷新数据卷
                </el-button>
              </div>
            </div>

            <div class="surface-box table-wrap panel-table-wrap">
              <el-table :data="filteredVolumes" height="100%" v-loading="volumesLoading" stripe style="width: 100%;">
                <el-table-column prop="name" label="数据卷名称" min-width="220" show-overflow-tooltip>
                  <template #default="{ row }">
                    <span class="mono-val" style="font-weight: 600;">{{ row.name }}</span>
                  </template>
                </el-table-column>
                <el-table-column prop="driver" label="驱动" width="90">
                  <template #default="{ row }">
                    <span class="pill-gray">{{ row.driver || 'local' }}</span>
                  </template>
                </el-table-column>
                <el-table-column prop="mountpoint" label="宿主机挂载路径" min-width="280" show-overflow-tooltip>
                  <template #default="{ row }">
                    <span class="mono-val">{{ settingsStore.maskPath(row.mountpoint) }}</span>
                  </template>
                </el-table-column>
                <el-table-column label="关联容器" min-width="190">
                  <template #default="{ row }">
                    <div v-if="row.usedBy && row.usedBy.length > 0" class="image-containers-cell">
                      <span v-for="cname in row.usedBy.slice(0, 3)" :key="cname" class="pill-ok">{{ cname }}</span>
                      <span v-if="row.usedBy.length > 3" class="pill-gray tabular-nums">+{{ row.usedBy.length - 3 }}</span>
                    </div>
                    <span v-else class="font-muted">未使用</span>
                  </template>
                </el-table-column>
                <el-table-column label="操作" width="110" fixed="right">
                  <template #default="{ row }">
                    <el-button
                      size="small"
                      type="danger"
                      plain
                      :disabled="row.inUse"
                      :title="row.inUse ? `正被容器 [${row.usedBy.join(', ')}] 挂载，禁止删除` : '删除该未使用数据卷'"
                      @click="triggerDeleteVolume(row)"
                    >
                      删除
                    </el-button>
                  </template>
                </el-table-column>
              </el-table>
            </div>
          </template>
        </section>

        <!-- 3.4 网络管理 (Networks) -->
        <section v-show="activeTab === 'networks'" class="panel-section">
          <div class="panel-header">
            <div>
              <h1 class="panel-title">网络管理 (Networks)</h1>
              <p class="panel-subtitle">查看虚拟子网、网关配置与容器连接拓扑，支持创建与安全清理自定义网络</p>
            </div>
          </div>

          <div v-if="!isDockerInstalled" class="no-docker-card">
            <div class="no-docker-icon"><AppIcon name="network" :size="36" /></div>
            <div class="no-docker-title">该服务器未检测到 Docker 环境</div>
            <div class="no-docker-desc">安装 Docker 引擎后即可管理虚拟网络与容器连接拓扑。</div>
            <el-button type="primary" size="small" class="apple-btn primary-btn" @click="openAppStoreInstallApp('docker')">
              前往应用商店安装 Docker
            </el-button>
          </div>

          <template v-else>
            <div class="action-bar">
              <div class="filter-chips">
                <span class="count-badge tabular-nums">共 {{ networks.length }} 个 Docker 网络</span>
              </div>

              <div class="center-search">
                <SearchHistoryInput v-model="networkSearch" history-key="networks" placeholder="搜索网络名称、子网或接入容器..." />
              </div>

              <div class="view-controls">
                <el-button size="small" type="primary" class="apple-btn primary-btn" @click="openCreateNetworkModal">
                  + 新建网络
                </el-button>
                <el-button size="small" class="apple-btn" :icon="Refresh" :loading="networksLoading" @click="fetchNetworks">
                  刷新网络
                </el-button>
              </div>
            </div>

            <div class="surface-box table-wrap panel-table-wrap">
              <el-table :data="filteredNetworks" height="100%" v-loading="networksLoading" stripe style="width: 100%;">
                <el-table-column prop="name" label="网络名称" min-width="190" show-overflow-tooltip>
                  <template #default="{ row }">
                    <div class="tag-cell-box">
                      <span class="mono-val" style="font-weight: 600;">{{ row.name }}</span>
                      <span v-if="row.isSystem" class="pill-gray">系统内置</span>
                      <span v-if="row.internal" class="pill-warn">Internal</span>
                    </div>
                  </template>
                </el-table-column>
                <el-table-column prop="driver" label="驱动" width="96">
                  <template #default="{ row }">
                    <span class="pill-gray">{{ row.driver || '-' }}</span>
                  </template>
                </el-table-column>
                <el-table-column prop="scope" label="作用域" width="84" />
                <el-table-column label="子网 / 网关" min-width="200">
                  <template #default="{ row }">
                    <div v-if="row.subnet || row.gateway" class="mono-val tabular-nums">
                      <div>{{ settingsStore.maskNetworkAddr(row.subnet) }}</div>
                      <div v-if="row.gateway" style="font-size: 11px; color: var(--ink-muted);">GW: {{ settingsStore.maskNetworkAddr(row.gateway) }}</div>
                    </div>
                    <span v-else class="font-muted">-</span>
                  </template>
                </el-table-column>
                <el-table-column label="已接入容器" min-width="220">
                  <template #default="{ row }">
                    <div v-if="row.containers && row.containers.length > 0" class="image-containers-cell">
                      <span v-for="cname in row.containers.slice(0, 3)" :key="cname" class="pill-ok">{{ cname }}</span>
                      <span
                        v-if="row.containers.length > 3"
                        class="pill-gray tabular-nums"
                        :title="row.containers.join(', ')"
                      >
                        +{{ row.containers.length - 3 }}
                      </span>
                    </div>
                    <span v-else class="font-muted">无接入容器</span>
                  </template>
                </el-table-column>
                <el-table-column label="操作" width="110" fixed="right">
                  <template #default="{ row }">
                    <el-button
                      size="small"
                      type="danger"
                      plain
                      :disabled="row.isSystem || row.containerCount > 0"
                      :title="
                        row.isSystem
                          ? '系统内置网络禁止删除'
                          : (row.containerCount > 0 ? `仍有 ${row.containerCount} 个容器接入，禁止删除` : '删除该自定义网络')
                      "
                      @click="triggerDeleteNetwork(row)"
                    >
                      删除
                    </el-button>
                  </template>
                </el-table-column>
              </el-table>
            </div>
          </template>
        </section>

        <!-- 4. 数据库与中间件智能雷达 -->
        <section v-show="activeTab === 'middlewares'" class="panel-section">
          <div class="panel-header">
            <div>
              <h1 class="panel-title">中间件与数据库雷达</h1>
              <p class="panel-subtitle">自动探测宿主机及容器内的数据库、缓存、消息队列与网关服务</p>
            </div>
          </div>

          <div class="action-bar">
            <div class="filter-chips">
              <button
                type="button"
                class="chip-btn tabular-nums"
                :class="{ active: mwCategoryFilter === 'all' }"
                @click="mwCategoryFilter = 'all'"
              >
                全部服务 ({{ middlewares.length }})
              </button>
              <button
                v-for="cat in mwCategories"
                :key="cat"
                type="button"
                class="chip-btn tabular-nums"
                :class="{ active: mwCategoryFilter === cat }"
                @click="mwCategoryFilter = cat"
              >
                {{ cat }} ({{ getCategoryCount(cat) }})
              </button>
            </div>

            <div class="center-search">
              <SearchHistoryInput
                v-model="mwSearch"
                history-key="middlewares"
                placeholder="搜索服务名、端口、容器或 PID..."
              />
            </div>

            <div class="view-controls" style="display: flex; gap: 8px; align-items: center;">
              <el-button
                size="small"
                type="warning"
                plain
                class="apple-btn"
                @click="openNginxConfigs"
              >
                Nginx 配置
              </el-button>
              <el-button
                size="small"
                plain
                class="apple-btn"
                @click="activeTab = 'appstore'"
              >
                <AppIcon name="store" :size="13" style="margin-right: 4px;" />
                应用商店安装
              </el-button>
              <el-button
                size="small"
                type="primary"
                class="apple-btn primary-btn"
                :icon="Refresh"
                :loading="middlewaresLoading"
                @click="fetchMiddlewares(true)"
              >
                重新智能扫描
              </el-button>
            </div>
          </div>

          <div v-if="filteredMiddlewares.length === 0 && !middlewaresLoading" class="empty-panel-box">
            <el-empty description="当前服务器暂未扫描到知名数据库或常用中间件服务（如 MySQL, Redis, PGSQL, MQ, ES 等）" />
          </div>

          <div v-else class="panel-scroll-body" v-loading="middlewaresLoading">
            <div class="mw-radar-grid">
            <article v-for="mw in filteredMiddlewares" :key="mw.id" class="mw-card">
              <div class="mw-card-header">
                <div class="mw-title-row">
                  <div class="mw-icon-badge">
                    {{ getServiceAbbr(mw.type) }}
                  </div>
                  <div class="mw-title-meta">
                    <span class="mw-name">{{ mw.name }}</span>
                    <span class="mw-category-tag">{{ mw.category }}</span>
                  </div>
                </div>
                <span class="state-pill ok">运行中</span>
              </div>

              <div class="mw-card-body">
                <div class="mw-info-row">
                  <span class="mw-label">部署架构</span>
                  <span class="mw-val">
                    <el-tag size="small" :type="mw.deployMode === 'docker' ? 'success' : 'info'" effect="plain">
                      {{ mw.deployMode === 'docker' ? 'Docker 容器' : '宿主机原生进程' }}
                    </el-tag>
                    <el-tag
                      v-if="mw.source === 'baota'"
                      size="small"
                      type="warning"
                      effect="light"
                      style="margin-left: 6px;"
                    >
                      宝塔面板
                    </el-tag>
                  </span>
                </div>

                <div class="mw-info-row">
                  <span class="mw-label">监听端口</span>
                  <button
                    type="button"
                    class="mw-val port-copy-btn tabular-nums"
                    @click="copyText(`${currentServer?.host}:${mw.port}`)"
                  >
                    <span class="port-number">{{ settingsStore.maskPorts(mw.ports) }}</span>
                    <el-tag
                      size="small"
                      :type="mw.isPublic ? 'primary' : 'warning'"
                      effect="light"
                    >
                      {{ mw.isPublic ? '公网/局域网可达' : '仅本机 127.0.0.1' }}
                    </el-tag>
                    <el-icon class="copy-icon"><CopyDocument /></el-icon>
                  </button>
                </div>

                <div v-if="mw.deployMode === 'docker'" class="mw-info-row">
                  <span class="mw-label">容器名称</span>
                  <span class="mw-val font-mono" :title="mw.containerName">{{ mw.containerName }}</span>
                </div>
                <div v-if="mw.deployMode === 'docker' && mw.image" class="mw-info-row">
                  <span class="mw-label">镜像仓库</span>
                  <span class="mw-val font-mono font-muted" :title="settingsStore.hideSensitive ? '' : mw.image">{{ settingsStore.maskImage(mw.image) }}</span>
                </div>
                <div v-if="mw.deployMode === 'host' && mw.pid" class="mw-info-row">
                  <span class="mw-label">进程 / PID</span>
                  <span class="mw-val font-mono tabular-nums">{{ mw.process }} (PID: {{ mw.pid }})</span>
                </div>
                <div v-if="mw.installDir" class="mw-info-row">
                  <span class="mw-label">运行目录</span>
                  <span class="mw-val font-mono font-muted" :title="settingsStore.hideSensitive ? '' : mw.installDir">{{ settingsStore.maskPath(mw.installDir) }}</span>
                </div>
                <div v-if="mw.version" class="mw-info-row">
                  <span class="mw-label">服务版本</span>
                  <span class="mw-val font-mono font-muted">{{ mw.version }}</span>
                </div>
              </div>

              <div class="mw-card-footer">
                <el-button
                  size="small"
                  type="primary"
                  plain
                  @click="copyText(`${currentServer?.host}:${mw.port}`)"
                >
                  复制地址
                </el-button>
                <el-button
                  v-if="mw.type === 'nginx'"
                  size="small"
                  type="warning"
                  plain
                  @click="openNginxConfigs"
                >
                  查看配置
                </el-button>
                <el-button
                  v-if="mw.type === 'jenkins'"
                  size="small"
                  type="primary"
                  plain
                  @click="activeTab = 'jenkins'"
                >
                  打开 CI/CD 面板
                </el-button>
                <el-button
                  v-if="mw.deployMode === 'docker' && mw.containerId"
                  size="small"
                  plain
                  @click="openMiddlewareLogs(mw)"
                >
                  实时日志
                </el-button>
                <el-button
                  v-if="mw.deployMode === 'host'"
                  size="small"
                  plain
                  @click="openHostServiceLogs(mw)"
                >
                  实时日志
                </el-button>
              </div>
            </article>
            </div>
          </div>
        </section>

        <!-- 5. 备份文件监控 -->
        <section v-show="activeTab === 'backups'" class="panel-section">
          <div class="panel-header">
            <div>
              <h1 class="panel-title">备份文件监控</h1>
              <p class="panel-subtitle">巡检备份目录时效与容量，并支持手动触发远程备份脚本</p>
            </div>
          </div>

          <div v-if="backupReport" class="backup-overview-cards">
            <div class="backup-stat-card">
              <div class="stat-card-title">监控备份目录</div>
              <div class="v-paths">
                <span v-for="p in backupReport.pathsScanned" :key="p" class="pill-gray mono-val">{{ settingsStore.maskPath(p) }}</span>
              </div>
            </div>

            <div class="backup-stat-card">
              <div class="stat-card-title">备份总量 / 占用容量</div>
              <div class="backup-stat-val tabular-nums">
                <strong style="color: var(--accent-primary);">{{ backupReport.totalFiles }}</strong> 个文件 / <strong>{{ backupReport.totalSizeHuman }}</strong>
              </div>
            </div>

            <div class="backup-stat-card">
              <div class="stat-card-title">最新备份时效</div>
              <div class="backup-stat-val tabular-nums">
                <span v-if="backupReport.latestBackup" style="color: var(--status-ok); font-weight: 600;">
                  {{ backupReport.latestBackup.ageHuman }} ({{ backupReport.latestBackup.modTimeStr }})
                </span>
                <span v-else style="color: var(--ink-muted);">未扫描到备份文件</span>
              </div>
            </div>
          </div>

          <div class="action-bar">
            <div class="filter-chips">
              <el-button
                type="primary"
                class="apple-btn primary-btn"
                :icon="VideoPlay"
                @click="triggerBackupScript"
              >
                立即触发服务器备份任务
              </el-button>
            </div>
            <div class="view-controls">
              <el-button size="small" class="apple-btn" :icon="Refresh" :loading="backupsLoading" @click="fetchBackups">
                刷新文件
              </el-button>
            </div>
          </div>

          <div class="surface-box table-wrap panel-table-wrap">
            <el-table :data="backupReport?.files || []" height="100%" v-loading="backupsLoading" style="width: 100%;" stripe>
              <el-table-column prop="name" label="备份文件名" min-width="220" show-overflow-tooltip>
                <template #default="{ row }">
                  <span class="mono-val" style="font-weight: 600;">{{ row.name }}</span>
                </template>
              </el-table-column>
              <el-table-column prop="directory" label="所在目录" min-width="180" show-overflow-tooltip>
                <template #default="{ row }">
                  <span class="mono-val">{{ settingsStore.maskPath(row.directory) }}</span>
                </template>
              </el-table-column>
              <el-table-column prop="sizeHuman" label="大小" width="110">
                <template #default="{ row }">
                  <span class="tabular-nums">{{ row.sizeHuman }}</span>
                </template>
              </el-table-column>
              <el-table-column prop="modTimeStr" label="生成时间" width="170">
                <template #default="{ row }">
                  <span class="tabular-nums">{{ row.modTimeStr }}</span>
                </template>
              </el-table-column>
              <el-table-column prop="ageHuman" label="时效" width="100" />
              <el-table-column prop="status" label="健康状态" width="110">
                <template #default="{ row }">
                  <span
                    :class="row.status === 'healthy' ? 'pill-ok' : (row.status === 'warning' ? 'pill-warn' : 'pill-gray')"
                  >
                    {{ row.status === 'healthy' ? '正常时效' : (row.status === 'warning' ? '超24小时' : '历史归档') }}
                  </span>
                </template>
              </el-table-column>
            </el-table>
          </div>
        </section>

        <!-- 5.5 附件存储管理（保留实例实现切换菜单不重置、不重复统计） -->
        <ServerPortsPanel
          v-if="portsTabActivated && currentServer"
          ref="portsPanelRef"
          v-show="activeTab === 'ports'"
          :server-id="currentServer.id"
          :ssh-port="currentServer.port || 22"
          @loaded="portsListeningCount = $event.listeningTotal"
        />

        <AttachmentStoragePanel
          v-if="attachmentsTabActivated && currentServer"
          v-show="activeTab === 'attachments'"
          :server-id="currentServer.id"
          :attachment-paths="currentServer.attachmentPaths"
          @paths-updated="serverStore.loadServers()"
        />

        <!-- 5.6 服务器文件管理（保留实例实现记忆目录与多页签切换不重置） -->
        <ServerFileManagerPanel
          v-if="filesTabActivated && currentServer"
          ref="fileManagerRef"
          v-show="activeTab === 'files'"
          :server-id="currentServer.id"
          :attachment-paths="currentServer.attachmentPaths"
          :backup-paths="currentServer.backupPaths"
        />

        <!-- 5.5 服务器应用商店（强制双重确认安装） -->
        <section v-show="activeTab === 'appstore'" class="panel-section">
          <AppStorePanel
            v-if="appStoreTabActivated && currentServer"
            ref="appStorePanelRef"
            :server-id="currentServer.id"
            :server-name="currentServer.name"
            :server-host="currentServer.host"
            @installed="handleAppStoreInstalled"
            @open-jenkins-panel="activeTab = 'jenkins'"
            @bind-installed-jenkins="handleBindInstalledJenkins"
          />
        </section>

        <!-- 5.6 Jenkins CI/CD 构建面板 -->
        <section v-show="activeTab === 'jenkins'" class="panel-section">
          <JenkinsPanel
            v-if="jenkinsTabActivated && currentServer"
            ref="jenkinsPanelRef"
            :server-id="currentServer.id"
            :server-name="currentServer.name"
            :server-host="currentServer.host"
            :detected-jenkins="detectedJenkinsService"
            :detecting-jenkins="middlewaresLoading"
            @open-app-store-install-jenkins="openAppStoreInstallJenkins"
          />
        </section>

        <!-- 6. Web SSH 终端 -->
        <section v-show="activeTab === 'terminal'" class="panel-section terminal-section">
          <div class="panel-header terminal-panel-header">
            <div>
              <h1 class="panel-title">Web SSH 终端</h1>
              <p class="panel-subtitle">通过本地安全通道直连远端主机交互式 Shell，支持双栏目录查询上传、缩窄自动换行与多彩终端主题</p>
            </div>
          </div>

          <SshTerminal
            v-if="terminalTabActivated && currentServer"
            :key="currentServer.id"
            ref="sshTerminalRef"
            :server-id="currentServer.id"
            :server-name="currentServer.name"
            :server-host="currentServer.host"
            :server-user="currentServer.user"
            :active="activeTab === 'terminal'"
            @session-state-change="handleTerminalSessionStateChange"
          />
        </section>
      </main>

      <transition name="backtop-fade">
        <button
          v-show="showBackToTop"
          type="button"
          class="back-to-top-btn"
          :class="{ 'above-transfer-dock': hasTransferDock }"
          title="回到顶部"
          aria-label="回到顶部"
          @click="scrollWorkspaceToTop"
        >
          <AppIcon name="arrow-up" :size="14" />
          <span>回到顶部</span>
        </button>
      </transition>
    </div>

    <!-- 通用高危与二次确认弹窗 -->
    <ConfirmDialog
      v-model="showConfirmModal"
      :title="confirmTitle"
      :action-type="confirmActionType"
      :target-name="confirmTargetName"
      :is-dangerous="confirmIsDangerous"
      :message="confirmMessage"
      :loading="actionLoading"
      :require-double-confirm="confirmRequireDouble"
      :confirm-keyword="confirmKeyword"
      :extra-warning="confirmExtraWarning"
      @confirm="executeConfirmedAction"
    />

    <!-- 一键智能清理一周前未使用镜像弹窗 -->
    <ImageSmartPruneModal
      v-model="showSmartPruneDialog"
      :server-id="serverId"
      @pruned="handleSmartPruneDone"
    />

    <!-- 容器版本安全回滚弹窗 -->
    <el-dialog
      v-model="showRollbackDialog"
      title="还原容器至历史镜像版本"
      width="620px"
      destroy-on-close
    >
      <div v-if="rollbackImage" class="rollback-dialog-body">
        <div class="rollback-safe-banner">
          <AppIcon name="shield" :size="16" />
          <span>将完整保留原容器挂载卷、环境变量、端口映射与网络配置；若新容器启动失败将自动回滚恢复原容器。</span>
        </div>

        <el-form label-width="96px" size="default" style="margin-top: 12px;">
          <el-form-item label="目标容器">
            <el-select
              v-model="rollbackContainerId"
              style="width: 100%;"
              @change="loadRollbackPreview"
            >
              <el-option
                v-for="c in rollbackCandidateContainers"
                :key="c.id"
                :label="`${c.names}（当前: ${settingsStore.maskImage(c.image)}）`"
                :value="c.id"
              />
            </el-select>
          </el-form-item>

          <el-form-item label="还原镜像">
            <div class="rollback-target-card">
              <div class="mono-val" style="font-weight: 600;">
                {{ settingsStore.maskImage(getImageTargetRef(rollbackImage)) }}
              </div>
              <div class="rollback-meta tabular-nums">
                ID: {{ rollbackImage.id }} · 构建于 {{ formatDockerRelativeTime(rollbackImage.createdSince) }}
                <span v-if="formatDockerDateTime(rollbackImage.createdAt)">
                  ({{ formatDockerDateTime(rollbackImage.createdAt) }})
                </span>
              </div>
            </div>
          </el-form-item>
        </el-form>

        <div v-if="rollbackPreviewLoading" class="surface-box" style="padding: 14px;">
          <el-skeleton :rows="3" animated />
        </div>

        <div v-else-if="rollbackPreview" class="rollback-preview-box">
          <div class="preview-stats-grid tabular-nums">
            <div class="p-stat">
              <span class="k">挂载卷</span>
              <span class="v">{{ rollbackPreview.mountCount }} 项</span>
            </div>
            <div class="p-stat">
              <span class="k">端口映射</span>
              <span class="v">{{ rollbackPreview.portCount }} 项</span>
            </div>
            <div class="p-stat">
              <span class="k">环境变量</span>
              <span class="v">{{ rollbackPreview.envCount }} 项</span>
            </div>
            <div class="p-stat">
              <span class="k">网络 / 重启</span>
              <span class="v">{{ rollbackPreview.networkMode }} / {{ rollbackPreview.restartPolicy || 'no' }}</span>
            </div>
          </div>

          <el-collapse style="margin-top: 10px;">
            <el-collapse-item title="查看重建命令预览（敏感环境变量已脱敏）" name="cmd">
              <pre class="cmd-preview-code">{{ rollbackPreview.commandPreview }}</pre>
            </el-collapse-item>
          </el-collapse>
        </div>
      </div>

      <template #footer>
        <div class="dialog-footer">
          <el-button class="apple-btn" :disabled="rollbackExecuting" @click="showRollbackDialog = false">取消</el-button>
          <el-button
            type="primary"
            class="apple-btn primary-btn"
            :loading="rollbackExecuting"
            :disabled="!rollbackContainerId || rollbackPreviewLoading"
            @click="executeContainerRollback"
          >
            确认还原并重建容器
          </el-button>
        </div>
      </template>
    </el-dialog>

    <!-- 容器/服务实时日志查看器 -->
    <ContainerLogs
      v-model="showLogsModal"
      :server-id="serverId"
      :container-id="activeContainer?.id || ''"
      :container-name="activeContainer?.names || ''"
      :log-mode="logModalMode"
      :service-type="logModalServiceType"
      :service-name="logModalServiceName"
      @open-host-dir="jumpToServerFilesDir"
    />

    <!-- Nginx 配置树抽屉 -->
    <NginxConfigDrawer
      v-model="showNginxDrawer"
      :server-id="serverId"
      :server-name="currentServer?.name"
      :server-host="settingsStore.maskHost(currentServer?.host)"
    />

    <!-- 镜像导出备份弹窗 -->
    <el-dialog v-model="showSaveImageDialog" title="导出 Docker 镜像备份 (.tar)" width="500px">
      <el-form label-width="110px">
        <el-form-item label="目标镜像">
          <span class="pill-gray mono-val">{{ savingImage?.repository }}:{{ savingImage?.tag }}</span>
        </el-form-item>
        <el-form-item label="远程保存路径">
          <el-input
            v-model="saveImageTargetPath"
            placeholder="例如: /data/backup/my-image.tar"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <span class="dialog-footer">
          <el-button class="apple-btn" @click="showSaveImageDialog = false">取消</el-button>
          <el-button type="primary" class="apple-btn primary-btn" :loading="savingImageLoading" @click="handleExecuteSaveImage">确认导出</el-button>
        </span>
      </template>
    </el-dialog>

    <!-- 拉取远程 Docker 镜像弹窗 -->
    <el-dialog v-model="showPullImageDialog" title="拉取远程 Docker 镜像 (docker pull)" width="560px" destroy-on-close>
      <el-form label-width="96px">
        <el-form-item label="镜像地址" required>
          <el-input
            v-model="pullImageRef"
            placeholder="例如: nginx:1.25-alpine 或 harbor.example.com/app:v1.0"
            clearable
            :disabled="pullImageLoading"
          />
        </el-form-item>
      </el-form>
      <div v-if="pullImageOutput" class="pull-output-wrap">
        <div class="pull-output-title">拉取日志输出</div>
        <pre class="cmd-preview-code">{{ pullImageOutput }}</pre>
      </div>
      <template #footer>
        <span class="dialog-footer">
          <el-button class="apple-btn" :disabled="pullImageLoading" @click="showPullImageDialog = false">关闭</el-button>
          <el-button
            type="primary"
            class="apple-btn primary-btn"
            :loading="pullImageLoading"
            :disabled="!pullImageRef.trim()"
            @click="handleExecutePullImage"
          >
            开始拉取
          </el-button>
        </span>
      </template>
    </el-dialog>

    <!-- 创建自定义 Docker 网络弹窗 -->
    <el-dialog v-model="showCreateNetworkDialog" title="新建 Docker 网络" width="520px" destroy-on-close>
      <el-form label-width="100px">
        <el-form-item label="网络名称" required>
          <el-input v-model="createNetworkForm.name" placeholder="例如: app-internal-net" clearable />
        </el-form-item>
        <el-form-item label="网络驱动">
          <el-select v-model="createNetworkForm.driver" style="width: 100%;">
            <el-option label="bridge (单机桥接 · 常用)" value="bridge" />
            <el-option label="overlay (跨主机 Swarm)" value="overlay" />
            <el-option label="macvlan (直通物理网卡)" value="macvlan" />
          </el-select>
        </el-form-item>
        <el-form-item label="子网网段">
          <el-input v-model="createNetworkForm.subnet" placeholder="可选，例如 172.28.0.0/16" clearable />
        </el-form-item>
        <el-form-item label="默认网关">
          <el-input v-model="createNetworkForm.gateway" placeholder="可选，例如 172.28.0.1" clearable />
        </el-form-item>
        <el-form-item label="纯内部网络">
          <el-switch v-model="createNetworkForm.internal" />
          <span style="margin-left: 10px; font-size: 12px; color: var(--ink-muted);">禁止容器主动访问宿主机外部网络</span>
        </el-form-item>
      </el-form>
      <template #footer>
        <span class="dialog-footer">
          <el-button class="apple-btn" :disabled="createNetworkLoading" @click="showCreateNetworkDialog = false">取消</el-button>
          <el-button
            type="primary"
            class="apple-btn primary-btn"
            :loading="createNetworkLoading"
            :disabled="!createNetworkForm.name.trim()"
            @click="handleExecuteCreateNetwork"
          >
            确认创建
          </el-button>
        </span>
      </template>
    </el-dialog>

    <!-- 容器配置全量详情抽屉 (docker inspect) -->
    <ContainerInspectDrawer
      v-model="showInspectDrawer"
      :server-id="serverId"
      :container-id="inspectTargetId"
      :container-name="inspectTargetName"
      @open-host-dir="jumpToServerFilesDir"
      @open-logs="openLogsById"
    />

    <!-- 容器内部交互式终端弹窗 (docker exec -it) -->
    <ContainerExecModal
      v-model="showExecModal"
      :server-id="serverId"
      :container-id="execTargetId"
      :container-name="execTargetName"
    />

    <!-- 可视化创建 / 部署容器弹窗 -->
    <ContainerCreateModal
      v-model="showCreateContainerDialog"
      :server-id="serverId"
      :default-image="createContainerDefaultImage"
      :networks="networks"
      @created="handleContainerCreated"
    />

    <!-- 版本与热更新中心 -->
    <UpdateModal v-model="showUpdateModal" @updated="silentCheckUpdate" />
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch, onMounted, onBeforeUnmount, nextTick } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { ArrowLeft, Refresh, VideoPlay, CopyDocument } from '@element-plus/icons-vue'
import { useServerStore } from '../store/server'
import { useSettingsStore } from '../store/settings'
import {
  getMetrics,
  getContainers,
  startContainer,
  stopContainer,
  restartContainer,
  removeContainer,
  batchOperateContainers,
  getMiddlewares,
  getImages,
  removeImage,
  pruneImages,
  saveImage,
  pullImage,
  previewContainerRollback,
  rollbackContainer,
  getComposeStacks,
  operateComposeStack,
  getDockerVolumes,
  removeDockerVolume,
  pruneDockerVolumes,
  getDockerNetworks,
  createDockerNetwork,
  removeDockerNetwork,
  getBackups,
  executeBackup,
  checkHealth,
  checkUpdate,
  trimRuntimeMemory,
  SystemMetrics,
  ContainerItem,
  MiddlewareItem,
  ImageItem,
  RollbackPreview,
  ComposeStackInfo,
  VolumeInfo,
  NetworkInfo,
  BackupReport
} from '../api'
import MetricCard from '../components/MetricCard.vue'
import SshTerminal, { type TerminalSessionState } from '../components/SshTerminal.vue'
import ContainerLogs from '../components/ContainerLogs.vue'
import ContainerInspectDrawer from '../components/ContainerInspectDrawer.vue'
import ContainerExecModal from '../components/ContainerExecModal.vue'
import ContainerCreateModal from '../components/ContainerCreateModal.vue'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import ImageSmartPruneModal from '../components/ImageSmartPruneModal.vue'
import NginxConfigDrawer from '../components/NginxConfigDrawer.vue'
import AppIcon from '../components/AppIcon.vue'
import UpdateModal from '../components/UpdateModal.vue'
import SearchHistoryInput from '../components/SearchHistoryInput.vue'
import ThemeModeSwitch from '../components/ThemeModeSwitch.vue'
import DesktopWindowControls from '../components/DesktopWindowControls.vue'
import AttachmentStoragePanel from '../components/AttachmentStoragePanel.vue'
import ServerFileManagerPanel from '../components/ServerFileManagerPanel.vue'
import ServerPortsPanel from '../components/ServerPortsPanel.vue'
import AppStorePanel from '../components/AppStorePanel.vue'
import JenkinsPanel from '../components/JenkinsPanel.vue'
import { parseSearchTerms, matchesAnyTerm } from '../utils/searchMatcher'
import { transferState } from '../utils/transferStore'
import { handleDesktopHeaderMouseDown, handleDesktopHeaderDblClick } from '../utils/desktopWindow'
import { markAnnouncementSeen, shouldAutoOpenAnnouncement } from '../utils/changelog'

const handleHeaderMouseDown = handleDesktopHeaderMouseDown
const handleHeaderDblClick = handleDesktopHeaderDblClick

const route = useRoute()
const router = useRouter()
const serverStore = useServerStore()
const settingsStore = useSettingsStore()

const serverId = computed(() => route.params.id as string)
const currentServer = computed(() => serverStore.servers.find(s => s.id === serverId.value))

const VALID_DETAIL_TABS = new Set([
  'metrics',
  'ports',
  'containers',
  'images',
  'compose',
  'volumes',
  'networks',
  'middlewares',
  'appstore',
  'jenkins',
  'backups',
  'attachments',
  'files',
  'terminal'
])
const resolveQueryTab = (q: any): string => {
  const raw = typeof q === 'string' ? q : ''
  return VALID_DETAIL_TABS.has(raw) ? raw : 'metrics'
}

const activeTab = ref(resolveQueryTab(route.query.tab))
const portsTabActivated = ref(activeTab.value === 'ports')
const appStoreTabActivated = ref(activeTab.value === 'appstore')
const jenkinsTabActivated = ref(activeTab.value === 'jenkins')
const attachmentsTabActivated = ref(activeTab.value === 'attachments')
const filesTabActivated = ref(activeTab.value === 'files')
const terminalTabActivated = ref(activeTab.value === 'terminal')
const portsPanelRef = ref<InstanceType<typeof ServerPortsPanel> | null>(null)
const appStorePanelRef = ref<InstanceType<typeof AppStorePanel> | null>(null)
const jenkinsPanelRef = ref<InstanceType<typeof JenkinsPanel> | null>(null)
const portsListeningCount = ref(0)
const fileManagerRef = ref<InstanceType<typeof ServerFileManagerPanel> | null>(null)
const sshTerminalRef = ref<InstanceType<typeof SshTerminal> | null>(null)
const terminalSessionState = ref<TerminalSessionState>({
  connected: false,
  bgRemainingSeconds: 0,
  bgTimeoutClosed: false,
  bgTimeoutMinutes: 5
})
const handleTerminalSessionStateChange = (state: TerminalSessionState) => {
  terminalSessionState.value = state
}
const formatCountdown = (seconds: number): string => {
  const safe = Math.max(0, Math.floor(seconds))
  const m = Math.floor(safe / 60)
  const s = safe % 60
  return `${String(m).padStart(2, '0')}:${String(s).padStart(2, '0')}`
}
const workspaceMainRef = ref<HTMLElement | null>(null)
const showBackToTop = ref(false)
let activeScrollContainer: HTMLElement | null = null
const hasTransferDock = computed(() => Boolean(transferState.supported && transferState.tasks.length > 0))

const handleWorkspaceScrollCapture = (event: Event) => {
  const target = event.target as HTMLElement | null
  if (!target || target === document.body || target === document.documentElement) return
  if (typeof target.scrollTop !== 'number') return
  activeScrollContainer = target
  showBackToTop.value = target.scrollTop > 220
}

const updateBackToTopState = () => {
  const activeTop = activeScrollContainer?.scrollTop || 0
  const containerTop = workspaceMainRef.value?.scrollTop || 0
  const docTop = window.scrollY || document.documentElement.scrollTop || 0
  showBackToTop.value = Math.max(activeTop, containerTop, docTop) > 220
}

const scrollWorkspaceToTop = () => {
  if (activeScrollContainer && activeScrollContainer.scrollTop > 0) {
    activeScrollContainer.scrollTo({ top: 0, behavior: 'smooth' })
  }
  if (workspaceMainRef.value && workspaceMainRef.value.scrollTop > 0) {
    workspaceMainRef.value.scrollTo({ top: 0, behavior: 'smooth' })
  }
  if ((window.scrollY || document.documentElement.scrollTop || 0) > 0) {
    window.scrollTo({ top: 0, behavior: 'smooth' })
  }
}

watch(
  activeTab,
  (tab) => {
    if (tab === 'ports') {
      portsTabActivated.value = true
    }
    if (tab === 'appstore') {
      appStoreTabActivated.value = true
    }
    if (tab === 'jenkins') {
      jenkinsTabActivated.value = true
    }
    if (tab === 'attachments') {
      attachmentsTabActivated.value = true
    }
    if (tab === 'files') {
      filesTabActivated.value = true
    }
    if (tab === 'terminal') {
      terminalTabActivated.value = true
    }
    nextTick(() => {
      activeScrollContainer = null
      showBackToTop.value = false
      updateBackToTopState()
      if (tab === 'terminal') {
        sshTerminalRef.value?.fit?.()
      }
    })
  },
  { immediate: true }
)
watch(serverId, () => {
  terminalTabActivated.value = activeTab.value === 'terminal'
  terminalSessionState.value = {
    connected: false,
    bgRemainingSeconds: 0,
    bgTimeoutClosed: false,
    bgTimeoutMinutes: 5
  }
})
watch(
  () => route.query.tab,
  (q) => {
    const resolved = resolveQueryTab(q)
    if (q && VALID_DETAIL_TABS.has(resolved)) {
      activeTab.value = resolved
    }
  }
)
const refreshInterval = ref(15)
let pollTimer: any = null
let isFetchingContainers = false
let isUnmounted = false
let lastContainerErrorAt = 0
let lastPollTickAt = 0

const showUpdateModal = ref(false)
const appVersion = ref('1.0.0')
const hasAvailableUpdate = ref(false)

const loading = ref(false)
const metricsLoading = ref(false)
const containersLoading = ref(false)
const telemetryLoading = ref(false)
const imagesLoading = ref(false)
const backupsLoading = ref(false)

const metrics = ref<SystemMetrics | null>(null)
const containers = ref<ContainerItem[]>([])
const images = ref<ImageItem[]>([])
const backupReport = ref<BackupReport | null>(null)

// 容器与镜像控制状态
const containerViewMode = ref<'matrix' | 'table'>('matrix')
const filterStatus = ref<'all' | 'running' | 'stopped'>('all')
const autoTelemetry = ref(false)
const containerSearch = ref('')
const imageSearch = ref('')
const imageUsageFilter = ref<'all' | 'used' | 'unused'>('all')
const activeContainer = ref<ContainerItem | null>(null)
const showLogsModal = ref(false)
const isDockerInstalled = ref(true)
const showNginxDrawer = ref(false)
const logModalMode = ref<'docker' | 'host'>('docker')
const logModalServiceType = ref('nginx')
const logModalServiceName = ref('')

// 二次/双重确认控制
const showConfirmModal = ref(false)
const confirmTitle = ref('二次确认')
const confirmActionType = ref('restart')
const confirmTargetName = ref('')
const confirmIsDangerous = ref(false)
const confirmMessage = ref('')
const confirmRequireDouble = ref(false)
const confirmKeyword = ref('')
const confirmExtraWarning = ref('')
const actionLoading = ref(false)
let pendingActionCallback: (() => Promise<void>) | null = null

// 镜像版本回滚弹窗状态
const showRollbackDialog = ref(false)
const rollbackImage = ref<ImageItem | null>(null)
const rollbackCandidateContainers = ref<ContainerItem[]>([])
const rollbackContainerId = ref('')
const rollbackPreview = ref<RollbackPreview | null>(null)
const rollbackPreviewLoading = ref(false)
const rollbackExecuting = ref(false)

// 镜像备份与拉取
const showSaveImageDialog = ref(false)
const savingImage = ref<ImageItem | null>(null)
const saveImageTargetPath = ref('')
const savingImageLoading = ref(false)

const showPullImageDialog = ref(false)
const pullImageRef = ref('')
const pullImageLoading = ref(false)
const pullImageOutput = ref('')
const showSmartPruneDialog = ref(false)

// 容器多选批量运维 + Exec 终端 + Inspect 详情 + 新建容器
const selectedContainerIds = ref<string[]>([])
const containerTableRef = ref<any>(null)
const showInspectDrawer = ref(false)
const inspectTargetId = ref('')
const inspectTargetName = ref('')
const showExecModal = ref(false)
const execTargetId = ref('')
const execTargetName = ref('')
const showCreateContainerDialog = ref(false)
const createContainerDefaultImage = ref('')

// Compose 编排栈 / Volumes 数据卷 / Networks 网络
const composeStacks = ref<ComposeStackInfo[]>([])
const composeLoading = ref(false)
const composeSearch = ref('')
const composeStatusFilter = ref<'all' | 'running' | 'partial' | 'stopped'>('all')

const volumes = ref<VolumeInfo[]>([])
const volumesLoading = ref(false)
const volumeFilter = ref<'all' | 'used' | 'unused'>('all')
const volumeSearch = ref('')

const networks = ref<NetworkInfo[]>([])
const networksLoading = ref(false)
const networkSearch = ref('')
const showCreateNetworkDialog = ref(false)
const createNetworkLoading = ref(false)
const createNetworkForm = ref({
  name: '',
  driver: 'bridge',
  subnet: '',
  gateway: '',
  internal: false
})

const runningContainerCount = computed(() => {
  return containers.value.filter(c => c.state === 'running').length
})

const stoppedContainerCount = computed(() => {
  return containers.value.filter(c => c.state !== 'running').length
})

const filteredContainers = computed(() => {
  let list = containers.value
  if (filterStatus.value === 'running') {
    list = list.filter(c => c.state === 'running')
  } else if (filterStatus.value === 'stopped') {
    list = list.filter(c => c.state !== 'running')
  }

  const terms = parseSearchTerms(containerSearch.value)
  if (terms.length === 0) return list
  return list.filter(c => matchesAnyTerm([c.names, c.image], terms))
})

const totalImageCount = computed(() => {
  return images.value.length || metrics.value?.dockerImages || 0
})

const parseImageRef = (imageStr: string): { repo: string; tag: string } => {
  const clean = (imageStr || '').trim()
  if (!clean) return { repo: '', tag: '' }
  const noDigest = clean.split('@')[0]
  const lastSlash = noDigest.lastIndexOf('/')
  const lastColon = noDigest.lastIndexOf(':')
  if (lastColon > lastSlash) {
    return {
      repo: noDigest.slice(0, lastColon),
      tag: noDigest.slice(lastColon + 1)
    }
  }
  return { repo: noDigest, tag: 'latest' }
}

const getImageKey = (img: ImageItem) => {
  return `${img.id}::${img.repository}:${img.tag}`
}

const getImageTargetRef = (img: ImageItem) => {
  if (img.repository && img.repository !== '<none>' && img.tag && img.tag !== '<none>') {
    return `${img.repository}:${img.tag}`
  }
  return img.id
}

// 将 Docker 英文相对时间转换为直观中文
const formatDockerRelativeTime = (raw?: string): string => {
  if (!raw) return '-'
  let text = raw.trim()
  if (!text) return '-'

  const lower = text.toLowerCase()
  if (lower.includes('less than a second')) return '刚刚'
  if (lower.includes('about a minute')) return '约 1 分钟前'
  if (lower.includes('about an hour')) return '约 1 小时前'

  const unitMap: Record<string, string> = {
    second: '秒',
    seconds: '秒',
    minute: '分钟',
    minutes: '分钟',
    hour: '小时',
    hours: '小时',
    day: '天',
    days: '天',
    week: '周',
    weeks: '周',
    month: '个月',
    months: '个月',
    year: '年',
    years: '年'
  }

  let prefix = ''
  if (lower.startsWith('up ')) {
    prefix = '已运行 '
    text = text.slice(3).trim()
  } else if (lower.startsWith('exited ')) {
    text = text.replace(/^Exited\s*\([^)]*\)\s*/i, '').trim()
    prefix = '已退出 '
  }

  let replaced = text
    .replace(/\bAbout an?\s+/gi, '约 1 ')
    .replace(/\b(\d+)\s+(seconds?|minutes?|hours?|days?|weeks?|months?|years?)\b/gi, (_, num, unit) => {
      const zhUnit = unitMap[unit.toLowerCase()] || unit
      return `${num} ${zhUnit}`
    })
    .replace(/\s+ago\b/gi, '前')
    .replace(/\s+/g, ' ')
    .trim()

  if (prefix) {
    return `${prefix}${replaced}`
  }
  return replaced
}

const parseDockerTimestamp = (createdAt?: string): number => {
  if (!createdAt) return 0
  // Docker 常见格式: "2026-12-01 15:20:30 +0800 CST" -> 截取前段 + 时区偏移供 Date 解析
  const m = createdAt.trim().match(/^(\d{4}-\d{2}-\d{2})\s+(\d{2}:\d{2}:\d{2})\s+([+-]\d{4})/)
  if (m) {
    const offset = `${m[3].slice(0, 3)}:${m[3].slice(3)}`
    const ts = Date.parse(`${m[1]}T${m[2]}${offset}`)
    if (!isNaN(ts)) return ts
  }
  const fallback = Date.parse(createdAt)
  return isNaN(fallback) ? 0 : fallback
}

const formatDockerDateTime = (createdAt?: string): string => {
  const ts = parseDockerTimestamp(createdAt)
  if (!ts) return ''
  const d = new Date(ts)
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}

const parseDockerSizeToBytes = (sizeStr?: string): number => {
  if (!sizeStr) return 0
  const m = sizeStr.trim().match(/^([\d.]+)\s*(B|KB|KiB|MB|MiB|GB|GiB|TB|TiB)$/i)
  if (!m) return 0
  const val = parseFloat(m[1])
  if (isNaN(val)) return 0
  const unit = m[2].toUpperCase()
  const scaleMap: Record<string, number> = {
    B: 1,
    KB: 1e3,
    KIB: 1024,
    MB: 1e6,
    MIB: 1024 * 1024,
    GB: 1e9,
    GIB: 1024 * 1024 * 1024,
    TB: 1e12,
    TIB: 1024 * 1024 * 1024 * 1024
  }
  return val * (scaleMap[unit] || 1)
}

const sortImageTag = (a: ImageItem, b: ImageItem): number => {
  const ta = (a.tag || '').trim()
  const tb = (b.tag || '').trim()
  const aNone = !ta || ta === '<none>'
  const bNone = !tb || tb === '<none>'
  if (aNone !== bNone) return aNone ? -1 : 1
  return ta.localeCompare(tb, undefined, { numeric: true, sensitivity: 'base' })
}

const sortImageSize = (a: ImageItem, b: ImageItem): number => {
  return parseDockerSizeToBytes(a.size) - parseDockerSizeToBytes(b.size)
}

const sortImageCreatedAt = (a: ImageItem, b: ImageItem): number => {
  return parseDockerTimestamp(a.createdAt) - parseDockerTimestamp(b.createdAt)
}

const imageContainersMap = computed(() => {
  const map = new Map<string, string[]>()
  for (const img of images.value) {
    const key = getImageKey(img)
    // 优先采用后端按真实 sha256 镜像 ID 关联的容器列表，避免同 Tag 覆盖或未加载容器列表时误判
    if (Array.isArray(img.usedBy)) {
      map.set(key, Array.from(new Set(img.usedBy.filter(Boolean))))
      continue
    }
    const imgId = (img.id || '').replace(/^sha256:/, '').toLowerCase()
    const fullRef = img.tag && img.tag !== '<none>' ? `${img.repository}:${img.tag}` : img.repository
    const matched: string[] = []
    for (const c of containers.value) {
      const cImg = (c.image || '').trim()
      const cImgLower = cImg.toLowerCase().replace(/^sha256:/, '')
      const parsed = parseImageRef(cImg)
      const cFullRef = `${parsed.repo}:${parsed.tag}`
      const isIdMatch = imgId && (cImgLower === imgId || imgId.startsWith(cImgLower) || cImgLower.startsWith(imgId))
      const isRefMatch = fullRef === cImg || (img.repository !== '<none>' && fullRef === cFullRef)
      if (isIdMatch || isRefMatch) {
        matched.push(c.names)
      }
    }
    map.set(key, matched)
  }
  return map
})

const isImageInUse = (img: ImageItem): boolean => {
  return (imageContainersMap.value.get(getImageKey(img)) || []).length > 0
}

export interface ImageLineageTag {
  kind: 'current' | 'recommended' | 'prev-dangling' | 'newer'
  label: string
}

// 按镜像仓库分组分析真实构建时间线：将紧邻当前运行版本的第 1 个更早未使用构建（含同 Tag 被覆盖的 <none>）标为「上一版本 · 推荐回滚」
const imageLineageMap = computed(() => {
  const map = new Map<string, ImageLineageTag>()
  const byRepo = new Map<string, ImageItem[]>()

  for (const img of images.value) {
    if (!img.repository || img.repository === '<none>') continue
    const list = byRepo.get(img.repository) || []
    list.push(img)
    byRepo.set(img.repository, list)
  }

  for (const [, list] of byRepo.entries()) {
    const sorted = [...list].sort((a, b) => parseDockerTimestamp(b.createdAt) - parseDockerTimestamp(a.createdAt))
    const currentIndices: number[] = []
    const runningIds = new Set<string>()
    sorted.forEach((img, idx) => {
      if (isImageInUse(img)) {
        map.set(getImageKey(img), { kind: 'current', label: '当前运行' })
        currentIndices.push(idx)
        const normId = (img.id || '').replace(/^sha256:/, '').toLowerCase()
        if (normId) runningIds.add(normId)
      }
    })

    if (currentIndices.length === 0) continue

    const earliestCurrentIdx = currentIndices[currentIndices.length - 1]
    const latestCurrentIdx = currentIndices[0]

    // 标出比当前运行更新且不同 ID 的未启用新包
    for (let i = 0; i < latestCurrentIdx; i++) {
      const candidate = sorted[i]
      const normId = (candidate.id || '').replace(/^sha256:/, '').toLowerCase()
      if (!isImageInUse(candidate) && !(normId && runningIds.has(normId))) {
        map.set(getImageKey(candidate), { kind: 'newer', label: '最新构建' })
      }
    }

    // 严格按时间线取紧邻当前运行版本的第 1 个更早未使用构建（无论具名 Tag 还是 <none>）作为推荐回滚版本
    for (let i = earliestCurrentIdx + 1; i < sorted.length; i++) {
      const candidate = sorted[i]
      const normId = (candidate.id || '').replace(/^sha256:/, '').toLowerCase()
      if (isImageInUse(candidate) || (normId && runningIds.has(normId))) continue
      map.set(getImageKey(candidate), { kind: 'recommended', label: '上一版本 · 推荐回滚' })
      break
    }
  }

  return map
})

const getImageRowClass = ({ row }: { row: ImageItem }) => {
  const lineage = imageLineageMap.value.get(getImageKey(row))
  if (lineage?.kind === 'recommended') return 'row-recommended-rollback'
  if (lineage?.kind === 'current') return 'row-current-image'
  return ''
}

const getRollbackTargetsForImage = (img: ImageItem): ContainerItem[] => {
  if (isImageInUse(img) || !img.repository || img.repository === '<none>') {
    return []
  }
  const repoRunningNames = new Set<string>()
  for (const other of images.value) {
    if (other.repository !== img.repository) continue
    const names = imageContainersMap.value.get(getImageKey(other)) || []
    for (const n of names) {
      repoRunningNames.add(n)
    }
  }
  return containers.value.filter(c => {
    const { repo } = parseImageRef(c.image)
    return repo === img.repository || repoRunningNames.has(c.names)
  })
}

const usedImagesCount = computed(() => {
  return images.value.filter(img => (imageContainersMap.value.get(getImageKey(img)) || []).length > 0).length
})

const unusedImagesCount = computed(() => {
  return images.value.length - usedImagesCount.value
})

const filteredImages = computed(() => {
  let list = images.value
  if (imageUsageFilter.value === 'used') {
    list = list.filter(img => (imageContainersMap.value.get(getImageKey(img)) || []).length > 0)
  } else if (imageUsageFilter.value === 'unused') {
    list = list.filter(img => (imageContainersMap.value.get(getImageKey(img)) || []).length === 0)
  }
  const terms = parseSearchTerms(imageSearch.value)
  if (terms.length === 0) return list
  return list.filter(img =>
    matchesAnyTerm([img.repository, img.tag, `${img.repository}:${img.tag}`, img.id], terms)
  )
})

const getContainerImageSummary = (c: ContainerItem) => {
  const cImg = (c.image || '').trim()
  const { repo, tag } = parseImageRef(cImg)
  const cImgLower = cImg.toLowerCase().replace(/^sha256:/, '')
  let exactImage: ImageItem | undefined
  let repoImageCount = 0

  for (const img of images.value) {
    const imgId = (img.id || '').replace(/^sha256:/, '').toLowerCase()
    const isExact =
      (img.repository === repo && img.tag === tag) ||
      `${img.repository}:${img.tag}` === cImg ||
      (imgId && (cImgLower === imgId || imgId.startsWith(cImgLower)))
    if (isExact && !exactImage) {
      exactImage = img
    }
    if (repo && img.repository === repo) {
      repoImageCount++
    }
  }
  return { exactImage, repoImageCount }
}

const jumpToContainerImage = (imageStr: string) => {
  const { repo } = parseImageRef(imageStr)
  imageSearch.value = repo && repo !== '<none>' ? repo : imageStr
  imageUsageFilter.value = 'all'
  activeTab.value = 'images'
  if (images.value.length === 0 && isDockerInstalled.value) {
    fetchImages()
  }
}

const parsePercentStr = (str?: string) => {
  if (!str) return '0%'
  const clean = str.trim()
  if (clean.endsWith('%')) return clean
  const val = parseFloat(clean)
  if (!isNaN(val)) return `${val}%`
  return '0%'
}

const goBack = () => {
  router.push('/')
}

const silentCheckUpdate = async () => {
  try {
    const h: any = await checkHealth()
    if (h?.version) {
      appVersion.value = h.frontendVersion || h.version
      if (!isUnmounted && shouldAutoOpenAnnouncement(appVersion.value)) {
        markAnnouncementSeen(appVersion.value)
        showUpdateModal.value = true
      }
    }
    const u: any = await checkUpdate()
    if (!isUnmounted && u?.data) {
      hasAvailableUpdate.value = Boolean(u.data.hasCoreUpdate || u.data.hasFrontendUpdate)
    }
  } catch (_) {}
}

const fetchMetrics = async (force = false) => {
  if (metricsLoading.value || isUnmounted) return
  metricsLoading.value = true
  try {
    const res: any = await getMetrics(serverId.value, force === true)
    if (isUnmounted) return
    metrics.value = res.data
    lastPollTickAt = Date.now()
  } catch (err: any) {
    console.error('获取指标失败', err)
  } finally {
    metricsLoading.value = false
  }
}

// 双阶段极速渲染流水线：阶段一基础列表，阶段二异步遥测（默认不触发重型 docker stats 以保护目标主机）
const fetchContainers = async (triggerTelemetry = true, force = false) => {
  if (isFetchingContainers || isUnmounted) return
  isFetchingContainers = true
  if (containers.value.length === 0) {
    containersLoading.value = true
  }
  try {
    const res: any = await getContainers(serverId.value, false, force === true)
    if (isUnmounted) return
    if (res.installed === false) {
      isDockerInstalled.value = false
      containers.value = []
      if (activeTab.value === 'containers') {
        activeTab.value = 'middlewares'
      }
      return
    }
    isDockerInstalled.value = true
    const freshList = res.data || []

    if (containers.value.length > 0) {
      const existingMap = new Map(containers.value.map(c => [c.id, c]))
      containers.value = freshList.map((item: any) => {
        const old = existingMap.get(item.id)
        if (old) {
          return {
            ...item,
            cpuPerc: old.cpuPerc,
            memUsage: old.memUsage,
            memPerc: old.memPerc,
            netIO: old.netIO,
            blockIO: old.blockIO,
            pids: old.pids
          }
        }
        return item
      })
    } else {
      containers.value = freshList
    }
    containersLoading.value = false

    if (triggerTelemetry && autoTelemetry.value && containers.value.length > 0 && !telemetryLoading.value && !isUnmounted) {
      telemetryLoading.value = true
      try {
        const statsRes: any = await getContainers(serverId.value, true, force === true)
        if (isUnmounted) return
        if (statsRes.data && Array.isArray(statsRes.data)) {
          const statsMap = new Map()
          statsRes.data.forEach((item: any) => statsMap.set(item.id, item))
          containers.value = containers.value.map(c => {
            const full = statsMap.get(c.id)
            if (full) {
              return {
                ...c,
                cpuPerc: full.cpuPerc || c.cpuPerc,
                memUsage: full.memUsage || c.memUsage,
                memPerc: full.memPerc || c.memPerc,
                netIO: full.netIO || c.netIO,
                blockIO: full.blockIO || c.blockIO,
                pids: full.pids || c.pids
              }
            }
            return c
          })
        }
      } catch (statsErr) {
        console.warn('异步遥测指标获取稍缓或跳过', statsErr)
      } finally {
        telemetryLoading.value = false
      }
    }
  } catch (err: any) {
    if (isUnmounted) return
    const msg = (err.message || '').toLowerCase()
    const isDockerMissing = /(?:exit )?status 127\b|command not found|docker: not found|not found: docker/.test(msg)
    if (containers.value.length === 0 && isDockerMissing) {
      isDockerInstalled.value = false
      containers.value = []
      if (activeTab.value === 'containers') {
        activeTab.value = 'middlewares'
      }
    } else {
      const now = Date.now()
      if (now - lastContainerErrorAt > 8000) {
        lastContainerErrorAt = now
        ElMessage.error(`获取容器列表失败: ${err.message}`)
      }
    }
  } finally {
    containersLoading.value = false
    isFetchingContainers = false
  }
}

const handleTelemetryToggle = (val: any) => {
  if (val) {
    ElMessage.success('已开启容器性能实时遥测')
    fetchContainers(true)
  } else {
    ElMessage.info('已暂停后台性能遥测，降低目标机负载')
  }
}

let lastImagesFetchedAt = 0
let imageSearchRefreshTimer: ReturnType<typeof setTimeout> | null = null

const fetchImages = async (force = false) => {
  if (imagesLoading.value || isUnmounted) return
  imagesLoading.value = true
  try {
    const res: any = await getImages(serverId.value, force === true)
    if (isUnmounted) return
    if (res.installed === false) {
      images.value = []
      return
    }
    images.value = res.data || []
    lastImagesFetchedAt = Date.now()
  } catch (err: any) {
    if (!isUnmounted) {
      ElMessage.error(`获取镜像列表失败: ${err.message}`)
    }
  } finally {
    imagesLoading.value = false
  }
}

const refreshImagesAndContainers = async (force = false) => {
  if (!isDockerInstalled.value || isUnmounted) return
  const tasks: Array<Promise<any>> = [fetchImages(force)]
  if (!isFetchingContainers) {
    tasks.push(fetchContainers(false, force))
  }
  await Promise.all(tasks)
}

const syncServerImagesForQuery = async (force = false) => {
  if (!isDockerInstalled.value || isUnmounted) return
  if (!force && Date.now() - lastImagesFetchedAt < 3000) return
  await refreshImagesAndContainers(false)
}

watch(imageSearch, (val) => {
  if (imageSearchRefreshTimer) {
    clearTimeout(imageSearchRefreshTimer)
    imageSearchRefreshTimer = null
  }
  if (activeTab.value !== 'images' || val.trim().length === 0) return
  imageSearchRefreshTimer = setTimeout(() => {
    imageSearchRefreshTimer = null
    syncServerImagesForQuery(false)
  }, 600)
})

const fetchBackups = async () => {
  if (backupsLoading.value || isUnmounted) return
  backupsLoading.value = true
  try {
    const res: any = await getBackups(serverId.value)
    if (isUnmounted) return
    backupReport.value = res.data || null
  } catch (err: any) {
    if (!isUnmounted) {
      ElMessage.error(`获取备份报告失败: ${err.message}`)
    }
  } finally {
    backupsLoading.value = false
  }
}

// 中间件与数据库雷达
const middlewares = ref<MiddlewareItem[]>([])
const middlewaresLoading = ref(false)
const mwCategoryFilter = ref('all')
const mwSearch = ref('')

const mwCategories = computed(() => {
  const set = new Set<string>()
  middlewares.value.forEach(m => {
    if (m.category) set.add(m.category)
  })
  return Array.from(set)
})

const getCategoryCount = (cat: string) => {
  return middlewares.value.filter(m => m.category === cat).length
}

const filteredMiddlewares = computed(() => {
  let list = middlewares.value
  if (mwCategoryFilter.value !== 'all') {
    list = list.filter(m => m.category === mwCategoryFilter.value)
  }
  const terms = parseSearchTerms(mwSearch.value)
  if (terms.length > 0) {
    list = list.filter(m =>
      matchesAnyTerm([m.name, m.type, m.ports, m.containerName, m.pid, m.process], terms)
    )
  }
  return list
})

const fetchMiddlewares = async (force = false) => {
  if (middlewaresLoading.value || isUnmounted) return
  middlewaresLoading.value = true
  try {
    const res: any = await getMiddlewares(serverId.value, force === true)
    if (isUnmounted) return
    middlewares.value = res.data || []
  } catch (err: any) {
    if (!isUnmounted) {
      ElMessage.error(`探查中间件与数据库失败: ${err.message}`)
    }
  } finally {
    middlewaresLoading.value = false
  }
}

const getServiceAbbr = (type: string) => {
  switch (type) {
    case 'mysql': return 'MY'
    case 'postgresql': return 'PG'
    case 'redis': return 'RD'
    case 'memcached': return 'MC'
    case 'rabbitmq': return 'MQ'
    case 'elasticsearch': return 'ES'
    case 'kafka': return 'KF'
    case 'rocketmq': return 'RM'
    case 'mongodb': return 'MG'
    case 'nacos': return 'NC'
    case 'zookeeper': return 'ZK'
    case 'nginx': return 'NX'
    case 'caddy': return 'CD'
    case 'minio': return 'S3'
    case 'clickhouse': return 'CH'
    case 'sqlserver': return 'MS'
    case 'jenkins': return 'JK'
    case 'gitea': return 'GT'
    case 'portainer': return 'PT'
    case 'prometheus': return 'PM'
    case 'grafana': return 'GF'
    case 'uptime-kuma': return 'UK'
    default: return 'SV'
  }
}

const detectedJenkinsService = computed<MiddlewareItem | null>(() => {
  return middlewares.value.find((m) => m.type === 'jenkins') || null
})

const openAppStoreInstallApp = async (appId: string) => {
  appStoreTabActivated.value = true
  activeTab.value = 'appstore'
  await nextTick()
  appStorePanelRef.value?.openInstallForApp(appId)
}

const openAppStoreInstallJenkins = () => openAppStoreInstallApp('jenkins')

const handleAppStoreInstalled = (payload?: { appId: string; deployMode: 'docker' | 'host'; containerName?: string; port: number }) => {
  fetchMiddlewares(true)
  if (payload?.appId === 'docker') {
    isDockerInstalled.value = true
    fetchMetrics(true)
    fetchContainers(false, true)
    return
  }
  if (isDockerInstalled.value) {
    fetchContainers(autoTelemetry.value, true)
  }
}

const handleBindInstalledJenkins = async (payload: { port: number; deployMode: 'docker' | 'host'; containerName?: string }) => {
  jenkinsTabActivated.value = true
  activeTab.value = 'jenkins'
  await nextTick()
  jenkinsPanelRef.value?.openBindModal({
    name: currentServer.value ? `${currentServer.value.name} Jenkins` : 'Jenkins',
    url: currentServer.value ? `http://${currentServer.value.host}:${payload.port}` : '',
    serverId: currentServer.value?.id || ''
  })
}

const copyText = (txt: string) => {
  if (!txt) return
  navigator.clipboard.writeText(txt)
  ElMessage.success(`已复制连接地址: ${txt}`)
}

const openMiddlewareLogs = (mw: MiddlewareItem) => {
  if (!mw.containerId) return
  logModalMode.value = 'docker'
  activeContainer.value = {
    id: mw.containerId,
    names: mw.containerName || mw.name,
    image: mw.image || mw.type,
    command: '',
    createdAt: '',
    runningFor: '',
    ports: mw.ports,
    state: 'running',
    status: 'Up'
  }
  showLogsModal.value = true
}

const openHostServiceLogs = (mw: MiddlewareItem) => {
  logModalMode.value = 'host'
  logModalServiceType.value = mw.type
  logModalServiceName.value = mw.name
  showLogsModal.value = true
}

const openNginxConfigs = () => {
  showNginxDrawer.value = true
}

const refreshAllData = async () => {
  loading.value = true
  if (activeTab.value === 'metrics') {
    await fetchMetrics(true)
  } else if (activeTab.value === 'ports') {
    await portsPanelRef.value?.refresh(true)
  } else if (activeTab.value === 'containers') {
    await fetchContainers(autoTelemetry.value, true)
  } else if (activeTab.value === 'middlewares') {
    await fetchMiddlewares(true)
  } else if (activeTab.value === 'images') {
    await refreshImagesAndContainers(true)
  } else if (activeTab.value === 'compose') {
    await fetchComposeStacks()
  } else if (activeTab.value === 'volumes') {
    await fetchVolumes()
  } else if (activeTab.value === 'networks') {
    await fetchNetworks()
  } else if (activeTab.value === 'backups') {
    await fetchBackups()
  }
  loading.value = false
  ElMessage.success('最新数据已刷新')
}

// 批量选择与容器高级运维动作
const isContainerSelected = (cid: string) => selectedContainerIds.value.includes(cid)

const toggleContainerSelection = (cid: string, checked: boolean) => {
  if (checked) {
    if (!selectedContainerIds.value.includes(cid)) {
      selectedContainerIds.value = [...selectedContainerIds.value, cid]
    }
  } else {
    selectedContainerIds.value = selectedContainerIds.value.filter(id => id !== cid)
  }
}

const handleContainerTableSelection = (rows: ContainerItem[]) => {
  selectedContainerIds.value = rows.map(r => r.id)
}

const selectAllFilteredContainers = () => {
  selectedContainerIds.value = filteredContainers.value.map(c => c.id)
  if (containerTableRef.value) {
    filteredContainers.value.forEach(row => {
      containerTableRef.value.toggleRowSelection(row, true)
    })
  }
}

const clearContainerSelection = () => {
  selectedContainerIds.value = []
  if (containerTableRef.value) {
    containerTableRef.value.clearSelection()
  }
}

const triggerBatchContainers = (action: 'start' | 'stop' | 'restart') => {
  const ids = [...selectedContainerIds.value]
  if (ids.length === 0) return
  const actionMap = { start: '批量启动', restart: '批量重启', stop: '批量停止' }
  confirmActionType.value = `batch_${action}`
  confirmTitle.value = `${actionMap[action]}容器确认`
  confirmTargetName.value = `共 ${ids.length} 个选中容器`
  confirmIsDangerous.value = action === 'stop'
  confirmRequireDouble.value = false
  confirmKeyword.value = action === 'stop' ? 'STOP' : ''
  confirmExtraWarning.value = ''
  confirmMessage.value = `将对选中的 ${ids.length} 个容器并发执行「${actionMap[action]}」操作，请确认。`

  pendingActionCallback = async () => {
    const res: any = await batchOperateContainers(serverId.value, ids, action)
    const data = res.data
    if (data && data.failed > 0) {
      ElMessage.warning(`批量操作完成：成功 ${data.succeeded} 个，失败 ${data.failed} 个`)
    } else {
      ElMessage.success(`已成功${actionMap[action]} ${ids.length} 个容器`)
    }
    clearContainerSelection()
    await fetchContainers(true)
  }
  showConfirmModal.value = true
}

const openContainerInspect = (c: ContainerItem) => {
  inspectTargetId.value = c.id
  inspectTargetName.value = c.names
  showInspectDrawer.value = true
}

const openInspectById = (id: string, name: string) => {
  inspectTargetId.value = id
  inspectTargetName.value = name
  showInspectDrawer.value = true
}

const openContainerExec = (c: ContainerItem) => {
  if (c.state !== 'running') {
    ElMessage.warning('仅运行中的容器可打开交互式终端')
    return
  }
  execTargetId.value = c.id
  execTargetName.value = c.names
  showExecModal.value = true
}

const openExecById = (id: string, name: string) => {
  execTargetId.value = id
  execTargetName.value = name
  showExecModal.value = true
}

const openLogsById = (id: string, name: string) => {
  logModalMode.value = 'docker'
  activeContainer.value = {
    id,
    names: name,
    image: '',
    command: '',
    createdAt: '',
    runningFor: '',
    ports: '',
    state: 'running',
    status: 'Up'
  }
  showLogsModal.value = true
}

const openCreateContainerModal = (defaultImg = '') => {
  createContainerDefaultImage.value = defaultImg
  if (networks.value.length === 0 && isDockerInstalled.value) {
    fetchNetworks()
  }
  showCreateContainerDialog.value = true
}

const handleContainerCreated = async () => {
  activeTab.value = 'containers'
  await fetchContainers(true)
  await fetchImages()
}

const openPullImageModal = () => {
  pullImageRef.value = ''
  pullImageOutput.value = ''
  showPullImageDialog.value = true
}

const handleExecutePullImage = async () => {
  const refStr = pullImageRef.value.trim()
  if (!refStr) return
  pullImageLoading.value = true
  pullImageOutput.value = `正在执行 docker pull ${refStr}，请稍候...`
  try {
    const res: any = await pullImage(serverId.value, refStr)
    pullImageOutput.value = res.output || '拉取完成'
    ElMessage.success(`镜像 [${refStr}] 拉取成功`)
    await fetchImages()
  } catch (err: any) {
    pullImageOutput.value = err.message || '拉取失败'
    ElMessage.error(`拉取镜像失败: ${err.message}`)
  } finally {
    pullImageLoading.value = false
  }
}

// Compose 编排栈管理
const composeRunningCount = computed(() => composeStacks.value.filter(s => s.status === 'running').length)
const composePartialCount = computed(() => composeStacks.value.filter(s => s.status === 'partial').length)
const composeStoppedCount = computed(() => composeStacks.value.filter(s => s.status === 'stopped').length)

const filteredComposeStacks = computed(() => {
  let list = composeStacks.value
  if (composeStatusFilter.value !== 'all') {
    list = list.filter(s => s.status === composeStatusFilter.value)
  }
  const terms = parseSearchTerms(composeSearch.value)
  if (terms.length === 0) return list
  return list.filter(s =>
    matchesAnyTerm([s.project, ...s.services.flatMap(svc => [svc.name, svc.service])], terms)
  )
})

const fetchComposeStacks = async () => {
  if (composeLoading.value || isUnmounted) return
  composeLoading.value = true
  try {
    const res: any = await getComposeStacks(serverId.value)
    if (isUnmounted) return
    if (res.installed === false) {
      composeStacks.value = []
      return
    }
    composeStacks.value = res.data || []
  } catch (err: any) {
    if (!isUnmounted) ElMessage.error(`获取 Compose 编排栈失败: ${err.message}`)
  } finally {
    composeLoading.value = false
  }
}

const triggerComposeAction = (stack: ComposeStackInfo, action: 'start' | 'stop' | 'restart') => {
  const actionMap = { start: '全部启动', restart: '全部重启', stop: '全部停止' }
  confirmActionType.value = `compose_${action}`
  confirmTitle.value = `Compose 编排栈${actionMap[action]}`
  confirmTargetName.value = `${stack.project} (${stack.totalServices} 个服务容器)`
  confirmIsDangerous.value = action === 'stop'
  confirmRequireDouble.value = false
  confirmKeyword.value = action === 'stop' ? stack.project : ''
  confirmExtraWarning.value = ''
  confirmMessage.value = `将对该 Compose 项目下的全部 ${stack.totalServices} 个容器执行「${actionMap[action]}」。`

  pendingActionCallback = async () => {
    await operateComposeStack(serverId.value, stack.project, action)
    ElMessage.success(`Compose 项目 [${stack.project}] ${actionMap[action]}成功`)
    await fetchComposeStacks()
    await fetchContainers(false)
  }
  showConfirmModal.value = true
}

// Volumes 数据卷管理
const usedVolumeCount = computed(() => volumes.value.filter(v => v.inUse).length)
const unusedVolumeCount = computed(() => volumes.value.filter(v => !v.inUse).length)

const filteredVolumes = computed(() => {
  let list = volumes.value
  if (volumeFilter.value === 'used') list = list.filter(v => v.inUse)
  else if (volumeFilter.value === 'unused') list = list.filter(v => !v.inUse)
  const terms = parseSearchTerms(volumeSearch.value)
  if (terms.length === 0) return list
  return list.filter(v => matchesAnyTerm([v.name, v.mountpoint], terms))
})

const fetchVolumes = async () => {
  if (volumesLoading.value || isUnmounted) return
  volumesLoading.value = true
  try {
    const res: any = await getDockerVolumes(serverId.value)
    if (isUnmounted) return
    if (res.installed === false) {
      volumes.value = []
      return
    }
    volumes.value = res.data || []
  } catch (err: any) {
    if (!isUnmounted) ElMessage.error(`获取数据卷失败: ${err.message}`)
  } finally {
    volumesLoading.value = false
  }
}

const triggerDeleteVolume = (vol: VolumeInfo) => {
  if (vol.inUse) {
    ElMessage.warning(`数据卷 [${vol.name}] 正被容器 [${vol.usedBy.join(', ')}] 挂载，禁止删除！`)
    return
  }
  confirmActionType.value = 'remove_volume'
  confirmTitle.value = '删除 Docker 数据卷（双重确认）'
  confirmTargetName.value = vol.name
  confirmKeyword.value = vol.name
  confirmIsDangerous.value = true
  confirmRequireDouble.value = true
  confirmExtraWarning.value = '删除数据卷将永久清除该卷中持久化的所有文件，无法找回！'
  confirmMessage.value = `驱动: ${vol.driver || 'local'} · 挂载路径: ${vol.mountpoint || '-'}`

  pendingActionCallback = async () => {
    await removeDockerVolume(serverId.value, vol.name)
    ElMessage.success(`数据卷 [${vol.name}] 已安全删除`)
    await fetchVolumes()
  }
  showConfirmModal.value = true
}

const triggerPruneVolumes = () => {
  confirmActionType.value = 'prune_volumes'
  confirmTitle.value = '清理所有未使用数据卷（双重确认）'
  confirmTargetName.value = `预计清理 ${unusedVolumeCount.value} 个未被挂载的数据卷`
  confirmKeyword.value = 'PRUNE'
  confirmIsDangerous.value = true
  confirmRequireDouble.value = true
  confirmExtraWarning.value = '将执行 docker volume prune -f 永久删除所有未被任何容器挂载的本地数据卷！'
  confirmMessage.value = '正在被容器使用的数据卷受保护不会被清理，但历史已删除容器遗留的数据卷将被清空。'

  pendingActionCallback = async () => {
    await pruneDockerVolumes(serverId.value)
    ElMessage.success('未使用数据卷清理完成')
    await fetchVolumes()
  }
  showConfirmModal.value = true
}

// Networks 网络管理
const filteredNetworks = computed(() => {
  const terms = parseSearchTerms(networkSearch.value)
  if (terms.length === 0) return networks.value
  return networks.value.filter(n =>
    matchesAnyTerm([n.name, n.subnet, ...(n.containers || [])], terms)
  )
})

const fetchNetworks = async () => {
  if (networksLoading.value || isUnmounted) return
  networksLoading.value = true
  try {
    const res: any = await getDockerNetworks(serverId.value)
    if (isUnmounted) return
    if (res.installed === false) {
      networks.value = []
      return
    }
    networks.value = res.data || []
  } catch (err: any) {
    if (!isUnmounted) ElMessage.error(`获取网络列表失败: ${err.message}`)
  } finally {
    networksLoading.value = false
  }
}

const openCreateNetworkModal = () => {
  createNetworkForm.value = { name: '', driver: 'bridge', subnet: '', gateway: '', internal: false }
  showCreateNetworkDialog.value = true
}

const handleExecuteCreateNetwork = async () => {
  const name = createNetworkForm.value.name.trim()
  if (!name) return
  createNetworkLoading.value = true
  try {
    await createDockerNetwork(serverId.value, {
      name,
      driver: createNetworkForm.value.driver,
      subnet: createNetworkForm.value.subnet.trim(),
      gateway: createNetworkForm.value.gateway.trim(),
      internal: createNetworkForm.value.internal
    })
    ElMessage.success(`网络 [${name}] 创建成功`)
    showCreateNetworkDialog.value = false
    await fetchNetworks()
  } catch (err: any) {
    ElMessage.error(`创建网络失败: ${err.message}`)
  } finally {
    createNetworkLoading.value = false
  }
}

const triggerDeleteNetwork = (net: NetworkInfo) => {
  if (net.isSystem) {
    ElMessage.warning(`系统内置网络 [${net.name}] 禁止删除！`)
    return
  }
  if (net.containerCount > 0) {
    ElMessage.warning(`网络 [${net.name}] 仍有 ${net.containerCount} 个容器连接，禁止删除！`)
    return
  }
  confirmActionType.value = 'remove_network'
  confirmTitle.value = '删除 Docker 网络（双重确认）'
  confirmTargetName.value = net.name
  confirmKeyword.value = net.name
  confirmIsDangerous.value = true
  confirmRequireDouble.value = true
  confirmExtraWarning.value = ''
  confirmMessage.value = `将永久删除自定义网络 [${net.name}] (${net.driver})。`

  pendingActionCallback = async () => {
    await removeDockerNetwork(serverId.value, net.id || net.name)
    ElMessage.success(`网络 [${net.name}] 已安全删除`)
    await fetchNetworks()
  }
  showConfirmModal.value = true
}

const getHudToneClass = (pct: number) => {
  if (pct >= 85) return 'tone-danger'
  if (pct >= 70) return 'tone-warn'
  return 'tone-ok'
}

const formatHudBytes = (bytes?: number) => {
  if (!bytes || bytes <= 0) return '0 B'
  const gb = bytes / (1024 * 1024 * 1024)
  if (gb >= 1) return `${gb.toFixed(1)} GB`
  return `${Math.round(bytes / (1024 * 1024))} MB`
}

const setupPolling = () => {
  if (pollTimer) {
    clearInterval(pollTimer)
    pollTimer = null
  }
  if (typeof document !== 'undefined' && document.hidden) return
  if (refreshInterval.value > 0) {
    pollTimer = setInterval(() => {
      if (isUnmounted || (typeof document !== 'undefined' && document.hidden)) return
      fetchMetrics(false)
      if (activeTab.value === 'ports') {
        portsPanelRef.value?.refresh(false)
      }
      if (activeTab.value === 'containers' && !isFetchingContainers && isDockerInstalled.value) {
        fetchContainers(autoTelemetry.value, false)
      }
    }, refreshInterval.value * 1000)
  }
}

const handleDetailVisibilityChange = () => {
  if (isUnmounted) return
  if (document.hidden) {
    if (pollTimer) {
      clearInterval(pollTimer)
      pollTimer = null
    }
  } else {
    if (refreshInterval.value > 0 && Date.now() - lastPollTickAt >= refreshInterval.value * 1000) {
      fetchMetrics(false)
      if (activeTab.value === 'ports') {
        portsPanelRef.value?.refresh(false)
      }
      if (activeTab.value === 'containers' && !isFetchingContainers && isDockerInstalled.value) {
        fetchContainers(autoTelemetry.value, false)
      }
    }
    setupPolling()
  }
}

const triggerContainerAction = (action: 'start' | 'stop' | 'restart' | 'delete', container: ContainerItem) => {
  confirmActionType.value = action
  confirmTargetName.value = container.names || container.id
  confirmRequireDouble.value = false
  confirmKeyword.value = ''
  confirmExtraWarning.value = ''
  if (action === 'start') {
    confirmTitle.value = '启动容器确认'
    confirmIsDangerous.value = false
    confirmMessage.value = `确定要启动容器 [${container.names}] 吗？`
    pendingActionCallback = async () => {
      await startContainer(serverId.value, container.id)
      ElMessage.success(`容器 [${container.names}] 启动指令已下发`)
      await fetchContainers(false)
    }
  } else if (action === 'stop') {
    confirmTitle.value = '停止容器确认'
    confirmIsDangerous.value = true
    confirmMessage.value = `停止容器将中断该服务对外提供的网络访问，请再次核对容器业务重要性。`
    pendingActionCallback = async () => {
      await stopContainer(serverId.value, container.id)
      ElMessage.success(`容器 [${container.names}] 已停止`)
      await fetchContainers(false)
    }
  } else if (action === 'restart') {
    confirmTitle.value = '重启容器确认'
    confirmIsDangerous.value = false
    confirmMessage.value = `重启容器将短暂中断服务连接约 1~3 秒。`
    pendingActionCallback = async () => {
      await restartContainer(serverId.value, container.id)
      ElMessage.success(`容器 [${container.names}] 已成功重启`)
      await fetchContainers(false)
    }
  } else if (action === 'delete') {
    confirmTitle.value = '彻底删除容器 (高危操作)'
    confirmIsDangerous.value = true
    confirmMessage.value = `删除容器将永久销毁容器运行时及其未挂载卷中的临时数据！本操作不可逆，请务必核对容器名称！`
    pendingActionCallback = async () => {
      await removeContainer(serverId.value, container.id, true)
      ElMessage.success(`容器 [${container.names}] 已强制删除`)
      await fetchContainers(false)
    }
  }
  showConfirmModal.value = true
}

const executeConfirmedAction = async () => {
  if (!pendingActionCallback) return
  actionLoading.value = true
  try {
    await pendingActionCallback()
    showConfirmModal.value = false
  } catch (err: any) {
    ElMessage.error(`操作执行失败: ${err.message}`)
  } finally {
    actionLoading.value = false
  }
}

const openLogs = (container: ContainerItem) => {
  logModalMode.value = 'docker'
  activeContainer.value = container
  showLogsModal.value = true
}

const openLogsForImageContainer = (containerName: string) => {
  const matched = containers.value.find(c => c.names === containerName)
  if (matched) {
    openLogs(matched)
    return
  }
  openLogsById(containerName, containerName)
}

const jumpToServerFilesDir = async (target: string | { dirPath: string; highlightPath?: string }) => {
  const dirPath = typeof target === 'string' ? target : target?.dirPath
  const highlightPath = typeof target === 'string' ? undefined : target?.highlightPath
  if (!dirPath) return
  filesTabActivated.value = true
  activeTab.value = 'files'
  await nextTick()
  await fileManagerRef.value?.openDirectory(dirPath, highlightPath)
}

const triggerDeleteImage = (img: ImageItem) => {
  if (isImageInUse(img)) {
    const users = imageContainersMap.value.get(getImageKey(img)) || []
    ElMessage.warning(`该镜像正被容器 [${users.join(', ')}] 使用，禁止删除！`)
    return
  }

  const lineage = imageLineageMap.value.get(getImageKey(img))
  confirmActionType.value = 'delete'
  confirmTitle.value = '删除 Docker 镜像（双重确认）'
  confirmTargetName.value = `${img.repository}:${img.tag} (${img.id})`
  confirmKeyword.value = img.id
  confirmIsDangerous.value = true
  confirmRequireDouble.value = true
  confirmExtraWarning.value =
    lineage?.kind === 'recommended'
      ? '注意：该镜像已被标记为「上一版本 · 推荐回滚」，删除后将无法通过此版本快速回退！'
      : ''
  confirmMessage.value = `镜像创建时间：${formatDockerRelativeTime(img.createdSince)}，大小 ${img.size}。删除后本地将不再保留该镜像层。`

  pendingActionCallback = async () => {
    await removeImage(serverId.value, img.id, false)
    ElMessage.success('镜像已安全删除')
    await Promise.all([fetchImages(true), fetchMetrics(true)])
  }
  showConfirmModal.value = true
}

const triggerPruneImages = () => {
  const danglingUnusedCount = images.value.filter(
    img => !isImageInUse(img) && (img.tag === '<none>' || img.repository === '<none>')
  ).length

  confirmActionType.value = 'prune'
  confirmTitle.value = '清理无用悬空镜像（双重确认）'
  confirmTargetName.value = `全部未被引用的悬空镜像（预计约 ${danglingUnusedCount} 个）`
  confirmKeyword.value = 'PRUNE'
  confirmIsDangerous.value = true
  confirmRequireDouble.value = true
  confirmExtraWarning.value = '系统仅清理未被任何容器引用的悬空 (<none>) 镜像，正在使用的镜像受保护不会被删除。'
  confirmMessage.value = `将执行 docker image prune -f 释放磁盘空间。若近期包还在回滚观察期，请谨慎清理历史构建层。`

  pendingActionCallback = async () => {
    await pruneImages(serverId.value)
    ElMessage.success('清理无用镜像完成')
    await Promise.all([fetchImages(true), fetchMetrics(true)])
  }
  showConfirmModal.value = true
}

const openSmartPruneModal = () => {
  showSmartPruneDialog.value = true
}

const handleSmartPruneDone = async () => {
  await Promise.all([fetchImages(true), fetchContainers(true), fetchMetrics(true)])
}

const loadRollbackPreview = async () => {
  if (!rollbackImage.value || !rollbackContainerId.value) return
  rollbackPreviewLoading.value = true
  rollbackPreview.value = null
  try {
    const res: any = await previewContainerRollback(
      serverId.value,
      rollbackContainerId.value,
      getImageTargetRef(rollbackImage.value)
    )
    rollbackPreview.value = res.data || null
  } catch (err: any) {
    ElMessage.error(`读取容器回滚预览失败: ${err.message}`)
  } finally {
    rollbackPreviewLoading.value = false
  }
}

const openRollbackModal = async (img: ImageItem) => {
  const targets = getRollbackTargetsForImage(img)
  if (targets.length === 0) {
    ElMessage.info('未找到与该镜像同仓库的容器实例')
    return
  }
  rollbackImage.value = img
  rollbackCandidateContainers.value = targets
  const runningTarget = targets.find(c => c.state === 'running')
  rollbackContainerId.value = (runningTarget || targets[0]).id
  showRollbackDialog.value = true
  await loadRollbackPreview()
}

const executeContainerRollback = async () => {
  if (!rollbackImage.value || !rollbackContainerId.value) return
  rollbackExecuting.value = true
  try {
    await rollbackContainer(
      serverId.value,
      rollbackContainerId.value,
      getImageTargetRef(rollbackImage.value)
    )
    ElMessage.success('容器已安全还原至选定镜像并重新启动')
    showRollbackDialog.value = false
    await fetchContainers(true)
    await fetchImages()
  } catch (err: any) {
    ElMessage.error(`回滚失败: ${err.message}`)
  } finally {
    rollbackExecuting.value = false
  }
}

const openSaveImageModal = (img: ImageItem) => {
  savingImage.value = img
  const tagClean = img.repository.replace(/\//g, '_')
  saveImageTargetPath.value = `/data/backup/${tagClean}_${img.tag || 'latest'}.tar`
  showSaveImageDialog.value = true
}

const handleExecuteSaveImage = async () => {
  if (!savingImage.value || !saveImageTargetPath.value) return
  savingImageLoading.value = true
  try {
    await saveImage(serverId.value, `${savingImage.value.repository}:${savingImage.value.tag}`, saveImageTargetPath.value)
    ElMessage.success('镜像备份已成功导出至服务器路径')
    showSaveImageDialog.value = false
  } catch (err: any) {
    ElMessage.error(`导出镜像失败: ${err.message}`)
  } finally {
    savingImageLoading.value = false
  }
}

const triggerBackupScript = () => {
  confirmActionType.value = 'backup'
  confirmTitle.value = '执行服务器备份任务确认'
  confirmTargetName.value = currentServer.value?.backupCommand || '自定义备份'
  confirmIsDangerous.value = false
  confirmRequireDouble.value = false
  confirmKeyword.value = ''
  confirmExtraWarning.value = ''
  confirmMessage.value = `系统将通过 SSH 远程执行服务器预设的备份指令。备份过程根据数据量可能持续数秒至数分钟。`

  pendingActionCallback = async () => {
    await executeBackup(serverId.value, currentServer.value?.backupCommand)
    ElMessage.success('备份任务执行完成')
    await fetchBackups()
  }
  showConfirmModal.value = true
}

watch(activeTab, (tab) => {
  if (tab === 'containers' && containers.value.length === 0 && isDockerInstalled.value) {
    fetchContainers(autoTelemetry.value)
  } else if (tab === 'middlewares' && middlewares.value.length === 0) {
    fetchMiddlewares()
  } else if (tab === 'jenkins' && middlewares.value.length === 0) {
    fetchMiddlewares()
  } else if (tab === 'images' && isDockerInstalled.value) {
    if (images.value.length === 0) {
      fetchImages()
    }
    if (containers.value.length === 0 && !isFetchingContainers) {
      fetchContainers(false)
    }
  } else if (tab === 'compose' && composeStacks.value.length === 0 && isDockerInstalled.value) {
    fetchComposeStacks()
  } else if (tab === 'volumes' && volumes.value.length === 0 && isDockerInstalled.value) {
    fetchVolumes()
  } else if (tab === 'networks' && networks.value.length === 0 && isDockerInstalled.value) {
    fetchNetworks()
  } else if (tab === 'backups' && !backupReport.value) {
    fetchBackups()
  }
})

onMounted(async () => {
  window.addEventListener('scroll', updateBackToTopState, { passive: true })
  workspaceMainRef.value?.addEventListener('scroll', handleWorkspaceScrollCapture, { capture: true, passive: true })
  if (typeof document !== 'undefined') {
    document.addEventListener('visibilitychange', handleDetailVisibilityChange)
  }
  await serverStore.loadServers()
  silentCheckUpdate()
  await fetchMetrics()
  // 按需懒加载：仅初始化当前激活标签页所需数据，避免进入瞬间并发轰炸目标服务器
  if (!isUnmounted) {
    if (activeTab.value === 'containers') await fetchContainers(false)
    if (activeTab.value === 'images') await refreshImagesAndContainers(false)
    if (activeTab.value === 'compose') fetchComposeStacks()
    if (activeTab.value === 'volumes') fetchVolumes()
    if (activeTab.value === 'networks') fetchNetworks()
    if (activeTab.value === 'middlewares') fetchMiddlewares()
    if (activeTab.value === 'backups') fetchBackups()
  }
  setupPolling()
})

onBeforeUnmount(() => {
  isUnmounted = true
  window.removeEventListener('scroll', updateBackToTopState)
  workspaceMainRef.value?.removeEventListener('scroll', handleWorkspaceScrollCapture, true)
  if (typeof document !== 'undefined') {
    document.removeEventListener('visibilitychange', handleDetailVisibilityChange)
  }
  if (pollTimer) {
    clearInterval(pollTimer)
    pollTimer = null
  }
  if (imageSearchRefreshTimer) {
    clearTimeout(imageSearchRefreshTimer)
    imageSearchRefreshTimer = null
  }
  // 离开主机详情时自动释放可重建大数组与后端空闲连接
  metrics.value = null
  containers.value = []
  images.value = []
  composeStacks.value = []
  volumes.value = []
  networks.value = []
  middlewares.value = []
  backupReport.value = null
  trimRuntimeMemory().catch(() => {})
})
</script>

<style scoped>
.detail-shell {
  width: 100%;
  height: 100vh;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  background: var(--bg-canvas);
}

/* 顶部通栏 */
.detail-topbar {
  height: 52px;
  min-height: 52px;
  position: sticky;
  top: 0;
  z-index: 100;
  display: flex;
  justify-content: space-between;
  align-items: center;
  background: var(--bg-toolbar);
  backdrop-filter: blur(20px) saturate(160%);
  -webkit-backdrop-filter: blur(20px) saturate(160%);
  border-bottom: 1px solid var(--border-hairline);
  padding: 0 var(--topbar-padding-right, 24px) 0 var(--topbar-padding-left, 20px);
  gap: 12px;
  user-select: none;
}

.topbar-left {
  display: flex;
  align-items: center;
  gap: 8px;
  flex: 1;
  min-width: 0;
  overflow: hidden;
}

.divider {
  color: var(--border-strong);
}

.server-title {
  font-size: 15px;
  font-weight: 600;
  color: var(--ink-primary);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.host-pill {
  font-family: var(--font-mono);
  font-size: 12px;
  background: var(--bg-subtle);
  color: var(--ink-secondary);
  padding: 2px 9px;
  border-radius: var(--radius-pill);
  flex-shrink: 0;
}

.os-pill {
  font-size: 12px;
  background: var(--status-ok-bg);
  color: var(--status-ok);
  padding: 2px 9px;
  border-radius: var(--radius-pill);
  font-weight: 500;
  white-space: nowrap;
}

.topbar-right {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;
}

/* 顶部科技感实时遥测 HUD 胶囊 & 高斯模糊隐退过渡 */
.topbar-hud-pill {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  height: 28px;
  padding: 0 11px;
  border-radius: var(--radius-pill);
  border: 1px solid var(--hud-border);
  background: var(--hud-bg);
  backdrop-filter: blur(16px) saturate(180%);
  -webkit-backdrop-filter: blur(16px) saturate(180%);
  box-shadow: var(--hud-shadow);
  color: var(--ink-primary);
  font-size: 11.5px;
  cursor: pointer;
  transition: all 0.22s cubic-bezier(0.22, 1, 0.36, 1);
}

.topbar-hud-pill:hover {
  border-color: var(--accent-primary);
  box-shadow: var(--hud-shadow), 0 4px 14px var(--accent-primary-soft);
  transform: translateY(-0.5px);
}

.hud-item {
  display: inline-flex;
  align-items: center;
  gap: 4px;
}

.hud-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  flex-shrink: 0;
}

.hud-dot.tone-ok {
  background: #1f883d;
  box-shadow: 0 0 6px rgba(31, 136, 61, 0.45);
}

.hud-dot.tone-warn {
  background: #d97706;
  box-shadow: 0 0 6px rgba(217, 119, 6, 0.45);
}

.hud-dot.tone-danger {
  background: #cf222e;
  box-shadow: 0 0 6px rgba(207, 34, 46, 0.55);
}

.hud-k {
  color: var(--ink-muted);
  font-weight: 500;
}

.hud-v {
  color: var(--ink-primary);
  font-weight: 600;
}

.hud-uptime-val {
  max-width: 112px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.hud-sep {
  width: 1px;
  height: 11px;
  background: rgba(100, 116, 139, 0.24);
}

.hud-glass-enter-active,
.hud-glass-leave-active {
  transition:
    opacity 0.32s cubic-bezier(0.22, 1, 0.36, 1),
    transform 0.32s cubic-bezier(0.22, 1, 0.36, 1),
    filter 0.32s cubic-bezier(0.22, 1, 0.36, 1);
  will-change: opacity, transform, filter;
}

.hud-glass-enter-from,
.hud-glass-leave-to {
  opacity: 0;
  transform: translateY(-5px) scale(0.94);
  filter: blur(10px);
}

@media (max-width: 1380px) {
  .detail-topbar {
    padding: 0 var(--topbar-padding-right, 14px) 0 var(--topbar-padding-left, 14px);
    gap: 8px;
  }
  .server-os-pill {
    display: none;
  }
}

@media (max-width: 1220px) {
  .hud-uptime-part {
    display: none;
  }
}

.privacy-pill {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 28px;
  padding: 0 10px;
  border-radius: var(--radius-pill);
  border: 1px solid var(--border-hairline);
  background: var(--bg-surface);
  color: var(--ink-secondary);
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  transition: all 0.16s ease;
}

.privacy-pill:hover {
  border-color: var(--border-strong);
  color: var(--ink-primary);
}

.privacy-pill.active {
  background: var(--status-warn-bg);
  border-color: var(--status-warn-border);
  color: var(--status-warn);
  font-weight: 600;
}

.version-pill {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 28px;
  padding: 0 10px;
  border-radius: var(--radius-pill);
  border: 1px solid var(--border-hairline);
  background: var(--bg-surface);
  color: var(--ink-secondary);
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
}

.version-pill:hover {
  border-color: var(--border-strong);
  color: var(--ink-primary);
}

.update-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--accent-primary);
}

.apple-btn {
  height: 30px;
  padding: 0 12px;
  font-size: 12.5px;
}

.primary-btn {
  background: var(--accent-primary) !important;
  border-color: var(--accent-primary) !important;
  color: var(--accent-on-primary) !important;
}

/* 主体布局：左侧固定侧边栏 + 右侧独立滚动内容区 */
.workspace-body {
  flex: 1;
  width: 100%;
  display: flex;
  min-height: 0;
  overflow: hidden;
}

.apple-sidebar {
  width: 224px;
  height: 100%;
  flex-shrink: 0;
  background: var(--bg-sidebar);
  border-right: 1px solid var(--border-hairline);
  padding: 16px 12px;
  display: flex;
  flex-direction: column;
  gap: 4px;
  overflow-y: auto;
}

.sidebar-group-title {
  font-size: 11px;
  font-weight: 600;
  color: var(--ink-muted);
  padding: 10px 10px 4px;
  letter-spacing: 0.02em;
}

.sidebar-group-title:first-child {
  padding-top: 2px;
}

.nav-item {
  width: 100%;
  display: flex;
  align-items: center;
  gap: 9px;
  padding: 8px 10px;
  border: none;
  background: transparent;
  border-radius: 8px;
  font-size: 13px;
  font-weight: 500;
  color: var(--ink-secondary);
  cursor: pointer;
  text-align: left;
  transition: background 0.14s ease, color 0.14s ease;
}

.nav-item:hover {
  background: var(--bg-hover);
  color: var(--ink-primary);
}

.nav-item.active {
  background: var(--accent-primary);
  color: var(--accent-on-primary);
}

.nav-label {
  flex: 1;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.nav-badge {
  font-size: 11px;
  font-weight: 600;
  padding: 1px 7px;
  border-radius: var(--radius-pill);
  background: rgba(0, 0, 0, 0.08);
  color: var(--ink-secondary);
}

.nav-item.active .nav-badge {
  background: rgba(255, 255, 255, 0.22);
  color: #ffffff;
}

.nav-badge-terminal-live {
  background: rgba(16, 185, 129, 0.14);
  color: #059669;
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
}

.nav-badge-terminal-timeout {
  background: rgba(245, 158, 11, 0.16);
  color: #b45309;
}

:global(html.dark) .nav-badge-terminal-live {
  background: rgba(16, 185, 129, 0.2);
  color: #6ee7b7;
}

:global(html.dark) .nav-badge-terminal-timeout {
  background: rgba(245, 158, 11, 0.22);
  color: #fcd34d;
}

.workspace-main {
  flex: 1;
  min-width: 0;
  height: 100%;
  display: flex;
  flex-direction: column;
  padding: 16px 24px 16px;
  overflow: hidden;
}

.workspace-main.is-terminal-mode {
  display: flex;
  flex-direction: column;
  padding: 16px 20px 18px;
  overflow: hidden;
}

.terminal-section {
  display: flex;
  flex-direction: column;
  flex: 1;
  min-height: 0;
  height: 100%;
}

.terminal-panel-header {
  margin-bottom: 12px;
  flex-shrink: 0;
}

.back-to-top-btn {
  position: fixed;
  right: 26px;
  bottom: 24px;
  z-index: 1950;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 36px;
  padding: 0 14px;
  border-radius: var(--radius-pill);
  background: var(--bg-surface);
  backdrop-filter: blur(14px);
  -webkit-backdrop-filter: blur(14px);
  border: 1px solid var(--border-strong);
  box-shadow: var(--shadow-hover);
  color: var(--ink-primary);
  font-size: 12.5px;
  font-weight: 600;
  cursor: pointer;
  transition: transform 0.18s ease, border-color 0.18s ease, color 0.18s ease, box-shadow 0.18s ease, bottom 0.2s ease;
}

.back-to-top-btn:hover {
  transform: translateY(-2px);
  border-color: var(--accent-primary);
  color: var(--accent-primary);
}

.back-to-top-btn.above-transfer-dock {
  bottom: 72px;
}

.backtop-fade-enter-active,
.backtop-fade-leave-active {
  transition: opacity 0.2s ease, transform 0.2s ease;
}

.backtop-fade-enter-from,
.backtop-fade-leave-to {
  opacity: 0;
  transform: translateY(8px);
}

.panel-section {
  width: 100%;
  max-width: none;
  margin: 0;
  flex: 1;
  min-height: 0;
  height: 100%;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

.panel-flex-body {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

.panel-scroll-body {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  overflow-x: hidden;
  padding-right: 2px;
  padding-bottom: 12px;
}

.panel-header {
  display: flex;
  justify-content: space-between;
  align-items: flex-end;
  margin-bottom: 12px;
  flex-shrink: 0;
}

.panel-title {
  font-size: 19px;
  font-weight: 600;
  color: var(--ink-primary);
  line-height: 1.3;
}

.panel-subtitle {
  font-size: 12.5px;
  color: var(--ink-muted);
  margin-top: 2px;
}

.surface-box {
  background: var(--bg-surface);
  border: 1px solid var(--border-hairline);
  border-radius: var(--radius-lg);
  padding: 16px;
  box-shadow: var(--shadow-card);
}

.table-wrap {
  padding: 8px 12px;
}

.panel-table-wrap {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

.panel-table-wrap :deep(.el-table) {
  flex: 1;
  min-height: 0;
}

.empty-panel-box {
  background: var(--bg-surface);
  border: 1px solid var(--border-hairline);
  border-radius: var(--radius-lg);
  padding: 40px 20px;
  text-align: center;
}

/* 操作工具条 */
.action-bar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
  background: var(--bg-surface);
  border: 1px solid var(--border-hairline);
  border-radius: var(--radius-md);
  padding: 10px 14px;
  margin-bottom: 12px;
  flex-shrink: 0;
}

.filter-chips {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.chip-btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 5px 11px;
  border-radius: var(--radius-pill);
  font-size: 12px;
  font-weight: 500;
  background: var(--bg-subtle);
  color: var(--ink-secondary);
  border: 1px solid transparent;
  cursor: pointer;
  transition: all 0.14s ease;
}

.chip-btn:hover {
  color: var(--ink-primary);
  background: var(--bg-hover);
}

.chip-btn.active {
  background: var(--chip-active-bg);
  color: var(--chip-active-text);
  border-color: var(--chip-active-border);
}

.chip-images {
  background: var(--accent-primary-soft);
  color: var(--accent-primary);
}

.chip-images:hover {
  background: rgba(0, 113, 227, 0.16);
  color: var(--accent-primary-hover);
}

.mini-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
}

.mini-dot.ok {
  background: var(--status-ok);
}

.mini-dot.muted {
  background: var(--ink-muted);
}

.center-search {
  flex: 1;
  min-width: 220px;
  max-width: 340px;
}

.view-controls {
  display: flex;
  align-items: center;
  gap: 10px;
}

.telemetry-switch-box {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  color: var(--ink-secondary);
  padding: 3px 10px;
  background: var(--bg-subtle);
  border-radius: var(--radius-pill);
}

.telemetry-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--ink-muted);
}

.telemetry-dot.active {
  background: var(--accent-primary);
}

.segmented-control {
  display: inline-flex;
  align-items: center;
  background: var(--seg-track-bg);
  border: 1px solid var(--seg-track-border);
  padding: 3px;
  border-radius: var(--radius-md);
  gap: 2px;
}

.seg-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 4px;
  border: 1px solid transparent;
  background: transparent;
  padding: 4px 10px;
  border-radius: 7px;
  font-size: 12px;
  font-weight: 500;
  line-height: 1.25;
  color: var(--ink-secondary);
  cursor: pointer;
  transition: all 0.15s ease;
}

.seg-btn:hover {
  color: var(--ink-primary);
}

.seg-btn.active {
  background: var(--seg-active-bg);
  border-color: var(--seg-active-border);
  color: var(--seg-active-text);
  box-shadow: var(--seg-active-shadow);
  font-weight: 600;
}

/* 容器网格：随右侧工作区 100% 全宽按比例自适应拉伸 */
.container-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(360px, 1fr));
  gap: 16px;
}

.container-card {
  background: var(--bg-surface);
  border: 1px solid var(--border-hairline);
  border-radius: var(--radius-lg);
  padding: 15px 16px;
  box-shadow: var(--shadow-card);
  display: flex;
  flex-direction: column;
  gap: 12px;
  transition: border-color 0.15s ease, box-shadow 0.15s ease;
}

.container-card:hover {
  border-color: var(--border-strong);
  box-shadow: var(--shadow-hover);
}

.container-card.stopped {
  opacity: 0.88;
}

.c-card-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 8px;
}

.c-title-box {
  display: flex;
  align-items: center;
  gap: 7px;
  flex: 1;
}

.c-status-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  flex-shrink: 0;
}

.c-status-dot.ok {
  background: var(--status-ok);
}

.c-status-dot.muted {
  background: var(--ink-muted);
}

.c-name {
  font-size: 14px;
  font-weight: 600;
  color: var(--ink-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.state-pill {
  font-size: 11px;
  font-weight: 600;
  padding: 2px 8px;
  border-radius: var(--radius-pill);
  text-transform: uppercase;
  flex-shrink: 0;
}

.state-pill.ok {
  background: var(--status-ok-bg);
  color: var(--status-ok);
}

.state-pill.muted {
  background: var(--bg-subtle);
  color: var(--ink-muted);
}

.c-meta-section {
  background: var(--bg-subtle);
  border-radius: var(--radius-md);
  padding: 10px 12px;
  display: flex;
  flex-direction: column;
  gap: 5px;
  font-size: 12px;
}

.meta-row {
  display: flex;
  gap: 8px;
  overflow: hidden;
}

.meta-lbl {
  color: var(--ink-muted);
  width: 30px;
  flex-shrink: 0;
}

.meta-val {
  color: var(--ink-secondary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.mono-val {
  font-family: var(--font-mono);
  font-size: 12px;
}

.image-val {
  font-family: var(--font-mono);
  white-space: normal;
  word-break: break-all;
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
  line-height: 1.4;
}

.image-link {
  color: var(--accent-primary);
  cursor: pointer;
}

.image-link:hover {
  color: var(--accent-primary-hover);
  text-decoration: underline;
}

.image-ref-row {
  align-items: center;
}

.image-ref-chip {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 11px;
  color: var(--accent-primary);
  background: var(--accent-primary-soft);
  border: none;
  padding: 2px 8px;
  border-radius: 6px;
  cursor: pointer;
  transition: background 0.14s ease;
}

.image-ref-chip:hover {
  background: rgba(0, 113, 227, 0.16);
}

.ref-arrow {
  font-weight: 600;
}

.c-telemetry {
  display: flex;
  gap: 12px;
}

.tel-item {
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.tel-lbl {
  display: flex;
  justify-content: space-between;
  font-size: 11.5px;
  color: var(--ink-muted);
}

.tel-val {
  font-weight: 600;
  color: var(--ink-muted);
}

.tel-val.accent {
  color: var(--accent-primary);
}

.tel-val.ok {
  color: var(--status-ok);
}

.tel-track {
  height: 5px;
  border-radius: 999px;
  background: var(--bg-subtle);
  overflow: hidden;
}

.tel-fill {
  height: 100%;
  border-radius: 999px;
  transition: width 0.3s ease;
}

.tel-fill.cpu {
  background: var(--accent-primary);
}

.tel-fill.mem {
  background: var(--status-ok);
}

.c-card-footer {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 6px;
  padding-top: 9px;
  border-top: 1px solid var(--border-hairline);
}

.btn-group-left {
  display: flex;
  align-items: center;
  gap: 5px;
  flex-wrap: nowrap;
  min-width: 0;
}

.c-card-footer :deep(.el-button) {
  padding: 0 8px;
  height: 26px;
  font-size: 12px;
  border-radius: 6px;
  flex-shrink: 0;
}

.c-card-footer :deep(.el-button + .el-button),
.action-buttons :deep(.el-button + .el-button) {
  margin-left: 0 !important;
}

.container-name-text {
  font-weight: 600;
  color: var(--ink-primary);
}

.table-image-cell {
  display: flex;
  align-items: center;
  gap: 8px;
  overflow: hidden;
}

.table-image-cell .image-link {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.table-image-badge {
  flex-shrink: 0;
  font-size: 11px;
  color: var(--accent-primary);
  background: var(--accent-primary-soft);
  padding: 1px 7px;
  border-radius: var(--radius-pill);
  cursor: pointer;
}

.image-containers-cell {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
}

.pill-ok,
.pill-warn,
.pill-gray {
  display: inline-flex;
  align-items: center;
  padding: 2px 8px;
  border-radius: var(--radius-pill);
  font-size: 11.5px;
  font-weight: 500;
}

.pill-ok {
  background: var(--status-ok-bg);
  color: var(--status-ok);
}

.pill-warn {
  background: var(--status-warn-bg);
  color: var(--status-warn);
}

.pill-gray {
  background: var(--bg-subtle);
  color: var(--ink-secondary);
}

.font-mono {
  font-family: var(--font-mono);
}

.font-muted {
  color: var(--ink-muted);
  font-size: 12px;
}

/* 中间件雷达卡片 */
.mw-radar-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(340px, 1fr));
  gap: 14px;
}

.mw-card {
  background: var(--bg-surface);
  border: 1px solid var(--border-hairline);
  border-radius: var(--radius-lg);
  padding: 16px;
  box-shadow: var(--shadow-card);
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.mw-card-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
}

.mw-title-row {
  display: flex;
  align-items: center;
  gap: 10px;
}

.mw-icon-badge {
  width: 34px;
  height: 34px;
  border-radius: 8px;
  background: var(--accent-primary-soft);
  color: var(--accent-primary);
  font-size: 12px;
  font-weight: 700;
  font-family: var(--font-mono);
  display: flex;
  align-items: center;
  justify-content: center;
}

.mw-title-meta {
  display: flex;
  flex-direction: column;
}

.mw-name {
  font-size: 14.5px;
  font-weight: 600;
  color: var(--ink-primary);
}

.mw-category-tag {
  font-size: 11.5px;
  color: var(--ink-muted);
}

.mw-card-body {
  background: var(--bg-subtle);
  border-radius: var(--radius-md);
  padding: 10px 12px;
  display: flex;
  flex-direction: column;
  gap: 7px;
  font-size: 12.5px;
}

.mw-info-row {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 8px;
}

.mw-label {
  color: var(--ink-muted);
  flex-shrink: 0;
}

.mw-val {
  color: var(--ink-primary);
  text-align: right;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.port-copy-btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  border: none;
  background: transparent;
  padding: 2px 4px;
  border-radius: 6px;
  cursor: pointer;
}

.port-copy-btn:hover {
  background: rgba(0, 0, 0, 0.05);
}

.port-number {
  font-family: var(--font-mono);
  font-weight: 600;
  color: var(--accent-primary);
}

.copy-icon {
  font-size: 12px;
  color: var(--ink-muted);
}

.mw-card-footer {
  display: flex;
  justify-content: flex-end;
  gap: 6px;
  margin-top: auto;
}

/* 备份概览卡 */
.backup-overview-cards {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(260px, 1fr));
  gap: 12px;
  margin-bottom: 12px;
  flex-shrink: 0;
}

.backup-stat-card {
  background: var(--bg-surface);
  border: 1px solid var(--border-hairline);
  border-radius: var(--radius-lg);
  padding: 14px 16px;
  box-shadow: var(--shadow-card);
}

.stat-card-title {
  font-size: 12px;
  font-weight: 500;
  color: var(--ink-muted);
  margin-bottom: 8px;
}

.backup-stat-val {
  font-size: 15px;
  color: var(--ink-primary);
}

.v-paths {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

/* 未安装 Docker 引导 */
.no-docker-card {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  padding: 56px 24px;
  background: var(--bg-surface);
  border-radius: var(--radius-lg);
  border: 1px dashed var(--border-strong);
  text-align: center;
}

.no-docker-icon {
  width: 64px;
  height: 64px;
  border-radius: 16px;
  background: var(--bg-subtle);
  color: var(--ink-secondary);
  display: flex;
  align-items: center;
  justify-content: center;
  margin-bottom: 14px;
}

.no-docker-title {
  font-size: 16px;
  font-weight: 600;
  color: var(--ink-primary);
  margin-bottom: 6px;
}

.no-docker-desc {
  font-size: 13px;
  color: var(--ink-secondary);
  max-width: 460px;
  line-height: 1.6;
  margin-bottom: 18px;
}

.action-buttons {
  display: flex;
  align-items: center;
  gap: 5px;
  flex-wrap: nowrap;
}

.tag-cell-box {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.lineage-badge {
  display: inline-flex;
  align-items: center;
  padding: 1px 7px;
  border-radius: var(--radius-pill);
  font-size: 11px;
  font-weight: 600;
  white-space: nowrap;
}

.lineage-current {
  background: var(--status-ok-bg);
  color: var(--status-ok);
}

.lineage-recommended {
  background: var(--accent-primary-soft);
  color: var(--accent-primary);
  border: 1px solid rgba(0, 113, 227, 0.25);
}

.lineage-prev-dangling {
  background: var(--status-warn-bg);
  color: var(--status-warn);
}

.lineage-newer {
  background: var(--bg-subtle);
  color: var(--ink-secondary);
}

.time-cell {
  display: flex;
  flex-direction: column;
  gap: 1px;
}

.time-rel {
  font-size: 12.5px;
  font-weight: 500;
  color: var(--ink-primary);
}

.time-abs {
  font-size: 11px;
  color: var(--ink-muted);
}

:deep(.el-table .row-recommended-rollback) {
  background-color: rgba(0, 113, 227, 0.04) !important;
}

.rollback-dialog-body {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.rollback-safe-banner {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  padding: 10px 12px;
  background: var(--status-ok-bg);
  color: var(--status-ok);
  border: 1px solid var(--status-ok-border);
  border-radius: var(--radius-sm);
  font-size: 12.5px;
  line-height: 1.5;
}

.rollback-target-card {
  width: 100%;
  padding: 8px 12px;
  background: var(--bg-subtle);
  border-radius: var(--radius-sm);
}

.rollback-meta {
  font-size: 12px;
  color: var(--ink-muted);
  margin-top: 2px;
}

.rollback-preview-box {
  background: var(--bg-subtle);
  border-radius: var(--radius-md);
  padding: 12px;
}

.preview-stats-grid {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  gap: 8px;
}

.p-stat {
  background: var(--bg-surface);
  border-radius: var(--radius-sm);
  padding: 8px 10px;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.p-stat .k {
  font-size: 11px;
  color: var(--ink-muted);
}

.p-stat .v {
  font-size: 13px;
  font-weight: 600;
  color: var(--ink-primary);
}

.cmd-preview-code {
  font-family: var(--font-mono);
  font-size: 11.5px;
  line-height: 1.5;
  white-space: pre-wrap;
  word-break: break-all;
  background: #1d1d1f;
  color: #f5f5f7;
  padding: 10px 12px;
  border-radius: var(--radius-sm);
  max-height: 180px;
  overflow-y: auto;
}

/* 批量运维操作栏 */
.batch-action-bar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
  background: var(--accent-primary-soft);
  border: 1px solid rgba(0, 113, 227, 0.22);
  border-radius: var(--radius-md);
  padding: 8px 14px;
  margin-bottom: 10px;
  flex-shrink: 0;
}

.batch-left,
.batch-right {
  display: flex;
  align-items: center;
  gap: 8px;
}

.batch-count {
  font-size: 13px;
  color: var(--ink-primary);
}

.container-card.selected {
  border-color: var(--accent-primary);
  box-shadow: 0 0 0 2px rgba(0, 113, 227, 0.14);
}

/* Compose 编排栈 */
.compose-stack-list {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.compose-card {
  background: var(--bg-surface);
  border: 1px solid var(--border-hairline);
  border-radius: var(--radius-lg);
  box-shadow: var(--shadow-card);
  padding: 16px 18px;
}

.compose-card-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
}

.compose-title-group {
  display: flex;
  align-items: center;
  gap: 9px;
}

.compose-icon {
  color: var(--accent-primary);
  flex-shrink: 0;
}

.compose-name {
  font-size: 16px;
  font-weight: 600;
  color: var(--ink-primary);
}

.compose-actions {
  display: flex;
  align-items: center;
  gap: 6px;
}

.compose-paths {
  display: flex;
  flex-wrap: wrap;
  gap: 16px;
  margin-top: 6px;
  font-size: 12px;
  color: var(--ink-muted);
}

.state-pill.warn {
  background: var(--status-warn-bg);
  color: var(--status-warn);
}

.count-badge {
  font-size: 12.5px;
  font-weight: 500;
  color: var(--ink-secondary);
}

.pull-output-wrap {
  margin-top: 10px;
}

.pull-output-title {
  font-size: 12px;
  font-weight: 600;
  color: var(--ink-secondary);
  margin-bottom: 6px;
}

/* 响应式适配：窄屏自动切换为横向导航栏 */
@media (max-width: 960px) {
  .detail-shell {
    height: auto;
    min-height: 100vh;
    overflow: visible;
  }
  .detail-topbar {
    padding: 8px 16px;
    height: auto;
    flex-wrap: wrap;
  }
  .workspace-body {
    flex-direction: column;
    overflow: visible;
  }
  .apple-sidebar {
    width: 100%;
    height: auto;
    flex-direction: row;
    overflow-x: auto;
    overflow-y: hidden;
    border-right: none;
    border-bottom: 1px solid var(--border-hairline);
    padding: 8px 12px;
    gap: 6px;
  }
  .sidebar-group-title {
    display: none;
  }
  .nav-item {
    width: auto;
    flex-shrink: 0;
    padding: 6px 12px;
  }
  .workspace-main {
    height: auto;
    overflow: visible;
    padding: 16px 16px 76px;
  }
  .workspace-main.is-terminal-mode {
    overflow: visible;
    padding: 14px 14px 20px;
  }
  .terminal-section {
    height: calc(100vh - 180px);
    min-height: 440px;
  }
}
</style>
