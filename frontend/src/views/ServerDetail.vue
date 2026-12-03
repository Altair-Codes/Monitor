<template>
  <div class="server-detail-page">
    <!-- 顶部导航 macOS 通栏顶格工具栏 (88px 间距避开交通灯) -->
    <header class="detail-topbar" @mousedown="handleHeaderMouseDown" @dblclick="handleHeaderDblClick">
      <div class="left">
        <el-button class="mac-capsule-btn" :icon="ArrowLeft" @click="goBack">返回大盘</el-button>
        <span class="divider">/</span>
        <span class="server-title-text">{{ currentServer?.name || '服务器详情' }}</span>
        <span class="host-pill">{{ currentServer?.host }}:{{ currentServer?.port }}</span>
        <span v-if="metrics" class="os-pill">{{ metrics.os }}</span>
      </div>
      <div class="right">
        <el-select v-model="refreshInterval" size="small" style="width: 130px; margin-right: 8px;" @change="setupPolling">
          <el-option label="3秒自动刷新" :value="3" />
          <el-option label="5秒自动刷新" :value="5" />
          <el-option label="10秒自动刷新" :value="10" />
          <el-option label="关闭自动刷新" :value="0" />
        </el-select>
        <el-button class="mac-capsule-btn" size="small" :loading="loading" :icon="Refresh" @click="refreshAllData">
          刷新数据
        </el-button>
      </div>
    </header>

    <main class="detail-content">
      <!-- 主 Tab 页签 (采用未来感毛玻璃 Segmented Control) -->
      <el-tabs v-model="activeTab" class="detail-tabs" type="border-card">
        <!-- Tab 1: 硬件与系统性能 -->
        <el-tab-pane label="⚡ 系统与性能监控" name="metrics">
          <div v-if="metricsLoading && !metrics" class="tab-loading">
            <el-skeleton :rows="6" animated />
          </div>
          <div v-else-if="metrics">
            <MetricCard :metrics="metrics" />
          </div>
          <el-empty v-else description="暂无法获取该服务器系统指标，请检查网络或 SSH 连通性" />
        </el-tab-pane>

        <!-- Tab 2: Docker 容器管理 (支持无 Docker 优雅降级) -->
        <el-tab-pane :label="isDockerInstalled ? '🐳 Docker 容器管理' : '🐳 Docker (未安装)'" name="containers">
          <div v-if="!isDockerInstalled" class="no-docker-card">
            <div class="no-docker-icon">🐳</div>
            <div class="no-docker-title">该服务器未检测到 Docker 环境</div>
            <div class="no-docker-desc">当前服务器为原生宿主机部署，无需管理容器。已为您就绪「数据库与中间件雷达」探测能力。</div>
            <el-button type="primary" size="small" class="mac-capsule-btn primary-capsule" @click="activeTab = 'middlewares'">
              前往查看中间件雷达
            </el-button>
          </div>
          <div v-else>
            <!-- 科技控制控制台头部 -->
            <div class="cyber-action-bar">
            <!-- 左侧：快速筛选胶囊组 -->
            <div class="filter-chips">
              <span
                class="chip-btn"
                :class="{ active: filterStatus === 'all' }"
                @click="filterStatus = 'all'"
              >
                全部 ({{ containers.length }})
              </span>
              <span
                class="chip-btn chip-running"
                :class="{ active: filterStatus === 'running' }"
                @click="filterStatus = 'running'"
              >
                <span class="mini-dot green-dot"></span> 运行中 ({{ runningContainerCount }})
              </span>
              <span
                class="chip-btn chip-stopped"
                :class="{ active: filterStatus === 'stopped' }"
                @click="filterStatus = 'stopped'"
              >
                <span class="mini-dot gray-dot"></span> 已停止 ({{ stoppedContainerCount }})
              </span>
              <span
                class="chip-btn chip-images"
                title="查看并管理该服务器上的所有本地 Docker 镜像"
                @click="activeTab = 'images'"
              >
                📦 镜像 ({{ totalImageCount }})
              </span>
            </div>

            <!-- 中间：搜索输入框 -->
            <div class="center-search">
              <el-input
                v-model="containerSearch"
                size="small"
                placeholder="搜索容器名称或镜像仓库..."
                clearable
                class="cyber-search-input"
              />
            </div>

            <!-- 右侧：视图切换与遥测开关 -->
            <div class="view-controls">
              <!-- 实时遥测指示灯与开关 -->
              <div class="telemetry-switch-box" :title="autoTelemetry ? '已开启后台异步实时指标注入' : '已暂停实时指标获取以节省服务器资源'">
                <span class="telemetry-light" :class="{ pulsing: telemetryLoading }"></span>
                <span class="telemetry-text">实时遥测</span>
                <el-switch v-model="autoTelemetry" size="small" @change="handleTelemetryToggle" />
              </div>

              <!-- 矩阵网格 / 数据表格切换器 -->
              <div class="view-mode-toggle">
                <button
                  type="button"
                  class="toggle-btn"
                  :class="{ active: containerViewMode === 'matrix' }"
                  title="科技蜂窝矩阵视图"
                  @click="containerViewMode = 'matrix'"
                >
                  🗂 矩阵
                </button>
                <button
                  type="button"
                  class="toggle-btn"
                  :class="{ active: containerViewMode === 'table' }"
                  title="全息紧凑数据表格"
                  @click="containerViewMode = 'table'"
                >
                  📋 表格
                </button>
              </div>

              <el-button
                size="small"
                class="mac-capsule-btn"
                :icon="Refresh"
                :loading="containersLoading"
                @click="fetchContainers(true)"
              >
                刷新
              </el-button>
            </div>
          </div>

          <!-- 加载中骨架 -->
          <div v-if="containersLoading && containers.length === 0" class="tab-loading">
            <el-skeleton :rows="6" animated />
          </div>

          <!-- 模式 A：科技矩阵蜂窝卡片 (默认) -->
          <div v-else-if="containerViewMode === 'matrix'" class="cyber-container-grid">
            <div
              v-for="c in filteredContainers"
              :key="c.id"
              class="cyber-container-card"
              :class="{ 'card-running': c.state === 'running', 'card-stopped': c.state !== 'running' }"
            >
              <!-- 顶部：状态灯 + 容器名 + 状态胶囊 -->
              <div class="c-card-header">
                <div class="c-title-box">
                  <span class="c-status-dot" :class="c.state === 'running' ? 'dot-running' : 'dot-stopped'"></span>
                  <span class="c-name" :title="c.names">{{ c.names }}</span>
                </div>
                <span class="c-state-pill" :class="c.state === 'running' ? 'state-running' : 'state-stopped'">
                  {{ c.state }}
                </span>
              </div>

              <!-- 镜像与端口元数据 -->
              <div class="c-card-meta">
                <div class="meta-row meta-row-image" :title="`${c.image}（点击前往镜像仓库查看）`">
                  <span class="meta-lbl">镜像:</span>
                  <span class="meta-val image-val image-link" @click="jumpToContainerImage(c.image)">{{ c.image }}</span>
                </div>
                <div
                  v-if="getContainerImageSummary(c).exactImage || getContainerImageSummary(c).repoImageCount > 0"
                  class="meta-row image-ref-row"
                >
                  <span class="meta-lbl"></span>
                  <span class="image-ref-chip" @click="jumpToContainerImage(c.image)">
                    <template v-if="getContainerImageSummary(c).exactImage">
                      📦 {{ getContainerImageSummary(c).exactImage?.size }}
                    </template>
                    <template v-if="getContainerImageSummary(c).repoImageCount > 0">
                      {{ getContainerImageSummary(c).exactImage ? ' · ' : '📦 ' }}同仓库 {{ getContainerImageSummary(c).repoImageCount }} 个镜像
                    </template>
                    <span class="ref-arrow">查看 →</span>
                  </span>
                </div>
                <div class="meta-row">
                  <span class="meta-lbl">端口:</span>
                  <span class="meta-val port-val">{{ c.ports || '-' }}</span>
                </div>
                <div class="meta-row">
                  <span class="meta-lbl">时效:</span>
                  <span class="meta-val">{{ c.runningFor || c.status || '-' }}</span>
                </div>
              </div>

              <!-- 实时性能遥测条 (CPU & 内存) -->
              <div class="c-card-telemetry">
                <div class="tel-item">
                  <div class="tel-lbl">
                    <span>CPU</span>
                    <span class="tel-val" :style="{ color: c.cpuPerc ? '#0284c7' : '#94a3b8' }">{{ c.cpuPerc || '-' }}</span>
                  </div>
                  <div class="tel-bar-track">
                    <div
                      class="tel-bar-fill fill-cpu"
                      :style="{ width: parsePercentStr(c.cpuPerc) }"
                    />
                  </div>
                </div>

                <div class="tel-item">
                  <div class="tel-lbl">
                    <span>内存</span>
                    <span class="tel-val" :style="{ color: c.memUsage ? '#8b5cf6' : '#94a3b8' }">{{ c.memUsage || '-' }}</span>
                  </div>
                  <div class="tel-bar-track">
                    <div
                      class="tel-bar-fill fill-mem"
                      :style="{ width: parsePercentStr(c.memPerc) }"
                    />
                  </div>
                </div>
              </div>

              <!-- 底部快捷运维按钮组 -->
              <div class="c-card-footer">
                <div class="btn-group-left">
                  <el-button
                    v-if="c.state !== 'running'"
                    size="small"
                    class="cyber-mini-btn btn-success"
                    @click="triggerContainerAction('start', c)"
                  >
                    启动
                  </el-button>
                  <el-button
                    v-if="c.state === 'running'"
                    size="small"
                    class="cyber-mini-btn btn-warning"
                    @click="triggerContainerAction('restart', c)"
                  >
                    重启
                  </el-button>
                  <el-button
                    v-if="c.state === 'running'"
                    size="small"
                    class="cyber-mini-btn btn-info"
                    @click="triggerContainerAction('stop', c)"
                  >
                    停止
                  </el-button>
                  <el-button
                    size="small"
                    class="cyber-mini-btn btn-primary"
                    @click="openLogs(c)"
                  >
                    日志
                  </el-button>
                </div>
                <el-button
                  size="small"
                  class="cyber-mini-btn btn-danger"
                  @click="triggerContainerAction('delete', c)"
                >
                  删除
                </el-button>
              </div>
            </div>
          </div>

          <!-- 模式 B：全息紧凑数据表格 -->
          <div v-else class="cyber-table-box">
            <el-table :data="filteredContainers" style="width: 100%;" stripe class="cyber-holo-table">
              <el-table-column prop="names" label="容器名称" min-width="160" show-overflow-tooltip>
                <template #default="{ row }">
                  <span class="container-name-text">{{ row.names }}</span>
                </template>
              </el-table-column>
              <el-table-column prop="image" label="镜像" min-width="220" show-overflow-tooltip>
                <template #default="{ row }">
                  <div class="table-image-cell">
                    <span class="image-link" @click="jumpToContainerImage(row.image)">{{ row.image }}</span>
                    <span
                      v-if="getContainerImageSummary(row).repoImageCount > 0"
                      class="table-image-badge"
                      @click="jumpToContainerImage(row.image)"
                    >
                      {{ getContainerImageSummary(row).repoImageCount }} 镜像
                    </span>
                  </div>
                </template>
              </el-table-column>
              <el-table-column prop="state" label="状态" width="110">
                <template #default="{ row }">
                  <span class="c-state-pill" :class="row.state === 'running' ? 'state-running' : 'state-stopped'">
                    {{ row.state }}
                  </span>
                </template>
              </el-table-column>
              <el-table-column prop="cpuPerc" label="CPU" width="90">
                <template #default="{ row }">
                  <span style="font-weight: 600; color: #0284c7;">{{ row.cpuPerc || '-' }}</span>
                </template>
              </el-table-column>
              <el-table-column prop="memUsage" label="内存占用" min-width="140" show-overflow-tooltip>
                <template #default="{ row }">
                  <span style="font-weight: 500;">{{ row.memUsage || '-' }}</span>
                </template>
              </el-table-column>
              <el-table-column prop="ports" label="端口映射" min-width="180" show-overflow-tooltip>
                <template #default="{ row }">
                  <span class="ports-text">{{ row.ports || '-' }}</span>
                </template>
              </el-table-column>
              <el-table-column prop="runningFor" label="运行时间" width="130" show-overflow-tooltip />
              
              <el-table-column label="运维操作" width="260" fixed="right">
                <template #default="{ row }">
                  <div class="action-buttons">
                    <el-button
                      v-if="row.state !== 'running'"
                      size="small"
                      class="cyber-mini-btn btn-success"
                      @click="triggerContainerAction('start', row)"
                    >
                      启动
                    </el-button>
                    <el-button
                      v-if="row.state === 'running'"
                      size="small"
                      class="cyber-mini-btn btn-warning"
                      @click="triggerContainerAction('restart', row)"
                    >
                      重启
                    </el-button>
                    <el-button
                      v-if="row.state === 'running'"
                      size="small"
                      class="cyber-mini-btn btn-info"
                      @click="triggerContainerAction('stop', row)"
                    >
                      停止
                    </el-button>
                    <el-button size="small" class="cyber-mini-btn btn-primary" @click="openLogs(row)">
                      日志
                    </el-button>
                    <el-button
                      size="small"
                      class="cyber-mini-btn btn-danger"
                      @click="triggerContainerAction('delete', row)"
                    >
                      删除
                    </el-button>
                  </div>
                </template>
              </el-table-column>
            </el-table>
          </div>
        </div>
        </el-tab-pane>

        <!-- Tab 3: 中间件与数据库智能雷达 -->
        <el-tab-pane name="middlewares">
          <template #label>
            <div class="tab-label-box">
              <span>📡 数据库与中间件雷达</span>
              <span v-if="middlewares.length > 0" class="tab-count-pill">{{ middlewares.length }}</span>
            </div>
          </template>

          <div class="cyber-action-bar">
            <!-- 左侧分类过滤胶囊 -->
            <div class="filter-chips">
              <span
                class="chip-btn"
                :class="{ active: mwCategoryFilter === 'all' }"
                @click="mwCategoryFilter = 'all'"
              >
                全部服务 ({{ middlewares.length }})
              </span>
              <span
                v-for="cat in mwCategories"
                :key="cat"
                class="chip-btn"
                :class="{ active: mwCategoryFilter === cat }"
                @click="mwCategoryFilter = cat"
              >
                {{ cat }} ({{ getCategoryCount(cat) }})
              </span>
            </div>

            <!-- 中间搜索 -->
            <div class="center-search">
              <el-input
                v-model="mwSearch"
                size="small"
                placeholder="搜索服务名、端口、容器或PID..."
                clearable
                class="cyber-search-input"
              />
            </div>

            <!-- 右侧刷新 -->
            <div class="view-controls">
              <el-button
                size="small"
                class="mac-capsule-btn primary-capsule"
                :icon="Refresh"
                :loading="middlewaresLoading"
                @click="fetchMiddlewares"
              >
                重新智能扫描
              </el-button>
            </div>
          </div>

          <!-- 雷达空状态 -->
          <div v-if="filteredMiddlewares.length === 0 && !middlewaresLoading" class="cyber-empty-box">
            <el-empty description="当前服务器暂未扫描到知名数据库或常用中间件服务（如 MySQL, Redis, PGSQL, MQ, ES 等）" />
          </div>

          <!-- 矩阵卡片网格 -->
          <div v-else class="mw-radar-grid" v-loading="middlewaresLoading">
            <div
              v-for="mw in filteredMiddlewares"
              :key="mw.id"
              class="mw-card"
            >
              <!-- 顶部服务标识与状态 -->
              <div class="mw-card-header">
                <div class="mw-title-row">
                  <div class="mw-icon-badge">
                    {{ getServiceIcon(mw.type) }}
                  </div>
                  <div class="mw-title-meta">
                    <span class="mw-name">{{ mw.name }}</span>
                    <span class="mw-category-tag">{{ mw.category }}</span>
                  </div>
                </div>
                <span class="c-state-pill state-running">
                  <span class="c-status-dot dot-running" style="display:inline-block; margin-right:4px;"></span>运行中
                </span>
              </div>

              <!-- 核心技术拓扑与网络参数 -->
              <div class="mw-card-body">
                <div class="mw-info-row">
                  <span class="mw-label">部署架构</span>
                  <span class="mw-val">
                    <el-tag size="small" :type="mw.deployMode === 'docker' ? 'success' : 'info'" effect="plain">
                      {{ mw.deployMode === 'docker' ? '🐳 Docker 容器' : '🖥️ 宿主机原生进程' }}
                    </el-tag>
                  </span>
                </div>

                <div class="mw-info-row">
                  <span class="mw-label">监听端口</span>
                  <div class="mw-val port-val" @click="copyText(`${currentServer?.host}:${mw.port}`)">
                    <span class="port-number">{{ mw.ports }}</span>
                    <el-tag
                      size="small"
                      :type="mw.isPublic ? 'primary' : 'warning'"
                      class="access-tag"
                      effect="light"
                    >
                      {{ mw.isPublic ? '公网/局域网可达' : '仅本机127.0.0.1' }}
                    </el-tag>
                    <el-icon class="copy-icon"><CopyDocument /></el-icon>
                  </div>
                </div>

                <div v-if="mw.deployMode === 'docker'" class="mw-info-row">
                  <span class="mw-label">容器名称</span>
                  <span class="mw-val font-mono" :title="mw.containerName">{{ mw.containerName }}</span>
                </div>
                <div v-if="mw.deployMode === 'docker' && mw.image" class="mw-info-row">
                  <span class="mw-label">镜像仓库</span>
                  <span class="mw-val font-mono font-muted" :title="mw.image">{{ mw.image }}</span>
                </div>

                <div v-if="mw.deployMode === 'host' && mw.pid" class="mw-info-row">
                  <span class="mw-label">进程 / PID</span>
                  <span class="mw-val font-mono">{{ mw.process }} (PID: {{ mw.pid }})</span>
                </div>

                <div v-if="mw.version" class="mw-info-row">
                  <span class="mw-label">服务版本</span>
                  <span class="mw-val font-mono font-muted">{{ mw.version }}</span>
                </div>
              </div>

              <!-- 底部操作底栏 -->
              <div class="mw-card-footer">
                <el-button
                  size="small"
                  class="cyber-mini-btn btn-primary"
                  @click="copyText(`${currentServer?.host}:${mw.port}`)"
                >
                  复制地址
                </el-button>
                <el-button
                  v-if="mw.type === 'nginx'"
                  size="small"
                  class="cyber-mini-btn btn-warning"
                  @click="openNginxConfigs"
                >
                  📄 查看配置
                </el-button>
                <el-button
                  v-if="mw.deployMode === 'docker' && mw.containerId"
                  size="small"
                  class="cyber-mini-btn btn-info"
                  @click="openMiddlewareLogs(mw)"
                >
                  实时日志
                </el-button>
                <el-button
                  v-if="mw.deployMode === 'host'"
                  size="small"
                  class="cyber-mini-btn btn-info"
                  @click="openHostServiceLogs(mw)"
                >
                  实时日志
                </el-button>
              </div>
            </div>
          </div>
        </el-tab-pane>

        <!-- Tab 4: Docker 镜像管理 -->
        <el-tab-pane name="images">
          <template #label>
            <div class="tab-label-box">
              <span>📦 Docker 镜像仓库</span>
              <span v-if="totalImageCount > 0" class="tab-count-pill">{{ totalImageCount }}</span>
            </div>
          </template>

          <div class="cyber-action-bar">
            <div class="filter-chips">
              <span
                class="chip-btn"
                :class="{ active: imageUsageFilter === 'all' }"
                @click="imageUsageFilter = 'all'"
              >
                全部镜像 ({{ images.length }})
              </span>
              <span
                class="chip-btn chip-running"
                :class="{ active: imageUsageFilter === 'used' }"
                @click="imageUsageFilter = 'used'"
              >
                <span class="mini-dot green-dot"></span> 使用中 ({{ usedImagesCount }})
              </span>
              <span
                class="chip-btn chip-stopped"
                :class="{ active: imageUsageFilter === 'unused' }"
                @click="imageUsageFilter = 'unused'"
              >
                <span class="mini-dot gray-dot"></span> 未使用 ({{ unusedImagesCount }})
              </span>
            </div>

            <div class="center-search">
              <el-input
                v-model="imageSearch"
                size="small"
                placeholder="搜索镜像仓库、标签或 Image ID..."
                clearable
                class="cyber-search-input"
              />
            </div>

            <div class="view-controls">
              <el-button size="small" class="cyber-mini-btn btn-danger" @click="triggerPruneImages">
                清理无用悬空镜像
              </el-button>
              <el-button size="small" class="mac-capsule-btn" :icon="Refresh" :loading="imagesLoading" @click="fetchImages">
                刷新镜像
              </el-button>
            </div>
          </div>

          <el-table :data="filteredImages" v-loading="imagesLoading" style="width: 100%;" stripe class="cyber-holo-table">
            <el-table-column prop="repository" label="镜像仓库" min-width="240" show-overflow-tooltip />
            <el-table-column prop="tag" label="标签 (Tag)" width="140" show-overflow-tooltip />
            <el-table-column label="关联容器" min-width="200">
              <template #default="{ row }">
                <div v-if="(imageContainersMap.get(getImageKey(row)) || []).length > 0" class="image-containers-cell">
                  <span
                    v-for="cname in (imageContainersMap.get(getImageKey(row)) || []).slice(0, 2)"
                    :key="cname"
                    class="cyber-pill emerald-pill"
                    :title="cname"
                  >
                    {{ cname }}
                  </span>
                  <span
                    v-if="(imageContainersMap.get(getImageKey(row)) || []).length > 2"
                    class="cyber-pill"
                    :title="(imageContainersMap.get(getImageKey(row)) || []).join(', ')"
                  >
                    +{{ (imageContainersMap.get(getImageKey(row)) || []).length - 2 }}
                  </span>
                </div>
                <span v-else class="font-muted">未使用</span>
              </template>
            </el-table-column>
            <el-table-column prop="id" label="Image ID" width="140" />
            <el-table-column prop="size" label="大小" width="110" />
            <el-table-column prop="createdSince" label="创建时间" min-width="140" show-overflow-tooltip />
            
            <el-table-column label="操作" width="200" fixed="right">
              <template #default="{ row }">
                <el-button size="small" class="cyber-mini-btn btn-primary" @click="openSaveImageModal(row)">
                  导出备份
                </el-button>
                <el-button size="small" class="cyber-mini-btn btn-danger" @click="triggerDeleteImage(row)">
                  删除
                </el-button>
              </template>
            </el-table-column>
          </el-table>
        </el-tab-pane>

        <!-- Tab 4: 备份文件监控 -->
        <el-tab-pane label="💾 备份文件监控" name="backups">
          <div class="backup-overview-cards" v-if="backupReport">
            <div class="cyber-metric-card">
              <div class="cyber-card-header">
                <span class="title-text">监控备份目录</span>
              </div>
              <div class="v-paths">
                <span v-for="p in backupReport.pathsScanned" :key="p" class="cyber-pill">{{ p }}</span>
              </div>
            </div>

            <div class="cyber-metric-card">
              <div class="cyber-card-header">
                <span class="title-text">备份总量 / 占用容量</span>
              </div>
              <div class="backup-stat-val">
                <strong style="color: #0284c7;">{{ backupReport.totalFiles }}</strong> 个文件 / <strong>{{ backupReport.totalSizeHuman }}</strong>
              </div>
            </div>

            <div class="cyber-metric-card">
              <div class="cyber-card-header">
                <span class="title-text">最新备份时效</span>
              </div>
              <div class="backup-stat-val">
                <span v-if="backupReport.latestBackup" style="color: #059669; font-weight: 600;">
                  {{ backupReport.latestBackup.ageHuman }} ({{ backupReport.latestBackup.modTimeStr }})
                </span>
                <span v-else style="color: #94a3b8;">未扫描到备份文件</span>
              </div>
            </div>
          </div>

          <div class="cyber-action-bar">
            <div class="filter-chips">
              <el-button
                type="primary"
                class="mac-capsule-btn primary-capsule"
                :icon="VideoPlay"
                @click="triggerBackupScript"
              >
                立即触发服务器备份任务
              </el-button>
            </div>
            <div class="view-controls">
              <el-button size="small" class="mac-capsule-btn" :icon="Refresh" :loading="backupsLoading" @click="fetchBackups">
                刷新文件
              </el-button>
            </div>
          </div>

          <el-table :data="backupReport?.files || []" v-loading="backupsLoading" style="width: 100%;" stripe class="cyber-holo-table">
            <el-table-column prop="name" label="备份文件名" min-width="220" show-overflow-tooltip>
              <template #default="{ row }">
                <span class="file-name-text">{{ row.name }}</span>
              </template>
            </el-table-column>
            <el-table-column prop="directory" label="所在目录" min-width="180" show-overflow-tooltip />
            <el-table-column prop="sizeHuman" label="大小" width="120" />
            <el-table-column prop="modTimeStr" label="生成时间" width="180" />
            <el-table-column prop="ageHuman" label="时效" width="110" />
            <el-table-column prop="status" label="健康状态" width="110">
              <template #default="{ row }">
                <span
                  class="cyber-pill"
                  :class="row.status === 'healthy' ? 'emerald-pill' : ''"
                >
                  {{ row.status === 'healthy' ? '正常时效' : (row.status === 'warning' ? '超24小时' : '历史归档') }}
                </span>
              </template>
            </el-table-column>
          </el-table>
        </el-tab-pane>

        <!-- Tab 5: Web SSH 终端 -->
        <el-tab-pane label="💻 Web SSH 极客终端" name="terminal">
          <SshTerminal
            v-if="activeTab === 'terminal' && currentServer"
            :server-id="currentServer.id"
            :server-name="currentServer.name"
            :server-host="currentServer.host"
          />
        </el-tab-pane>
      </el-tabs>

      <!-- 通用高危与二次确认弹窗组件 -->
      <ConfirmDialog
        v-model="showConfirmModal"
        :title="confirmTitle"
        :action-type="confirmActionType"
        :target-name="confirmTargetName"
        :is-dangerous="confirmIsDangerous"
        :message="confirmMessage"
        :loading="actionLoading"
        @confirm="executeConfirmedAction"
      />

      <!-- 容器/服务实时日志查看器 -->
      <ContainerLogs
        v-model="showLogsModal"
        :server-id="serverId"
        :container-id="activeContainer?.id || ''"
        :container-name="activeContainer?.names || ''"
        :log-mode="logModalMode"
        :service-type="logModalServiceType"
        :service-name="logModalServiceName"
      />

      <!-- Nginx 配置树抽屉 -->
      <NginxConfigDrawer
        v-model="showNginxDrawer"
        :server-id="serverId"
        :server-name="currentServer?.name"
        :server-host="currentServer?.host"
      />

      <!-- 镜像导出备份弹窗 -->
      <el-dialog v-model="showSaveImageDialog" title="导出 Docker 镜像备份 (.tar)" width="500px">
        <el-form label-width="110px">
          <el-form-item label="目标镜像">
            <span class="cyber-pill">{{ savingImage?.repository }}:{{ savingImage?.tag }}</span>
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
            <el-button class="mac-capsule-btn" @click="showSaveImageDialog = false">取消</el-button>
            <el-button type="primary" class="mac-capsule-btn primary-capsule" :loading="savingImageLoading" @click="handleExecuteSaveImage">确认导出</el-button>
          </span>
        </template>
      </el-dialog>
    </main>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch, onMounted, onBeforeUnmount } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { ArrowLeft, Refresh, VideoPlay, CopyDocument } from '@element-plus/icons-vue'
import { useServerStore } from '../store/server'

const handleHeaderMouseDown = (e: MouseEvent) => {
  if ((e.target as HTMLElement).closest('button, .el-button, input, select, .el-select, a, .clickable, .el-tag, .el-dropdown')) {
    return
  }
  if ((window as any).webkit?.messageHandlers?.windowDragHandler) {
    (window as any).webkit.messageHandlers.windowDragHandler.postMessage('drag')
  }
}

const handleHeaderDblClick = (e: MouseEvent) => {
  if ((e.target as HTMLElement).closest('button, .el-button, input, select, .el-select, a, .clickable, .el-tag, .el-dropdown')) {
    return
  }
  if ((window as any).webkit?.messageHandlers?.windowZoomHandler) {
    (window as any).webkit.messageHandlers.windowZoomHandler.postMessage('zoom')
  }
}

import {
  getMetrics,
  getContainers,
  startContainer,
  stopContainer,
  restartContainer,
  removeContainer,
  getMiddlewares,
  getImages,
  removeImage,
  pruneImages,
  saveImage,
  getBackups,
  executeBackup,
  SystemMetrics,
  ContainerItem,
  MiddlewareItem,
  ImageItem,
  BackupReport
} from '../api'
import MetricCard from '../components/MetricCard.vue'
import SshTerminal from '../components/SshTerminal.vue'
import ContainerLogs from '../components/ContainerLogs.vue'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import NginxConfigDrawer from '../components/NginxConfigDrawer.vue'

const route = useRoute()
const router = useRouter()
const serverStore = useServerStore()

const serverId = computed(() => route.params.id as string)
const currentServer = computed(() => serverStore.servers.find(s => s.id === serverId.value))

const activeTab = ref('metrics')
const refreshInterval = ref(5)
let pollTimer: any = null
let isFetchingContainers = false
let isUnmounted = false
let lastContainerErrorAt = 0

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

// 容器管理专属控制状态
const containerViewMode = ref<'matrix' | 'table'>('matrix')
const filterStatus = ref<'all' | 'running' | 'stopped'>('all')
const autoTelemetry = ref(true)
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

// 二次确认控制
const showConfirmModal = ref(false)
const confirmTitle = ref('二次确认')
const confirmActionType = ref('restart')
const confirmTargetName = ref('')
const confirmIsDangerous = ref(false)
const confirmMessage = ref('')
const actionLoading = ref(false)
let pendingActionCallback: (() => Promise<void>) | null = null

// 镜像备份
const showSaveImageDialog = ref(false)
const savingImage = ref<ImageItem | null>(null)
const saveImageTargetPath = ref('')
const savingImageLoading = ref(false)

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

  if (!containerSearch.value) return list
  const kw = containerSearch.value.toLowerCase()
  return list.filter(c =>
    c.names.toLowerCase().includes(kw) ||
    c.image.toLowerCase().includes(kw)
  )
})

const totalImageCount = computed(() => {
  return images.value.length || metrics.value?.dockerImages || 0
})

// 解析镜像引用（兼容带端口的私有仓库地址，如 registry:5000/ns/app:v1）
const parseImageRef = (imageStr: string): { repo: string, tag: string } => {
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

const imageContainersMap = computed(() => {
  const map = new Map<string, string[]>()
  for (const img of images.value) {
    const key = getImageKey(img)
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
  const kw = imageSearch.value.trim().toLowerCase()
  if (!kw) return list
  return list.filter(img =>
    (img.repository || '').toLowerCase().includes(kw) ||
    (img.tag || '').toLowerCase().includes(kw) ||
    `${img.repository}:${img.tag}`.toLowerCase().includes(kw) ||
    (img.id || '').toLowerCase().includes(kw)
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

const fetchMetrics = async () => {
  if (metricsLoading.value || isUnmounted) return
  metricsLoading.value = true
  try {
    const res: any = await getMetrics(serverId.value)
    if (isUnmounted) return
    metrics.value = res.data
  } catch (err: any) {
    console.error('获取指标失败', err)
  } finally {
    metricsLoading.value = false
  }
}

// 双阶段极速渲染流水线：阶段一极速上屏 (stats=false)，阶段二异步注入 CPU/内存 (stats=true)
const fetchContainers = async (triggerTelemetry = true) => {
  if (isFetchingContainers || isUnmounted) return
  isFetchingContainers = true
  // 仅在首次未加载任何容器时显示遮罩，避免轮询时界面白屏或抖动
  if (containers.value.length === 0) {
    containersLoading.value = true
  }
  try {
    // 阶段一：拉取所有容器基础信息
    const res: any = await getContainers(serverId.value, false)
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
      // 关键核心：保留已展示的 CPU/内存遥测指标，避免在轮询时被冲掉重置为 "-"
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

    // 阶段二：若开启了性能遥测，异步补齐 CPU 与内存占用指标
    if (triggerTelemetry && autoTelemetry.value && containers.value.length > 0 && !telemetryLoading.value && !isUnmounted) {
      telemetryLoading.value = true
      try {
        const statsRes: any = await getContainers(serverId.value, true)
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

const fetchImages = async () => {
  if (imagesLoading.value || isUnmounted) return
  imagesLoading.value = true
  try {
    const res: any = await getImages(serverId.value)
    if (isUnmounted) return
    if (res.installed === false) {
      images.value = []
      return
    }
    images.value = res.data || []
  } catch (err: any) {
    if (!isUnmounted) {
      ElMessage.error(`获取镜像列表失败: ${err.message}`)
    }
  } finally {
    imagesLoading.value = false
  }
}

const fetchBackups = async () => {
  if (backupsLoading.value) return
  backupsLoading.value = true
  try {
    const res: any = await getBackups(serverId.value)
    backupReport.value = res.data || null
  } catch (err: any) {
    ElMessage.error(`获取备份报告失败: ${err.message}`)
  } finally {
    backupsLoading.value = false
  }
}

// 中间件与数据库智能雷达状态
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
  if (mwSearch.value) {
    const kw = mwSearch.value.toLowerCase()
    list = list.filter(m =>
      m.name.toLowerCase().includes(kw) ||
      m.type.toLowerCase().includes(kw) ||
      m.ports.toLowerCase().includes(kw) ||
      (m.containerName && m.containerName.toLowerCase().includes(kw)) ||
      (m.pid && m.pid.includes(kw)) ||
      (m.process && m.process.toLowerCase().includes(kw))
    )
  }
  return list
})

const fetchMiddlewares = async () => {
  if (middlewaresLoading.value || isUnmounted) return
  middlewaresLoading.value = true
  try {
    const res: any = await getMiddlewares(serverId.value)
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

const getServiceIcon = (type: string) => {
  switch (type) {
    case 'mysql': return '🐬'
    case 'postgresql': return '🐘'
    case 'redis': return '⚡'
    case 'rabbitmq': return '🐇'
    case 'elasticsearch': return '🔍'
    case 'kafka': return '📨'
    case 'rocketmq': return '🚀'
    case 'mongodb': return '🍃'
    case 'nacos': return '🌐'
    case 'zookeeper': return '🦁'
    case 'nginx': return '🟢'
    case 'minio': return '📦'
    case 'clickhouse': return '📊'
    case 'sqlserver': return '🗄️'
    default: return '⚙️'
  }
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
    await fetchMetrics()
  } else if (activeTab.value === 'containers') {
    await fetchContainers(true)
  } else if (activeTab.value === 'middlewares') {
    await fetchMiddlewares()
  } else if (activeTab.value === 'images') {
    await fetchImages()
  } else if (activeTab.value === 'backups') {
    await fetchBackups()
  }
  loading.value = false
  ElMessage.success('最新数据已刷新')
}

const setupPolling = () => {
  if (pollTimer) clearInterval(pollTimer)
  if (refreshInterval.value > 0) {
    pollTimer = setInterval(() => {
      if (isUnmounted) return
      if (activeTab.value === 'metrics') {
        fetchMetrics()
      } else if (activeTab.value === 'containers') {
        if (!isFetchingContainers && isDockerInstalled.value) {
          fetchContainers(autoTelemetry.value)
        }
      }
    }, refreshInterval.value * 1000)
  }
}

// 容器操作与二次确认
const triggerContainerAction = (action: 'start' | 'stop' | 'restart' | 'delete', container: ContainerItem) => {
  confirmActionType.value = action
  confirmTargetName.value = container.names || container.id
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
    confirmTitle.value = '⚠️ 彻底删除容器 (高危操作)'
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

// 镜像管理
const triggerDeleteImage = (img: ImageItem) => {
  confirmActionType.value = 'delete'
  confirmTitle.value = '删除 Docker 镜像确认'
  confirmTargetName.value = `${img.repository}:${img.tag}`
  confirmIsDangerous.value = true
  confirmMessage.value = `确认删除镜像 [${img.repository}:${img.tag}] 吗？如果镜像正被运行中的容器占用可能导致失败。`

  pendingActionCallback = async () => {
    await removeImage(serverId.value, img.id, false)
    ElMessage.success('镜像已成功删除')
    await fetchImages()
  }
  showConfirmModal.value = true
}

const triggerPruneImages = () => {
  confirmActionType.value = 'delete'
  confirmTitle.value = '清理无用悬空镜像 (dangling)'
  confirmTargetName.value = '全部未被标签标记的悬空镜像'
  confirmIsDangerous.value = true
  confirmMessage.value = `系统将执行 docker image prune -f，安全释放未被任何容器引用的废弃镜像空间。`

  pendingActionCallback = async () => {
    await pruneImages(serverId.value)
    ElMessage.success('清理无用镜像完成')
    await fetchImages()
  }
  showConfirmModal.value = true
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

// 触发备份任务
const triggerBackupScript = () => {
  confirmActionType.value = 'backup'
  confirmTitle.value = '执行服务器备份任务确认'
  confirmTargetName.value = currentServer.value?.backupCommand || '自定义备份'
  confirmIsDangerous.value = false
  confirmMessage.value = `系统将通过 SSH 远程执行服务器预设的备份指令。备份过程根据数据量可能持续数秒至数分钟。`

  pendingActionCallback = async () => {
    await executeBackup(serverId.value, currentServer.value?.backupCommand)
    ElMessage.success('备份任务执行完成')
    await fetchBackups()
  }
  showConfirmModal.value = true
}

watch(activeTab, (tab) => {
  if (tab === 'middlewares' && middlewares.value.length === 0) {
    fetchMiddlewares()
  } else if (tab === 'images' && images.value.length === 0 && isDockerInstalled.value) {
    fetchImages()
  } else if (tab === 'backups' && !backupReport.value) {
    fetchBackups()
  }
})

onMounted(async () => {
  await serverStore.loadServers()
  await fetchMetrics()
  await fetchContainers(true)
  if (isDockerInstalled.value && !isUnmounted) {
    fetchImages() // 异步预热镜像列表，支撑容器页对应镜像与镜像仓库总数展示
  }
  fetchMiddlewares() // 异步预热数据库与中间件雷达数据
  setupPolling()
})

onBeforeUnmount(() => {
  isUnmounted = true
  if (pollTimer) clearInterval(pollTimer)
})
</script>

<style scoped>
.server-detail-page {
  min-height: 100vh;
  display: flex;
  flex-direction: column;
  background-color: #f8fafc;
}

.detail-topbar {
  height: 52px;
  min-height: 52px;
  position: sticky;
  top: 0;
  z-index: 100;
  display: flex;
  justify-content: space-between;
  align-items: center;
  background: rgba(255, 255, 255, 0.88);
  backdrop-filter: blur(25px) saturate(180%);
  -webkit-backdrop-filter: blur(25px) saturate(180%);
  border-bottom: 1px solid rgba(0, 0, 0, 0.08);
  padding: 0 24px 0 88px;
  user-select: none;
  cursor: default;
}

.detail-topbar .left {
  display: flex;
  align-items: center;
  gap: 10px;
}

.detail-topbar .right {
  display: flex;
  align-items: center;
  gap: 8px;
}

.mac-capsule-btn {
  border-radius: 20px !important;
  font-weight: 500;
  height: 32px;
  padding: 0 14px;
  font-size: 13px;
  transition: all 0.2s cubic-bezier(0.4, 0, 0.2, 1);
  border: 1px solid rgba(0, 0, 0, 0.1);
  background: rgba(255, 255, 255, 0.95);
  color: #1e293b;
}

.mac-capsule-btn:hover {
  background: #f1f5f9;
  border-color: #cbd5e1;
}

.primary-capsule {
  background: #0071e3 !important;
  border-color: #0071e3 !important;
  color: #ffffff !important;
  box-shadow: 0 2px 6px rgba(0, 113, 227, 0.25);
}

.primary-capsule:hover {
  background: #0077ed !important;
  border-color: #0077ed !important;
}

.host-pill {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  font-size: 12px;
  background: #f1f5f9;
  color: #475569;
  padding: 3px 8px;
  border-radius: 12px;
  border: 1px solid #e2e8f0;
}

.os-pill {
  font-size: 12px;
  background: #ecfdf5;
  color: #059669;
  padding: 3px 8px;
  border-radius: 12px;
  border: 1px solid #a7f3d0;
  font-weight: 500;
}

.divider {
  color: #cbd5e1;
}

.server-title-text {
  font-weight: 700;
  font-size: 15px;
  color: #0f172a;
}

.detail-content {
  flex: 1;
  padding: 20px 32px 40px;
  max-width: 1560px;
  width: 100%;
  margin: 0 auto;
}

/* 未来毛玻璃 Segmented Control 页签 */
:deep(.detail-tabs) {
  border: 1px solid rgba(226, 232, 240, 0.8) !important;
  background: rgba(255, 255, 255, 0.75) !important;
  backdrop-filter: blur(25px) saturate(180%) !important;
  border-radius: 16px !important;
  box-shadow: 0 4px 20px rgba(0, 0, 0, 0.03) !important;
  overflow: hidden;
}

:deep(.el-tabs__header) {
  background: rgba(241, 245, 249, 0.6) !important;
  border-bottom: 1px solid rgba(0, 0, 0, 0.06) !important;
  margin: 0 !important;
  padding: 6px 12px 0 !important;
}

:deep(.el-tabs__item) {
  border-radius: 10px 10px 0 0 !important;
  font-weight: 500 !important;
  color: #64748b !important;
  transition: all 0.2s cubic-bezier(0.4, 0, 0.2, 1) !important;
  border: none !important;
  padding: 0 20px !important;
}

:deep(.el-tabs__item.is-active) {
  background: #ffffff !important;
  color: #0071e3 !important;
  font-weight: 700 !important;
  box-shadow: 0 -2px 10px rgba(0, 0, 0, 0.03) !important;
}

:deep(.el-tabs__content) {
  padding: 20px !important;
}

/* 科技控制操作栏 */
.cyber-action-bar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 14px;
  margin-bottom: 18px;
  flex-wrap: wrap;
}

.filter-chips {
  display: flex;
  align-items: center;
  gap: 8px;
}

.chip-btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  font-weight: 500;
  padding: 5px 12px;
  border-radius: 20px;
  background: rgba(0, 0, 0, 0.04);
  color: #64748b;
  cursor: pointer;
  transition: all 0.2s ease;
  user-select: none;
  border: 1px solid rgba(0, 0, 0, 0.06);
}

.chip-btn:hover {
  background: rgba(0, 0, 0, 0.08);
}

.chip-btn.active {
  background: #1e293b;
  color: #ffffff;
  border-color: #1e293b;
}

.chip-running.active {
  background: #059669;
  border-color: #059669;
}

.mini-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
}

.green-dot {
  background: #10b981;
  box-shadow: 0 0 6px rgba(16, 185, 129, 0.8);
}

.gray-dot {
  background: #94a3b8;
}

.center-search {
  flex: 1;
  max-width: 320px;
}

.view-controls {
  display: flex;
  align-items: center;
  gap: 12px;
}

/* 实时遥测指示器 */
.telemetry-switch-box {
  display: flex;
  align-items: center;
  gap: 6px;
  background: rgba(2, 132, 199, 0.08);
  border: 1px solid rgba(2, 132, 199, 0.2);
  padding: 3px 10px;
  border-radius: 20px;
}

.telemetry-light {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: #0284c7;
}

.telemetry-light.pulsing {
  animation: pulse-telemetry 1.5s infinite;
}

@keyframes pulse-telemetry {
  0% { transform: scale(0.9); box-shadow: 0 0 0 0 rgba(2, 132, 199, 0.8); }
  70% { transform: scale(1.1); box-shadow: 0 0 0 5px rgba(2, 132, 199, 0); }
  100% { transform: scale(0.9); box-shadow: 0 0 0 0 rgba(2, 132, 199, 0); }
}

.telemetry-text {
  font-size: 12px;
  font-weight: 500;
  color: #0369a1;
}

/* 矩阵 / 表格切换器 */
.view-mode-toggle {
  display: inline-flex;
  background: rgba(0, 0, 0, 0.06);
  padding: 2px;
  border-radius: 16px;
  border: 1px solid rgba(0, 0, 0, 0.06);
}

.toggle-btn {
  border: none;
  background: transparent;
  padding: 4px 10px;
  font-size: 12px;
  border-radius: 14px;
  cursor: pointer;
  color: #64748b;
  font-weight: 500;
  transition: all 0.2s ease;
}

.toggle-btn.active {
  background: #ffffff;
  color: #0f172a;
  box-shadow: 0 2px 6px rgba(0, 0, 0, 0.08);
}

/* 科技矩阵网格视图 (针对 56+ 容器优化的卡片布局) */
.cyber-container-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(350px, 1fr));
  gap: 16px;
}

.cyber-container-card {
  background: #ffffff;
  border-radius: 14px;
  border: 1px solid #e2e8f0;
  padding: 16px;
  box-shadow: 0 3px 12px rgba(0, 0, 0, 0.02);
  display: flex;
  flex-direction: column;
  transition: all 0.2s cubic-bezier(0.4, 0, 0.2, 1);
}

.cyber-container-card:hover {
  transform: translateY(-2px);
  border-color: rgba(0, 113, 227, 0.4);
  box-shadow: 0 8px 24px rgba(0, 113, 227, 0.08);
}

.card-running {
  border: 1px solid rgba(16, 185, 129, 0.28);
  background: linear-gradient(180deg, #ffffff 0%, rgba(240, 253, 244, 0.45) 100%);
  box-shadow: 0 2px 10px rgba(16, 185, 129, 0.04);
}

.card-running:hover {
  transform: translateY(-2px);
  border-color: rgba(16, 185, 129, 0.65);
  box-shadow: 0 8px 24px rgba(16, 185, 129, 0.12), 0 0 12px rgba(16, 185, 129, 0.08);
}

.card-stopped {
  border: 1px solid rgba(226, 232, 240, 0.9);
  background: #ffffff;
  opacity: 0.82;
}

.card-stopped:hover {
  transform: translateY(-2px);
  border-color: #cbd5e1;
  box-shadow: 0 6px 18px rgba(0, 0, 0, 0.05);
}

.c-card-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 10px;
}

.c-title-box {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.c-status-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  flex-shrink: 0;
}

.dot-running {
  background: #10b981;
  box-shadow: 0 0 8px rgba(16, 185, 129, 0.8);
}

.dot-stopped {
  background: #94a3b8;
}

.c-name {
  font-weight: 700;
  font-size: 14px;
  color: #0f172a;
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.c-state-pill {
  font-size: 11px;
  padding: 2px 8px;
  border-radius: 12px;
  font-weight: 600;
  text-transform: uppercase;
}

.state-running {
  background: rgba(16, 185, 129, 0.12);
  color: #059669;
  border: 1px solid rgba(16, 185, 129, 0.25);
}

.state-stopped {
  background: rgba(148, 163, 184, 0.15);
  color: #64748b;
  border: 1px solid rgba(148, 163, 184, 0.3);
}

.c-card-meta {
  display: flex;
  flex-direction: column;
  gap: 4px;
  font-size: 12px;
  margin-bottom: 12px;
  background: #f8fafc;
  padding: 8px 10px;
  border-radius: 8px;
  border: 1px solid #f1f5f9;
}

.meta-row {
  display: flex;
  gap: 6px;
  overflow: hidden;
}

.meta-lbl {
  color: #64748b;
  width: 34px;
  flex-shrink: 0;
}

.meta-val {
  color: #334155;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.image-val {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  color: #0284c7;
  white-space: normal;
  word-break: break-all;
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
  line-height: 1.4;
}

.image-link {
  color: #0284c7;
  cursor: pointer;
  transition: color 0.15s ease;
}

.image-link:hover {
  color: #0369a1;
  text-decoration: underline;
}

.image-ref-row {
  align-items: center;
}

.image-ref-chip {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 11px;
  color: #0369a1;
  background: rgba(2, 132, 199, 0.08);
  border: 1px solid rgba(2, 132, 199, 0.18);
  padding: 2px 8px;
  border-radius: 6px;
  cursor: pointer;
  transition: all 0.15s ease;
}

.image-ref-chip:hover {
  background: rgba(2, 132, 199, 0.15);
  border-color: rgba(2, 132, 199, 0.35);
}

.ref-arrow {
  font-weight: 600;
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
  color: #0369a1;
  background: rgba(2, 132, 199, 0.1);
  border: 1px solid rgba(2, 132, 199, 0.22);
  padding: 0 6px;
  border-radius: 999px;
  cursor: pointer;
}

.image-containers-cell {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
}

.chip-images {
  color: #0369a1;
  border-color: rgba(2, 132, 199, 0.25);
  background: rgba(2, 132, 199, 0.06);
}

.chip-images:hover {
  background: rgba(2, 132, 199, 0.14);
}

.port-val {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  color: #475569;
}

/* 实时性能指标条 */
.c-card-telemetry {
  display: flex;
  gap: 12px;
  margin-bottom: 12px;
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
  font-size: 11px;
  color: #64748b;
}

.tel-val {
  font-weight: 700;
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
}

.tel-bar-track {
  height: 5px;
  border-radius: 3px;
  background: #e2e8f0;
  overflow: hidden;
}

.tel-bar-fill {
  height: 100%;
  border-radius: 3px;
  transition: width 0.3s ease;
}

.fill-cpu {
  background: linear-gradient(90deg, #38bdf8, #0284c7);
}

.fill-mem {
  background: linear-gradient(90deg, #a78bfa, #8b5cf6);
}

/* 底部操作按钮 */
.c-card-footer {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding-top: 10px;
  border-top: 1px solid #f1f5f9;
  margin-top: auto;
}

.btn-group-left {
  display: flex;
  gap: 4px;
}

.cyber-mini-btn {
  border-radius: 12px !important;
  font-size: 12px !important;
  padding: 0 8px !important;
  height: 26px !important;
  border: 1px solid rgba(0, 0, 0, 0.08) !important;
}

.btn-success {
  color: #059669 !important;
  background: rgba(16, 185, 129, 0.08) !important;
}

.btn-success:hover {
  background: #059669 !important;
  color: #ffffff !important;
}

.btn-warning {
  color: #d97706 !important;
  background: rgba(245, 158, 11, 0.08) !important;
}

.btn-warning:hover {
  background: #d97706 !important;
  color: #ffffff !important;
}

.btn-info {
  color: #475569 !important;
  background: rgba(0, 0, 0, 0.04) !important;
}

.btn-primary {
  color: #0284c7 !important;
  background: rgba(2, 132, 199, 0.08) !important;
}

.btn-primary:hover {
  background: #0284c7 !important;
  color: #ffffff !important;
}

.btn-danger {
  color: #e11d48 !important;
  background: rgba(244, 63, 94, 0.08) !important;
}

.btn-danger:hover {
  background: #e11d48 !important;
  color: #ffffff !important;
}

/* 全息表格视图 */
.cyber-table-box {
  background: #ffffff;
  border-radius: 14px;
  overflow: hidden;
  border: 1px solid #e2e8f0;
}

:deep(.cyber-holo-table) {
  --el-table-header-bg-color: #f8fafc;
  font-size: 13px;
}

.container-name-text {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  font-weight: 600;
  color: #0f172a;
}

.ports-text {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  font-size: 12px;
  color: #64748b;
}

.action-buttons {
  display: flex;
  gap: 4px;
}

/* 备份概览卡片 */
.backup-overview-cards {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(280px, 1fr));
  gap: 16px;
  margin-bottom: 20px;
}

.backup-stat-val {
  font-size: 15px;
  color: #1e293b;
  margin-top: 4px;
}

.v-paths {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-top: 4px;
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

.file-name-text {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  font-weight: 600;
  color: #0f172a;
}

/* 数据库与中间件雷达矩阵样式 */
.tab-label-box {
  display: flex;
  align-items: center;
  gap: 6px;
}

.tab-count-pill {
  font-size: 11px;
  background: #0284c7;
  color: #ffffff;
  padding: 1px 7px;
  border-radius: 10px;
  font-weight: 700;
  box-shadow: 0 1px 4px rgba(2, 132, 199, 0.3);
}

.mw-radar-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(360px, 1fr));
  gap: 16px;
}

.mw-card {
  background: #ffffff;
  border-radius: 14px;
  border: 1px solid rgba(2, 132, 199, 0.22);
  padding: 16px;
  box-shadow: 0 3px 12px rgba(0, 0, 0, 0.02);
  display: flex;
  flex-direction: column;
  transition: all 0.2s cubic-bezier(0.4, 0, 0.2, 1);
  background: linear-gradient(180deg, #ffffff 0%, rgba(240, 249, 255, 0.5) 100%);
}

.mw-card:hover {
  transform: translateY(-2px);
  border-color: rgba(2, 132, 199, 0.65);
  box-shadow: 0 8px 24px rgba(2, 132, 199, 0.12), 0 0 12px rgba(2, 132, 199, 0.08);
}

.mw-card-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 12px;
}

.mw-title-row {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
}

.mw-icon-badge {
  width: 36px;
  height: 36px;
  border-radius: 10px;
  background: rgba(2, 132, 199, 0.1);
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 18px;
  border: 1px solid rgba(2, 132, 199, 0.2);
  flex-shrink: 0;
}

.mw-title-meta {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}

.mw-name {
  font-size: 14px;
  font-weight: 700;
  color: #0f172a;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.mw-category-tag {
  font-size: 11px;
  color: #0284c7;
  font-weight: 500;
}

.mw-card-body {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 12px;
  background: rgba(248, 250, 252, 0.85);
  border-radius: 10px;
  border: 1px solid rgba(226, 232, 240, 0.8);
  margin-bottom: 12px;
  flex: 1;
}

.mw-info-row {
  display: flex;
  justify-content: space-between;
  align-items: center;
  font-size: 12px;
  gap: 8px;
}

.mw-label {
  color: #64748b;
  flex-shrink: 0;
}

.mw-val {
  color: #1e293b;
  font-weight: 500;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.port-val {
  display: flex;
  align-items: center;
  gap: 6px;
  cursor: pointer;
  padding: 2px 6px;
  border-radius: 6px;
  transition: background 0.15s ease;
}

.port-val:hover {
  background: rgba(2, 132, 199, 0.1);
}

.port-number {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  font-weight: 700;
  color: #0284c7;
}

.access-tag {
  font-size: 11px !important;
  padding: 0 6px !important;
  height: 20px !important;
  line-height: 18px !important;
}

.copy-icon {
  font-size: 12px;
  color: #94a3b8;
}

.font-mono {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
}

.font-muted {
  color: #64748b;
  font-size: 11px;
}

.mw-card-footer {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}

.no-docker-card {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  padding: 60px 20px;
  background: #ffffff;
  border-radius: 12px;
  border: 1px dashed #cbd5e1;
  text-align: center;
  margin: 20px 0;
}

.no-docker-icon {
  font-size: 48px;
  margin-bottom: 12px;
  filter: grayscale(0.5);
}

.no-docker-title {
  font-size: 16px;
  font-weight: 600;
  color: #334155;
  margin-bottom: 8px;
}

.no-docker-desc {
  font-size: 13px;
  color: #64748b;
  max-width: 480px;
  line-height: 20px;
  margin-bottom: 20px;
}
</style>
