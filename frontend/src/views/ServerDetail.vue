<template>
  <div class="detail-shell">
    <!-- 顶部 macOS 原生通栏导航 -->
    <header class="detail-topbar" @mousedown="handleHeaderMouseDown" @dblclick="handleHeaderDblClick">
      <div class="topbar-left min-w-0-safe">
        <el-button class="apple-btn" :icon="ArrowLeft" @click="goBack">返回大盘</el-button>
        <span class="divider">/</span>
        <span class="server-title">{{ currentServer?.name || '服务器详情' }}</span>
        <span class="host-pill tabular-nums">{{ currentServer?.host }}:{{ currentServer?.port }}</span>
        <span v-if="metrics" class="os-pill">{{ metrics.os }}</span>
      </div>

      <div class="topbar-right">
        <button
          type="button"
          class="version-pill tabular-nums"
          title="检查版本与热更新中心"
          @click="showUpdateModal = true"
        >
          <AppIcon name="update" :size="13" />
          <span>v{{ appVersion }}</span>
          <span v-if="hasAvailableUpdate" class="update-dot"></span>
        </button>

        <el-select v-model="refreshInterval" size="small" style="width: 126px;" @change="setupPolling">
          <el-option label="3 秒自动刷新" :value="3" />
          <el-option label="5 秒自动刷新" :value="5" />
          <el-option label="10 秒自动刷新" :value="10" />
          <el-option label="关闭自动刷新" :value="0" />
        </el-select>

        <el-button class="apple-btn" size="small" :loading="loading" :icon="Refresh" @click="refreshAllData">
          刷新数据
        </el-button>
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

        <div class="sidebar-group-title">容器与服务</div>
        <button
          type="button"
          class="nav-item"
          :class="{ active: activeTab === 'containers' }"
          @click="activeTab = 'containers'"
        >
          <AppIcon name="container" :size="16" />
          <span class="nav-label">{{ isDockerInstalled ? 'Docker 容器管理' : 'Docker (未安装)' }}</span>
          <span v-if="isDockerInstalled && containers.length > 0" class="nav-badge tabular-nums">
            {{ containers.length }}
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
          :class="{ active: activeTab === 'middlewares' }"
          @click="activeTab = 'middlewares'"
        >
          <AppIcon name="radar" :size="16" />
          <span class="nav-label">中间件与数据库</span>
          <span v-if="middlewares.length > 0" class="nav-badge tabular-nums">
            {{ middlewares.length }}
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
          :class="{ active: activeTab === 'terminal' }"
          @click="activeTab = 'terminal'"
        >
          <AppIcon name="terminal" :size="16" />
          <span class="nav-label">Web SSH 终端</span>
        </button>
      </aside>

      <!-- 右侧内容面板 -->
      <main class="workspace-main">
        <!-- 1. 系统与性能监控 -->
        <section v-show="activeTab === 'metrics'" class="panel-section">
          <div class="panel-header">
            <div>
              <h1 class="panel-title">系统与性能监控</h1>
              <p class="panel-subtitle">实时采集主机 CPU、内存、物理磁盘挂载与 Docker 概要</p>
            </div>
          </div>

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
            <div class="no-docker-desc">当前服务器为原生宿主机部署，无需管理容器。您可以前往「中间件与数据库」查看宿主机服务探测结果。</div>
            <el-button type="primary" size="small" class="apple-btn primary-btn" @click="activeTab = 'middlewares'">
              前往查看中间件雷达
            </el-button>
          </div>

          <div v-else>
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
                <el-input
                  v-model="containerSearch"
                  size="small"
                  placeholder="搜索容器名称或镜像仓库..."
                  clearable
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
                  class="apple-btn"
                  :icon="Refresh"
                  :loading="containersLoading"
                  @click="fetchContainers(true)"
                >
                  刷新
                </el-button>
              </div>
            </div>

            <div v-if="containersLoading && containers.length === 0" class="surface-box">
              <el-skeleton :rows="6" animated />
            </div>

            <div v-else-if="filteredContainers.length === 0" class="empty-panel-box">
              <el-empty description="没有匹配的容器记录" />
            </div>

            <!-- 矩阵视图 -->
            <div v-else-if="containerViewMode === 'matrix'" class="container-grid">
              <article
                v-for="c in filteredContainers"
                :key="c.id"
                class="container-card"
                :class="{ stopped: c.state !== 'running' }"
              >
                <div class="c-card-header">
                  <div class="c-title-box min-w-0-safe">
                    <span class="c-status-dot" :class="c.state === 'running' ? 'ok' : 'muted'"></span>
                    <span class="c-name" :title="c.names">{{ c.names }}</span>
                  </div>
                  <span class="state-pill" :class="c.state === 'running' ? 'ok' : 'muted'">
                    {{ c.state }}
                  </span>
                </div>

                <!-- 扁平轻底色元数据块 -->
                <div class="c-meta-section">
                  <div class="meta-row" :title="`${c.image}（点击前往镜像仓库查看）`">
                    <span class="meta-lbl">镜像</span>
                    <span class="meta-val image-val image-link" @click="jumpToContainerImage(c.image)">
                      {{ c.image }}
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
                    <span class="meta-val mono-val">{{ c.ports || '-' }}</span>
                  </div>
                  <div class="meta-row">
                    <span class="meta-lbl">时效</span>
                    <span class="meta-val">{{ c.runningFor || c.status || '-' }}</span>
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

            <!-- 表格视图 -->
            <div v-else class="surface-box table-wrap">
              <el-table :data="filteredContainers" style="width: 100%;" stripe>
                <el-table-column prop="names" label="容器名称" min-width="160" show-overflow-tooltip>
                  <template #default="{ row }">
                    <span class="container-name-text">{{ row.names }}</span>
                  </template>
                </el-table-column>
                <el-table-column prop="image" label="镜像" min-width="230" show-overflow-tooltip>
                  <template #default="{ row }">
                    <div class="table-image-cell">
                      <span class="image-link mono-val" @click="jumpToContainerImage(row.image)">{{ row.image }}</span>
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
                <el-table-column prop="state" label="状态" width="100">
                  <template #default="{ row }">
                    <span class="state-pill" :class="row.state === 'running' ? 'ok' : 'muted'">
                      {{ row.state }}
                    </span>
                  </template>
                </el-table-column>
                <el-table-column prop="cpuPerc" label="CPU" width="90">
                  <template #default="{ row }">
                    <span class="tabular-nums" style="font-weight: 600; color: var(--accent-primary);">{{ row.cpuPerc || '-' }}</span>
                  </template>
                </el-table-column>
                <el-table-column prop="memUsage" label="内存占用" min-width="140" show-overflow-tooltip>
                  <template #default="{ row }">
                    <span class="tabular-nums">{{ row.memUsage || '-' }}</span>
                  </template>
                </el-table-column>
                <el-table-column prop="ports" label="端口映射" min-width="170" show-overflow-tooltip>
                  <template #default="{ row }">
                    <span class="mono-val">{{ row.ports || '-' }}</span>
                  </template>
                </el-table-column>
                <el-table-column prop="runningFor" label="运行时间" width="120" show-overflow-tooltip />
                <el-table-column label="运维操作" width="250" fixed="right">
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
              <p class="panel-subtitle">查看本地全部镜像、关联运行容器，支持导出备份与安全清理</p>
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
              <el-input
                v-model="imageSearch"
                size="small"
                placeholder="搜索镜像仓库、标签或 Image ID..."
                clearable
              />
            </div>

            <div class="view-controls">
              <el-button size="small" type="danger" plain @click="triggerPruneImages">
                清理悬空镜像
              </el-button>
              <el-button size="small" class="apple-btn" :icon="Refresh" :loading="imagesLoading" @click="fetchImages">
                刷新镜像
              </el-button>
            </div>
          </div>

          <div class="surface-box table-wrap">
            <el-table :data="filteredImages" v-loading="imagesLoading" style="width: 100%;" stripe>
              <el-table-column prop="repository" label="镜像仓库" min-width="240" show-overflow-tooltip>
                <template #default="{ row }">
                  <span class="mono-val">{{ row.repository }}</span>
                </template>
              </el-table-column>
              <el-table-column prop="tag" label="标签 (Tag)" width="140" show-overflow-tooltip />
              <el-table-column label="关联容器" min-width="200">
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
              <el-table-column prop="id" label="Image ID" width="130">
                <template #default="{ row }">
                  <span class="mono-val">{{ row.id }}</span>
                </template>
              </el-table-column>
              <el-table-column prop="size" label="大小" width="100">
                <template #default="{ row }">
                  <span class="tabular-nums">{{ row.size }}</span>
                </template>
              </el-table-column>
              <el-table-column prop="createdSince" label="创建时间" min-width="140" show-overflow-tooltip />
              <el-table-column label="操作" width="170" fixed="right">
                <template #default="{ row }">
                  <el-button size="small" type="primary" plain @click="openSaveImageModal(row)">
                    导出备份
                  </el-button>
                  <el-button size="small" type="danger" plain @click="triggerDeleteImage(row)">
                    删除
                  </el-button>
                </template>
              </el-table-column>
            </el-table>
          </div>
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
              <el-input
                v-model="mwSearch"
                size="small"
                placeholder="搜索服务名、端口、容器或 PID..."
                clearable
              />
            </div>

            <div class="view-controls">
              <el-button
                size="small"
                type="primary"
                class="apple-btn primary-btn"
                :icon="Refresh"
                :loading="middlewaresLoading"
                @click="fetchMiddlewares"
              >
                重新智能扫描
              </el-button>
            </div>
          </div>

          <div v-if="filteredMiddlewares.length === 0 && !middlewaresLoading" class="empty-panel-box">
            <el-empty description="当前服务器暂未扫描到知名数据库或常用中间件服务（如 MySQL, Redis, PGSQL, MQ, ES 等）" />
          </div>

          <div v-else class="mw-radar-grid" v-loading="middlewaresLoading">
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
                  </span>
                </div>

                <div class="mw-info-row">
                  <span class="mw-label">监听端口</span>
                  <button
                    type="button"
                    class="mw-val port-copy-btn tabular-nums"
                    @click="copyText(`${currentServer?.host}:${mw.port}`)"
                  >
                    <span class="port-number">{{ mw.ports }}</span>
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
                  <span class="mw-val font-mono font-muted" :title="mw.image">{{ mw.image }}</span>
                </div>
                <div v-if="mw.deployMode === 'host' && mw.pid" class="mw-info-row">
                  <span class="mw-label">进程 / PID</span>
                  <span class="mw-val font-mono tabular-nums">{{ mw.process }} (PID: {{ mw.pid }})</span>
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
                <span v-for="p in backupReport.pathsScanned" :key="p" class="pill-gray mono-val">{{ p }}</span>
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

          <div class="surface-box table-wrap">
            <el-table :data="backupReport?.files || []" v-loading="backupsLoading" style="width: 100%;" stripe>
              <el-table-column prop="name" label="备份文件名" min-width="220" show-overflow-tooltip>
                <template #default="{ row }">
                  <span class="mono-val" style="font-weight: 600;">{{ row.name }}</span>
                </template>
              </el-table-column>
              <el-table-column prop="directory" label="所在目录" min-width="180" show-overflow-tooltip />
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

        <!-- 6. Web SSH 终端 -->
        <section v-show="activeTab === 'terminal'" class="panel-section">
          <div class="panel-header">
            <div>
              <h1 class="panel-title">Web SSH 终端</h1>
              <p class="panel-subtitle">通过本地安全通道直连远端主机交互式 Shell</p>
            </div>
          </div>

          <SshTerminal
            v-if="activeTab === 'terminal' && currentServer"
            :server-id="currentServer.id"
            :server-name="currentServer.name"
            :server-host="currentServer.host"
          />
        </section>
      </main>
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

    <!-- 版本与热更新中心 -->
    <UpdateModal v-model="showUpdateModal" @updated="silentCheckUpdate" />
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch, onMounted, onBeforeUnmount } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { ArrowLeft, Refresh, VideoPlay, CopyDocument } from '@element-plus/icons-vue'
import { useServerStore } from '../store/server'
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
  checkHealth,
  checkUpdate,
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
import AppIcon from '../components/AppIcon.vue'
import UpdateModal from '../components/UpdateModal.vue'

const handleHeaderMouseDown = (e: MouseEvent) => {
  if ((e.target as HTMLElement).closest('button, .el-button, input, select, .el-select, a, .clickable, .el-tag, .el-dropdown')) {
    return
  }
  if ((window as any).webkit?.messageHandlers?.windowDragHandler) {
    ;(window as any).webkit.messageHandlers.windowDragHandler.postMessage('drag')
  }
}

const handleHeaderDblClick = (e: MouseEvent) => {
  if ((e.target as HTMLElement).closest('button, .el-button, input, select, .el-select, a, .clickable, .el-tag, .el-dropdown')) {
    return
  }
  if ((window as any).webkit?.messageHandlers?.windowZoomHandler) {
    ;(window as any).webkit.messageHandlers.windowZoomHandler.postMessage('zoom')
  }
}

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

const silentCheckUpdate = async () => {
  try {
    const h: any = await checkHealth()
    if (h?.version) {
      appVersion.value = h.frontendVersion || h.version
    }
    const u: any = await checkUpdate()
    if (!isUnmounted && u?.data) {
      hasAvailableUpdate.value = Boolean(u.data.hasCoreUpdate || u.data.hasFrontendUpdate)
    }
  } catch (_) {}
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

// 双阶段极速渲染流水线：阶段一基础列表，阶段二异步遥测
const fetchContainers = async (triggerTelemetry = true) => {
  if (isFetchingContainers || isUnmounted) return
  isFetchingContainers = true
  if (containers.value.length === 0) {
    containersLoading.value = true
  }
  try {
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

const getServiceAbbr = (type: string) => {
  switch (type) {
    case 'mysql': return 'MY'
    case 'postgresql': return 'PG'
    case 'redis': return 'RD'
    case 'rabbitmq': return 'MQ'
    case 'elasticsearch': return 'ES'
    case 'kafka': return 'KF'
    case 'rocketmq': return 'RM'
    case 'mongodb': return 'MG'
    case 'nacos': return 'NC'
    case 'zookeeper': return 'ZK'
    case 'nginx': return 'NX'
    case 'minio': return 'S3'
    case 'clickhouse': return 'CH'
    case 'sqlserver': return 'MS'
    default: return 'SV'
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
  silentCheckUpdate()
  await fetchMetrics()
  await fetchContainers(true)
  if (isDockerInstalled.value && !isUnmounted) {
    fetchImages()
  }
  fetchMiddlewares()
  setupPolling()
})

onBeforeUnmount(() => {
  isUnmounted = true
  if (pollTimer) clearInterval(pollTimer)
})
</script>

<style scoped>
.detail-shell {
  min-height: 100vh;
  display: flex;
  flex-direction: column;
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
  padding: 0 24px 0 88px;
  gap: 12px;
  user-select: none;
}

.topbar-left {
  display: flex;
  align-items: center;
  gap: 10px;
  flex: 1;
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

/* 主体布局：左侧原生侧边栏 + 右侧内容区 */
.workspace-body {
  flex: 1;
  display: flex;
  min-height: 0;
}

.apple-sidebar {
  width: 224px;
  flex-shrink: 0;
  background: var(--bg-sidebar);
  border-right: 1px solid var(--border-hairline);
  padding: 16px 12px;
  display: flex;
  flex-direction: column;
  gap: 4px;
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

.workspace-main {
  flex: 1;
  min-width: 0;
  padding: 22px 26px;
  overflow-y: auto;
}

.panel-section {
  max-width: 1400px;
  margin: 0 auto;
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
  margin-bottom: 16px;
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
  background: rgba(0, 0, 0, 0.06);
}

.chip-btn.active {
  background: var(--ink-primary);
  color: #ffffff;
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
  background: var(--bg-subtle);
  padding: 2px;
  border-radius: 8px;
}

.seg-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  border: none;
  background: transparent;
  padding: 4px 10px;
  border-radius: 6px;
  font-size: 12px;
  font-weight: 500;
  color: var(--ink-secondary);
  cursor: pointer;
}

.seg-btn.active {
  background: var(--bg-surface);
  color: var(--ink-primary);
  box-shadow: 0 1px 2px rgba(0, 0, 0, 0.08);
}

/* 容器网格 */
.container-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(310px, 1fr));
  gap: 14px;
}

.container-card {
  background: var(--bg-surface);
  border: 1px solid var(--border-hairline);
  border-radius: var(--radius-lg);
  padding: 15px;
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
  padding-top: 8px;
  border-top: 1px solid var(--border-hairline);
}

.btn-group-left {
  display: flex;
  gap: 4px;
  flex-wrap: wrap;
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
  gap: 14px;
  margin-bottom: 16px;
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
  gap: 4px;
  flex-wrap: wrap;
}

/* 响应式适配：窄屏自动切换为横向导航栏 */
@media (max-width: 960px) {
  .detail-topbar {
    padding: 8px 16px;
    height: auto;
    flex-wrap: wrap;
  }
  .workspace-body {
    flex-direction: column;
  }
  .apple-sidebar {
    width: 100%;
    flex-direction: row;
    overflow-x: auto;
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
    padding: 16px;
  }
}
</style>
