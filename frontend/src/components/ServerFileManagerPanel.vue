<template>
  <section class="panel-section file-panel-section">
    <div class="file-frozen-head">
      <div class="panel-header file-panel-header">
        <div>
          <h1 class="panel-title">服务器文件管理</h1>
          <p class="panel-subtitle">
            直接读取服务器任意目录，支持多目录工作区记忆、表头文件名与子目录搜索、上传下载、批量打包、重命名与权限分配
          </p>
        </div>
        <div class="view-controls">
          <DownloadDirControl />
          <el-button size="small" type="primary" class="apple-btn primary-btn" @click="openUploadModal">
            <AppIcon name="upload" :size="13" style="margin-right: 4px;" />
            上传文件
          </el-button>
          <el-button size="small" class="apple-btn" @click="openMkdirModal">
            + 新建文件夹
          </el-button>
          <el-button size="small" class="apple-btn" :loading="loading || searching" @click="handleRefreshAction">
            刷新
          </el-button>
        </div>
      </div>

      <!-- 多目录工作区标签页（带目录记忆） -->
      <div class="workspace-tabs-bar" role="tablist" aria-label="多目录工作区">
        <div class="workspace-tabs-scroll">
          <button
            v-for="tab in tabs"
            :key="tab.id"
            type="button"
            class="ws-tab"
            :class="{ active: tab.id === activeTabId }"
            :title="settingsStore.maskPath(tab.path)"
            @click="switchWorkspaceTab(tab.id)"
            @auxclick.middle="tabs.length > 1 && closeWorkspaceTab(tab.id)"
          >
            <AppIcon name="folder" :size="13" class="ws-tab-icon" />
            <span class="ws-tab-label">{{ formatTabTitle(tab.path) }}</span>
            <span
              v-if="tabs.length > 1"
              class="ws-tab-close"
              title="关闭此目录页签"
              @click.stop="closeWorkspaceTab(tab.id)"
            >
              ×
            </span>
          </button>
        </div>
        <button
          type="button"
          class="ws-tab-add"
          :disabled="tabs.length >= 10"
          title="新开一个独立的目录浏览标签页（最多 10 个）"
          @click="addWorkspaceTab(currentPath)"
        >
          + 新开目录
        </button>
      </div>

      <!-- 快捷目录书签栏（单行紧凑可横向滑动，确保底部文件区有充足展示高度） -->
      <div class="bookmark-bar">
        <span class="bookmark-label">快捷目录</span>
        <div class="bookmark-scroll">
          <button
            v-for="bm in quickBookmarks"
            :key="bm.path"
            type="button"
            class="bookmark-chip"
            :class="{ active: currentPath === bm.path }"
            @click="navigateTo(bm.path)"
          >
            <AppIcon name="folder" :size="12" />
            <span>{{ bm.label }}</span>
            <span class="bm-path mono-val">{{ settingsStore.maskPath(bm.path) }}</span>
          </button>
        </div>
      </div>

      <!-- 路径导航工具栏 -->
      <div class="path-toolbar">
        <el-button
          size="small"
          class="apple-btn"
          :disabled="currentPath === '/'"
          title="返回上一级目录"
          @click="goParent"
        >
          ↑ 上一级
        </el-button>

        <div class="path-jump-box">
          <el-input
            v-model="pathInput"
            size="small"
            placeholder="输入服务器绝对路径，按回车直达，例如 /data/app 或 /var/log"
            @keyup.enter="jumpToInputPath"
          >
            <template #prepend>路径</template>
            <template #append>
              <el-button @click="jumpToInputPath">前往</el-button>
            </template>
          </el-input>
        </div>

        <label class="hidden-toggle">
          <el-switch v-model="showHidden" size="small" @change="handleShowHiddenChange" />
          <span>显示隐藏文件</span>
        </label>
      </div>

      <!-- 面包屑导航 -->
      <div class="breadcrumb-bar">
        <button type="button" class="crumb-btn" :class="{ current: currentPath === '/' }" @click="navigateTo('/')">
          /
        </button>
        <template v-for="(seg, idx) in pathSegments" :key="idx">
          <span class="crumb-sep">/</span>
          <button
            type="button"
            class="crumb-btn"
            :class="{ current: idx === pathSegments.length - 1 }"
            @click="navigateTo('/' + pathSegments.slice(0, idx + 1).join('/'))"
          >
            {{ settingsStore.hideSensitive && idx >= 1 ? '•••' : seg }}
          </button>
        </template>
        <div class="breadcrumb-meta">
          <span v-if="remoteSearchResult" class="remote-search-pill">
            <AppIcon name="search" :size="11" />
            <span>
              {{ remoteSearchResult.recursive ? `含子目录搜索 (深${remoteSearchResult.maxDepth}层)` : '服务端全目录搜索' }}：
              <strong>{{ remoteSearchResult.query }}</strong>
              <template v-if="remoteSearchResult.truncated"> · 仅展示前 {{ remoteSearchResult.entries.length }} 项</template>
            </span>
            <button type="button" class="located-clear-btn" title="退出搜索返回当前目录" @click="clearFileSearch">×</button>
          </span>
          <span v-if="activeHighlightedEntry" class="located-file-pill">
            <AppIcon name="crosshair" :size="12" />
            <span class="located-label">已定位</span>
            <span class="mono-val located-file-name" :title="activeHighlightedEntry.name">{{ activeHighlightedEntry.name }}</span>
            <button type="button" class="located-clear-btn" title="取消定位高亮" @click="clearHighlight">×</button>
          </span>
          <span class="entry-count tabular-nums">
            共 {{ displayEntries.length }} 项{{ !remoteSearchResult && result?.truncated ? '（当前视图仅加载前 500 项，回车可服务端全量搜索）' : '' }}
          </span>
        </div>
      </div>

      <!-- 多选批量操作条 -->
      <transition name="batch-bar-fade">
        <div v-if="selectedEntries.length > 0" class="batch-action-bar">
          <div class="batch-info tabular-nums">
            <span class="batch-dot"></span>
            <span>已勾选 <strong>{{ selectedEntries.length }}</strong> 个文件 / 目录</span>
            <span v-if="hasCrossDirSelection" class="batch-cross-hint">（跨子目录选中项请先定位至目录或逐项操作）</span>
          </div>
          <div class="batch-actions">
            <el-button
              size="small"
              type="primary"
              class="apple-btn primary-btn"
              :loading="batchDownloading"
              :disabled="batchDeleting || hasCrossDirSelection"
              @click="handleBatchDownload"
            >
              <AppIcon name="download" :size="13" style="margin-right: 4px;" />
              {{ batchDownloadLabel }}
            </el-button>
            <el-tooltip :content="batchDeleteTooltip" placement="top">
              <span>
                <el-button
                  size="small"
                  type="danger"
                  plain
                  class="apple-btn"
                  :loading="batchDeleting"
                  :disabled="batchDownloading || hasCrossDirSelection || deletableSelectedEntries.length === 0"
                  @click="triggerBatchDoubleConfirmDelete"
                >
                  <AppIcon name="trash" :size="13" style="margin-right: 4px;" />
                  {{ batchDeleteLabel }}
                </el-button>
              </span>
            </el-tooltip>
            <el-button size="small" class="apple-btn" :disabled="batchDownloading || batchDeleting" @click="clearSelection">
              取消选择
            </el-button>
          </div>
        </div>
      </transition>
    </div>

    <!-- 目录内容表格（表头永久冻结，仅文件列表独立滚动） -->
    <div class="surface-box table-wrap file-table-container">
      <el-table
        ref="tableRef"
        :data="displayEntries"
        row-key="path"
        height="100%"
        :row-class-name="getEntryRowClass"
        v-loading="loading || searching"
        stripe
        style="width: 100%;"
        :empty-text="remoteSearchResult ? '服务端未搜索到匹配的文件或文件夹' : '该目录为空或无匹配的文件/文件夹'"
        @selection-change="handleSelectionChange"
      >
        <el-table-column type="selection" width="44" />

        <el-table-column prop="name" min-width="360" show-overflow-tooltip>
          <template #header>
            <div class="name-col-header" @click.stop>
              <button
                type="button"
                class="col-sort-btn"
                :class="{ active: sortField === 'name' }"
                title="按文件名称排序"
                @click="toggleSort('name')"
              >
                <span>文件名</span>
                <span class="sort-indicator">{{ getSortIndicator('name') }}</span>
              </button>

              <div class="header-search-inline">
                <div class="header-search-input-wrap">
                  <SearchHistoryInput
                    v-model="filterQuery"
                    history-key="server_files"
                    placeholder="搜索文件名（实时过滤，回车搜服务端）..."
                    @search="triggerServerFileSearch"
                    @select="handleSearchHistorySelect"
                  />
                </div>
                <button
                  type="button"
                  class="header-scope-btn"
                  :class="{ active: recursiveSearch }"
                  :title="recursiveSearch ? '已开启：按回车或点击搜索将递归查找子目录（最多 5 层）' : '点击开启递归搜索当前目录下的子目录'"
                  @click="toggleRecursiveSearch"
                >
                  含子目录
                </button>
                <button
                  type="button"
                  class="header-search-exec-btn"
                  :disabled="searching || !filterQuery.trim()"
                  title="在服务器执行全量文件名搜索（可突破 500 项限制与搜子目录）"
                  @click="triggerServerFileSearch()"
                >
                  <AppIcon name="search" :size="12" />
                  <span>{{ searching ? '搜中' : '搜服务端' }}</span>
                </button>
              </div>
            </div>
          </template>

          <template #default="{ row }">
            <div class="file-name-cell">
              <AppIcon
                :name="row.type === 'dir' ? 'folder' : (row.type === 'link' ? 'arrow-right' : 'document')"
                :size="14"
                class="entry-icon"
                :class="row.type"
              />
              <span
                class="mono-val file-title-text"
                :class="{ clickable: row.type === 'dir' || isPreviewable(row) }"
                :title="row.type === 'dir' ? '点击进入目录，Ctrl/Cmd+点击在新标签页打开' : row.path"
                @click="handleRowPrimaryClick(row, $event)"
              >
                {{ row.name }}
              </span>
              <button
                v-if="remoteSearchResult && getEntryRelDir(row)"
                type="button"
                class="rel-dir-chip mono-val"
                :title="`位于 ${settingsStore.maskPath(getEntryParentDir(row))}，点击进入并高亮定位`"
                @click.stop="locateSearchEntry(row)"
              >
                {{ settingsStore.maskPath(getEntryRelDir(row)) }}
              </button>
              <span v-if="isHighlightedRow(row)" class="target-file-badge">
                <AppIcon name="crosshair" :size="11" />
                <span>目标文件</span>
              </span>
              <span v-if="row.type === 'link' && row.linkTarget" class="link-target mono-val">
                -> {{ settingsStore.maskPath(row.linkTarget) }}
              </span>
            </div>
          </template>
        </el-table-column>

        <el-table-column prop="sizeHuman" width="118">
          <template #header>
            <button
              type="button"
              class="col-sort-btn"
              :class="{ active: sortField === 'size' }"
              title="按文件大小排序"
              @click="toggleSort('size')"
            >
              <span>大小</span>
              <span class="sort-indicator">{{ getSortIndicator('size') }}</span>
            </button>
          </template>
          <template #default="{ row }">
            <span class="tabular-nums metric-nowrap">{{ row.type === 'dir' ? '目录' : row.sizeHuman }}</span>
          </template>
        </el-table-column>

        <el-table-column prop="mode" width="180" show-overflow-tooltip>
          <template #header>
            <button
              type="button"
              class="col-sort-btn"
              :class="{ active: sortField === 'mode' }"
              title="按权限 / 属主排序"
              @click="toggleSort('mode')"
            >
              <span>权限 / 属主</span>
              <span class="sort-indicator">{{ getSortIndicator('mode') }}</span>
            </button>
          </template>
          <template #default="{ row }">
            <button
              type="button"
              class="perm-cell-btn mono-val"
              :disabled="!row.canDelete"
              :title="row.canDelete ? '点击分配权限 (chmod / chown)' : '系统保护：一级根目录不可直接修改权限'"
              @click="openChmodModal(row)"
            >
              <span>{{ row.mode }} · {{ row.owner }}</span>
            </button>
          </template>
        </el-table-column>

        <el-table-column prop="modTimeStr" width="176">
          <template #header>
            <button
              type="button"
              class="col-sort-btn"
              :class="{ active: sortField === 'modTime' }"
              title="按修改时间排序"
              @click="toggleSort('modTime')"
            >
              <span>修改时间</span>
              <span class="sort-indicator">{{ getSortIndicator('modTime') }}</span>
            </button>
          </template>
          <template #default="{ row }">
            <span class="tabular-nums metric-nowrap time-metric">{{ row.modTimeStr }}</span>
          </template>
        </el-table-column>

        <el-table-column label="操作" width="248" fixed="right" align="right">
          <template #default="{ row }">
            <div class="action-buttons">
              <template v-if="row.type === 'dir'">
                <el-button size="small" type="primary" plain @click="navigateTo(row.path)">
                  打开
                </el-button>
                <el-button
                  size="small"
                  type="primary"
                  plain
                  :loading="downloadingPath === row.path"
                  title="打包下载目录 (.zip)"
                  @click="handleDownloadDir(row)"
                >
                  下载
                </el-button>
              </template>
              <template v-else>
                <el-button v-if="isPreviewable(row)" size="small" plain @click="handlePreviewFile(row)">
                  预览
                </el-button>
                <el-button
                  size="small"
                  type="primary"
                  plain
                  :loading="downloadingPath === row.path"
                  @click="handleDownloadFile(row)"
                >
                  下载
                </el-button>
              </template>

              <el-dropdown trigger="click" @command="(cmd: string) => handleRowMoreCommand(cmd, row)">
                <el-button size="small" plain>
                  更多 ▾
                </el-button>
                <template #dropdown>
                  <el-dropdown-menu>
                    <el-dropdown-item v-if="remoteSearchResult" command="locate_dir">
                      进入所在目录并定位
                    </el-dropdown-item>
                    <el-dropdown-item v-if="row.type === 'dir'" command="open_tab">
                      在新标签页打开
                    </el-dropdown-item>
                    <el-dropdown-item command="rename" :disabled="!row.canDelete">
                      重命名
                    </el-dropdown-item>
                    <el-dropdown-item command="chmod" :disabled="!row.canDelete">
                      分配权限 / 属主
                    </el-dropdown-item>
                    <el-dropdown-item command="copy_path">
                      复制完整路径
                    </el-dropdown-item>
                    <el-dropdown-item command="delete" divided :disabled="!row.canDelete">
                      <span class="danger-menu-text">安全删除（双重确认）</span>
                    </el-dropdown-item>
                  </el-dropdown-menu>
                </template>
              </el-dropdown>
            </div>
          </template>
        </el-table-column>
      </el-table>
    </div>

    <!-- 上传文件弹窗 -->
    <el-dialog v-model="showUploadDialog" title="上传文件到服务器当前目录" width="560px" destroy-on-close>
      <div
        class="upload-dialog-body"
        @dragenter.prevent.stop="handleUploadDragEnter"
        @dragover.prevent.stop="handleUploadDragOver"
        @dragleave.prevent.stop="handleUploadDragLeave"
        @drop.prevent.stop="handleFileDrop"
      >
        <div class="upload-target-row">
          <span class="lbl">目标目录：</span>
          <span class="mono-val val">{{ settingsStore.maskPath(currentPath) }}</span>
        </div>

        <div
          class="upload-dropzone"
          :class="{ over: isDragOver }"
          @click="triggerFilePicker"
        >
          <input ref="fileInputRef" type="file" multiple class="hidden-file-input" @change="handleFileChosen" />
          <AppIcon name="upload" :size="28" class="drop-icon" />
          <div class="drop-title">点击选择文件，或将本地文件拖拽到此处</div>
          <div class="drop-sub">支持同时上传多个文件（通过 SSH 通道直接写入远端）</div>
        </div>

        <div v-if="uploadQueue.length > 0" class="upload-queue-list">
          <div v-for="(item, idx) in uploadQueue" :key="item.id" class="queue-item">
            <div class="q-left min-w-0-safe">
              <span class="mono-val q-name" :title="item.name">{{ item.name }}</span>
              <span class="q-size tabular-nums">{{ formatLocalBytes(item.size) }}</span>
            </div>
            <div class="q-right">
              <span v-if="item.status === 'pending'" class="pill-gray">待上传</span>
              <span v-else-if="item.status === 'uploading'" class="pill-warn">上传中...</span>
              <span v-else-if="item.status === 'done'" class="pill-ok">已完成</span>
              <span v-else class="pill-danger" :title="item.error">失败: {{ item.error }}</span>
              <el-button
                v-if="item.status !== 'uploading' && !uploading"
                link
                type="danger"
                size="small"
                @click="removeUploadItem(idx)"
              >
                移除
              </el-button>
            </div>
          </div>
        </div>

        <div class="upload-options-row">
          <el-checkbox v-model="uploadOverwrite">若远端存在同名文件则直接覆盖</el-checkbox>
        </div>
      </div>

      <template #footer>
        <span class="dialog-footer">
          <el-button class="apple-btn" :disabled="uploading" @click="showUploadDialog = false">关闭</el-button>
          <el-button
            type="primary"
            class="apple-btn primary-btn"
            :loading="uploading"
            :disabled="pendingUploadCount === 0"
            @click="executeUploadQueue"
          >
            开始上传 ({{ pendingUploadCount }})
          </el-button>
        </span>
      </template>
    </el-dialog>

    <!-- 新建文件夹弹窗（已移除冗余父目录行并修复标签折行） -->
    <el-dialog v-model="showMkdirDialog" title="新建文件夹" width="440px" destroy-on-close>
      <el-form label-width="102px" class="compact-modal-form" @submit.prevent>
        <el-form-item label="文件夹名称" required>
          <el-input
            v-model="newDirName"
            placeholder="例如 backup-2026"
            clearable
            autofocus
            @keyup.enter="executeMkdir"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <span class="dialog-footer">
          <el-button class="apple-btn" :disabled="creatingDir" @click="showMkdirDialog = false">取消</el-button>
          <el-button
            type="primary"
            class="apple-btn primary-btn"
            :loading="creatingDir"
            :disabled="!newDirName.trim()"
            @click="executeMkdir"
          >
            确认创建
          </el-button>
        </span>
      </template>
    </el-dialog>

    <!-- 重命名弹窗 -->
    <el-dialog v-model="showRenameDialog" title="重命名" width="440px" destroy-on-close>
      <el-form label-width="96px" class="compact-modal-form" @submit.prevent>
        <el-form-item label="原名称">
          <span class="mono-val font-muted">{{ renameTarget?.name }}</span>
        </el-form-item>
        <el-form-item label="新名称" required>
          <el-input
            v-model="renameNewName"
            placeholder="输入新的文件或文件夹名称"
            clearable
            @keyup.enter="executeRename"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <span class="dialog-footer">
          <el-button class="apple-btn" :disabled="renaming" @click="showRenameDialog = false">取消</el-button>
          <el-button
            type="primary"
            class="apple-btn primary-btn"
            :loading="renaming"
            :disabled="!renameNewName.trim() || renameNewName.trim() === renameTarget?.name"
            @click="executeRename"
          >
            确认重命名
          </el-button>
        </span>
      </template>
    </el-dialog>

    <!-- 权限分配弹窗 (chmod / chown) -->
    <el-dialog v-model="showChmodDialog" title="分配权限与属主 (chmod / chown)" width="520px" destroy-on-close>
      <div v-if="chmodTarget" class="chmod-dialog-body">
        <div class="chmod-target-banner">
          <span class="lbl">目标路径：</span>
          <span class="mono-val val">{{ settingsStore.maskPath(chmodTarget.path) }}</span>
        </div>

        <div class="perm-matrix">
          <div class="perm-matrix-head">
            <span>权限角色</span>
            <span>读取 (r=4)</span>
            <span>写入 (w=2)</span>
            <span>执行 (x=1)</span>
          </div>
          <div v-for="(roleLabel, idx) in ['所有者 (Owner)', '所属组 (Group)', '其他人 (Other)']" :key="roleLabel" class="perm-matrix-row">
            <span class="role-name">{{ roleLabel }}</span>
            <el-checkbox v-model="permBits[idx].r" @change="syncModeFromBits">r</el-checkbox>
            <el-checkbox v-model="permBits[idx].w" @change="syncModeFromBits">w</el-checkbox>
            <el-checkbox v-model="permBits[idx].x" @change="syncModeFromBits">x</el-checkbox>
          </div>
        </div>

        <el-form label-width="102px" class="compact-modal-form" @submit.prevent>
          <el-form-item label="八进制权限">
            <div class="mode-input-row">
              <el-input
                v-model="chmodModeInput"
                maxlength="4"
                style="width: 110px;"
                class="mono-val"
                @input="syncBitsFromMode"
              />
              <div class="preset-chips">
                <button type="button" class="preset-btn" @click="applyModePreset('755')">755</button>
                <button type="button" class="preset-btn" @click="applyModePreset('644')">644</button>
                <button type="button" class="preset-btn" @click="applyModePreset('600')">600</button>
                <button type="button" class="preset-btn" @click="applyModePreset('777')">777</button>
              </div>
            </div>
          </el-form-item>

          <el-form-item label="属主 : 属组">
            <el-input
              v-model="chmodOwnerInput"
              placeholder="例如 www:www 或 root:root（留空则不修改）"
              clearable
            />
          </el-form-item>

          <el-form-item v-if="chmodTarget.type === 'dir'" label="递归设置">
            <el-checkbox v-model="chmodRecursive">
              同时应用到该目录下的全部子目录与文件 (-R)
            </el-checkbox>
          </el-form-item>
        </el-form>
      </div>
      <template #footer>
        <span class="dialog-footer">
          <el-button class="apple-btn" :disabled="chmodSaving" @click="showChmodDialog = false">取消</el-button>
          <el-button
            type="primary"
            class="apple-btn primary-btn"
            :loading="chmodSaving"
            :disabled="!chmodModeInput.trim() && !chmodOwnerInput.trim()"
            @click="executeChmod"
          >
            应用权限
          </el-button>
        </span>
      </template>
    </el-dialog>

    <!-- 统一多格式大屏在线预览弹窗 -->
    <FilePreviewDialog
      v-model="showPreviewDialog"
      :file-name="previewItem?.name || ''"
      :file-ext="previewItem?.ext || ''"
      :size-human="previewItem?.sizeHuman || ''"
      :loading="previewLoading"
      :downloading="Boolean(previewItem && downloadingPath === previewItem.path)"
      :error="previewError"
      :blob-url="previewBlobUrl"
      :raw-text="previewText"
      :encoding="previewEncoding"
      :text-truncated="previewTruncated"
      :office-data="previewOfficeData"
      @download="previewItem && handleDownloadFile(previewItem)"
      @closed="cleanupPreview"
    />

    <!-- 删除双重确认弹窗 -->
    <ConfirmDialog
      v-model="showDeleteConfirm"
      :title="deleteTarget?.type === 'dir' ? '删除服务器目录（双重确认）' : '删除服务器文件（双重确认）'"
      :action-type="deleteTarget?.type === 'dir' ? 'delete_dir' : 'delete_file'"
      :target-name="deleteTarget?.name || ''"
      :confirm-keyword="deleteTarget?.name || ''"
      :is-dangerous="true"
      :require-double-confirm="true"
      :loading="deleting"
      :message="deleteTarget ? `完整路径: ${settingsStore.maskPath(deleteTarget.path)}` : ''"
      :extra-warning="deleteTarget?.type === 'dir'
        ? '警告：将递归删除该目录及其下全部子文件和子目录，删除后无法从回收站恢复！'
        : '警告：将永久删除该远端文件，删除后无法撤销！'"
      @confirm="executeConfirmedDelete"
    />

    <!-- 批量删除双重确认弹窗 -->
    <ConfirmDialog
      v-model="showBatchDeleteConfirm"
      title="批量删除服务器文件 / 目录（双重确认）"
      action-type="batch_delete_files"
      :target-name="batchDeleteTargetSummary"
      :confirm-keyword="batchDeleteConfirmKeyword"
      :is-dangerous="true"
      :require-double-confirm="true"
      :loading="batchDeleting"
      :message="batchDeleteDetailMessage"
      :extra-warning="batchDeleteExtraWarning"
      @confirm="executeConfirmedBatchDelete"
    />
  </section>
</template>

<script setup lang="ts">
import { ref, computed, watch, nextTick, onBeforeUnmount } from 'vue'
import { ElMessage } from 'element-plus'
import AppIcon from './AppIcon.vue'
import SearchHistoryInput from './SearchHistoryInput.vue'
import ConfirmDialog from './ConfirmDialog.vue'
import DownloadDirControl from './DownloadDirControl.vue'
import FilePreviewDialog from './FilePreviewDialog.vue'
import { useSettingsStore } from '../store/settings'
import { parseSearchTerms, matchesAnyTerm } from '../utils/searchMatcher'
import { downloadServerFile, downloadBatchServerFiles } from '../utils/localDownload'
import { isPreviewableExtension, loadPreviewPayload } from '../utils/previewFormatter'
import {
  UploadQueueEntry,
  createFileQueueEntries,
  extractDroppedFiles,
  formatLocalBytes,
  hasFileDragPayload,
  openLocalFilePicker,
  releaseUploadQueueResources,
  splitNativeDroppedItems,
  subscribeNativeFileDrop,
  uploadQueueEntry
} from '../utils/localUpload'
import type { OfficePreviewResult } from '../api'
import {
  AttachmentPath,
  ServerFileEntry,
  ServerFileListResult,
  ServerFileSearchResult,
  listServerFiles,
  searchServerFiles,
  fetchServerFileBlob,
  createServerDir,
  renameServerPath,
  chmodServerPath,
  deleteServerPath,
  batchDeleteServerPaths
} from '../api'

type FileSortField = 'name' | 'size' | 'modTime' | 'mode'
type FileSortOrder = 'asc' | 'desc'

interface FileWorkspaceTab {
  id: string
  path: string
  pathInput: string
  showHidden: boolean
  filterQuery: string
  recursiveSearch: boolean
  sortField: FileSortField
  sortOrder: FileSortOrder
  highlightPath?: string
  result: ServerFileListResult | null
  searchResult: ServerFileSearchResult | null
  searching: boolean
  loading: boolean
}

const props = defineProps<{
  serverId: string
  attachmentPaths?: AttachmentPath[]
  backupPaths?: string[]
}>()

const settingsStore = useSettingsStore()

let tabSeq = 1
const makeTab = (path = '/', showHidden = false, id?: string): FileWorkspaceTab => ({
  id: id || `ws-${Date.now()}-${tabSeq++}`,
  path,
  pathInput: path,
  showHidden,
  filterQuery: '',
  recursiveSearch: false,
  sortField: 'name',
  sortOrder: 'asc',
  result: null,
  searchResult: null,
  searching: false,
  loading: false
})

const tabs = ref<FileWorkspaceTab[]>([makeTab('/')])
const activeTabId = ref(tabs.value[0].id)

const activeTab = computed<FileWorkspaceTab>(() => {
  return tabs.value.find(t => t.id === activeTabId.value) || tabs.value[0]
})

const currentPath = computed({
  get: () => activeTab.value.path,
  set: (v: string) => {
    activeTab.value.path = v
  }
})
const pathInput = computed({
  get: () => activeTab.value.pathInput,
  set: (v: string) => {
    activeTab.value.pathInput = v
  }
})
const showHidden = computed({
  get: () => activeTab.value.showHidden,
  set: (v: boolean) => {
    activeTab.value.showHidden = v
  }
})
const filterQuery = computed({
  get: () => activeTab.value.filterQuery,
  set: (v: string) => {
    activeTab.value.filterQuery = v
    if (!v.trim() && activeTab.value.searchResult) {
      activeTab.value.searchResult = null
    }
  }
})
const recursiveSearch = computed({
  get: () => activeTab.value.recursiveSearch,
  set: (v: boolean) => {
    activeTab.value.recursiveSearch = v
  }
})
const sortField = computed(() => activeTab.value.sortField)
const sortOrder = computed(() => activeTab.value.sortOrder)
const loading = computed(() => activeTab.value.loading)
const searching = computed(() => activeTab.value.searching)
const result = computed(() => activeTab.value.result)
const remoteSearchResult = computed(() => activeTab.value.searchResult)

const tableRef = ref<any>(null)
const selectedEntries = ref<ServerFileEntry[]>([])
const downloadingPath = ref('')
const batchDownloading = ref(false)

const getEntryParentDir = (entry: ServerFileEntry): string => {
  const clean = (entry.path || '').replace(/\/+$/, '')
  const idx = clean.lastIndexOf('/')
  if (idx <= 0) return '/'
  return clean.slice(0, idx)
}

const getEntryRelDir = (entry: ServerFileEntry): string => {
  const rel = (entry.relPath || '').trim()
  if (!rel || !rel.includes('/')) return ''
  const idx = rel.lastIndexOf('/')
  return idx > 0 ? rel.slice(0, idx) : ''
}

const hasCrossDirSelection = computed(() => {
  if (!remoteSearchResult.value || selectedEntries.value.length === 0) return false
  const base = currentPath.value === '/' ? '/' : currentPath.value.replace(/\/+$/, '')
  return selectedEntries.value.some(entry => getEntryParentDir(entry) !== base)
})

const isSinglePlainFileSelected = computed(
  () => selectedEntries.value.length === 1 && selectedEntries.value[0].type === 'file'
)
const batchDownloadLabel = computed(() =>
  isSinglePlainFileSelected.value ? '下载文件' : '打包下载 (.zip)'
)

const deletableSelectedEntries = computed(() =>
  selectedEntries.value.filter(entry => entry.canDelete)
)
const batchDeleteLabel = computed(() => {
  const count = deletableSelectedEntries.value.length > 0
    ? deletableSelectedEntries.value.length
    : selectedEntries.value.length
  return count > 1 ? `批量删除 (${count} 项)` : '安全删除'
})
const batchDeleteTooltip = computed(() => {
  if (deletableSelectedEntries.value.length === 0) {
    return '系统安全保护：根目录或一级顶层目录禁止直接删除'
  }
  return '批量安全删除所选文件 / 目录（需输入口令并双重确认）'
})

// 上传
const showUploadDialog = ref(false)
const fileInputRef = ref<HTMLInputElement | null>(null)
const isDragOver = ref(false)
const uploadOverwrite = ref(false)
const uploading = ref(false)
const pickingFiles = ref(false)
const uploadQueue = ref<UploadQueueEntry[]>([])
const pendingUploadCount = computed(() => uploadQueue.value.filter(i => i.status !== 'done').length)
let uploadDragDepth = 0
let unsubscribeUploadNativeDrop: (() => void) | null = null

// 新建文件夹
const showMkdirDialog = ref(false)
const newDirName = ref('')
const creatingDir = ref(false)

// 重命名
const showRenameDialog = ref(false)
const renameTarget = ref<ServerFileEntry | null>(null)
const renameNewName = ref('')
const renaming = ref(false)

// 权限分配
const showChmodDialog = ref(false)
const chmodTarget = ref<ServerFileEntry | null>(null)
const chmodModeInput = ref('755')
const chmodOwnerInput = ref('')
const chmodRecursive = ref(false)
const chmodSaving = ref(false)
const permBits = ref([
  { r: true, w: true, x: true },
  { r: true, w: false, x: true },
  { r: true, w: false, x: true }
])

// 预览
const showPreviewDialog = ref(false)
const previewLoading = ref(false)
const previewError = ref('')
const previewItem = ref<ServerFileEntry | null>(null)
const previewBlobUrl = ref('')
const previewText = ref('')
const previewEncoding = ref('')
const previewTruncated = ref(false)
const previewOfficeData = ref<OfficePreviewResult | null>(null)

// 双重确认删除
const showDeleteConfirm = ref(false)
const deleting = ref(false)
const deleteTarget = ref<ServerFileEntry | null>(null)

// 批量双重确认删除
const showBatchDeleteConfirm = ref(false)
const batchDeleting = ref(false)
const batchDeleteTargets = ref<ServerFileEntry[]>([])
const batchDeleteBaseDir = ref('')

const storageKeyForServer = (serverId: string) => `monitor_file_workspaces_v1:${serverId}`

const saveWorkspacesToStorage = () => {
  if (!props.serverId) return
  try {
    const payload = {
      activeTabId: activeTabId.value,
      tabs: tabs.value.map(t => ({
        id: t.id,
        path: t.path,
        showHidden: t.showHidden
      }))
    }
    localStorage.setItem(storageKeyForServer(props.serverId), JSON.stringify(payload))
  } catch {
    // 忽略浏览器存储配额异常
  }
}

const restoreWorkspacesFromStorage = (serverId: string) => {
  try {
    const raw = localStorage.getItem(storageKeyForServer(serverId))
    if (raw) {
      const parsed = JSON.parse(raw)
      if (Array.isArray(parsed?.tabs) && parsed.tabs.length > 0) {
        const restored = parsed.tabs
          .slice(0, 10)
          .map((item: any) => {
            const p = typeof item?.path === 'string' && item.path.startsWith('/') ? item.path : '/'
            return makeTab(p, Boolean(item?.showHidden), typeof item?.id === 'string' ? item.id : undefined)
          })
        if (restored.length > 0) {
          tabs.value = restored
          const hit = restored.find((t: FileWorkspaceTab) => t.id === parsed.activeTabId)
          activeTabId.value = hit ? hit.id : restored[0].id
          return
        }
      }
    }
  } catch {
    // 解析失败回落根目录
  }
  const initial = makeTab('/')
  tabs.value = [initial]
  activeTabId.value = initial.id
}

const formatTabTitle = (p: string) => {
  if (!p || p === '/') return '根目录 /'
  if (settingsStore.hideSensitive) {
    const segs = p.split('/').filter(Boolean)
    return segs.length > 1 ? `•••/${segs[segs.length - 1]}` : segs[0] || '/'
  }
  const segs = p.split('/').filter(Boolean)
  return segs[segs.length - 1] || '/'
}

const quickBookmarks = computed(() => {
  const seen = new Set<string>()
  const list: Array<{ label: string; path: string }> = []
  const add = (label: string, rawPath: string) => {
    const clean = rawPath === '/' ? '/' : rawPath.trim().replace(/\/+$/, '')
    if (!clean || !clean.startsWith('/') || seen.has(clean)) return
    seen.add(clean)
    list.push({ label, path: clean })
  }

  add('根目录', '/')
  add('挂载盘', '/mnt')
  add('宝塔目录', '/www/server')
  for (const ap of props.attachmentPaths || []) {
    if (ap.path) add(ap.name || '附件目录', ap.path)
  }
  for (const bp of props.backupPaths || []) {
    if (bp) add('备份目录', bp)
  }
  add('应用目录', '/opt')
  add('数据盘', '/data')
  add('Nginx配置', '/etc/nginx')
  add('系统日志', '/var/log')
  return list
})

const pathSegments = computed(() => {
  return currentPath.value.split('/').filter(Boolean)
})

const filteredEntries = computed(() => {
  if (remoteSearchResult.value) {
    const entries = remoteSearchResult.value.entries || []
    const terms = parseSearchTerms(filterQuery.value)
    if (terms.length === 0) return entries
    return entries.filter(e => matchesAnyTerm([e.name, e.relPath || '', e.owner, e.linkTarget], terms))
  }
  const entries = result.value?.entries || []
  const terms = parseSearchTerms(filterQuery.value)
  if (terms.length === 0) return entries
  return entries.filter(e => matchesAnyTerm([e.name, e.owner, e.linkTarget], terms))
})

const entryTypeRank = (t: string) => (t === 'dir' ? 0 : t === 'link' ? 1 : 2)

const displayEntries = computed(() => {
  const list = [...filteredEntries.value]
  const field = sortField.value
  const dir = sortOrder.value === 'asc' ? 1 : -1

  list.sort((a, b) => {
    const ra = entryTypeRank(a.type)
    const rb = entryTypeRank(b.type)
    if (ra !== rb) return ra - rb

    let cmp = 0
    if (field === 'size') {
      cmp = (a.sizeBytes || 0) - (b.sizeBytes || 0)
    } else if (field === 'modTime') {
      cmp = (a.modTimeStr || '').localeCompare(b.modTimeStr || '')
    } else if (field === 'mode') {
      cmp = `${a.mode} ${a.owner}`.localeCompare(`${b.mode} ${b.owner}`)
    } else {
      cmp = a.name.localeCompare(b.name, undefined, { numeric: true, sensitivity: 'base' })
    }
    if (cmp !== 0) return cmp * dir
    return a.path.localeCompare(b.path)
  })
  return list
})

const toggleSort = (field: FileSortField) => {
  if (activeTab.value.sortField === field) {
    activeTab.value.sortOrder = activeTab.value.sortOrder === 'asc' ? 'desc' : 'asc'
  } else {
    activeTab.value.sortField = field
    activeTab.value.sortOrder = field === 'modTime' || field === 'size' ? 'desc' : 'asc'
  }
}

const getSortIndicator = (field: FileSortField) => {
  if (sortField.value !== field) return '↕'
  return sortOrder.value === 'asc' ? '↑' : '↓'
}

const triggerServerFileSearch = async (overrideQuery?: string) => {
  if (!props.serverId) return
  const tab = activeTab.value
  const q = (typeof overrideQuery === 'string' ? overrideQuery : tab.filterQuery).trim()
  if (!q) {
    tab.searchResult = null
    return
  }
  tab.searching = true
  clearSelection()
  try {
    const res: any = await searchServerFiles(props.serverId, {
      path: tab.path,
      query: q,
      recursive: tab.recursiveSearch,
      showHidden: tab.showHidden,
      maxDepth: 5,
      limit: 300
    })
    tab.searchResult = res.data || null
    if (tab.searchResult && tab.searchResult.entries.length === 0) {
      ElMessage.info(
        tab.recursiveSearch
          ? `在 ${tab.path} 及其子目录中未搜到匹配「${q}」的文件`
          : `当前目录中未搜到匹配「${q}」的文件，可尝试开启「含子目录」重新搜索`
      )
    }
  } catch (err: any) {
    ElMessage.error(`搜索服务器文件失败: ${err.message}`)
  } finally {
    tab.searching = false
  }
}

const handleSearchHistorySelect = (val: string) => {
  filterQuery.value = val
  if (remoteSearchResult.value || recursiveSearch.value) {
    triggerServerFileSearch(val)
  }
}

const toggleRecursiveSearch = () => {
  recursiveSearch.value = !recursiveSearch.value
  if (filterQuery.value.trim()) {
    triggerServerFileSearch()
  }
}

const clearFileSearch = () => {
  activeTab.value.filterQuery = ''
  activeTab.value.searchResult = null
  clearSelection()
}

const locateSearchEntry = async (row: ServerFileEntry) => {
  const parentDir = getEntryParentDir(row)
  activeTab.value.searchResult = null
  activeTab.value.filterQuery = ''
  activeTab.value.path = parentDir
  activeTab.value.pathInput = parentDir
  activeTab.value.highlightPath = row.path
  clearSelection()
  saveWorkspacesToStorage()
  await fetchDirForTab(activeTab.value)
}

const handleRefreshAction = async () => {
  if (remoteSearchResult.value && filterQuery.value.trim()) {
    await triggerServerFileSearch()
  } else {
    await fetchDir()
  }
}

const isPreviewable = (item: ServerFileEntry) => {
  if (item.type !== 'file') return false
  return isPreviewableExtension(item.name, item.ext)
}

const clearSelection = () => {
  selectedEntries.value = []
  tableRef.value?.clearSelection?.()
}

const handleSelectionChange = (rows: ServerFileEntry[]) => {
  selectedEntries.value = rows || []
}

const activeHighlightedEntry = computed<ServerFileEntry | null>(() => {
  const hp = activeTab.value.highlightPath
  if (!hp) return null
  return displayEntries.value.find(e => e.path === hp) || null
})

const isHighlightedRow = (row: ServerFileEntry) => {
  const hp = activeTab.value.highlightPath
  return Boolean(hp && row.path === hp)
}

const getEntryRowClass = ({ row }: { row: ServerFileEntry }) => {
  return isHighlightedRow(row) ? 'target-highlight-row' : ''
}

const clearHighlight = () => {
  activeTab.value.highlightPath = undefined
}

let highlightScrollTimer: number | null = null

const scrollToHighlightedRowIfNeeded = async (tab: FileWorkspaceTab) => {
  if (!tab.highlightPath || tab.id !== activeTabId.value) return
  const hit = (tab.result?.entries || []).find(e => e.path === tab.highlightPath)
  if (!hit) return
  await nextTick()
  if (tableRef.value?.clearSelection && tableRef.value?.toggleRowSelection) {
    tableRef.value.clearSelection()
    tableRef.value.toggleRowSelection(hit, true)
  }
  const scrollNow = () => {
    if (tab.id !== activeTabId.value || !tab.highlightPath) return
    const el = tableRef.value?.$el?.querySelector?.('.target-highlight-row') as HTMLElement | null
    if (el && typeof el.scrollIntoView === 'function') {
      el.scrollIntoView({ block: 'center', behavior: 'smooth' })
    }
  }
  await nextTick()
  if (typeof requestAnimationFrame === 'function') {
    requestAnimationFrame(() => scrollNow())
  } else {
    scrollNow()
  }
  if (highlightScrollTimer !== null) {
    window.clearTimeout(highlightScrollTimer)
  }
  // 弹窗关闭动画约 300ms 结束后再次兜底居中滚动，避免 body overflow 锁定期失效
  highlightScrollTimer = window.setTimeout(() => {
    highlightScrollTimer = null
    scrollNow()
  }, 340)
}

const fetchDirForTab = async (tab: FileWorkspaceTab) => {
  if (!props.serverId) return
  const reactiveTab = tabs.value.find(t => t.id === tab.id) || tab
  reactiveTab.loading = true
  try {
    const res: any = await listServerFiles(props.serverId, {
      path: reactiveTab.path,
      showHidden: reactiveTab.showHidden,
      limit: 500
    })
    reactiveTab.result = res.data || null
    if (res.data?.path) {
      reactiveTab.path = res.data.path
      reactiveTab.pathInput = res.data.path
    }
    saveWorkspacesToStorage()
    await scrollToHighlightedRowIfNeeded(reactiveTab)
  } catch (err: any) {
    ElMessage.error(`读取目录失败: ${err.message}`)
  } finally {
    reactiveTab.loading = false
  }
}

const fetchDir = async () => {
  clearSelection()
  await fetchDirForTab(activeTab.value)
}

const switchWorkspaceTab = async (tabId: string) => {
  const target = tabs.value.find(t => t.id === tabId)
  if (!target) return
  activeTabId.value = target.id
  clearSelection()
  saveWorkspacesToStorage()
  if (!target.result && !target.loading) {
    await fetchDirForTab(target)
  } else {
    await scrollToHighlightedRowIfNeeded(target)
  }
}

const addWorkspaceTab = async (startPath = '/', highlightFilePath?: string) => {
  if (tabs.value.length >= 10) {
    ElMessage.warning('最多同时开启 10 个目录标签页')
    return
  }
  const newTab = makeTab(startPath || '/', activeTab.value.showHidden)
  newTab.highlightPath = highlightFilePath
  tabs.value.push(newTab)
  activeTabId.value = newTab.id
  const reactiveTab = tabs.value.find(t => t.id === newTab.id) || activeTab.value
  clearSelection()
  saveWorkspacesToStorage()
  await fetchDirForTab(reactiveTab)
}

const closeWorkspaceTab = async (tabId: string) => {
  if (tabs.value.length <= 1) return
  const idx = tabs.value.findIndex(t => t.id === tabId)
  if (idx === -1) return
  const closingActive = activeTabId.value === tabId
  tabs.value.splice(idx, 1)
  if (closingActive) {
    const nextTab = tabs.value[Math.min(idx, tabs.value.length - 1)]
    activeTabId.value = nextTab.id
    clearSelection()
    if (!nextTab.result && !nextTab.loading) {
      await fetchDirForTab(nextTab)
    }
  }
  saveWorkspacesToStorage()
}

const navigateTo = (target: string) => {
  const clean = target.trim() || '/'
  const normalized = clean === '/' ? '/' : clean.replace(/\/+$/, '')
  activeTab.value.path = normalized
  activeTab.value.pathInput = normalized
  activeTab.value.filterQuery = ''
  activeTab.value.searchResult = null
  activeTab.value.highlightPath = undefined
  saveWorkspacesToStorage()
  fetchDir()
}

const handleShowHiddenChange = () => {
  saveWorkspacesToStorage()
  if (remoteSearchResult.value && filterQuery.value.trim()) {
    triggerServerFileSearch()
  } else {
    fetchDir()
  }
}

const goParent = () => {
  if (result.value?.parentPath) {
    navigateTo(result.value.parentPath)
  } else {
    navigateTo('/')
  }
}

const jumpToInputPath = () => {
  const raw = pathInput.value.trim()
  if (!raw.startsWith('/')) {
    ElMessage.warning('请输入以 / 开头的绝对路径')
    return
  }
  navigateTo(raw)
}

const handleRowPrimaryClick = (row: ServerFileEntry, ev?: MouseEvent) => {
  if (row.type === 'dir') {
    if (ev && (ev.metaKey || ev.ctrlKey)) {
      addWorkspaceTab(row.path)
      return
    }
    navigateTo(row.path)
  } else if (isPreviewable(row)) {
    handlePreviewFile(row)
  }
}

const copyFullPath = async (row: ServerFileEntry) => {
  const txt = settingsStore.hideSensitive ? row.name : row.path
  try {
    await navigator.clipboard.writeText(txt)
    ElMessage.success('已复制路径')
  } catch {
    ElMessage.warning('复制失败')
  }
}

const handleDownloadFile = async (row: ServerFileEntry) => {
  if (!props.serverId) return
  downloadingPath.value = row.path
  try {
    await downloadServerFile(props.serverId, row.path, row.name)
  } catch (err: any) {
    ElMessage.error(`下载失败: ${err.message}`)
  } finally {
    downloadingPath.value = ''
  }
}

const handleDownloadDir = async (row: ServerFileEntry) => {
  if (!props.serverId) return
  downloadingPath.value = row.path
  try {
    await downloadBatchServerFiles(props.serverId, currentPath.value, [row.name], `${row.name}.zip`)
  } catch (err: any) {
    ElMessage.error(`打包下载目录失败: ${err.message}`)
  } finally {
    downloadingPath.value = ''
  }
}

const handleBatchDownload = async () => {
  if (!props.serverId || selectedEntries.value.length === 0 || batchDownloading.value) return
  batchDownloading.value = true
  try {
    if (isSinglePlainFileSelected.value) {
      const entry = selectedEntries.value[0]
      await downloadServerFile(props.serverId, entry.path, entry.name)
      return
    }
    const names = selectedEntries.value.map(e => e.name)
    const suggestedName = selectedEntries.value.length === 1 ? `${selectedEntries.value[0].name}.zip` : undefined
    await downloadBatchServerFiles(props.serverId, currentPath.value, names, suggestedName)
  } catch (err: any) {
    ElMessage.error(`批量下载失败: ${err.message}`)
  } finally {
    batchDownloading.value = false
  }
}

const cleanupPreview = () => {
  if (previewBlobUrl.value) {
    URL.revokeObjectURL(previewBlobUrl.value)
    previewBlobUrl.value = ''
  }
  previewText.value = ''
  previewEncoding.value = ''
  previewTruncated.value = false
  previewOfficeData.value = null
  previewError.value = ''
}

const handlePreviewFile = async (row: ServerFileEntry) => {
  if (row.sizeBytes > 15 * 1024 * 1024) {
    ElMessage.warning('文件超过 15MB，建议直接下载到本地查看')
    return
  }
  cleanupPreview()
  previewItem.value = row
  showPreviewDialog.value = true
  previewLoading.value = true
  try {
    const { blob } = await fetchServerFileBlob(props.serverId, row.path, true)
    const loaded = await loadPreviewPayload(row.name, row.ext, blob)
    previewBlobUrl.value = loaded.blobUrl
    previewText.value = loaded.rawText
    previewEncoding.value = loaded.encoding
    previewTruncated.value = loaded.textTruncated
    previewOfficeData.value = loaded.officeData
  } catch (err: any) {
    previewError.value = err.message || '预览失败'
  } finally {
    previewLoading.value = false
  }
}

// 上传交互
const warnSkippedDirs = (skippedDirs: string[]) => {
  if (skippedDirs.length === 0) return
  const preview = skippedDirs.slice(0, 3).join('、')
  const suffix = skippedDirs.length > 3 ? ` 等 ${skippedDirs.length} 项` : ''
  ElMessage.warning(`暂不支持直接拖拽文件夹，已跳过：${preview}${suffix}（请拖拽文件或打包后上传）`)
}

const cleanupUploadDropState = () => {
  uploadDragDepth = 0
  isDragOver.value = false
  if (unsubscribeUploadNativeDrop) {
    unsubscribeUploadNativeDrop()
    unsubscribeUploadNativeDrop = null
  }
}

const resetUploadQueue = () => {
  if (uploadQueue.value.length > 0) {
    releaseUploadQueueResources(uploadQueue.value)
    uploadQueue.value = []
  }
}

const openUploadModal = () => {
  resetUploadQueue()
  uploadOverwrite.value = false
  uploadDragDepth = 0
  isDragOver.value = false
  showUploadDialog.value = true
}

const removeUploadItem = (idx: number) => {
  const [removed] = uploadQueue.value.splice(idx, 1)
  if (removed) {
    releaseUploadQueueResources([removed])
  }
}

const triggerFilePicker = async () => {
  if (uploading.value || pickingFiles.value) return
  pickingFiles.value = true
  try {
    const res = await openLocalFilePicker(fileInputRef.value, {
      multiple: true,
      prompt: '选择要上传到服务器的本地文件'
    })
    if (res.usedNativePicker && !res.cancelled && res.entries.length > 0) {
      uploadQueue.value.push(...res.entries)
    }
  } finally {
    pickingFiles.value = false
  }
}

const enqueueFiles = (files: File[]) => {
  if (!files || files.length === 0) return
  uploadQueue.value.push(...createFileQueueEntries(files))
}

const handleFileChosen = (e: Event) => {
  const input = e.target as HTMLInputElement
  if (input.files && input.files.length > 0) {
    enqueueFiles(Array.from(input.files))
  }
  input.value = ''
}

const handleUploadDragEnter = (e: DragEvent) => {
  if (!hasFileDragPayload(e.dataTransfer)) return
  uploadDragDepth++
  isDragOver.value = true
}

const handleUploadDragOver = (e: DragEvent) => {
  if (!hasFileDragPayload(e.dataTransfer)) return
  if (e.dataTransfer) {
    e.dataTransfer.dropEffect = 'copy'
  }
  isDragOver.value = true
}

const handleUploadDragLeave = () => {
  uploadDragDepth = Math.max(0, uploadDragDepth - 1)
  if (uploadDragDepth === 0) {
    isDragOver.value = false
  }
}

const handleFileDrop = (e: DragEvent) => {
  uploadDragDepth = 0
  isDragOver.value = false
  if (uploading.value) return
  const { files, skippedDirs } = extractDroppedFiles(e.dataTransfer)
  warnSkippedDirs(skippedDirs)
  enqueueFiles(files)
}

watch(showUploadDialog, (visible) => {
  if (visible) {
    cleanupUploadDropState()
    unsubscribeUploadNativeDrop = subscribeNativeFileDrop({
      onDragState: (state) => {
        if (state === 'enter') {
          isDragOver.value = true
        } else {
          uploadDragDepth = 0
          isDragOver.value = false
        }
      },
      onDrop: (items) => {
        uploadDragDepth = 0
        isDragOver.value = false
        if (uploading.value) return
        const { entries, skippedDirs } = splitNativeDroppedItems(items)
        warnSkippedDirs(skippedDirs)
        if (entries.length > 0) {
          uploadQueue.value.push(...entries)
        }
      }
    })
  } else {
    cleanupUploadDropState()
    resetUploadQueue()
  }
})

const executeUploadQueue = async () => {
  if (uploading.value) return
  uploading.value = true
  let successCount = 0
  for (const item of uploadQueue.value) {
    if (item.status === 'done') continue
    item.status = 'uploading'
    item.error = ''
    try {
      await uploadQueueEntry(props.serverId, currentPath.value, item, uploadOverwrite.value)
      item.status = 'done'
      successCount++
    } catch (err: any) {
      item.status = 'error'
      item.error = err.message
    }
  }
  uploading.value = false
  if (successCount > 0) {
    ElMessage.success(`成功上传 ${successCount} 个文件`)
    await fetchDir()
  }
}

// 新建文件夹
const openMkdirModal = () => {
  newDirName.value = ''
  showMkdirDialog.value = true
}

const executeMkdir = async () => {
  const name = newDirName.value.trim()
  if (!name || creatingDir.value) return
  creatingDir.value = true
  try {
    await createServerDir(props.serverId, currentPath.value, name)
    ElMessage.success(`已创建目录 [${name}]`)
    showMkdirDialog.value = false
    await fetchDir()
  } catch (err: any) {
    ElMessage.error(`创建目录失败: ${err.message}`)
  } finally {
    creatingDir.value = false
  }
}

// 重命名
const openRenameModal = (row: ServerFileEntry) => {
  if (!row.canDelete) {
    ElMessage.warning('系统保护：禁止重命名根目录或一级顶层目录')
    return
  }
  renameTarget.value = row
  renameNewName.value = row.name
  showRenameDialog.value = true
}

const executeRename = async () => {
  if (!renameTarget.value || renaming.value) return
  const nextName = renameNewName.value.trim()
  if (!nextName || nextName === renameTarget.value.name) return
  renaming.value = true
  try {
    await renameServerPath(props.serverId, renameTarget.value.path, nextName)
    ElMessage.success(`已重命名为 [${nextName}]`)
    showRenameDialog.value = false
    renameTarget.value = null
    await fetchDir()
  } catch (err: any) {
    ElMessage.error(`重命名失败: ${err.message}`)
  } finally {
    renaming.value = false
  }
}

// 权限分配解析与联动
const parseSymbolicModeToOctal = (symbolic: string): string => {
  // 例如 drwxr-xr-x -> 取第 1..9 位
  const s = (symbolic || '').trim()
  if (s.length < 10) return '755'
  const rwx = s.slice(1, 10)
  let out = ''
  for (let i = 0; i < 3; i++) {
    const chunk = rwx.slice(i * 3, i * 3 + 3)
    let val = 0
    if (chunk[0] === 'r') val += 4
    if (chunk[1] === 'w') val += 2
    if (chunk[2] === 'x' || chunk[2] === 's' || chunk[2] === 't' || chunk[2] === 'S' || chunk[2] === 'T') {
      if (chunk[2] === 'x' || chunk[2] === 's' || chunk[2] === 't') val += 1
    }
    out += String(val)
  }
  return out
}

const syncBitsFromMode = () => {
  const digits = chmodModeInput.value.replace(/[^0-7]/g, '').slice(-3).padStart(3, '0')
  for (let i = 0; i < 3; i++) {
    const v = parseInt(digits[i], 10) || 0
    permBits.value[i] = {
      r: (v & 4) !== 0,
      w: (v & 2) !== 0,
      x: (v & 1) !== 0
    }
  }
}

const syncModeFromBits = () => {
  chmodModeInput.value = permBits.value
    .map(b => String((b.r ? 4 : 0) + (b.w ? 2 : 0) + (b.x ? 1 : 0)))
    .join('')
}

const applyModePreset = (preset: string) => {
  chmodModeInput.value = preset
  syncBitsFromMode()
}

const openChmodModal = (row: ServerFileEntry) => {
  if (!row.canDelete) {
    ElMessage.warning('系统保护：禁止直接修改系统根目录或一级顶层目录权限')
    return
  }
  chmodTarget.value = row
  chmodModeInput.value = parseSymbolicModeToOctal(row.mode)
  chmodOwnerInput.value = row.owner || ''
  chmodRecursive.value = false
  syncBitsFromMode()
  showChmodDialog.value = true
}

const executeChmod = async () => {
  if (!chmodTarget.value || chmodSaving.value) return
  const modeStr = chmodModeInput.value.trim()
  const rawOwner = chmodOwnerInput.value.trim()
  // 仅当用户输入与原 owner 不同时发送 owner，防止非 root 用户只改 chmod 时触发 chown 报错
  const sendOwner = rawOwner && rawOwner !== (chmodTarget.value.owner || '').trim() ? rawOwner : ''
  if (!modeStr && !sendOwner) {
    ElMessage.info('权限与属主未发生变化')
    showChmodDialog.value = false
    return
  }
  chmodSaving.value = true
  try {
    await chmodServerPath(props.serverId, {
      path: chmodTarget.value.path,
      mode: modeStr || undefined,
      owner: sendOwner || undefined,
      recursive: chmodTarget.value.type === 'dir' ? chmodRecursive.value : false
    })
    ElMessage.success('权限设置已应用')
    showChmodDialog.value = false
    chmodTarget.value = null
    await fetchDir()
  } catch (err: any) {
    ElMessage.error(`权限分配失败: ${err.message}`)
  } finally {
    chmodSaving.value = false
  }
}

// 更多操作下拉命令分发
const handleRowMoreCommand = (cmd: string, row: ServerFileEntry) => {
  switch (cmd) {
    case 'locate_dir':
      locateSearchEntry(row)
      break
    case 'open_tab':
      addWorkspaceTab(row.path)
      break
    case 'rename':
      openRenameModal(row)
      break
    case 'chmod':
      openChmodModal(row)
      break
    case 'copy_path':
      copyFullPath(row)
      break
    case 'delete':
      triggerDoubleConfirmDelete(row)
      break
  }
}

// 双重确认删除
const triggerDoubleConfirmDelete = (row: ServerFileEntry) => {
  if (!row.canDelete) {
    ElMessage.warning('系统安全保护：禁止直接删除根目录或一级顶层目录')
    return
  }
  deleteTarget.value = row
  showDeleteConfirm.value = true
}

const executeConfirmedDelete = async () => {
  if (!deleteTarget.value) return
  deleting.value = true
  try {
    await deleteServerPath(props.serverId, deleteTarget.value.path, deleteTarget.value.name)
    ElMessage.success(`已安全删除: ${deleteTarget.value.name}`)
    showDeleteConfirm.value = false
    deleteTarget.value = null
    await fetchDir()
  } catch (err: any) {
    ElMessage.error(`删除失败: ${err.message}`)
  } finally {
    deleting.value = false
  }
}

// 批量双重确认删除
const batchDeleteConfirmKeyword = computed(() => `DELETE ${batchDeleteTargets.value.length}`)

const batchDeleteTargetSummary = computed(() => {
  const list = batchDeleteTargets.value
  if (list.length === 0) return ''
  const dirCount = list.filter(item => item.type === 'dir').length
  const linkCount = list.filter(item => item.type === 'link').length
  const fileCount = list.length - dirCount - linkCount
  const parts: string[] = []
  if (dirCount > 0) parts.push(`${dirCount} 个目录`)
  if (fileCount > 0) parts.push(`${fileCount} 个文件`)
  if (linkCount > 0) parts.push(`${linkCount} 个软链`)
  return `共 ${list.length} 项（${parts.join('、')}）`
})

const batchDeleteDetailMessage = computed(() => {
  const list = batchDeleteTargets.value
  if (list.length === 0) return ''
  const preview = list.slice(0, 12).map(item => {
    const kind = item.type === 'dir' ? '[目录]' : item.type === 'link' ? '[软链]' : '[文件]'
    return `• ${kind} ${item.name}`
  })
  if (list.length > 12) {
    preview.push(`... 以及其余 ${list.length - 12} 项`)
  }
  return `所在目录: ${settingsStore.maskPath(batchDeleteBaseDir.value)}\n${preview.join('\n')}`
})

const batchDeleteExtraWarning = computed(() => {
  const hasDir = batchDeleteTargets.value.some(item => item.type === 'dir')
  if (hasDir) {
    return '警告：勾选项中包含目录，将递归永久删除所选目录及其下全部子文件和子目录，无法从回收站恢复！'
  }
  return '警告：将从服务器磁盘永久批量删除以上所选项目，删除后无法撤销！'
})

const triggerBatchDoubleConfirmDelete = () => {
  const deletable = deletableSelectedEntries.value
  if (deletable.length === 0) {
    ElMessage.warning('系统安全保护：禁止直接删除根目录或一级顶层目录')
    return
  }
  if (selectedEntries.value.length === 1 && deletable.length === 1) {
    triggerDoubleConfirmDelete(deletable[0])
    return
  }
  if (deletable.length > 200) {
    ElMessage.warning('单次批量删除最多支持 200 项，请分批勾选')
    return
  }
  batchDeleteTargets.value = [...deletable]
  batchDeleteBaseDir.value = currentPath.value
  showBatchDeleteConfirm.value = true
}

const executeConfirmedBatchDelete = async () => {
  if (!props.serverId || batchDeleteTargets.value.length === 0) return
  batchDeleting.value = true
  try {
    const names = batchDeleteTargets.value.map(item => item.name)
    const token = `DELETE ${names.length}`
    const resp = await batchDeleteServerPaths(props.serverId, batchDeleteBaseDir.value, names, token)
    const res = resp?.data
    const deletedCount = res?.deleted?.length || 0
    const missingCount = res?.missing?.length || 0
    const failedList = res?.failed || []

    if (failedList.length > 0) {
      const firstErr = `${failedList[0].name}: ${failedList[0].reason}`
      ElMessage.warning(`已删除 ${deletedCount} 项，${failedList.length} 项删除失败（${firstErr}）`)
    } else if (deletedCount === 0 && missingCount > 0) {
      ElMessage.info(`所选 ${missingCount} 项已不存在，已刷新当前目录`)
    } else if (missingCount > 0) {
      ElMessage.success(`已安全批量删除 ${deletedCount} 项（另有 ${missingCount} 项已不存在）`)
    } else {
      ElMessage.success(`已安全批量删除 ${deletedCount} 个项目`)
    }

    showBatchDeleteConfirm.value = false
    batchDeleteTargets.value = []
    await fetchDir()
  } catch (err: any) {
    ElMessage.error(`批量删除失败: ${err.message}`)
  } finally {
    batchDeleting.value = false
  }
}

watch(
  () => props.serverId,
  (newId) => {
    if (!newId) return
    clearSelection()
    restoreWorkspacesFromStorage(newId)
    fetchDirForTab(activeTab.value)
  },
  { immediate: true }
)

onBeforeUnmount(() => {
  if (highlightScrollTimer !== null) {
    window.clearTimeout(highlightScrollTimer)
    highlightScrollTimer = null
  }
  cleanupUploadDropState()
  resetUploadQueue()
  cleanupPreview()
})

const openDirectory = async (targetPath: string, highlightFilePath?: string) => {
  const raw = (targetPath || '').trim()
  if (!raw.startsWith('/')) return
  const normalized = raw === '/' ? '/' : raw.replace(/\/+$/, '')
  const normalizedHighlight = highlightFilePath?.trim()
    ? highlightFilePath.trim().replace(/\/+$/, '')
    : undefined
  const existing = tabs.value.find(t => t.path === normalized)
  if (existing) {
    existing.highlightPath = normalizedHighlight
    existing.filterQuery = ''
    existing.searchResult = null
    activeTabId.value = existing.id
    clearSelection()
    saveWorkspacesToStorage()
    await fetchDirForTab(existing)
    return
  }
  if (tabs.value.length < 10) {
    await addWorkspaceTab(normalized, normalizedHighlight)
    return
  }
  activeTab.value.path = normalized
  activeTab.value.pathInput = normalized
  activeTab.value.filterQuery = ''
  activeTab.value.searchResult = null
  activeTab.value.highlightPath = normalizedHighlight
  saveWorkspacesToStorage()
  await fetchDir()
}

defineExpose({ refresh: fetchDir, openDirectory })
</script>

<style scoped>
.panel-section {
  width: 100%;
  min-width: 0;
  box-sizing: border-box;
}

.file-panel-section {
  display: flex;
  flex-direction: column;
  flex: 1;
  height: 100%;
  min-height: 0;
  overflow: hidden;
}

.file-frozen-head {
  flex-shrink: 0;
  display: flex;
  flex-direction: column;
}

.file-panel-header {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  gap: 14px;
  flex-wrap: wrap;
  margin-bottom: 10px;
}

.file-panel-header > div:first-child {
  flex: 1;
  min-width: 240px;
}

.table-wrap {
  width: 100%;
  max-width: 100%;
  overflow-x: auto;
}

.file-table-container {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  padding: 6px 10px;
}

.file-table-container :deep(.el-table) {
  flex: 1;
  min-height: 0;
}

/* 表头内联排序与文件名搜索（冻结在顶部） */
.name-col-header {
  display: flex;
  align-items: center;
  gap: 10px;
  width: 100%;
  min-width: 0;
}

.col-sort-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  border: none;
  background: transparent;
  padding: 2px 4px;
  margin: -2px -4px;
  border-radius: 5px;
  font-size: 12.5px;
  font-weight: 600;
  color: var(--ink-secondary);
  cursor: pointer;
  white-space: nowrap;
  flex-shrink: 0;
  transition: color 0.14s ease, background 0.14s ease;
}

.col-sort-btn:hover {
  color: var(--ink-primary);
  background: var(--bg-subtle);
}

.col-sort-btn.active {
  color: var(--accent-primary);
}

.sort-indicator {
  font-size: 11px;
  opacity: 0.72;
}

.col-sort-btn.active .sort-indicator {
  opacity: 1;
}

.header-search-inline {
  display: flex;
  align-items: center;
  gap: 6px;
  flex: 1;
  min-width: 210px;
  max-width: 470px;
  font-weight: 400;
}

.header-search-input-wrap {
  flex: 1;
  min-width: 150px;
}

.header-search-input-wrap :deep(.el-input__wrapper) {
  height: 26px;
  min-height: 26px;
  font-size: 12px;
}

.header-scope-btn,
.header-search-exec-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 26px;
  padding: 0 8px;
  border-radius: 6px;
  border: 1px solid var(--border-hairline);
  background: var(--bg-surface);
  color: var(--ink-secondary);
  font-size: 11.5px;
  font-weight: 500;
  cursor: pointer;
  white-space: nowrap;
  flex-shrink: 0;
  transition: all 0.14s ease;
}

.header-scope-btn:hover,
.header-search-exec-btn:hover:not(:disabled) {
  border-color: var(--accent-primary);
  color: var(--accent-primary);
}

.header-scope-btn.active {
  background: var(--accent-primary-soft, rgba(0, 113, 227, 0.12));
  border-color: var(--accent-primary);
  color: var(--accent-primary);
  font-weight: 600;
}

.header-search-exec-btn:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}

.remote-search-pill {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 2px 8px;
  border-radius: var(--radius-pill);
  background: var(--accent-primary-soft, rgba(0, 113, 227, 0.1));
  border: 1px solid var(--accent-primary);
  color: var(--accent-primary);
  font-size: 11.5px;
}

.rel-dir-chip {
  display: inline-flex;
  align-items: center;
  max-width: 190px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  padding: 1px 6px;
  border-radius: 4px;
  border: 1px solid var(--border-hairline);
  background: var(--bg-subtle);
  color: var(--ink-muted);
  font-size: 11px;
  cursor: pointer;
  flex-shrink: 0;
  transition: all 0.14s ease;
}

.rel-dir-chip:hover {
  border-color: var(--accent-primary);
  color: var(--accent-primary);
}

.batch-cross-hint {
  font-size: 11.5px;
  color: var(--status-warn);
}

.view-controls {
  display: flex;
  align-items: center;
  gap: 8px;
}

/* 多目录工作区标签栏 */
.workspace-tabs-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 8px;
  padding: 5px 8px;
  background: var(--bg-surface);
  border: 1px solid var(--border-hairline);
  border-radius: var(--radius-md);
}

.workspace-tabs-scroll {
  display: flex;
  align-items: center;
  gap: 6px;
  overflow-x: auto;
  flex: 1;
  min-width: 0;
}

.ws-tab {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 28px;
  padding: 0 10px;
  border-radius: 6px;
  border: 1px solid var(--border-hairline);
  background: var(--bg-subtle);
  color: var(--ink-secondary);
  font-size: 12px;
  cursor: pointer;
  flex-shrink: 0;
  max-width: 180px;
  transition: all 0.14s ease;
}

.ws-tab:hover {
  border-color: var(--border-strong);
  color: var(--ink-primary);
}

.ws-tab.active {
  background: var(--accent-soft, rgba(0, 113, 227, 0.12));
  border-color: var(--accent-primary);
  color: var(--accent-primary);
  font-weight: 600;
}

.ws-tab-icon {
  flex-shrink: 0;
}

.ws-tab-label {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ws-tab-close {
  font-size: 14px;
  line-height: 1;
  opacity: 0.65;
  padding: 0 2px;
  border-radius: 3px;
}

.ws-tab-close:hover {
  opacity: 1;
  background: rgba(0, 0, 0, 0.08);
}

.ws-tab-add {
  height: 28px;
  padding: 0 10px;
  border-radius: 6px;
  border: 1px dashed var(--border-strong);
  background: transparent;
  color: var(--accent-primary);
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  flex-shrink: 0;
  transition: all 0.14s ease;
}

.ws-tab-add:hover:not(:disabled) {
  background: var(--accent-soft, rgba(0, 113, 227, 0.08));
}

.ws-tab-add:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}

.bookmark-bar {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 8px;
  min-width: 0;
}

.bookmark-label {
  font-size: 12px;
  color: var(--ink-muted);
  font-weight: 500;
  flex-shrink: 0;
}

.bookmark-scroll {
  display: flex;
  align-items: center;
  gap: 6px;
  flex: 1;
  min-width: 0;
  overflow-x: auto;
  scrollbar-width: none;
}

.bookmark-scroll::-webkit-scrollbar {
  display: none;
}

.bookmark-chip {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 3px 10px;
  border-radius: var(--radius-pill);
  border: 1px solid var(--border-hairline);
  background: var(--bg-surface);
  color: var(--ink-secondary);
  font-size: 12px;
  cursor: pointer;
  flex-shrink: 0;
  white-space: nowrap;
  transition: all 0.14s ease;
}

.bookmark-chip:hover {
  border-color: var(--border-strong);
  color: var(--ink-primary);
}

.bookmark-chip.active {
  background: var(--accent-soft, rgba(0, 113, 227, 0.1));
  border-color: var(--accent-primary);
  color: var(--accent-primary);
  font-weight: 600;
}

.bm-path {
  font-size: 11px;
  opacity: 0.72;
}

.path-toolbar {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
  margin-bottom: 8px;
}

.path-jump-box {
  flex: 1 1 320px;
  min-width: 240px;
}

.hidden-toggle {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  color: var(--ink-secondary);
  cursor: pointer;
  flex-shrink: 0;
}

.breadcrumb-bar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 4px;
  background: var(--bg-surface);
  border: 1px solid var(--border-hairline);
  border-radius: var(--radius-md);
  padding: 5px 12px;
  margin-bottom: 8px;
}

.breadcrumb-meta {
  margin-left: auto;
  display: inline-flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}

.crumb-btn {
  border: none;
  background: transparent;
  color: var(--accent-primary);
  font-family: var(--font-mono);
  font-size: 12.5px;
  padding: 2px 6px;
  border-radius: 4px;
  cursor: pointer;
}

.crumb-btn:hover {
  background: var(--bg-subtle);
}

.crumb-btn.current {
  color: var(--ink-primary);
  font-weight: 600;
}

.crumb-sep {
  color: var(--ink-muted);
  font-size: 12px;
}

.entry-count {
  font-size: 12px;
  color: var(--ink-muted);
  white-space: nowrap;
}

/* 批量下载操作条（滚动长目录时吸附顶部便于随时下载） */
.batch-action-bar {
  position: sticky;
  top: 0;
  z-index: 15;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 8px 14px;
  margin-bottom: 10px;
  background: var(--bg-surface);
  background-image: linear-gradient(135deg, rgba(0, 113, 227, 0.09), rgba(56, 189, 248, 0.05));
  backdrop-filter: blur(10px);
  -webkit-backdrop-filter: blur(10px);
  border: 1px solid rgba(0, 113, 227, 0.25);
  border-radius: var(--radius-md);
  box-shadow: 0 4px 14px rgba(0, 113, 227, 0.07);
}

.batch-info {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 13px;
  color: var(--ink-primary);
}

.batch-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: var(--accent-primary);
}

.batch-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}

.batch-bar-fade-enter-active,
.batch-bar-fade-leave-active {
  transition: all 0.2s ease;
}

.batch-bar-fade-enter-from,
.batch-bar-fade-leave-to {
  opacity: 0;
  transform: translateY(-4px);
}

.file-name-cell {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}

.entry-icon {
  flex-shrink: 0;
  color: var(--ink-muted);
}

.entry-icon.dir {
  color: var(--accent-primary);
}

.file-title-text {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.file-title-text.clickable {
  color: var(--accent-primary);
  cursor: pointer;
}

.file-title-text.clickable:hover {
  text-decoration: underline;
}

.link-target {
  font-size: 11px;
  color: var(--ink-muted);
}

.perm-cell-btn {
  border: 1px solid transparent;
  background: transparent;
  color: var(--ink-secondary);
  font-size: 12px;
  padding: 2px 6px;
  border-radius: 4px;
  cursor: pointer;
  transition: all 0.14s ease;
}

.perm-cell-btn:hover:not(:disabled) {
  background: var(--bg-subtle);
  border-color: var(--border-hairline);
  color: var(--accent-primary);
}

.perm-cell-btn:disabled {
  cursor: default;
  opacity: 0.78;
}

.action-buttons {
  display: inline-flex;
  align-items: center;
  justify-content: flex-end;
  gap: 6px;
  white-space: nowrap;
}

.action-buttons :deep(.el-button + .el-button) {
  margin-left: 0 !important;
}

.danger-menu-text {
  color: var(--status-danger, #cf222e);
}

.compact-modal-form :deep(.el-form-item__label) {
  white-space: nowrap;
}

.chmod-dialog-body {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.chmod-target-banner {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 12px;
  background: var(--bg-subtle);
  border-radius: var(--radius-sm);
  font-size: 12.5px;
  word-break: break-all;
}

.chmod-target-banner .lbl {
  color: var(--ink-muted);
  flex-shrink: 0;
}

.chmod-target-banner .val {
  color: var(--ink-primary);
  font-weight: 600;
}

.perm-matrix {
  border: 1px solid var(--border-hairline);
  border-radius: var(--radius-md);
  overflow: hidden;
}

.perm-matrix-head,
.perm-matrix-row {
  display: grid;
  grid-template-columns: 1.4fr 1fr 1fr 1fr;
  align-items: center;
  padding: 8px 12px;
  font-size: 12.5px;
}

.perm-matrix-head {
  background: var(--bg-subtle);
  color: var(--ink-muted);
  font-weight: 600;
}

.perm-matrix-row {
  border-top: 1px solid var(--border-hairline);
}

.role-name {
  color: var(--ink-primary);
  font-weight: 500;
}

.mode-input-row {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}

.preset-chips {
  display: flex;
  align-items: center;
  gap: 6px;
}

.preset-btn {
  border: 1px solid var(--border-hairline);
  background: var(--bg-subtle);
  color: var(--ink-secondary);
  font-family: var(--font-mono);
  font-size: 12px;
  padding: 3px 9px;
  border-radius: 5px;
  cursor: pointer;
}

.preset-btn:hover {
  border-color: var(--accent-primary);
  color: var(--accent-primary);
}

.upload-target-row {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 12px;
  font-size: 12.5px;
}

.upload-target-row .lbl {
  color: var(--ink-muted);
}

.upload-target-row .val {
  color: var(--ink-primary);
  font-weight: 600;
}

.upload-dropzone {
  border: 1.5px dashed var(--border-strong);
  border-radius: var(--radius-lg);
  padding: 28px 16px;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 6px;
  cursor: pointer;
  background: var(--bg-subtle);
  transition: all 0.15s ease;
}

.upload-dropzone:hover,
.upload-dropzone.over {
  border-color: var(--accent-primary);
  background: var(--accent-soft, rgba(0, 113, 227, 0.06));
}

.hidden-file-input {
  display: none;
}

.upload-dropzone .drop-icon,
.upload-dropzone .drop-title,
.upload-dropzone .drop-sub {
  pointer-events: none;
}

.drop-icon {
  color: var(--accent-primary);
}

.drop-title {
  font-size: 13.5px;
  font-weight: 600;
  color: var(--ink-primary);
}

.drop-sub {
  font-size: 12px;
  color: var(--ink-muted);
}

.upload-queue-list {
  display: flex;
  flex-direction: column;
  gap: 6px;
  margin-top: 12px;
  max-height: 190px;
  overflow-y: auto;
}

.queue-item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 6px 10px;
  background: var(--bg-subtle);
  border-radius: var(--radius-sm);
  font-size: 12px;
}

.q-left {
  display: flex;
  align-items: center;
  gap: 8px;
  flex: 1;
}

.q-name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.q-size {
  color: var(--ink-muted);
  flex-shrink: 0;
}

.q-right {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;
}

.pill-danger {
  font-size: 11px;
  padding: 2px 7px;
  border-radius: var(--radius-pill);
  background: var(--status-danger-bg, rgba(217, 56, 41, 0.1));
  color: var(--status-danger, #d93829);
}

.upload-options-row {
  margin-top: 12px;
}

.preview-body {
  min-height: 220px;
  max-height: 65vh;
  overflow: auto;
}

.preview-error {
  color: var(--status-danger);
  padding: 24px;
  text-align: center;
}

.preview-image-wrap {
  display: flex;
  justify-content: center;
  align-items: center;
  background: var(--bg-subtle);
  border-radius: var(--radius-md);
  padding: 16px;
}

.preview-image {
  max-width: 100%;
  max-height: 60vh;
  object-fit: contain;
  border-radius: 6px;
}

.preview-text-code {
  margin: 0;
  padding: 14px;
  background: var(--bg-subtle);
  border: 1px solid var(--border-hairline);
  border-radius: var(--radius-md);
  font-family: var(--font-mono);
  font-size: 12px;
  line-height: 1.55;
  white-space: pre-wrap;
  word-break: break-all;
}

.metric-nowrap {
  display: inline-block;
  white-space: nowrap;
  font-size: 12.5px;
}

.time-metric {
  color: var(--ink-secondary);
}

.located-file-pill {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 2px 9px;
  border-radius: var(--radius-pill);
  background: rgba(0, 113, 227, 0.1);
  border: 1px solid rgba(0, 113, 227, 0.26);
  color: var(--accent-primary);
  font-size: 11.5px;
  font-weight: 600;
}

.located-label {
  flex-shrink: 0;
}

.located-file-name {
  max-width: 240px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.located-clear-btn {
  border: none;
  background: transparent;
  color: inherit;
  cursor: pointer;
  padding: 0 2px;
  font-size: 13px;
  line-height: 1;
  opacity: 0.72;
}

.located-clear-btn:hover {
  opacity: 1;
}

.target-file-badge {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 2px 7px;
  border-radius: 5px;
  background: rgba(0, 113, 227, 0.13);
  border: 1px solid rgba(0, 113, 227, 0.28);
  color: var(--accent-primary);
  font-size: 11px;
  font-weight: 600;
  line-height: 1.25;
  flex-shrink: 0;
}

.table-wrap :deep(.el-table__cell) {
  padding: 8px 0;
}

:deep(.el-table__row.target-highlight-row > td.el-table__cell) {
  background-color: rgba(0, 113, 227, 0.08) !important;
  border-top: 1px solid rgba(0, 113, 227, 0.22);
  border-bottom: 1px solid rgba(0, 113, 227, 0.22);
}

:deep(.el-table__row.target-highlight-row:hover > td.el-table__cell) {
  background-color: rgba(0, 113, 227, 0.12) !important;
}

:deep(.el-table__row.target-highlight-row > td.el-table__cell:first-child) {
  box-shadow: inset 3px 0 0 var(--accent-primary);
}
</style>
