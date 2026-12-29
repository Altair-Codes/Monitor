<template>
  <div class="apple-shell">
    <!-- 顶部 macOS 原生通栏工具栏（左侧预留交通灯安全区） -->
    <header class="apple-topbar" @mousedown="handleHeaderMouseDown" @dblclick="handleHeaderDblClick">
      <div class="toolbar-left">
        <div class="brand">
          <span class="brand-mark">
            <AppIcon name="server" :size="16" />
          </span>
          <span class="brand-text">Multi-Server Monitor</span>
        </div>

        <div class="network-pill">
          <span class="status-indicator ok"></span>
          <span>本机网络直通<span class="network-detail"> (VPN / 内网直连)</span></span>
        </div>

        <div class="count-pill tabular-nums">
          {{ serverStore.servers.length }} 台受控主机
        </div>
      </div>

      <div class="toolbar-right">
        <ThemeModeSwitch />

        <button
          type="button"
          class="privacy-pill"
          :class="{ active: settingsStore.hideSensitive }"
          :title="settingsStore.hideSensitive ? '已开启全局隐藏敏感信息（点击恢复明文显示）' : '开启全局隐藏敏感信息（隐藏 IP / 账户 / 仓库域名 / 路径）'"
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
          <span v-if="hasAvailableUpdate" class="update-dot" title="发现新版本"></span>
        </button>

        <el-button type="primary" class="apple-btn primary-btn" :icon="Plus" @click="handleAddServer">
          添加服务器
        </el-button>
        <el-button class="apple-btn" :icon="Upload" @click="handleImportExport">
          导入 / 导出
        </el-button>
        <el-button class="apple-btn" :icon="Document" @click="showAuditDrawer = true">
          审计日志
        </el-button>
        <el-button class="apple-btn" @click="router.push('/jenkins')">
          <AppIcon name="jenkins" :size="14" style="margin-right: 4px;" />
          Jenkins
        </el-button>
        <el-button class="apple-btn" :icon="Refresh" :loading="refreshing" @click="refreshAll">
          刷新
        </el-button>
        <DesktopWindowControls />
      </div>
    </header>

    <!-- 主工作区 -->
    <main class="apple-content">
      <!-- 低占用事件驱动状态与内存预算看板 -->
      <LowPowerCard :display-version="appVersion" />

      <!-- 空状态 -->
      <div v-if="!loading && serverStore.servers.length === 0" class="empty-stage">
        <div class="empty-card">
          <div class="empty-icon-wrap">
            <AppIcon name="server" :size="32" />
          </div>
          <h1 class="empty-title">尚未接入受控服务器</h1>
          <p class="empty-desc">
            免装任何 Agent 探针，直接通过标准 SSH 协议实时采集 CPU、内存、存储、Docker 容器与镜像，以及备份目录状态。
          </p>
          <div class="empty-actions">
            <el-button type="primary" size="large" class="apple-btn primary-btn" :icon="Plus" @click="handleAddServer">
              添加第一台服务器
            </el-button>
            <el-button size="large" class="apple-btn" :icon="Upload" @click="handleImportExport">
              导入已有配置
            </el-button>
          </div>
          <div class="empty-note">
            <AppIcon name="info" :size="16" class="note-icon" />
            <div>
              <div class="note-title">内网 VPN 直连说明</div>
              <div class="note-desc">
                本系统完全运行在您本机网络栈上。只要已连接目标内网 VPN，输入内网 IP（例如 <code>192.168.1.100</code>）与 SSH 凭据即可直连。
              </div>
            </div>
          </div>
        </div>
      </div>

      <!-- 主机内容（非空时提供工具条 + 三模式切换） -->
      <template v-else>
        <!-- 大盘筛选与视图模式工具条 -->
        <div class="dashboard-toolbar">
          <div class="toolbar-filters">
            <div class="filter-chips">
              <button
                type="button"
                class="chip-btn tabular-nums"
                :class="{ active: hostFilterStatus === 'all' }"
                @click="hostFilterStatus = 'all'"
              >
                全部 ({{ serverStore.servers.length }})
              </button>
              <button
                type="button"
                class="chip-btn tabular-nums"
                :class="{ active: hostFilterStatus === 'online' }"
                @click="hostFilterStatus = 'online'"
              >
                <span class="mini-dot ok"></span> 在线 ({{ onlineCount }})
              </button>
              <button
                type="button"
                class="chip-btn tabular-nums"
                :class="{ active: hostFilterStatus === 'offline' }"
                @click="hostFilterStatus = 'offline'"
              >
                <span class="mini-dot danger"></span> 离线 ({{ offlineCount }})
              </button>
            </div>

            <div class="search-input-wrap">
              <SearchHistoryInput
                v-model="hostSearch"
                history-key="dashboard_hosts"
                placeholder="搜索主机名/分组/IP，多个用「、」分隔..."
              />
            </div>
          </div>

          <div class="toolbar-mode-group">
            <button
              type="button"
              class="chip-btn group-toggle-btn"
              :class="{ active: settingsStore.groupByCategory }"
              title="按归属分组 / 标签把同类主机归类排列"
              @click="settingsStore.toggleGroupByCategory()"
            >
              <AppIcon name="folder" :size="13" />
              <span>按分组归类</span>
            </button>

            <div class="segmented-control" role="group" aria-label="大盘视图模式切换">
              <button
                type="button"
                class="seg-btn"
                :class="{ active: dashboardViewMode === 'cards' }"
                title="卡片网格模式"
                @click="setDashboardViewMode('cards')"
              >
                <AppIcon name="grid" :size="13" />
                <span>卡片网格</span>
              </button>
              <button
                type="button"
                class="seg-btn"
                :class="{ active: dashboardViewMode === 'list' }"
                title="紧凑运维列表"
                @click="setDashboardViewMode('list')"
              >
                <AppIcon name="list" :size="13" />
                <span>紧凑列表</span>
              </button>
              <button
                type="button"
                class="seg-btn"
                :class="{ active: dashboardViewMode === 'cockpit' }"
                title="集群指挥舱（主从分栏）"
                @click="setDashboardViewMode('cockpit')"
              >
                <AppIcon name="cockpit" :size="13" />
                <span>集群指挥舱</span>
              </button>
            </div>
          </div>
        </div>

        <!-- 分组快捷筛选栏（存在分组或标签时显示） -->
        <div v-if="hasAnyCustomGroups" class="group-filter-bar">
          <span class="gf-label">
            <AppIcon name="tag" :size="13" />
            <span>业务分组:</span>
          </span>
          <button
            type="button"
            class="gf-chip tabular-nums"
            :class="{ active: activeGroupFilter === 'all' }"
            @click="handleGroupChipClick('all')"
          >
            全部分组 ({{ serverStore.servers.length }})
          </button>
          <button
            v-for="g in groupFacetList"
            :key="g.name"
            type="button"
            class="gf-chip tabular-nums"
            :draggable="groupFacetList.length > 1"
            :class="{
              active: activeGroupFilter === g.name,
              'gf-chip-draggable': groupFacetList.length > 1,
              'is-chip-dragging': draggingGroupName === g.name,
              'is-chip-drag-over': dragOverGroupName === g.name && draggingGroupName !== g.name
            }"
            :title="groupFacetList.length > 1 ? '点击筛选该分组，左右拖动可调整分组顺序' : '点击筛选该分组'"
            @dragstart="onGroupDragStart($event, g.name)"
            @dragover.prevent="onGroupDragOver($event, g.name)"
            @drop.prevent="onGroupDrop($event, g.name)"
            @dragend="onGroupDragEnd"
            @click="handleGroupChipClick(g.name)"
          >
            <AppIcon v-if="groupFacetList.length > 1" name="grip" :size="11" class="gf-chip-grip" />
            <span>{{ g.name }} ({{ g.count }})</span>
          </button>
        </div>

        <div v-if="filteredServers.length === 0" class="empty-filter-box">
          <el-empty description="没有符合当前搜索、分组或状态条件的主机" />
        </div>

        <!-- 模式 1：卡片网格视图（支持自动按分组归类与拖动排序） -->
        <div v-else-if="dashboardViewMode === 'cards'" v-loading="loading" class="cards-workspace">
          <template v-if="shouldShowGroupSections">
            <section
              v-for="grp in groupedFilteredServers"
              :key="grp.name"
              class="group-section"
              :class="{
                'is-group-dragging': draggingGroupName === grp.name,
                'is-group-drag-over': dragOverGroupName === grp.name && draggingGroupName !== grp.name
              }"
              @dragover.prevent="onGroupDragOver($event, grp.name)"
              @drop.prevent="onGroupDrop($event, grp.name)"
            >
              <div
                class="group-section-header"
                draggable="true"
                :class="{
                  'is-group-dragging': draggingGroupName === grp.name,
                  'is-group-drag-over': dragOverGroupName === grp.name && draggingGroupName !== grp.name
                }"
                @dragstart="onGroupDragStart($event, grp.name)"
                @dragend="onGroupDragEnd"
                @click="handleGroupHeaderClick(grp.name)"
              >
                <div class="gsh-left">
                  <span class="drag-handle group-drag-handle" title="拖动调整业务分组顺序" @click.stop>
                    <AppIcon name="grip" :size="13" />
                  </span>
                  <AppIcon :name="collapsedGroups[grp.name] ? 'chevron-right' : 'chevron-down'" :size="14" />
                  <AppIcon name="folder" :size="15" class="gsh-folder-icon" />
                  <span class="gsh-title">{{ grp.name }}</span>
                  <span class="gsh-count tabular-nums">{{ grp.onlineCount }}/{{ grp.servers.length }} 在线</span>
                </div>
                <span class="gsh-drag-hint">可拖动分组/卡片排序</span>
              </div>

              <div v-show="!collapsedGroups[grp.name]" class="server-grid">
                <article
                  v-for="s in grp.servers"
                  :key="s.id"
                  class="server-card"
                  draggable="true"
                  :class="{
                    'is-dragging': draggingHostId === s.id,
                    'is-drag-over': dragOverHostId === s.id && draggingHostId !== s.id
                  }"
                  @dragstart="onHostDragStart($event, s)"
                  @dragover.prevent="onHostDragOver($event, s)"
                  @drop.prevent="onHostDrop($event, s)"
                  @dragend="onHostDragEnd"
                  @click="handleCardClick(s.id)"
                >
                  <div class="card-header">
                    <div class="header-left min-w-0-safe">
                      <span class="drag-handle" title="按住拖动调整排序" @click.stop>
                        <AppIcon name="grip" :size="13" />
                      </span>
                      <span
                        class="status-dot"
                        :class="{
                          online: serverStatus[s.id]?.online,
                          offline: serverStatus[s.id] && !serverStatus[s.id]?.online,
                          checking: !serverStatus[s.id]
                        }"
                      />
                      <h2 class="server-name" :title="s.name">{{ s.name }}</h2>
                    </div>
                    <span class="host-pill tabular-nums">{{ settingsStore.maskHost(s.host, s.port) }}</span>
                  </div>

                  <div class="server-meta-row">
                    <span class="meta-tag">
                      <AppIcon name="user" :size="13" />
                      {{ settingsStore.maskUser(s.user) }}
                    </span>
                    <span v-if="s.group" class="card-group-badge">{{ s.group }}</span>
                    <span v-for="t in (s.tags || []).slice(0, 2)" :key="t" class="card-tag-badge">{{ t }}</span>
                    <span v-if="serverStatus[s.id]?.metrics?.os" class="meta-tag os-tag">
                      {{ serverStatus[s.id]?.metrics?.os }}
                    </span>
                    <span v-if="serverStatus[s.id]?.latency" class="meta-tag latency-tag tabular-nums">
                      <AppIcon name="activity" :size="12" />
                      {{ serverStatus[s.id]?.latency }}
                    </span>
                    <span v-else-if="serverStatus[s.id]?.online === false" class="meta-tag offline-tag">
                      连接离线
                    </span>
                  </div>

                  <div class="metrics-section">
                    <div class="metric-item">
                      <div class="metric-header">
                        <span class="metric-name">CPU 占用</span>
                        <span
                          class="metric-val tabular-nums"
                          :style="{ color: getMetricTextColor(serverStatus[s.id]?.metrics?.cpu?.usagePercent || 0) }"
                        >
                          {{ (serverStatus[s.id]?.metrics?.cpu?.usagePercent || 0).toFixed(1) }}%
                        </span>
                      </div>
                      <div class="progress-track">
                        <div
                          class="progress-bar"
                          :style="{
                            width: `${Math.min(100, Math.round(serverStatus[s.id]?.metrics?.cpu?.usagePercent || 0))}%`,
                            backgroundColor: getProgressColor(serverStatus[s.id]?.metrics?.cpu?.usagePercent || 0)
                          }"
                        />
                      </div>
                    </div>

                    <div class="metric-item">
                      <div class="metric-header">
                        <span class="metric-name">内存使用</span>
                        <span
                          class="metric-val tabular-nums"
                          :style="{ color: getMetricTextColor(serverStatus[s.id]?.metrics?.memory?.usagePercent || 0) }"
                        >
                          {{ (serverStatus[s.id]?.metrics?.memory?.usagePercent || 0).toFixed(1) }}%
                          <span v-if="serverStatus[s.id]?.metrics?.memory" class="sub-size">
                            ({{ formatBytes(serverStatus[s.id]?.metrics?.memory?.usedBytes || 0) }} / {{ formatBytes(serverStatus[s.id]?.metrics?.memory?.totalBytes || 0) }})
                          </span>
                        </span>
                      </div>
                      <div class="progress-track">
                        <div
                          class="progress-bar"
                          :style="{
                            width: `${Math.min(100, Math.round(serverStatus[s.id]?.metrics?.memory?.usagePercent || 0))}%`,
                            backgroundColor: getProgressColor(serverStatus[s.id]?.metrics?.memory?.usagePercent || 0)
                          }"
                        />
                      </div>
                    </div>

                    <div
                      v-for="disk in getDisplayDisks(serverStatus[s.id]?.metrics?.disks)"
                      :key="disk.mountPoint"
                      class="metric-item"
                      :title="formatDiskSummaryTooltip(serverStatus[s.id]?.metrics?.disks)"
                    >
                      <div class="metric-header">
                        <span class="metric-name">
                          {{ disk.mountPoint === '/' ? '根磁盘 /' : `数据盘 ${disk.mountPoint}` }}
                          <span
                            v-if="disk.mountPoint === '/' && (serverStatus[s.id]?.metrics?.disks?.length || 0) > 2"
                            class="sub-size"
                          >
                            (+{{ (serverStatus[s.id]?.metrics?.disks?.length || 0) - 2 }})
                          </span>
                        </span>
                        <span
                          class="metric-val tabular-nums"
                          :style="{ color: getMetricTextColor(disk.usagePercent || 0) }"
                        >
                          {{ (disk.usagePercent || 0).toFixed(1) }}%
                          <span class="sub-size">
                            ({{ formatBytes(disk.usedBytes || 0) }} / {{ formatBytes(disk.totalBytes || 0) }})
                          </span>
                        </span>
                      </div>
                      <div class="progress-track">
                        <div
                          class="progress-bar"
                          :style="{
                            width: `${Math.min(100, Math.round(disk.usagePercent || 0))}%`,
                            backgroundColor: getProgressColor(disk.usagePercent || 0)
                          }"
                        />
                      </div>
                    </div>
                  </div>

                  <div class="card-footer" @click.stop>
                    <div class="footer-badges">
                      <span
                        v-if="serverStatus[s.id]?.metrics?.dockerTotal !== undefined"
                        class="docker-capsule tabular-nums"
                        :class="serverStatus[s.id]?.metrics?.dockerRun > 0 ? 'docker-active' : 'docker-idle'"
                      >
                        <AppIcon name="container" :size="13" />
                        <template v-if="(serverStatus[s.id]?.metrics?.dockerImages ?? 0) > 0">
                          容器 {{ serverStatus[s.id]?.metrics?.dockerRun }}/{{ serverStatus[s.id]?.metrics?.dockerTotal }} · 镜像 {{ serverStatus[s.id]?.metrics?.dockerImages }}
                        </template>
                        <template v-else>
                          Docker {{ serverStatus[s.id]?.metrics?.dockerRun }} / {{ serverStatus[s.id]?.metrics?.dockerTotal }}
                        </template>
                      </span>
                      <span v-else class="docker-capsule docker-none">
                        Docker 未运行
                      </span>
                    </div>

                    <div class="footer-actions">
                      <el-button type="primary" plain size="small" class="apple-btn" @click.stop="goToDetail(s.id)">
                        进入控制台
                      </el-button>
                      <el-button size="small" class="icon-btn" :icon="Edit" circle aria-label="编辑服务器配置" title="编辑配置" @click.stop="handleEditServer(s)" />
                      <el-button size="small" type="danger" plain class="icon-btn" :icon="Delete" circle aria-label="删除服务器" title="删除服务器" @click.stop="handleDeleteServer(s)" />
                    </div>
                  </div>
                </article>
              </div>
            </section>
          </template>

          <div v-else class="server-grid">
            <article
              v-for="s in orderedFilteredServers"
              :key="s.id"
              class="server-card"
              draggable="true"
              :class="{
                'is-dragging': draggingHostId === s.id,
                'is-drag-over': dragOverHostId === s.id && draggingHostId !== s.id
              }"
              @dragstart="onHostDragStart($event, s)"
              @dragover.prevent="onHostDragOver($event, s)"
              @drop.prevent="onHostDrop($event, s)"
              @dragend="onHostDragEnd"
              @click="handleCardClick(s.id)"
            >
              <div class="card-header">
                <div class="header-left min-w-0-safe">
                  <span class="drag-handle" title="按住拖动调整排序" @click.stop>
                    <AppIcon name="grip" :size="13" />
                  </span>
                  <span
                    class="status-dot"
                    :class="{
                      online: serverStatus[s.id]?.online,
                      offline: serverStatus[s.id] && !serverStatus[s.id]?.online,
                      checking: !serverStatus[s.id]
                    }"
                  />
                  <h2 class="server-name" :title="s.name">{{ s.name }}</h2>
                </div>
                <span class="host-pill tabular-nums">{{ settingsStore.maskHost(s.host, s.port) }}</span>
              </div>

              <div class="server-meta-row">
                <span class="meta-tag">
                  <AppIcon name="user" :size="13" />
                  {{ settingsStore.maskUser(s.user) }}
                </span>
                <span v-if="s.group" class="card-group-badge">{{ s.group }}</span>
                <span v-for="t in (s.tags || []).slice(0, 2)" :key="t" class="card-tag-badge">{{ t }}</span>
                <span v-if="serverStatus[s.id]?.metrics?.os" class="meta-tag os-tag">
                  {{ serverStatus[s.id]?.metrics?.os }}
                </span>
                <span v-if="serverStatus[s.id]?.latency" class="meta-tag latency-tag tabular-nums">
                  <AppIcon name="activity" :size="12" />
                  {{ serverStatus[s.id]?.latency }}
                </span>
                <span v-else-if="serverStatus[s.id]?.online === false" class="meta-tag offline-tag">
                  连接离线
                </span>
              </div>

              <div class="metrics-section">
                <div class="metric-item">
                  <div class="metric-header">
                    <span class="metric-name">CPU 占用</span>
                    <span
                      class="metric-val tabular-nums"
                      :style="{ color: getMetricTextColor(serverStatus[s.id]?.metrics?.cpu?.usagePercent || 0) }"
                    >
                      {{ (serverStatus[s.id]?.metrics?.cpu?.usagePercent || 0).toFixed(1) }}%
                    </span>
                  </div>
                  <div class="progress-track">
                    <div
                      class="progress-bar"
                      :style="{
                        width: `${Math.min(100, Math.round(serverStatus[s.id]?.metrics?.cpu?.usagePercent || 0))}%`,
                        backgroundColor: getProgressColor(serverStatus[s.id]?.metrics?.cpu?.usagePercent || 0)
                      }"
                    />
                  </div>
                </div>

                <div class="metric-item">
                  <div class="metric-header">
                    <span class="metric-name">内存使用</span>
                    <span
                      class="metric-val tabular-nums"
                      :style="{ color: getMetricTextColor(serverStatus[s.id]?.metrics?.memory?.usagePercent || 0) }"
                    >
                      {{ (serverStatus[s.id]?.metrics?.memory?.usagePercent || 0).toFixed(1) }}%
                      <span v-if="serverStatus[s.id]?.metrics?.memory" class="sub-size">
                        ({{ formatBytes(serverStatus[s.id]?.metrics?.memory?.usedBytes || 0) }} / {{ formatBytes(serverStatus[s.id]?.metrics?.memory?.totalBytes || 0) }})
                      </span>
                    </span>
                  </div>
                  <div class="progress-track">
                    <div
                      class="progress-bar"
                      :style="{
                        width: `${Math.min(100, Math.round(serverStatus[s.id]?.metrics?.memory?.usagePercent || 0))}%`,
                        backgroundColor: getProgressColor(serverStatus[s.id]?.metrics?.memory?.usagePercent || 0)
                      }"
                    />
                  </div>
                </div>

                <div
                  v-for="disk in getDisplayDisks(serverStatus[s.id]?.metrics?.disks)"
                  :key="disk.mountPoint"
                  class="metric-item"
                  :title="formatDiskSummaryTooltip(serverStatus[s.id]?.metrics?.disks)"
                >
                  <div class="metric-header">
                    <span class="metric-name">
                      {{ disk.mountPoint === '/' ? '根磁盘 /' : `数据盘 ${disk.mountPoint}` }}
                      <span
                        v-if="disk.mountPoint === '/' && (serverStatus[s.id]?.metrics?.disks?.length || 0) > 2"
                        class="sub-size"
                      >
                        (+{{ (serverStatus[s.id]?.metrics?.disks?.length || 0) - 2 }})
                      </span>
                    </span>
                    <span
                      class="metric-val tabular-nums"
                      :style="{ color: getMetricTextColor(disk.usagePercent || 0) }"
                    >
                      {{ (disk.usagePercent || 0).toFixed(1) }}%
                      <span class="sub-size">
                        ({{ formatBytes(disk.usedBytes || 0) }} / {{ formatBytes(disk.totalBytes || 0) }})
                      </span>
                    </span>
                  </div>
                  <div class="progress-track">
                    <div
                      class="progress-bar"
                      :style="{
                        width: `${Math.min(100, Math.round(disk.usagePercent || 0))}%`,
                        backgroundColor: getProgressColor(disk.usagePercent || 0)
                      }"
                    />
                  </div>
                </div>
              </div>

              <div class="card-footer" @click.stop>
                <div class="footer-badges">
                  <span
                    v-if="serverStatus[s.id]?.metrics?.dockerTotal !== undefined"
                    class="docker-capsule tabular-nums"
                    :class="serverStatus[s.id]?.metrics?.dockerRun > 0 ? 'docker-active' : 'docker-idle'"
                  >
                    <AppIcon name="container" :size="13" />
                    <template v-if="(serverStatus[s.id]?.metrics?.dockerImages ?? 0) > 0">
                      容器 {{ serverStatus[s.id]?.metrics?.dockerRun }}/{{ serverStatus[s.id]?.metrics?.dockerTotal }} · 镜像 {{ serverStatus[s.id]?.metrics?.dockerImages }}
                    </template>
                    <template v-else>
                      Docker {{ serverStatus[s.id]?.metrics?.dockerRun }} / {{ serverStatus[s.id]?.metrics?.dockerTotal }}
                    </template>
                  </span>
                  <span v-else class="docker-capsule docker-none">
                    Docker 未运行
                  </span>
                </div>

                <div class="footer-actions">
                  <el-button type="primary" plain size="small" class="apple-btn" @click.stop="goToDetail(s.id)">
                    进入控制台
                  </el-button>
                  <el-button size="small" class="icon-btn" :icon="Edit" circle aria-label="编辑服务器配置" title="编辑配置" @click.stop="handleEditServer(s)" />
                  <el-button size="small" type="danger" plain class="icon-btn" :icon="Delete" circle aria-label="删除服务器" title="删除服务器" @click.stop="handleDeleteServer(s)" />
                </div>
              </div>
            </article>
          </div>
        </div>

        <!-- 模式 2：紧凑列表视图（支持拖动行排序） -->
        <div
          v-else-if="dashboardViewMode === 'list'"
          v-loading="loading"
          class="surface-table-card"
          @dragover.prevent="onListContainerDragOver"
          @drop.prevent="onListContainerDrop"
        >
          <el-table
            :data="orderedFilteredServers"
            row-key="id"
            stripe
            style="width: 100%;"
            :row-class-name="getListRowClass"
            @row-click="(row: ServerItem) => handleCardClick(row.id)"
          >
            <el-table-column width="42" align="center">
              <template #default="{ row }">
                <div
                  class="list-drag-handle"
                  draggable="true"
                  title="按住拖动调整顺序"
                  @click.stop
                  @dragstart="onHostDragStart($event, row)"
                  @dragend="onHostDragEnd"
                >
                  <AppIcon name="grip" :size="14" />
                </div>
              </template>
            </el-table-column>

            <el-table-column label="主机名称" min-width="180" show-overflow-tooltip>
              <template #default="{ row }">
                <div class="list-host-cell">
                  <span
                    class="status-dot"
                    :class="{
                      online: serverStatus[row.id]?.online,
                      offline: serverStatus[row.id] && !serverStatus[row.id]?.online,
                      checking: !serverStatus[row.id]
                    }"
                  />
                  <div class="list-host-info min-w-0-safe">
                    <span class="list-host-name">{{ row.name }}</span>
                    <span class="list-host-user">{{ settingsStore.maskUser(row.user) }}</span>
                  </div>
                </div>
              </template>
            </el-table-column>

            <el-table-column label="分组 / 标签" min-width="140">
              <template #default="{ row }">
                <div class="list-group-cell">
                  <span v-if="row.group" class="card-group-badge">{{ row.group }}</span>
                  <span v-for="t in (row.tags || []).slice(0, 2)" :key="t" class="card-tag-badge">{{ t }}</span>
                  <span v-if="!row.group && !(row.tags && row.tags.length)" class="text-muted-sm">未分组</span>
                </div>
              </template>
            </el-table-column>

            <el-table-column label="主机地址" width="168">
              <template #default="{ row }">
                <span class="mono-val tabular-nums">{{ settingsStore.maskHost(row.host, row.port) }}</span>
              </template>
            </el-table-column>

            <el-table-column label="操作系统" min-width="150" show-overflow-tooltip>
              <template #default="{ row }">
                <span v-if="serverStatus[row.id]?.metrics?.os" class="os-tag">{{ serverStatus[row.id]?.metrics?.os }}</span>
                <span v-else class="text-muted-sm">{{ serverStatus[row.id]?.online === false ? '离线' : '探测中...' }}</span>
              </template>
            </el-table-column>

            <el-table-column label="CPU" width="128">
              <template #default="{ row }">
                <div class="inline-metric tabular-nums">
                  <span :style="{ color: getMetricTextColor(serverStatus[row.id]?.metrics?.cpu?.usagePercent || 0) }">
                    {{ (serverStatus[row.id]?.metrics?.cpu?.usagePercent || 0).toFixed(1) }}%
                  </span>
                  <div class="mini-bar-track">
                    <div
                      class="mini-bar-fill"
                      :style="{
                        width: `${Math.min(100, Math.round(serverStatus[row.id]?.metrics?.cpu?.usagePercent || 0))}%`,
                        backgroundColor: getProgressColor(serverStatus[row.id]?.metrics?.cpu?.usagePercent || 0)
                      }"
                    />
                  </div>
                </div>
              </template>
            </el-table-column>

            <el-table-column label="内存" width="180">
              <template #default="{ row }">
                <div class="inline-metric tabular-nums">
                  <span :style="{ color: getMetricTextColor(serverStatus[row.id]?.metrics?.memory?.usagePercent || 0) }">
                    {{ (serverStatus[row.id]?.metrics?.memory?.usagePercent || 0).toFixed(1) }}%
                  </span>
                  <span v-if="serverStatus[row.id]?.metrics?.memory" class="sub-size">
                    {{ formatBytes(serverStatus[row.id]?.metrics?.memory?.usedBytes || 0) }}/{{ formatBytes(serverStatus[row.id]?.metrics?.memory?.totalBytes || 0) }}
                  </span>
                  <div class="mini-bar-track">
                    <div
                      class="mini-bar-fill"
                      :style="{
                        width: `${Math.min(100, Math.round(serverStatus[row.id]?.metrics?.memory?.usagePercent || 0))}%`,
                        backgroundColor: getProgressColor(serverStatus[row.id]?.metrics?.memory?.usagePercent || 0)
                      }"
                    />
                  </div>
                </div>
              </template>
            </el-table-column>

            <el-table-column label="磁盘" width="132">
              <template #default="{ row }">
                <span
                  v-if="serverStatus[row.id]?.metrics?.disks?.length"
                  class="tabular-nums"
                  style="font-weight: 600;"
                  :title="formatDiskSummaryTooltip(serverStatus[row.id]?.metrics?.disks)"
                  :style="{ color: getMetricTextColor(getPeakDisk(serverStatus[row.id]?.metrics?.disks)?.usagePercent || 0) }"
                >
                  {{ (serverStatus[row.id]?.metrics?.disks[0]?.usagePercent || 0).toFixed(1) }}%
                  <span
                    v-if="(serverStatus[row.id]?.metrics?.disks?.length || 0) > 1"
                    class="text-muted-sm"
                    style="font-weight: 400; margin-left: 3px;"
                  >
                    ({{ serverStatus[row.id]?.metrics?.disks?.length }}盘)
                  </span>
                </span>
                <span v-else class="text-muted-sm">-</span>
              </template>
            </el-table-column>

            <el-table-column label="Docker" min-width="155">
              <template #default="{ row }">
                <span
                  v-if="serverStatus[row.id]?.metrics?.dockerTotal !== undefined"
                  class="docker-capsule tabular-nums"
                  :class="serverStatus[row.id]?.metrics?.dockerRun > 0 ? 'docker-active' : 'docker-idle'"
                >
                  {{ serverStatus[row.id]?.metrics?.dockerRun }}/{{ serverStatus[row.id]?.metrics?.dockerTotal }} 容器
                  <template v-if="(serverStatus[row.id]?.metrics?.dockerImages ?? 0) > 0">
                    · {{ serverStatus[row.id]?.metrics?.dockerImages }} 镜像
                  </template>
                </span>
                <span v-else class="text-muted-sm">-</span>
              </template>
            </el-table-column>

            <el-table-column label="延迟" width="84">
              <template #default="{ row }">
                <span v-if="serverStatus[row.id]?.latency" class="latency-tag tabular-nums">{{ serverStatus[row.id]?.latency }}</span>
                <span v-else-if="serverStatus[row.id]?.online === false" class="offline-tag">离线</span>
                <span v-else class="text-muted-sm">-</span>
              </template>
            </el-table-column>

            <el-table-column label="操作" width="242" fixed="right" align="right">
              <template #default="{ row }">
                <div class="table-actions" @click.stop>
                  <el-button size="small" type="primary" plain @click="goToDetail(row.id)">控制台</el-button>
                  <el-button size="small" plain @click="goToDetail(row.id, 'terminal')">终端</el-button>
                  <el-button size="small" :icon="Edit" circle title="编辑" @click="handleEditServer(row)" />
                  <el-button size="small" type="danger" plain :icon="Delete" circle title="删除" @click="handleDeleteServer(row)" />
                </div>
              </template>
            </el-table-column>
          </el-table>
        </div>

        <!-- 模式 3：集群指挥舱（主从分栏全景模式） -->
        <div v-else class="cockpit-stage">
          <!-- 顶部集群聚合 KPI  strip -->
          <div class="cluster-kpi-strip tabular-nums">
            <div class="kpi-card">
              <div class="kpi-head">
                <span class="kpi-label">集群在线节点</span>
                <AppIcon name="server" :size="15" class="kpi-icon" />
              </div>
              <div class="kpi-value">
                <strong>{{ onlineCount }}</strong>
                <span class="kpi-sub">/ {{ serverStore.servers.length }} 台</span>
              </div>
              <div class="kpi-foot">{{ offlineCount > 0 ? `${offlineCount} 台节点离线` : '全部节点心跳正常' }}</div>
            </div>

            <div class="kpi-card">
              <div class="kpi-head">
                <span class="kpi-label">集群平均 CPU</span>
                <AppIcon name="cpu" :size="15" class="kpi-icon" />
              </div>
              <div class="kpi-value" :style="{ color: getMetricTextColor(clusterStats.avgCpu) }">
                <strong>{{ clusterStats.avgCpu.toFixed(1) }}%</strong>
              </div>
              <div class="kpi-foot">{{ clusterStats.peakCpuHost ? `峰值节点: ${clusterStats.peakCpuHost} (${clusterStats.peakCpu.toFixed(1)}%)` : '等待指标采集' }}</div>
            </div>

            <div class="kpi-card">
              <div class="kpi-head">
                <span class="kpi-label">集群聚合内存</span>
                <AppIcon name="memory" :size="15" class="kpi-icon" />
              </div>
              <div class="kpi-value" :style="{ color: getMetricTextColor(clusterStats.memPercent) }">
                <strong>{{ clusterStats.memPercent.toFixed(1) }}%</strong>
              </div>
              <div class="kpi-foot">{{ formatBytes(clusterStats.usedMem) }} / {{ formatBytes(clusterStats.totalMem) }}</div>
            </div>

            <div class="kpi-card">
              <div class="kpi-head">
                <span class="kpi-label">容器与镜像资产</span>
                <AppIcon name="container" :size="15" class="kpi-icon" />
              </div>
              <div class="kpi-value">
                <strong>{{ clusterStats.runningContainers }}</strong>
                <span class="kpi-sub">/ {{ clusterStats.totalContainers }} 容器</span>
              </div>
              <div class="kpi-foot">共 {{ clusterStats.totalImages }} 个本地 Docker 镜像</div>
            </div>
          </div>

          <!-- 下方左右分栏驾驶舱 -->
          <div class="cockpit-split">
            <!-- 左侧主机导航轨（支持按分组小标题归类） -->
            <aside class="cockpit-rail" aria-label="主机选择列表">
              <div class="rail-header tabular-nums">主机列表 ({{ orderedFilteredServers.length }})</div>
              <div class="rail-list">
                <template v-for="grp in groupedFilteredServers" :key="grp.name">
                  <div
                    v-if="shouldShowGroupSections"
                    class="rail-group-title tabular-nums"
                    draggable="true"
                    :class="{
                      'is-group-dragging': draggingGroupName === grp.name,
                      'is-group-drag-over': dragOverGroupName === grp.name && draggingGroupName !== grp.name
                    }"
                    title="拖动调整业务分组顺序"
                    @dragstart="onGroupDragStart($event, grp.name)"
                    @dragover.prevent="onGroupDragOver($event, grp.name)"
                    @drop.prevent="onGroupDrop($event, grp.name)"
                    @dragend="onGroupDragEnd"
                  >
                    <AppIcon name="grip" :size="11" class="rail-group-grip" />
                    <AppIcon name="folder" :size="12" />
                    <span>{{ grp.name }} ({{ grp.servers.length }})</span>
                  </div>
                  <button
                    v-for="s in grp.servers"
                    :key="s.id"
                    type="button"
                    class="rail-item"
                    draggable="true"
                    :class="{
                      active: selectedServer?.id === s.id,
                      'is-dragging': draggingHostId === s.id,
                      'is-drag-over': dragOverHostId === s.id && draggingHostId !== s.id
                    }"
                    @dragstart="onHostDragStart($event, s)"
                    @dragover.prevent="onHostDragOver($event, s)"
                    @drop.prevent="onHostDrop($event, s)"
                    @dragend="onHostDragEnd"
                    @click="selectedServerId = s.id"
                  >
                    <div class="rail-item-top">
                      <span class="drag-handle rail-grip" title="拖动调整顺序" @click.stop>
                        <AppIcon name="grip" :size="11" />
                      </span>
                      <span
                        class="status-dot"
                        :class="{
                          online: serverStatus[s.id]?.online,
                          offline: serverStatus[s.id] && !serverStatus[s.id]?.online,
                          checking: !serverStatus[s.id]
                        }"
                      />
                      <span class="rail-name" :title="s.name">{{ s.name }}</span>
                      <span v-if="serverStatus[s.id]?.latency" class="rail-latency tabular-nums">{{ serverStatus[s.id]?.latency }}</span>
                    </div>
                    <div class="rail-item-bottom tabular-nums">
                      <span class="mono-val">{{ settingsStore.maskHost(s.host) }}</span>
                      <span v-if="serverStatus[s.id]?.online" class="rail-mini-stats">
                        CPU {{ (serverStatus[s.id]?.metrics?.cpu?.usagePercent || 0).toFixed(0) }}% · Mem {{ (serverStatus[s.id]?.metrics?.memory?.usagePercent || 0).toFixed(0) }}%
                      </span>
                      <span v-else class="offline-tag">离线</span>
                    </div>
                  </button>
                </template>
              </div>
            </aside>

            <!-- 右侧焦点节点工作台 -->
            <section v-if="selectedServer" class="cockpit-detail">
              <div class="cockpit-detail-header">
                <div class="cd-title-area min-w-0-safe">
                  <div class="cd-title-row">
                    <span
                      class="status-dot"
                      :class="{
                        online: serverStatus[selectedServer.id]?.online,
                        offline: serverStatus[selectedServer.id] && !serverStatus[selectedServer.id]?.online,
                        checking: !serverStatus[selectedServer.id]
                      }"
                    />
                    <h2 class="cd-title">{{ selectedServer.name }}</h2>
                    <span v-if="selectedServer.group" class="card-group-badge">{{ selectedServer.group }}</span>
                    <span v-for="t in (selectedServer.tags || [])" :key="t" class="card-tag-badge">{{ t }}</span>
                    <span class="host-pill tabular-nums">
                      {{ settingsStore.maskUser(selectedServer.user) }}@{{ settingsStore.maskHost(selectedServer.host, selectedServer.port) }}
                    </span>
                  </div>
                  <div class="cd-meta-row tabular-nums">
                    <span v-if="serverStatus[selectedServer.id]?.metrics?.os" class="os-tag">
                      {{ serverStatus[selectedServer.id]?.metrics?.os }}
                    </span>
                    <span v-if="serverStatus[selectedServer.id]?.metrics?.kernel" class="meta-tag">
                      内核 {{ serverStatus[selectedServer.id]?.metrics?.kernel }}
                    </span>
                    <span v-if="serverStatus[selectedServer.id]?.metrics?.uptimeStr" class="meta-tag">
                      在线 {{ serverStatus[selectedServer.id]?.metrics?.uptimeStr }}
                    </span>
                    <span v-if="serverStatus[selectedServer.id]?.latency" class="latency-tag">
                      延迟 {{ serverStatus[selectedServer.id]?.latency }}
                    </span>
                  </div>
                </div>

                <div class="cd-actions">
                  <el-button type="primary" class="apple-btn primary-btn" @click="goToDetail(selectedServer.id)">
                    进入完整控制台
                  </el-button>
                  <el-button size="small" :icon="Edit" circle title="编辑" @click="handleEditServer(selectedServer)" />
                  <el-button size="small" type="danger" plain :icon="Delete" circle title="删除" @click="handleDeleteServer(selectedServer)" />
                </div>
              </div>

              <!-- 实时算力与存储条 -->
              <div v-if="serverStatus[selectedServer.id]?.metrics" class="cockpit-metrics-grid tabular-nums">
                <div class="cm-box">
                  <div class="cm-head">
                    <span>CPU 负载 ({{ serverStatus[selectedServer.id]?.metrics?.cpu?.cores || 0 }} 核)</span>
                    <strong :style="{ color: getMetricTextColor(serverStatus[selectedServer.id]?.metrics?.cpu?.usagePercent || 0) }">
                      {{ (serverStatus[selectedServer.id]?.metrics?.cpu?.usagePercent || 0).toFixed(1) }}%
                    </strong>
                  </div>
                  <div class="progress-track">
                    <div
                      class="progress-bar"
                      :style="{
                        width: `${Math.min(100, Math.round(serverStatus[selectedServer.id]?.metrics?.cpu?.usagePercent || 0))}%`,
                        backgroundColor: getProgressColor(serverStatus[selectedServer.id]?.metrics?.cpu?.usagePercent || 0)
                      }"
                    />
                  </div>
                  <div class="cm-sub">
                    Load Avg: {{ (serverStatus[selectedServer.id]?.metrics?.cpu?.load1 || 0).toFixed(2) }} /
                    {{ (serverStatus[selectedServer.id]?.metrics?.cpu?.load5 || 0).toFixed(2) }} /
                    {{ (serverStatus[selectedServer.id]?.metrics?.cpu?.load15 || 0).toFixed(2) }}
                  </div>
                </div>

                <div class="cm-box">
                  <div class="cm-head">
                    <span>物理内存</span>
                    <strong :style="{ color: getMetricTextColor(serverStatus[selectedServer.id]?.metrics?.memory?.usagePercent || 0) }">
                      {{ (serverStatus[selectedServer.id]?.metrics?.memory?.usagePercent || 0).toFixed(1) }}%
                    </strong>
                  </div>
                  <div class="progress-track">
                    <div
                      class="progress-bar"
                      :style="{
                        width: `${Math.min(100, Math.round(serverStatus[selectedServer.id]?.metrics?.memory?.usagePercent || 0))}%`,
                        backgroundColor: getProgressColor(serverStatus[selectedServer.id]?.metrics?.memory?.usagePercent || 0)
                      }"
                    />
                  </div>
                  <div class="cm-sub">
                    已用 {{ formatBytes(serverStatus[selectedServer.id]?.metrics?.memory?.usedBytes || 0) }} /
                    总计 {{ formatBytes(serverStatus[selectedServer.id]?.metrics?.memory?.totalBytes || 0) }}
                  </div>
                </div>

                <div
                  v-for="disk in (serverStatus[selectedServer.id]?.metrics?.disks || []).slice(0, 6)"
                  :key="disk.mountPoint"
                  class="cm-box"
                >
                  <div class="cm-head">
                    <span>磁盘 {{ disk.mountPoint }}</span>
                    <strong :style="{ color: getMetricTextColor(disk.usagePercent || 0) }">
                      {{ (disk.usagePercent || 0).toFixed(1) }}%
                    </strong>
                  </div>
                  <div class="progress-track">
                    <div
                      class="progress-bar"
                      :style="{
                        width: `${Math.min(100, Math.round(disk.usagePercent || 0))}%`,
                        backgroundColor: getProgressColor(disk.usagePercent || 0)
                      }"
                    />
                  </div>
                  <div class="cm-sub">
                    {{ formatBytes(disk.usedBytes || 0) }} / {{ formatBytes(disk.totalBytes || 0) }} · 可用 {{ formatBytes(disk.availBytes || 0) }}
                  </div>
                </div>
              </div>
              <div v-else class="empty-hint-box">
                当前节点暂无实时采集数据，点击「进入完整控制台」或「刷新」重新探测。
              </div>

              <!-- 快捷运维模块直达面板 -->
              <div class="quick-launch-section">
                <div class="ql-heading">直达工作台模块</div>
                <div class="ql-grid">
                  <button type="button" class="ql-card" @click="goToDetail(selectedServer.id, 'containers')">
                    <div class="ql-icon"><AppIcon name="container" :size="18" /></div>
                    <div class="ql-body">
                      <div class="ql-title">Docker 容器管理</div>
                      <div class="ql-desc tabular-nums">
                        运行 {{ serverStatus[selectedServer.id]?.metrics?.dockerRun ?? '-' }} / 共 {{ serverStatus[selectedServer.id]?.metrics?.dockerTotal ?? '-' }}
                      </div>
                    </div>
                    <AppIcon name="arrow-right" :size="14" class="ql-arrow" />
                  </button>

                  <button type="button" class="ql-card" @click="goToDetail(selectedServer.id, 'images')">
                    <div class="ql-icon"><AppIcon name="image" :size="18" /></div>
                    <div class="ql-body">
                      <div class="ql-title">Docker 镜像仓库</div>
                      <div class="ql-desc tabular-nums">
                        本地共 {{ serverStatus[selectedServer.id]?.metrics?.dockerImages ?? '-' }} 个镜像 · 含回滚与拉取
                      </div>
                    </div>
                    <AppIcon name="arrow-right" :size="14" class="ql-arrow" />
                  </button>

                  <button type="button" class="ql-card" @click="goToDetail(selectedServer.id, 'compose')">
                    <div class="ql-icon"><AppIcon name="layers" :size="18" /></div>
                    <div class="ql-body">
                      <div class="ql-title">Compose 编排栈</div>
                      <div class="ql-desc">多容器服务组与一键启停</div>
                    </div>
                    <AppIcon name="arrow-right" :size="14" class="ql-arrow" />
                  </button>

                  <button type="button" class="ql-card" @click="goToDetail(selectedServer.id, 'volumes')">
                    <div class="ql-icon"><AppIcon name="volume" :size="18" /></div>
                    <div class="ql-body">
                      <div class="ql-title">数据卷与网络</div>
                      <div class="ql-desc">Volumes 持久化挂载与隔离子网</div>
                    </div>
                    <AppIcon name="arrow-right" :size="14" class="ql-arrow" />
                  </button>

                  <button type="button" class="ql-card" @click="goToDetail(selectedServer.id, 'middlewares')">
                    <div class="ql-icon"><AppIcon name="radar" :size="18" /></div>
                    <div class="ql-body">
                      <div class="ql-title">中间件雷达</div>
                      <div class="ql-desc">数据库 / Redis / Nginx 自动探测</div>
                    </div>
                    <AppIcon name="arrow-right" :size="14" class="ql-arrow" />
                  </button>

                  <button type="button" class="ql-card" @click="goToDetail(selectedServer.id, 'terminal')">
                    <div class="ql-icon"><AppIcon name="terminal" :size="18" /></div>
                    <div class="ql-body">
                      <div class="ql-title">Web SSH 终端</div>
                      <div class="ql-desc">交互式宿主机远程 Shell</div>
                    </div>
                    <AppIcon name="arrow-right" :size="14" class="ql-arrow" />
                  </button>
                </div>
              </div>
            </section>
          </div>
        </div>
      </template>
    </main>

    <!-- 服务器配置弹窗 -->
    <ServerConfig
      v-model="showConfigModal"
      :edit-data="editingServer"
      @success="handleConfigSuccess"
    />

    <!-- 专业化配置导入与导出中心 -->
    <ImportExportModal v-model="showImportExportModal" @imported="loadData" />

    <!-- 操作审计日志抽屉 -->
    <AuditDrawer v-model="showAuditDrawer" />

    <!-- 版本与热更新中心 -->
    <UpdateModal v-model="showUpdateModal" @updated="silentCheckUpdate" />
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch, onMounted, onBeforeUnmount } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Plus, Upload, Document, Refresh, Edit, Delete } from '@element-plus/icons-vue'
import { useServerStore } from '../store/server'
import { useSettingsStore, DashboardViewMode } from '../store/settings'
import { getMetrics, deleteServer, checkHealth, checkUpdate, ServerItem } from '../api'
import ServerConfig from './ServerConfig.vue'
import AuditDrawer from '../components/AuditDrawer.vue'
import AppIcon from '../components/AppIcon.vue'
import LowPowerCard from '../components/LowPowerCard.vue'
import UpdateModal from '../components/UpdateModal.vue'
import ImportExportModal from '../components/ImportExportModal.vue'
import SearchHistoryInput from '../components/SearchHistoryInput.vue'
import ThemeModeSwitch from '../components/ThemeModeSwitch.vue'
import DesktopWindowControls from '../components/DesktopWindowControls.vue'
import { parseSearchTerms, matchesAnyTerm } from '../utils/searchMatcher'
import { reorderSubsetIds, reorderGroupSections } from '../utils/reorder'
import { handleDesktopHeaderMouseDown, handleDesktopHeaderDblClick } from '../utils/desktopWindow'
import { markAnnouncementSeen, shouldAutoOpenAnnouncement } from '../utils/changelog'

const router = useRouter()
const serverStore = useServerStore()
const settingsStore = useSettingsStore()

const loading = ref(false)
const refreshing = ref(false)
const showConfigModal = ref(false)
const editingServer = ref<ServerItem | null>(null)
const showImportExportModal = ref(false)
const showAuditDrawer = ref(false)
const showUpdateModal = ref(false)
const appVersion = ref('1.0.0')
const hasAvailableUpdate = ref(false)

const dashboardViewMode = computed(() => settingsStore.dashboardViewMode)
const hostFilterStatus = ref<'all' | 'online' | 'offline'>('all')
const activeGroupFilter = ref<string>('all')
const hostSearch = ref('')
const selectedServerId = ref('')
const collapsedGroups = ref<Record<string, boolean>>({})

const draggingHostId = ref('')
const dragOverHostId = ref('')
const draggingGroupName = ref('')
const dragOverGroupName = ref('')
let lastDragEndAt = 0

const setDashboardViewMode = (mode: DashboardViewMode) => {
  settingsStore.setDashboardViewMode(mode)
}

const resolveServerGroup = (s: ServerItem): string => {
  const g = s.group?.trim()
  if (g) return g
  const firstTag = s.tags?.find(t => t.trim())?.trim()
  return firstTag || '未分组'
}

const toggleGroupCollapse = (name: string) => {
  collapsedGroups.value[name] = !collapsedGroups.value[name]
}

const serverStatus = ref<Record<string, { online: boolean; latency?: string; metrics?: any }>>({})
const offlineStreak: Record<string, number> = {}
let pollTimer: any = null
let isRefreshingMetrics = false
let isUnmounted = false
let autoCycleSeq = 0
let lastMetricsCompletedAt = 0
let lastHiddenAt = 0
const DASHBOARD_POLL_INTERVAL_MS = 30000
const DASHBOARD_CONCURRENCY = 2

const onlineCount = computed(() => {
  return serverStore.servers.filter(s => serverStatus.value[s.id]?.online).length
})

const offlineCount = computed(() => {
  return serverStore.servers.filter(s => serverStatus.value[s.id] && !serverStatus.value[s.id]?.online).length
})

const hasCustomSortOrder = computed(() => {
  return serverStore.servers.some(s => (s.sortOrder || 0) > 0)
})

const buildOrderedGroupEntries = (servers: ServerItem[]): Array<[string, ServerItem[]]> => {
  const map = new Map<string, ServerItem[]>()
  for (const s of servers) {
    const g = resolveServerGroup(s)
    const arr = map.get(g) || []
    arr.push(s)
    map.set(g, arr)
  }

  const entries = Array.from(map.entries())
  if (!hasCustomSortOrder.value) {
    entries.sort(([a], [b]) => {
      if (a === '未分组') return 1
      if (b === '未分组') return -1
      return a.localeCompare(b, 'zh-CN')
    })
  }
  return entries
}

const groupFacetList = computed(() => {
  return buildOrderedGroupEntries(serverStore.servers).map(([name, list]) => ({
    name,
    count: list.length
  }))
})

const hasAnyCustomGroups = computed(() => {
  return groupFacetList.value.some(g => g.name !== '未分组')
})

watch(groupFacetList, (list) => {
  if (activeGroupFilter.value !== 'all' && !list.some(g => g.name === activeGroupFilter.value)) {
    activeGroupFilter.value = 'all'
  }
})

const filteredServers = computed(() => {
  let list = serverStore.servers
  if (hostFilterStatus.value === 'online') {
    list = list.filter(s => serverStatus.value[s.id]?.online)
  } else if (hostFilterStatus.value === 'offline') {
    list = list.filter(s => serverStatus.value[s.id] && !serverStatus.value[s.id]?.online)
  }
  if (activeGroupFilter.value !== 'all') {
    list = list.filter(s => resolveServerGroup(s) === activeGroupFilter.value)
  }
  const terms = parseSearchTerms(hostSearch.value)
  if (terms.length === 0) return list
  return list.filter(s =>
    matchesAnyTerm(
      [s.name, s.host, resolveServerGroup(s), ...(s.tags || []), serverStatus.value[s.id]?.metrics?.os],
      terms
    )
  )
})

const groupedFilteredServers = computed(() => {
  const entries = buildOrderedGroupEntries(filteredServers.value)
  return entries.map(([name, servers]) => {
    const ordered = hasCustomSortOrder.value
      ? servers
      : [...servers].sort((x, y) => x.name.localeCompare(y.name, 'zh-CN'))
    return {
      name,
      servers: ordered,
      onlineCount: ordered.filter(item => serverStatus.value[item.id]?.online).length
    }
  })
})

const handleCardClick = (id: string) => {
  if (Date.now() - lastDragEndAt < 250) return
  goToDetail(id)
}

const handleGroupHeaderClick = (name: string) => {
  if (Date.now() - lastDragEndAt < 250) return
  toggleGroupCollapse(name)
}

const handleGroupChipClick = (name: string) => {
  if (Date.now() - lastDragEndAt < 250) return
  activeGroupFilter.value = name
}

const commitServerReorder = async (nextOrder: string[] | null, successTip: string) => {
  if (!nextOrder || nextOrder.length === 0) return
  try {
    await serverStore.reorderServers(nextOrder)
    ElMessage.success(successTip)
  } catch (err: any) {
    ElMessage.error(`保存排序失败: ${err.message}`)
  }
}

const onHostDragStart = (e: DragEvent, s: ServerItem) => {
  draggingGroupName.value = ''
  dragOverGroupName.value = ''
  draggingHostId.value = s.id
  if (e.dataTransfer) {
    e.dataTransfer.effectAllowed = 'move'
    e.dataTransfer.setData('text/plain', s.id)
  }
}

const onHostDragOver = (e: DragEvent, target: ServerItem) => {
  if (!draggingHostId.value) return
  if (e.dataTransfer) {
    e.dataTransfer.dropEffect = 'move'
  }
  dragOverHostId.value = target.id
}

const onHostDrop = async (e: DragEvent, target: ServerItem) => {
  const fromId = draggingHostId.value || e.dataTransfer?.getData('text/plain') || ''
  onHostDragEnd()
  if (!fromId || fromId === target.id) return

  const draggedSrv = serverStore.servers.find(item => item.id === fromId)
  if (!draggedSrv) return

  if (dashboardViewMode.value === 'cards' && shouldShowGroupSections.value) {
    if (resolveServerGroup(draggedSrv) !== resolveServerGroup(target)) {
      ElMessage.info('按分组归类模式下仅支持组内调整主机顺序，可通过拖动分组标题调整组间顺序')
      return
    }
  }

  const allIds = serverStore.servers.map(item => item.id)
  const visibleIds = orderedFilteredServers.value.map(item => item.id)
  const nextIds = reorderSubsetIds(allIds, visibleIds, fromId, target.id)
  await commitServerReorder(nextIds, '主机排序已更新')
}

const onHostDragEnd = () => {
  lastDragEndAt = Date.now()
  draggingHostId.value = ''
  dragOverHostId.value = ''
}

const onGroupDragStart = (e: DragEvent, groupName: string) => {
  draggingHostId.value = ''
  dragOverHostId.value = ''
  draggingGroupName.value = groupName
  if (e.dataTransfer) {
    e.dataTransfer.effectAllowed = 'move'
    e.dataTransfer.setData('text/plain', `group:${groupName}`)
  }
}

const onGroupDragOver = (e: DragEvent, targetGroup: string) => {
  if (!draggingGroupName.value) return
  if (e.dataTransfer) {
    e.dataTransfer.dropEffect = 'move'
  }
  dragOverGroupName.value = targetGroup
}

const onGroupDrop = async (e: DragEvent, targetGroup: string) => {
  const rawTransfer = e.dataTransfer?.getData('text/plain') || ''
  const fromGroup = draggingGroupName.value || (rawTransfer.startsWith('group:') ? rawTransfer.slice(6) : '')
  onGroupDragEnd()
  if (!fromGroup || fromGroup === targetGroup) return

  // 将全量主机先按当前分组顺聚拢，再交给 reorderGroupSections 重排，确保筛选态不丢隐藏主机且三端视图完全一致
  const fullGroupedBaseline = buildOrderedGroupEntries(serverStore.servers).flatMap(([, list]) => list)
  const nextIds = reorderGroupSections(fullGroupedBaseline, resolveServerGroup, fromGroup, targetGroup)
  await commitServerReorder(nextIds, `分组 [${fromGroup}] 排序已更新`)
}

const onGroupDragEnd = () => {
  lastDragEndAt = Date.now()
  draggingGroupName.value = ''
  dragOverGroupName.value = ''
}

const getListRowClass = ({ row }: { row: ServerItem }) => {
  const classes = ['clickable-host-row']
  if (draggingHostId.value === row.id) classes.push('is-list-dragging')
  if (dragOverHostId.value === row.id && draggingHostId.value !== row.id) classes.push('is-list-drag-over')
  return classes.join(' ')
}

const resolveListDropRow = (e: DragEvent): ServerItem | null => {
  const tr = (e.target as HTMLElement | null)?.closest('tr.el-table__row')
  if (!tr || !tr.parentElement) return null
  const rows = Array.from(tr.parentElement.querySelectorAll(':scope > tr.el-table__row'))
  const idx = rows.indexOf(tr)
  if (idx < 0 || idx >= orderedFilteredServers.value.length) return null
  return orderedFilteredServers.value[idx]
}

const onListContainerDragOver = (e: DragEvent) => {
  if (!draggingHostId.value) return
  const target = resolveListDropRow(e)
  if (!target) return
  if (e.dataTransfer) {
    e.dataTransfer.dropEffect = 'move'
  }
  dragOverHostId.value = target.id
}

const onListContainerDrop = async (e: DragEvent) => {
  const target = resolveListDropRow(e)
  if (!target) {
    onHostDragEnd()
    return
  }
  await onHostDrop(e, target)
}

const orderedFilteredServers = computed(() => {
  if (!settingsStore.groupByCategory) {
    return filteredServers.value
  }
  return groupedFilteredServers.value.flatMap(g => g.servers)
})

const shouldShowGroupSections = computed(() => {
  return settingsStore.groupByCategory && hasAnyCustomGroups.value && groupedFilteredServers.value.length > 0
})

const selectedServer = computed(() => {
  if (orderedFilteredServers.value.length === 0) return null
  return orderedFilteredServers.value.find(s => s.id === selectedServerId.value) || orderedFilteredServers.value[0]
})

watch(
  orderedFilteredServers,
  (list) => {
    if (list.length > 0 && !list.some(s => s.id === selectedServerId.value)) {
      selectedServerId.value = list[0].id
    }
  },
  { immediate: true }
)

const clusterStats = computed(() => {
  let cpuSum = 0
  let cpuCount = 0
  let peakCpu = 0
  let peakCpuHost = ''
  let usedMem = 0
  let totalMem = 0
  let runningContainers = 0
  let totalContainers = 0
  let totalImages = 0

  for (const s of serverStore.servers) {
    const st = serverStatus.value[s.id]
    const m = st?.metrics
    if (!st?.online || !m) continue

    const cpu = m.cpu?.usagePercent ?? 0
    cpuSum += cpu
    cpuCount++
    if (cpu >= peakCpu) {
      peakCpu = cpu
      peakCpuHost = s.name
    }
    usedMem += m.memory?.usedBytes || 0
    totalMem += m.memory?.totalBytes || 0
    runningContainers += m.dockerRun || 0
    totalContainers += m.dockerTotal || 0
    totalImages += m.dockerImages || 0
  }

  const avgCpu = cpuCount > 0 ? cpuSum / cpuCount : 0
  const memPercent = totalMem > 0 ? (usedMem / totalMem) * 100 : 0
  return {
    avgCpu,
    peakCpu,
    peakCpuHost,
    usedMem,
    totalMem,
    memPercent,
    runningContainers,
    totalContainers,
    totalImages
  }
})

const formatBytes = (bytes: number) => {
  if (!bytes || bytes <= 0) return '0 B'
  const k = 1024
  const sizes = ['B', 'KB', 'MB', 'GB', 'TB']
  const i = Math.floor(Math.log(bytes) / Math.log(k))
  return parseFloat((bytes / Math.pow(k, i)).toFixed(1)) + ' ' + sizes[i]
}

const getProgressColor = (val: number) => {
  if (val > 85) return '#cf222e'
  if (val > 70) return '#b45309'
  return '#1f883d'
}

const getMetricTextColor = (val: number) => {
  if (val > 85) return 'var(--status-danger)'
  if (val > 70) return 'var(--status-warn)'
  return 'var(--status-ok)'
}

type DiskItem = SystemMetrics['disks'][number]

const getDisplayDisks = (disks?: DiskItem[]): DiskItem[] => {
  if (!disks || disks.length === 0) return []
  if (disks.length <= 2) return disks
  // 根分区优先，其次展示使用率最高的数据盘，确保高水位数据盘在大盘卡片可见
  const root = disks.find(d => d.mountPoint === '/') || disks[0]
  const others = disks.filter(d => d.mountPoint !== root.mountPoint)
  const hottest = others.reduce((best, item) => ((item.usagePercent || 0) > (best.usagePercent || 0) ? item : best), others[0])
  return [root, hottest]
}

const getPeakDisk = (disks?: DiskItem[]): DiskItem | undefined => {
  if (!disks || disks.length === 0) return undefined
  return disks.reduce((best, item) => ((item.usagePercent || 0) > (best.usagePercent || 0) ? item : best), disks[0])
}

const formatDiskSummaryTooltip = (disks?: DiskItem[]): string => {
  if (!disks || disks.length === 0) return ''
  return disks
    .map(d => `${d.mountPoint}: ${(d.usagePercent || 0).toFixed(1)}%（已用 ${formatBytes(d.usedBytes || 0)} / 总 ${formatBytes(d.totalBytes || 0)}，可用 ${formatBytes(d.availBytes || 0)}）`)
    .join('\n')
}

const handleHeaderMouseDown = handleDesktopHeaderMouseDown
const handleHeaderDblClick = handleDesktopHeaderDblClick

const loadData = async () => {
  loading.value = true
  try {
    await serverStore.loadServers()
    await refreshMetrics(false)
  } catch (err: any) {
    console.error('加载列表失败', err)
  } finally {
    loading.value = false
  }
}

const runWithConcurrency = async <T>(items: T[], limit: number, worker: (item: T) => Promise<void>) => {
  if (items.length === 0) return
  let idx = 0
  const workers = Array.from({ length: Math.min(limit, items.length) }, async () => {
    while (!isUnmounted) {
      const current = idx++
      if (current >= items.length) return
      await worker(items[current])
    }
  })
  await Promise.allSettled(workers)
}

const refreshMetrics = async (force = false) => {
  if (isRefreshingMetrics || isUnmounted) return
  if (!force && typeof document !== 'undefined' && document.hidden) return
  isRefreshingMetrics = true
  autoCycleSeq++
  try {
    if (serverStore.servers.length === 0) {
      try {
        await serverStore.loadServers()
      } catch (_) {}
    }
    if (isUnmounted) return

    // 限制同时并发仅 2 台且离线主机自动退避降频，避免对目标机群与本机造成并发突发压力
    const targets = serverStore.servers.filter((s) => {
      if (force) return true
      const streak = offlineStreak[s.id] || 0
      if (streak >= 2 && autoCycleSeq % 3 !== 0) {
        return false
      }
      return true
    })

    await runWithConcurrency(targets, DASHBOARD_CONCURRENCY, async (s) => {
      try {
        const res: any = await getMetrics(s.id, force)
        if (isUnmounted) return
        offlineStreak[s.id] = 0
        serverStatus.value[s.id] = {
          online: true,
          latency: res.latency,
          metrics: res.data
        }
      } catch (_err: any) {
        if (isUnmounted) return
        offlineStreak[s.id] = (offlineStreak[s.id] || 0) + 1
        serverStatus.value[s.id] = {
          online: false
        }
      }
    })
    lastMetricsCompletedAt = Date.now()
  } finally {
    isRefreshingMetrics = false
  }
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
  } catch (_) {
    // 离线或无 Releases 时静默跳过
  }
}

const refreshAll = async () => {
  refreshing.value = true
  await refreshMetrics(true)
  refreshing.value = false
  ElMessage.success('已刷新最新状态')
}

const handleAddServer = () => {
  editingServer.value = null
  showConfigModal.value = true
}

const handleEditServer = (s: ServerItem) => {
  editingServer.value = { ...s }
  showConfigModal.value = true
}

const handleDeleteServer = async (s: ServerItem) => {
  try {
    await ElMessageBox.confirm(
      `确定要删除服务器 [${s.name}] (${settingsStore.maskHost(s.host)}) 吗？该操作不会影响目标服务器上的任何实际服务。`,
      '删除确认',
      {
        confirmButtonText: '确定删除',
        cancelButtonText: '取消',
        type: 'warning'
      }
    )
    await deleteServer(s.id)
    ElMessage.success('删除成功')
    await serverStore.loadServers()
  } catch (err: any) {
    if (err !== 'cancel') {
      ElMessage.error(err.message || '删除失败')
    }
  }
}

const handleConfigSuccess = () => {
  showConfigModal.value = false
  loadData()
}

const goToDetail = (id: string, tab?: string) => {
  if (tab) {
    router.push({ path: `/server/${id}`, query: { tab } })
    return
  }
  router.push(`/server/${id}`)
}

const handleImportExport = () => {
  showImportExportModal.value = true
}

const startDashboardPolling = () => {
  if (pollTimer) {
    clearInterval(pollTimer)
    pollTimer = null
  }
  if (typeof document !== 'undefined' && document.hidden) return
  pollTimer = setInterval(() => {
    refreshMetrics(false)
  }, DASHBOARD_POLL_INTERVAL_MS)
}

const handleDashboardVisibility = () => {
  if (isUnmounted) return
  if (document.hidden) {
    lastHiddenAt = Date.now()
    if (pollTimer) {
      clearInterval(pollTimer)
      pollTimer = null
    }
  } else {
    if (lastHiddenAt > 0 && Date.now() - lastMetricsCompletedAt >= 15000) {
      refreshMetrics(false)
    }
    startDashboardPolling()
  }
}

onMounted(() => {
  loadData()
  silentCheckUpdate()
  startDashboardPolling()
  if (typeof document !== 'undefined') {
    document.addEventListener('visibilitychange', handleDashboardVisibility)
  }
})

onBeforeUnmount(() => {
  isUnmounted = true
  if (pollTimer) {
    clearInterval(pollTimer)
    pollTimer = null
  }
  if (typeof document !== 'undefined') {
    document.removeEventListener('visibilitychange', handleDashboardVisibility)
  }
  serverStatus.value = {}
})
</script>

<style scoped>
.apple-shell {
  min-height: 100vh;
  display: flex;
  flex-direction: column;
  background-color: var(--bg-canvas);
}

.apple-topbar {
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
  user-select: none;
  gap: 12px;
}

.toolbar-left {
  display: flex;
  align-items: center;
  gap: 10px;
  flex: 1;
  min-width: 0;
  overflow: hidden;
}

.brand {
  display: flex;
  align-items: center;
  gap: 8px;
}

.brand-mark {
  width: 26px;
  height: 26px;
  border-radius: 7px;
  background: var(--accent-primary);
  color: var(--accent-on-primary);
  display: inline-flex;
  align-items: center;
  justify-content: center;
}

.brand-text {
  font-weight: 600;
  font-size: 14.5px;
  color: var(--ink-primary);
  letter-spacing: -0.01em;
  white-space: nowrap;
}

.network-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  background: var(--status-ok-bg);
  color: var(--status-ok);
  padding: 4px 10px;
  border-radius: var(--radius-pill);
  font-size: 12px;
  font-weight: 500;
  white-space: nowrap;
}

.status-indicator {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: var(--status-ok);
}

.count-pill {
  display: inline-flex;
  align-items: center;
  background: var(--bg-hover);
  color: var(--ink-secondary);
  padding: 4px 10px;
  border-radius: var(--radius-pill);
  font-size: 12px;
  font-weight: 500;
  white-space: nowrap;
}

.toolbar-right {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;
}

.version-pill {
  position: relative;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 30px;
  padding: 0 11px;
  border-radius: var(--radius-pill);
  border: 1px solid var(--border-hairline);
  background: var(--bg-surface);
  color: var(--ink-secondary);
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  transition: all 0.16s ease;
}

.version-pill:hover {
  border-color: var(--border-strong);
  color: var(--ink-primary);
}

.update-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: var(--accent-primary);
}

.apple-btn {
  height: 32px;
  padding: 0 13px;
  font-size: 13px;
}

.primary-btn {
  background: var(--accent-primary) !important;
  border-color: var(--accent-primary) !important;
  color: var(--accent-on-primary) !important;
}

.primary-btn:hover {
  background: var(--accent-primary-hover) !important;
  border-color: var(--accent-primary-hover) !important;
}

.apple-content {
  flex: 1;
  padding: 22px 24px;
  width: 100%;
  max-width: none;
  margin: 0;
}

/* 空状态 */
.empty-stage {
  display: flex;
  justify-content: center;
  align-items: center;
  padding: 56px 0;
}

.empty-card {
  background: var(--bg-surface);
  border-radius: var(--radius-lg);
  border: 1px solid var(--border-hairline);
  box-shadow: var(--shadow-card);
  max-width: 580px;
  width: 100%;
  padding: 40px 32px;
  text-align: center;
}

.empty-icon-wrap {
  width: 64px;
  height: 64px;
  border-radius: 16px;
  background: var(--accent-primary-soft);
  color: var(--accent-primary);
  display: flex;
  align-items: center;
  justify-content: center;
  margin: 0 auto 18px;
}

.empty-title {
  font-size: 20px;
  font-weight: 600;
  color: var(--ink-primary);
  margin-bottom: 10px;
}

.empty-desc {
  font-size: 13.5px;
  color: var(--ink-secondary);
  line-height: 1.65;
  margin-bottom: 24px;
}

.empty-actions {
  display: flex;
  justify-content: center;
  gap: 10px;
  margin-bottom: 24px;
}

.empty-note {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  background: var(--bg-subtle);
  border-radius: var(--radius-md);
  padding: 14px 16px;
  text-align: left;
  font-size: 13px;
}

.note-icon {
  color: var(--accent-primary);
  margin-top: 2px;
}

.note-title {
  font-weight: 600;
  color: var(--ink-primary);
  margin-bottom: 3px;
}

.note-desc {
  color: var(--ink-secondary);
  line-height: 1.55;
}

/* 大盘工具条与视图切换 */
.dashboard-toolbar {
  position: sticky;
  top: 52px;
  z-index: 40;
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
  margin-bottom: 14px;
  padding: 8px 12px;
  border-radius: var(--radius-md);
  background: var(--bg-toolbar);
  backdrop-filter: blur(16px) saturate(150%);
  -webkit-backdrop-filter: blur(16px) saturate(150%);
  border: 1px solid var(--border-hairline);
}

.toolbar-filters {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
  flex: 1;
}

.filter-chips {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

.chip-btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 30px;
  padding: 0 12px;
  border-radius: var(--radius-pill);
  border: 1px solid var(--border-hairline);
  background: var(--bg-surface);
  color: var(--ink-secondary);
  font-size: 12.5px;
  font-weight: 500;
  cursor: pointer;
  transition: all 0.15s ease;
}

.chip-btn:hover {
  border-color: var(--border-strong);
  color: var(--ink-primary);
}

.chip-btn.active {
  background: var(--chip-active-bg);
  border-color: var(--chip-active-border);
  color: var(--chip-active-text);
}

.mini-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
}

.mini-dot.ok {
  background: var(--status-ok);
}

.mini-dot.danger {
  background: var(--status-danger);
}

.search-input-wrap {
  width: 240px;
}

.segmented-control {
  display: inline-flex;
  align-items: center;
  background: var(--seg-track-bg);
  border: 1px solid var(--seg-track-border);
  border-radius: var(--radius-md);
  padding: 3px;
  gap: 2px;
}

.seg-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 5px;
  height: 26px;
  padding: 0 10px;
  border: 1px solid transparent;
  background: transparent;
  color: var(--ink-secondary);
  border-radius: 7px;
  font-size: 12px;
  font-weight: 500;
  line-height: 1.25;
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

.empty-filter-box {
  background: var(--bg-surface);
  border: 1px solid var(--border-hairline);
  border-radius: var(--radius-lg);
  padding: 40px 20px;
}

/* 列表模式 */
.surface-table-card {
  background: var(--bg-surface);
  border: 1px solid var(--border-hairline);
  border-radius: var(--radius-lg);
  box-shadow: var(--shadow-card);
  padding: 8px 12px;
  overflow: hidden;
}

.list-host-cell {
  display: flex;
  align-items: center;
  gap: 9px;
}

.list-host-info {
  display: flex;
  flex-direction: column;
}

.list-host-name {
  font-weight: 600;
  color: var(--ink-primary);
  font-size: 13.5px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.list-host-user {
  font-size: 11.5px;
  color: var(--ink-muted);
}

.inline-metric {
  display: flex;
  flex-direction: column;
  gap: 4px;
  font-size: 12px;
  font-weight: 600;
}

.mini-bar-track {
  height: 4px;
  border-radius: 999px;
  background: rgba(0, 0, 0, 0.08);
  overflow: hidden;
}

.mini-bar-fill {
  height: 100%;
  border-radius: 999px;
}

.text-muted-sm {
  color: var(--ink-muted);
  font-size: 12px;
}

.mono-val {
  font-family: var(--font-mono);
  font-size: 12px;
}

.table-actions {
  display: inline-flex;
  align-items: center;
  justify-content: flex-end;
  gap: 6px;
  white-space: nowrap;
  padding-right: 4px;
}

.table-actions :deep(.el-button + .el-button) {
  margin-left: 0 !important;
}

:deep(.clickable-host-row) {
  cursor: pointer;
}

.list-drag-handle {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 24px;
  height: 24px;
  border-radius: 6px;
  color: var(--ink-muted);
  cursor: grab;
  transition: color 0.14s ease, background-color 0.14s ease;
}

.list-drag-handle:hover {
  color: var(--ink-primary);
  background: var(--bg-subtle);
}

.list-drag-handle:active {
  cursor: grabbing;
}

:deep(.is-list-dragging) {
  opacity: 0.48;
}

:deep(.is-list-drag-over td) {
  box-shadow: inset 0 2px 0 var(--accent-primary) !important;
  background: var(--accent-primary-soft) !important;
}

/* 集群指挥舱模式 */
.cockpit-stage {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.cluster-kpi-strip {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  gap: 14px;
}

.kpi-card {
  background: var(--bg-surface);
  border: 1px solid var(--border-hairline);
  border-radius: var(--radius-lg);
  box-shadow: var(--shadow-card);
  padding: 15px 18px;
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.kpi-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
}

.kpi-label {
  font-size: 12px;
  color: var(--ink-secondary);
  font-weight: 500;
}

.kpi-icon {
  color: var(--ink-muted);
}

.kpi-value {
  font-size: 24px;
  line-height: 1.2;
  color: var(--ink-primary);
}

.kpi-value strong {
  font-weight: 700;
}

.kpi-sub {
  font-size: 13px;
  color: var(--ink-muted);
  margin-left: 4px;
  font-weight: 500;
}

.kpi-foot {
  font-size: 12px;
  color: var(--ink-muted);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.cockpit-split {
  display: grid;
  grid-template-columns: 300px 1fr;
  gap: 16px;
  align-items: start;
}

.cockpit-rail {
  background: var(--bg-surface);
  border: 1px solid var(--border-hairline);
  border-radius: var(--radius-lg);
  box-shadow: var(--shadow-card);
  overflow: hidden;
}

.rail-header {
  padding: 12px 14px;
  font-size: 12px;
  font-weight: 600;
  color: var(--ink-secondary);
  background: var(--bg-subtle);
  border-bottom: 1px solid var(--border-hairline);
}

.rail-list {
  display: flex;
  flex-direction: column;
  max-height: 560px;
  overflow-y: auto;
}

.rail-item {
  width: 100%;
  text-align: left;
  border: none;
  background: transparent;
  padding: 11px 14px;
  border-bottom: 1px solid var(--border-hairline);
  cursor: pointer;
  display: flex;
  flex-direction: column;
  gap: 5px;
  transition: background 0.14s ease;
}

.rail-item:last-child {
  border-bottom: none;
}

.rail-item:hover {
  background: var(--bg-hover);
}

.rail-item.active {
  background: var(--accent-primary-soft);
  box-shadow: inset 3px 0 0 var(--accent-primary);
}

.rail-item.is-dragging {
  opacity: 0.45;
}

.rail-item.is-drag-over {
  box-shadow: inset 0 2px 0 var(--accent-primary);
  background: var(--accent-primary-soft);
}

.rail-grip {
  opacity: 0.45;
  flex-shrink: 0;
}

.rail-item:hover .rail-grip {
  opacity: 1;
}

.rail-item-top {
  display: flex;
  align-items: center;
  gap: 8px;
}

.rail-name {
  flex: 1;
  font-size: 13.5px;
  font-weight: 600;
  color: var(--ink-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.rail-latency {
  font-size: 11px;
  color: var(--status-ok);
  font-weight: 500;
}

.rail-item-bottom {
  display: flex;
  justify-content: space-between;
  align-items: center;
  font-size: 11.5px;
  color: var(--ink-muted);
  padding-left: 16px;
}

.rail-mini-stats {
  color: var(--ink-secondary);
}

.cockpit-detail {
  background: var(--bg-surface);
  border: 1px solid var(--border-hairline);
  border-radius: var(--radius-lg);
  box-shadow: var(--shadow-card);
  padding: 20px 22px;
  display: flex;
  flex-direction: column;
  gap: 18px;
}

.cockpit-detail-header {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  gap: 14px;
  padding-bottom: 14px;
  border-bottom: 1px solid var(--border-hairline);
}

.cd-title-area {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.cd-title-row {
  display: flex;
  align-items: center;
  gap: 9px;
  flex-wrap: wrap;
}

.cd-title {
  font-size: 18px;
  font-weight: 600;
  color: var(--ink-primary);
}

.cd-meta-row {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
  font-size: 12px;
  color: var(--ink-secondary);
}

.cd-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;
}

.cockpit-metrics-grid {
  display: grid;
  grid-template-columns: repeat(2, 1fr);
  gap: 12px;
}

.cm-box {
  background: var(--bg-subtle);
  border-radius: var(--radius-md);
  padding: 12px 14px;
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.cm-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  font-size: 12.5px;
  color: var(--ink-secondary);
}

.cm-sub {
  font-size: 11.5px;
  color: var(--ink-muted);
}

.empty-hint-box {
  background: var(--bg-subtle);
  border-radius: var(--radius-md);
  padding: 22px;
  text-align: center;
  color: var(--ink-muted);
  font-size: 13px;
}

.quick-launch-section {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.ql-heading {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--ink-secondary);
}

.ql-grid {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 10px;
}

.ql-card {
  border: 1px solid var(--border-hairline);
  background: var(--bg-surface);
  border-radius: var(--radius-md);
  padding: 12px 14px;
  display: flex;
  align-items: center;
  gap: 11px;
  cursor: pointer;
  text-align: left;
  transition: all 0.15s ease;
}

.ql-card:hover {
  border-color: var(--accent-primary);
  background: var(--accent-primary-soft);
}

.ql-icon {
  width: 34px;
  height: 34px;
  border-radius: 9px;
  background: var(--bg-subtle);
  color: var(--accent-primary);
  display: flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
}

.ql-card:hover .ql-icon {
  background: var(--bg-surface);
}

.ql-body {
  flex: 1;
  min-width: 0;
}

.ql-title {
  font-size: 13px;
  font-weight: 600;
  color: var(--ink-primary);
  margin-bottom: 2px;
}

.ql-desc {
  font-size: 11.5px;
  color: var(--ink-muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ql-arrow {
  color: var(--ink-muted);
  flex-shrink: 0;
}

@media (max-width: 1180px) {
  .cluster-kpi-strip {
    grid-template-columns: repeat(2, 1fr);
  }
  .cockpit-split {
    grid-template-columns: 1fr;
  }
  .ql-grid {
    grid-template-columns: repeat(2, 1fr);
  }
}

/* 服务器卡片网格 */
.server-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(368px, 1fr));
  gap: 16px;
}

.server-card {
  background: var(--bg-surface);
  border-radius: var(--radius-lg);
  border: 1px solid var(--border-hairline);
  box-shadow: var(--shadow-card);
  padding: 18px;
  cursor: pointer;
  transition: border-color 0.16s ease, box-shadow 0.16s ease, transform 0.16s ease;
  display: flex;
  flex-direction: column;
}

.server-card:hover {
  transform: translateY(-2px);
  box-shadow: var(--shadow-hover);
  border-color: var(--border-strong);
}

.server-card.is-dragging {
  opacity: 0.45;
  transform: scale(0.985);
}

.server-card.is-drag-over {
  border-color: var(--accent-primary);
  box-shadow: 0 0 0 2px rgba(0, 113, 227, 0.22), var(--shadow-hover);
}

.drag-handle {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  color: var(--ink-muted);
  cursor: grab;
  opacity: 0.55;
  flex-shrink: 0;
  transition: opacity 0.14s ease, color 0.14s ease;
}

.server-card:hover .drag-handle,
.group-section-header:hover .drag-handle,
.drag-handle:hover {
  opacity: 1;
  color: var(--ink-primary);
}

.drag-handle:active {
  cursor: grabbing;
}

.card-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 10px;
  margin-bottom: 8px;
}

.header-left {
  display: flex;
  align-items: center;
  gap: 8px;
  flex: 1;
}

.status-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  flex-shrink: 0;
  background: var(--ink-muted);
}

.status-dot.online {
  background: var(--status-ok);
}

.status-dot.offline {
  background: var(--status-danger);
}

.status-dot.checking {
  background: var(--status-warn);
}

.server-name {
  font-size: 15.5px;
  font-weight: 600;
  color: var(--ink-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.host-pill {
  font-family: var(--font-mono);
  font-size: 12px;
  background: var(--bg-subtle);
  color: var(--ink-secondary);
  padding: 3px 9px;
  border-radius: var(--radius-pill);
  flex-shrink: 0;
}

.server-meta-row {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 14px;
  flex-wrap: wrap;
}

.meta-tag {
  font-size: 12px;
  color: var(--ink-secondary);
  display: inline-flex;
  align-items: center;
  gap: 4px;
}

.os-tag {
  background: var(--bg-subtle);
  padding: 2px 8px;
  border-radius: var(--radius-sm);
  font-weight: 500;
}

.latency-tag {
  color: var(--status-ok);
  font-weight: 500;
}

.offline-tag {
  color: var(--status-danger);
  font-weight: 500;
}

/* 去嵌套的轻底色指标分区 */
.metrics-section {
  background: var(--bg-subtle);
  border-radius: var(--radius-md);
  padding: 12px 14px;
  display: flex;
  flex-direction: column;
  gap: 11px;
  margin-bottom: 14px;
}

.metric-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  font-size: 12px;
  margin-bottom: 5px;
}

.metric-name {
  color: var(--ink-secondary);
  font-weight: 500;
}

.metric-val {
  font-weight: 600;
  font-size: 12.5px;
}

.sub-size {
  font-weight: 400;
  color: var(--ink-muted);
  font-size: 11.5px;
}

.progress-track {
  height: 5px;
  border-radius: 999px;
  background: rgba(0, 0, 0, 0.08);
  overflow: hidden;
}

.progress-bar {
  height: 100%;
  border-radius: 999px;
  transition: width 0.3s ease, background-color 0.3s ease;
}

.card-footer {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-top: auto;
  padding-top: 12px;
  border-top: 1px solid var(--border-hairline);
  gap: 8px;
}

.docker-capsule {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 12px;
  padding: 3px 10px;
  border-radius: var(--radius-pill);
  font-weight: 500;
}

.docker-active {
  background: var(--status-ok-bg);
  color: var(--status-ok);
}

.docker-idle {
  background: var(--bg-subtle);
  color: var(--ink-secondary);
}

.docker-none {
  background: var(--bg-subtle);
  color: var(--ink-muted);
}

.footer-actions {
  display: flex;
  align-items: center;
  gap: 6px;
}

.icon-btn {
  border-radius: 50% !important;
}

/* 全局隐私开关与分组归类样式 */
.privacy-pill {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 30px;
  padding: 0 11px;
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

.toolbar-mode-group {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.group-filter-bar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  margin-bottom: 14px;
  padding: 6px 12px;
  background: var(--bg-surface);
  border: 1px solid var(--border-hairline);
  border-radius: var(--radius-md);
}

@media (max-width: 1380px) {
  .apple-topbar {
    padding: 0 var(--topbar-padding-right, 16px) 0 var(--topbar-padding-left, 16px);
    gap: 8px;
  }
  .network-detail {
    display: none;
  }
}

@media (max-width: 1295px) {
  .count-pill {
    display: none;
  }
}

.gf-label {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 12px;
  font-weight: 600;
  color: var(--ink-secondary);
  margin-right: 4px;
}

.gf-chip {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 5px;
  border: 1px solid transparent;
  background: var(--bg-subtle);
  color: var(--ink-secondary);
  border-radius: var(--radius-pill);
  min-height: 26px;
  padding: 0 11px;
  font-size: 12px;
  font-weight: 500;
  line-height: 1.25;
  cursor: pointer;
  transition: all 0.14s ease;
}

.gf-chip-draggable {
  cursor: grab;
}

.gf-chip-draggable:active {
  cursor: grabbing;
}

.gf-chip-grip {
  opacity: 0.45;
  flex-shrink: 0;
  transition: opacity 0.14s ease;
}

.gf-chip:hover .gf-chip-grip {
  opacity: 1;
}

.gf-chip.is-chip-dragging {
  opacity: 0.45;
}

.gf-chip.is-chip-drag-over {
  border-color: var(--accent-primary);
  box-shadow: -2px 0 0 var(--accent-primary), 0 0 0 2px var(--accent-primary-soft);
}

.gf-chip:hover {
  color: var(--ink-primary);
  border-color: var(--border-hairline);
}

.gf-chip.active {
  background: var(--gf-active-bg);
  border-color: var(--gf-active-border);
  color: var(--gf-active-text);
  font-weight: 600;
}

.cards-workspace {
  display: flex;
  flex-direction: column;
  gap: 20px;
}

.group-section {
  display: flex;
  flex-direction: column;
  gap: 10px;
  border-radius: var(--radius-md);
  transition: opacity 0.14s ease;
}

.group-section.is-group-dragging {
  opacity: 0.55;
}

.group-section.is-group-drag-over .group-section-header {
  border-color: var(--accent-primary);
  box-shadow: 0 0 0 2px var(--accent-primary-soft);
}

.group-section-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 7px 12px;
  border-radius: var(--radius-md);
  background: var(--bg-surface);
  border: 1px solid var(--border-hairline);
  cursor: pointer;
  user-select: none;
  transition: border-color 0.14s ease;
}

.group-section-header:hover {
  border-color: var(--border-strong);
}

.group-section-header.is-group-dragging {
  opacity: 0.48;
}

.group-section-header.is-group-drag-over {
  border-color: var(--accent-primary);
  box-shadow: 0 0 0 2px rgba(0, 113, 227, 0.18);
}

.gsh-drag-hint {
  font-size: 11px;
  color: var(--ink-muted);
  opacity: 0;
  transition: opacity 0.14s ease;
}

.group-section-header:hover .gsh-drag-hint {
  opacity: 1;
}

.gsh-left {
  display: flex;
  align-items: center;
  gap: 8px;
}

.gsh-folder-icon {
  color: var(--accent-primary);
}

.gsh-title {
  font-size: 13.5px;
  font-weight: 600;
  color: var(--ink-primary);
}

.gsh-count {
  font-size: 11.5px;
  padding: 1px 8px;
  border-radius: var(--radius-pill);
  background: var(--bg-subtle);
  color: var(--ink-secondary);
  font-weight: 500;
}

.card-group-badge {
  display: inline-flex;
  align-items: center;
  font-size: 11px;
  font-weight: 600;
  padding: 1px 7px;
  border-radius: var(--radius-pill);
  background: var(--accent-primary-soft);
  color: var(--accent-primary);
}

.card-tag-badge {
  display: inline-flex;
  align-items: center;
  font-size: 11px;
  padding: 1px 6px;
  border-radius: var(--radius-sm);
  background: var(--bg-subtle);
  color: var(--ink-secondary);
}

.list-group-cell {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 4px;
}

.rail-group-title {
  display: flex;
  align-items: center;
  gap: 5px;
  padding: 7px 14px;
  font-size: 11.5px;
  font-weight: 600;
  color: var(--ink-secondary);
  background: var(--bg-subtle);
  border-bottom: 1px solid var(--border-hairline);
  cursor: grab;
  user-select: none;
  transition: background-color 0.14s ease, box-shadow 0.14s ease, opacity 0.14s ease;
}

.rail-group-title:active {
  cursor: grabbing;
}

.rail-group-grip {
  opacity: 0.45;
  flex-shrink: 0;
}

.rail-group-title:hover .rail-group-grip {
  opacity: 1;
}

.rail-group-title.is-group-dragging {
  opacity: 0.45;
}

.rail-group-title.is-group-drag-over {
  background: var(--accent-primary-soft);
  box-shadow: inset 0 2px 0 var(--accent-primary);
}

@media (max-width: 960px) {
  .apple-topbar {
    padding: 8px 16px;
    height: auto;
    flex-wrap: wrap;
  }
  .network-pill {
    display: none;
  }
  .apple-content {
    padding: 16px;
  }
  .server-grid {
    grid-template-columns: 1fr;
  }
}
</style>
