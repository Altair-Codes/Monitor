<template>
  <section class="jenkins-panel">
    <!-- 顶栏工具区（全局模式常驻；单机模式仅在已绑定本机实例时显示，避免无 Jenkins 主机出现空白下拉条） -->
    <div v-if="!serverId || instances.length > 0" class="jk-header">
      <div class="jk-header-left">
        <div class="instance-selector-wrap">
          <span class="field-mini-label">Jenkins 实例</span>
          <el-select
            v-model="selectedInstanceId"
            size="small"
            placeholder="请选择 Jenkins 实例"
            style="width: 240px;"
            :disabled="instances.length === 0"
            @change="handleInstanceChange"
          >
            <el-option
              v-for="inst in instances"
              :key="inst.id"
              :label="inst.name"
              :value="inst.id"
            >
              <div class="inst-option">
                <span>{{ inst.name }}</span>
                <span class="inst-option-url mono-val">{{ formatJenkinsUrl(inst.url) }}</span>
              </div>
            </el-option>
          </el-select>
        </div>

        <span v-if="overview?.version" class="ver-pill tabular-nums">
          <span class="status-dot ok" />
          Jenkins v{{ overview.version }}
        </span>
        <span v-else-if="overviewError" class="ver-pill error">
          <span class="status-dot err" />
          连接异常
        </span>
        <span v-if="overview?.collectedAt" class="time-pill tabular-nums">
          更新于 {{ formatClockTime(overview.collectedAt) }}
        </span>
      </div>

      <div class="jk-header-right">
        <el-button size="small" type="primary" plain class="apple-btn" @click="openCreateInstance()">
          + 添加实例
        </el-button>
        <el-button
          v-if="currentInstance"
          size="small"
          class="apple-btn"
          @click="openEditInstance(currentInstance)"
        >
          编辑
        </el-button>
        <el-button
          v-if="currentInstance"
          size="small"
          type="danger"
          plain
          class="apple-btn"
          @click="confirmDeleteInstance(currentInstance)"
        >
          删除
        </el-button>
        <el-select v-model="autoRefreshSec" size="small" style="width: 112px;" @change="setupAutoRefresh">
          <el-option label="关闭自动刷新" :value="0" />
          <el-option label="10 秒刷新" :value="10" />
          <el-option label="30 秒刷新" :value="30" />
        </el-select>
        <el-button
          size="small"
          class="apple-btn"
          :loading="overviewLoading"
          :disabled="!selectedInstanceId"
          @click="fetchOverview(false)"
        >
          <AppIcon name="refresh" :size="13" style="margin-right: 4px;" />
          刷新
        </el-button>
      </div>
    </div>

    <!-- 无实例空状态 -->
    <div v-if="instances.length === 0 && !instancesLoading" class="empty-stage-card">
      <!-- 单机模式：正在探测本机中间件 -->
      <template v-if="serverId && detectingJenkins && !detectedJenkins">
        <div class="empty-icon">
          <AppIcon name="jenkins" :size="28" />
        </div>
        <h2 class="empty-title">正在检测当前服务器是否运行 Jenkins 服务...</h2>
        <p class="empty-desc">
          正在通过 SSH 嗅探本机容器与监听端口，请稍候。
        </p>
      </template>

      <!-- 单机模式：本机已检测到 Jenkins，尚未绑定凭据 -->
      <template v-else-if="serverId && detectedJenkins">
        <div class="empty-icon detected-icon">
          <AppIcon name="jenkins" :size="28" />
        </div>
        <div class="detected-meta-pill tabular-nums">
          已检测到本机 Jenkins ·
          {{ detectedJenkins.deployMode === 'docker' ? 'Docker 容器' : '宿主机进程' }}
          · 端口 {{ detectedJenkins.port }}
          <template v-if="detectedJenkins.version"> · v{{ detectedJenkins.version }}</template>
        </div>
        <h2 class="empty-title">绑定当前主机 Jenkins 后即可管理构建</h2>
        <p class="empty-desc">
          已自动识别本机 Jenkins 地址，补充用户名与 API Token（本地 AES-256-GCM 加密保存）即可在此查看视图分栏、构建队列、实时进度与控制台日志。
        </p>
        <div class="empty-btns">
          <el-button type="primary" class="apple-btn primary-btn" @click="quickBindDetectedJenkins">
            一键绑定本机 Jenkins
          </el-button>
        </div>
      </template>

      <!-- 单机模式：本机未安装/未检测到 Jenkins -->
      <template v-else-if="serverId">
        <div class="empty-icon">
          <AppIcon name="jenkins" :size="28" />
        </div>
        <h2 class="empty-title">当前服务器未安装或未检测到 Jenkins 服务</h2>
        <p class="empty-desc">
          主机「{{ serverName || settingsStore.maskHost(serverHost || '') }}」当前未检测到运行中的 Jenkins。您可以前往应用商店通过双重确认在本机一键安装 Jenkins LTS；若本机自定义端口已运行 Jenkins，也可手动绑定本机地址。
        </p>
        <div class="empty-btns">
          <el-button type="primary" class="apple-btn primary-btn" @click="emit('openAppStoreInstallJenkins')">
            <AppIcon name="store" :size="14" style="margin-right: 5px;" />
            前往应用商店一键安装 Jenkins
          </el-button>
          <el-button class="apple-btn" @click="openCreateInstance()">
            手动绑定本机 Jenkins
          </el-button>
        </div>
        <div v-if="otherServerInstancesCount > 0" class="other-center-hint">
          <el-button size="small" link type="primary" @click="router.push('/jenkins')">
            前往全局 Jenkins 中心（查看其他服务器已绑定的 {{ otherServerInstancesCount }} 个实例）→
          </el-button>
        </div>
      </template>

      <!-- 全局 Jenkins 中心：尚未绑定任何实例 -->
      <template v-else>
        <div class="empty-icon">
          <AppIcon name="jenkins" :size="28" />
        </div>
        <h2 class="empty-title">尚未绑定 Jenkins 实例</h2>
        <p class="empty-desc">
          填写 Jenkins 服务地址、用户名与 API Token（本地 AES-256-GCM 加密存储），即可查看视图分栏、构建队列、执行进度并触发/中止构建。
        </p>
        <div class="empty-btns">
          <el-button type="primary" class="apple-btn primary-btn" @click="openCreateInstance()">
            立即绑定 Jenkins 实例
          </el-button>
        </div>
      </template>
    </div>

    <!-- 主两栏工作台（对齐 Jenkins 原生视图） -->
    <div v-else class="jk-workspace" v-loading="instancesLoading">
      <!-- 左侧边栏：构建队列 + 执行器进度 -->
      <aside class="jk-side">
        <!-- 构建队列 -->
        <div class="side-card">
          <div class="side-card-head">
            <span class="side-title">构建队列</span>
            <span class="side-badge tabular-nums">{{ overview?.queue?.length || 0 }}</span>
          </div>
          <div v-if="!overview?.queue || overview.queue.length === 0" class="side-empty">
            队列中没有构建任务
          </div>
          <div v-else class="queue-list">
            <div v-for="q in overview.queue" :key="q.id" class="queue-item">
              <div class="queue-main">
                <div class="queue-name" :title="q.taskName">{{ q.taskName }}</div>
                <div class="queue-why" :title="q.why || '等待执行器分配'">
                  {{ q.why || '等待执行器分配' }}
                </div>
                <div class="queue-time tabular-nums">
                  排队 {{ formatRelativeTime(q.inQueueSince) }}
                </div>
              </div>
              <el-button
                size="small"
                type="danger"
                text
                :loading="cancelingQueueId === q.id"
                @click="handleCancelQueue(q)"
              >
                取消
              </el-button>
            </div>
          </div>
        </div>

        <!-- 构建执行状态 -->
        <div class="side-card">
          <div class="side-card-head">
            <span class="side-title">构建执行状态</span>
            <span class="side-badge accent tabular-nums">
              {{ overview?.executors?.busyExecutors ?? 0 }}/{{ overview?.executors?.totalExecutors ?? 0 }}
            </span>
          </div>
          <div v-if="!overview?.executors?.running || overview.executors.running.length === 0" class="side-empty">
            当前无正在执行的构建任务
          </div>
          <div v-else class="exec-list">
            <div
              v-for="ex in overview.executors.running"
              :key="`${ex.computerName}-${ex.executorNumber}-${ex.buildNumber}`"
              class="exec-item"
            >
              <div class="exec-top">
                <button
                  type="button"
                  class="exec-link"
                  :title="`查看 ${ex.jobName} #${ex.buildNumber} 实时日志`"
                  @click="openBuildConsoleFromExecutor(ex)"
                >
                  <span class="exec-name">{{ ex.jobName }}</span>
                  <span class="exec-num tabular-nums">#{{ ex.buildNumber }}</span>
                </button>
                <button
                  type="button"
                  class="exec-stop-btn"
                  title="中止此构建"
                  @click="confirmStopBuild(ex.jobName, ex.buildNumber)"
                >
                  <AppIcon name="close" :size="11" />
                </button>
              </div>
              <div class="exec-bar-track">
                <div
                  class="exec-bar-fill"
                  :class="{ indeterminate: ex.progress < 0 }"
                  :style="ex.progress >= 0 ? { width: `${Math.min(100, Math.max(4, ex.progress))}%` } : undefined"
                />
              </div>
              <div class="exec-meta tabular-nums">
                <span>{{ ex.computerName }}</span>
                <span>{{ ex.progress >= 0 ? `${ex.progress}%` : '执行中...' }}</span>
              </div>
            </div>
          </div>
        </div>

        <!-- 接口局部告警提示 -->
        <div v-if="overview?.warnings && overview.warnings.length > 0" class="side-warn">
          <div v-for="(w, idx) in overview.warnings" :key="idx" class="warn-line">
            {{ w }}
          </div>
        </div>
      </aside>

      <!-- 右侧主区：视图分栏 + 任务筛选 + 任务表格 -->
      <div class="jk-main">
        <!-- 错误条 -->
        <div v-if="overviewError && !overviewLoading" class="error-banner">
          <div class="error-left">
            <AppIcon name="warning" :size="15" />
            <span>{{ overviewError }}</span>
          </div>
          <el-button size="small" type="primary" @click="fetchOverview(false)">重试</el-button>
        </div>

        <!-- 视图标签条 -->
        <div class="views-bar" role="tablist" aria-label="Jenkins 视图">
          <button
            v-for="v in normalizedViews"
            :key="v.name"
            type="button"
            class="view-tab"
            :class="{ active: activeView === v.name }"
            @click="switchView(v.name)"
          >
            {{ v.name === 'all' ? '所有' : v.name }}
          </button>
        </div>

        <!-- 状态筛选与搜索 -->
        <div class="jobs-toolbar">
          <div class="status-filters">
            <button
              v-for="sf in statusFilterOptions"
              :key="sf.id"
              type="button"
              class="sf-chip tabular-nums"
              :class="{ active: statusFilter === sf.id }"
              @click="statusFilter = sf.id"
            >
              <span>{{ sf.label }}</span>
              <span class="sf-count">{{ sf.count }}</span>
            </button>
          </div>

          <el-input
            v-model="jobSearch"
            size="small"
            clearable
            placeholder="搜索任务名称..."
            style="width: 220px;"
          />
        </div>

        <!-- 任务列表 -->
        <div class="jobs-table-wrap" v-loading="overviewLoading">
          <el-table
            :data="filteredJobs"
            height="100%"
            size="small"
            stripe
            style="width: 100%;"
            empty-text="当前视图或筛选条件下暂无任务"
          >
            <el-table-column label="S" width="52" align="center">
              <template #default="{ row }">
                <span class="job-status-icon" :class="row.status" :title="statusLabel(row.status)">
                  <span v-if="row.status === 'building'" class="spin-dot" />
                  <AppIcon v-else-if="row.status === 'success'" name="check" :size="12" :stroke-width="2.4" />
                  <AppIcon v-else-if="row.status === 'failed'" name="close" :size="12" :stroke-width="2.4" />
                  <AppIcon v-else-if="row.status === 'unstable'" name="warning" :size="12" />
                  <span v-else class="plain-dot" />
                </span>
              </template>
            </el-table-column>

            <el-table-column label="W" width="58" align="center">
              <template #default="{ row }">
                <span
                  class="health-pill tabular-nums"
                  :class="healthClass(row.healthScore)"
                  :title="row.healthDesc || `健康度评分 ${row.healthScore}%`"
                >
                  {{ row.healthScore }}%
                </span>
              </template>
            </el-table-column>

            <el-table-column label="名称" min-width="240" show-overflow-tooltip>
              <template #default="{ row }">
                <div class="job-name-cell">
                  <button
                    type="button"
                    class="job-name-link"
                    @click="openJobDrawer(row)"
                  >
                    {{ row.fullName || row.name }}
                  </button>
                  <span v-if="row.hasParameters" class="mini-tag">参数</span>
                  <span v-if="row.inQueue" class="mini-tag warn">排队中</span>
                  <span v-if="row.building" class="mini-tag running">构建中</span>
                </div>
              </template>
            </el-table-column>

            <el-table-column label="上次成功" width="150">
              <template #default="{ row }">
                <div v-if="row.lastSuccessfulBuild" class="time-build-cell tabular-nums">
                  <span>{{ formatRelativeTime(row.lastSuccessfulBuild.timestamp) }}</span>
                  <button
                    type="button"
                    class="build-num-link"
                    @click="openJobDrawer(row, row.lastSuccessfulBuild.number)"
                  >
                    #{{ row.lastSuccessfulBuild.number }}
                  </button>
                </div>
                <span v-else class="muted-cell">无</span>
              </template>
            </el-table-column>

            <el-table-column label="上次失败" width="150">
              <template #default="{ row }">
                <div v-if="row.lastFailedBuild" class="time-build-cell tabular-nums">
                  <span>{{ formatRelativeTime(row.lastFailedBuild.timestamp) }}</span>
                  <button
                    type="button"
                    class="build-num-link danger"
                    @click="openJobDrawer(row, row.lastFailedBuild.number)"
                  >
                    #{{ row.lastFailedBuild.number }}
                  </button>
                </div>
                <span v-else class="muted-cell">无</span>
              </template>
            </el-table-column>

            <el-table-column label="上次持续时间" width="118">
              <template #default="{ row }">
                <span class="tabular-nums duration-cell">
                  {{ formatDuration(row.lastBuild?.duration || 0) }}
                </span>
              </template>
            </el-table-column>

            <el-table-column label="操作" width="142" fixed="right" align="right">
              <template #default="{ row }">
                <div class="row-actions">
                  <button
                    type="button"
                    class="trigger-icon-btn"
                    :disabled="!row.buildable || triggeringJob === row.fullName"
                    :title="row.hasParameters ? '填写参数并触发构建' : '立即触发构建'"
                    @click="handleTriggerJob(row)"
                  >
                    <AppIcon name="play" :size="12" />
                  </button>
                  <el-button
                    size="small"
                    text
                    @click="openJobDrawer(row)"
                  >
                    历史/日志
                  </el-button>
                </div>
              </template>
            </el-table-column>
          </el-table>
        </div>
      </div>
    </div>

    <!-- 新增 / 编辑 Jenkins 实例弹窗 -->
    <el-dialog
      v-model="instanceModalVisible"
      :title="instanceForm.id ? '编辑 Jenkins 实例' : '绑定 Jenkins 实例'"
      width="520px"
      align-center
      append-to-body
      destroy-on-close
    >
      <el-form label-width="110px" size="default" class="inst-form">
        <el-form-item label="实例名称" required>
          <el-input v-model="instanceForm.name" placeholder="例如：测试环境 Jenkins / 生产发布机" />
        </el-form-item>
        <el-form-item label="Jenkins 地址" required>
          <el-input
            v-model="instanceForm.url"
            placeholder="例如：http://192.168.1.100:8080"
            clearable
          />
        </el-form-item>
        <el-form-item label="用户名">
          <el-input v-model="instanceForm.username" placeholder="例如：admin" />
        </el-form-item>
        <el-form-item label="API Token">
          <el-input
            v-model="instanceForm.apiToken"
            type="password"
            show-password
            autocomplete="off"
            :placeholder="instanceForm.id ? '留空表示沿用已加密保存的 Token' : '在 Jenkins 个人设置 → API Token 中生成'"
          />
          <div class="form-tip">
            用户名与 API Token 将复用本机 AES-256-GCM 密钥库加密落盘，不会明文回传前端。
          </div>
        </el-form-item>
        <el-form-item label="关联受控主机">
          <el-select
            v-model="instanceForm.serverId"
            :clearable="!serverId"
            :disabled="Boolean(serverId)"
            placeholder="可选：绑定到某台已接入的受控主机"
            style="width: 100%;"
          >
            <el-option
              v-for="srv in serverStore.servers"
              :key="srv.id"
              :label="`${srv.name} (${settingsStore.maskHost(srv.host, srv.port)})`"
              :value="srv.id"
            />
          </el-select>
          <div v-if="serverId" class="form-tip">
            当前处于单机详情页，已锁定关联当前服务器；如需添加其他主机的 Jenkins，请前往大盘顶部「Jenkins」中心。
          </div>
        </el-form-item>
        <el-form-item label="TLS 校验">
          <el-checkbox v-model="instanceForm.insecureSkipVerify">
            跳过自签名 HTTPS 证书校验（内网自签证书时开启）
          </el-checkbox>
        </el-form-item>
      </el-form>

      <div v-if="testResultMsg" class="test-result-box" :class="testResultOk ? 'ok' : 'err'">
        {{ testResultMsg }}
      </div>

      <template #footer>
        <div class="dialog-footer-split">
          <el-button :loading="testingConnection" @click="handleTestInstance">
            测试连接
          </el-button>
          <div>
            <el-button @click="instanceModalVisible = false">取消</el-button>
            <el-button type="primary" class="apple-btn primary-btn" :loading="savingInstance" @click="handleSaveInstance">
              保存并连接
            </el-button>
          </div>
        </div>
      </template>
    </el-dialog>

    <!-- 参数化构建弹窗 -->
    <el-dialog
      v-model="paramModalVisible"
      :title="`参数化构建：${paramJob?.fullName || ''}`"
      width="500px"
      align-center
      append-to-body
      destroy-on-close
    >
      <el-form v-if="paramJob" label-position="top" size="default">
        <el-form-item
          v-for="p in paramJob.parameters || []"
          :key="p.name"
          :label="p.name"
        >
          <template #label>
            <div class="param-label-row">
              <strong>{{ p.name }}</strong>
              <span class="param-type-pill">{{ p.type }}</span>
            </div>
          </template>

          <el-select
            v-if="p.type === 'choice'"
            v-model="paramValues[p.name]"
            style="width: 100%;"
          >
            <el-option v-for="c in p.choices || []" :key="c" :label="c" :value="c" />
          </el-select>
          <el-switch
            v-else-if="p.type === 'boolean'"
            v-model="paramValues[p.name]"
            active-value="true"
            inactive-value="false"
            active-text="true"
            inactive-text="false"
          />
          <el-input
            v-else-if="p.type === 'password'"
            v-model="paramValues[p.name]"
            type="password"
            show-password
            autocomplete="off"
          />
          <el-input
            v-else-if="p.type === 'text'"
            v-model="paramValues[p.name]"
            type="textarea"
            :rows="3"
          />
          <el-input
            v-else
            v-model="paramValues[p.name]"
          />
          <div v-if="p.description" class="form-tip">{{ p.description }}</div>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="paramModalVisible = false">取消</el-button>
        <el-button type="primary" class="apple-btn primary-btn" :loading="Boolean(triggeringJob)" @click="submitParamBuild">
          立即触发构建
        </el-button>
      </template>
    </el-dialog>

    <!-- 构建历史与实时增量控制台日志抽屉 -->
    <el-drawer
      v-model="jobDrawerVisible"
      :title="`构建历史与控制台日志：${drawerJobName}`"
      size="780px"
      append-to-body
      destroy-on-close
      @closed="stopConsolePolling"
    >
      <div class="drawer-layout" v-loading="jobDetailLoading">
        <div class="builds-sidebar">
          <div class="builds-head">
            <span>最近构建记录</span>
            <el-button size="small" text @click="reloadJobDetail">刷新</el-button>
          </div>
          <div v-if="jobDetail?.builds && jobDetail.builds.length > 0" class="builds-list">
            <button
              v-for="b in jobDetail.builds"
              :key="b.number"
              type="button"
              class="build-hist-item"
              :class="{ active: activeBuildNumber === b.number }"
              @click="selectBuildForConsole(b.number)"
            >
              <div class="bh-top">
                <span class="bh-num tabular-nums">#{{ b.number }}</span>
                <span class="bh-status" :class="buildResultClass(b)">
                  {{ b.building ? '构建中' : b.result || '未知' }}
                </span>
              </div>
              <div class="bh-meta tabular-nums">
                <span>{{ formatRelativeTime(b.timestamp) }}</span>
                <span>{{ formatDuration(b.duration) }}</span>
              </div>
            </button>
          </div>
          <div v-else class="side-empty">暂无构建记录</div>
        </div>

        <div class="console-pane">
          <div class="console-toolbar">
            <div class="console-info">
              <strong class="tabular-nums">#{{ activeBuildNumber || '-' }}</strong>
              <span v-if="consoleHasMore" class="live-pill">
                <span class="live-dot" />
                实时追加中
              </span>
              <span v-else-if="activeBuildNumber" class="done-pill">已完成</span>
            </div>
            <div class="console-actions">
              <el-checkbox v-model="autoScrollConsole" size="small">自动滚底</el-checkbox>
              <el-button
                v-if="consoleHasMore && activeBuildNumber"
                size="small"
                type="danger"
                plain
                @click="confirmStopBuild(drawerJobName, activeBuildNumber)"
              >
                中止构建
              </el-button>
              <el-button size="small" :disabled="!consoleText" @click="copyConsoleText">
                复制日志
              </el-button>
            </div>
          </div>

          <pre ref="consolePreRef" class="console-output">{{ consoleText || (consoleLoading ? '正在加载控制台日志...' : '请选择左侧某次构建查看输出日志') }}</pre>
        </div>
      </div>
    </el-drawer>
  </section>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import AppIcon from './AppIcon.vue'
import {
  type JenkinsInstanceItem,
  type JenkinsJobDetail,
  type JenkinsJobItem,
  type JenkinsOverview,
  type JenkinsQueueItem,
  type JenkinsRunningExecutor,
  type MiddlewareItem,
  type SaveJenkinsInstancePayload,
  cancelJenkinsQueueItem,
  deleteJenkinsInstance,
  getJenkinsBuildConsole,
  getJenkinsInstances,
  getJenkinsJobDetail,
  getJenkinsOverview,
  saveJenkinsInstance,
  stopJenkinsBuild,
  testJenkinsInstance,
  triggerJenkinsBuild
} from '../api'
import { useServerStore } from '../store/server'
import { useSettingsStore } from '../store/settings'

const props = defineProps<{
  serverId?: string
  serverHost?: string
  serverName?: string
  detectedJenkins?: MiddlewareItem | null
  detectingJenkins?: boolean
}>()

const emit = defineEmits<{
  (e: 'openAppStoreInstallJenkins'): void
}>()

const router = useRouter()
const serverStore = useServerStore()
const settingsStore = useSettingsStore()

const allInstances = ref<JenkinsInstanceItem[]>([])
const instancesLoading = ref(false)
const selectedInstanceId = ref('')

const overview = ref<JenkinsOverview | null>(null)
const overviewLoading = ref(false)
const overviewError = ref('')
const activeView = ref('all')
const statusFilter = ref<'all' | 'building' | 'success' | 'failed' | 'other'>('all')
const jobSearch = ref('')
const autoRefreshSec = ref(10)
let refreshTimer: number | null = null

const triggeringJob = ref('')
const cancelingQueueId = ref<number | null>(null)

// 实例编辑弹窗
const instanceModalVisible = ref(false)
const savingInstance = ref(false)
const testingConnection = ref(false)
const testResultMsg = ref('')
const testResultOk = ref(false)
const instanceForm = ref<SaveJenkinsInstancePayload>({
  name: '',
  url: '',
  username: 'admin',
  apiToken: '',
  insecureSkipVerify: false,
  serverId: ''
})

// 参数化构建弹窗
const paramModalVisible = ref(false)
const paramJob = ref<JenkinsJobItem | null>(null)
const paramValues = ref<Record<string, string>>({})

// 构建历史与控制台日志抽屉
const jobDrawerVisible = ref(false)
const drawerJobName = ref('')
const jobDetail = ref<JenkinsJobDetail | null>(null)
const jobDetailLoading = ref(false)
const activeBuildNumber = ref<number | null>(null)
const consoleText = ref('')
const consoleOffset = ref(0)
const consoleHasMore = ref(false)
const consoleLoading = ref(false)
const autoScrollConsole = ref(true)
const consolePreRef = ref<HTMLElement | null>(null)
let consolePollTimer: number | null = null

const extractUrlHostname = (rawUrl: string): string => {
  try {
    return new URL(rawUrl.trim()).hostname.toLowerCase()
  } catch {
    return ''
  }
}

const matchesCurrentServer = (inst: JenkinsInstanceItem): boolean => {
  if (!props.serverId) return true
  const boundId = (inst.serverId || '').trim()
  if (boundId) {
    return boundId === props.serverId
  }
  const host = (props.serverHost || '').trim().toLowerCase()
  if (!host) return false
  return extractUrlHostname(inst.url) === host
}

const instances = computed<JenkinsInstanceItem[]>(() => {
  if (!props.serverId) return allInstances.value
  return allInstances.value.filter(matchesCurrentServer)
})

const otherServerInstancesCount = computed(() => {
  if (!props.serverId) return 0
  return Math.max(0, allInstances.value.length - instances.value.length)
})

const currentInstance = computed(() =>
  instances.value.find((i) => i.id === selectedInstanceId.value) || null
)

const normalizedViews = computed(() => {
  const raw = overview.value?.views || []
  const seen = new Set<string>(['all'])
  const list = [{ name: 'all', url: '', active: activeView.value === 'all' }]
  for (const v of raw) {
    if (!v.name || v.name.toLowerCase() === 'all' || seen.has(v.name)) continue
    seen.add(v.name)
    list.push(v)
  }
  return list
})

const statusFilterOptions = computed(() => {
  const jobs = overview.value?.jobs || []
  const count = (pred: (j: JenkinsJobItem) => boolean) => jobs.filter(pred).length
  return [
    { id: 'all' as const, label: '全部', count: jobs.length },
    { id: 'building' as const, label: '构建中', count: count((j) => j.status === 'building' || j.inQueue) },
    { id: 'success' as const, label: '成功', count: count((j) => j.status === 'success') },
    { id: 'failed' as const, label: '失败', count: count((j) => j.status === 'failed' || j.status === 'unstable') },
    { id: 'other' as const, label: '其他', count: count((j) => ['aborted', 'disabled', 'notbuilt'].includes(j.status)) }
  ]
})

const filteredJobs = computed(() => {
  const jobs = overview.value?.jobs || []
  const q = jobSearch.value.trim().toLowerCase()
  return jobs.filter((j) => {
    if (statusFilter.value === 'building' && j.status !== 'building' && !j.inQueue) return false
    if (statusFilter.value === 'success' && j.status !== 'success') return false
    if (statusFilter.value === 'failed' && j.status !== 'failed' && j.status !== 'unstable') return false
    if (statusFilter.value === 'other' && !['aborted', 'disabled', 'notbuilt'].includes(j.status)) return false
    if (q) {
      const target = `${j.fullName} ${j.name}`.toLowerCase()
      if (!target.includes(q)) return false
    }
    return true
  })
})

const formatJenkinsUrl = (url: string) => {
  if (!settingsStore.hideSensitive) return url
  return url.replace(/^((?:https?:\/\/)?)([^/:]+)(:\d+)?/, '$1•••.•••.•••.•••$3')
}

const formatClockTime = (iso: string) => {
  try {
    return new Date(iso).toLocaleTimeString('zh-CN', { hour12: false })
  } catch {
    return ''
  }
}

const formatRelativeTime = (ts?: number) => {
  if (!ts || ts <= 0) return '无'
  const diffSec = Math.max(0, Math.floor((Date.now() - ts) / 1000))
  if (diffSec < 60) return `${diffSec} 秒前`
  if (diffSec < 3600) return `${Math.floor(diffSec / 60)} 分 ${diffSec % 60} 秒前`
  if (diffSec < 86400) return `${Math.floor(diffSec / 3600)} 小时前`
  const days = Math.floor(diffSec / 86400)
  if (days < 30) return `${days} 天前`
  if (days < 365) return `${Math.floor(days / 30)} 月 ${days % 30} 天前`
  return `${Math.floor(days / 365)} 年 ${Math.floor((days % 365) / 30)} 月前`
}

const formatDuration = (ms?: number) => {
  if (!ms || ms <= 0) return '-'
  const sec = Math.round(ms / 1000)
  if (sec < 60) return `${sec} 秒`
  const min = Math.floor(sec / 60)
  const remSec = sec % 60
  if (min < 60) return `${min} 分 ${remSec} 秒`
  return `${Math.floor(min / 60)} 小时 ${min % 60} 分`
}

const statusLabel = (status: string) => {
  switch (status) {
    case 'success': return '上次构建成功'
    case 'failed': return '上次构建失败'
    case 'unstable': return '上次构建不稳定'
    case 'building': return '正在构建中'
    case 'aborted': return '已中止'
    case 'disabled': return '已禁用'
    default: return '尚未构建'
  }
}

const healthClass = (score: number) => {
  if (score >= 80) return 'good'
  if (score >= 50) return 'warn'
  return 'bad'
}

const buildResultClass = (b: { building: boolean; result: string }) => {
  if (b.building) return 'running'
  if (b.result === 'SUCCESS') return 'ok'
  if (b.result === 'FAILURE') return 'err'
  if (b.result === 'UNSTABLE') return 'warn'
  return 'muted'
}

const clearAutoRefresh = () => {
  if (refreshTimer !== null) {
    window.clearInterval(refreshTimer)
    refreshTimer = null
  }
}

const setupAutoRefresh = () => {
  clearAutoRefresh()
  if (autoRefreshSec.value > 0 && selectedInstanceId.value) {
    refreshTimer = window.setInterval(() => {
      if (!document.hidden && selectedInstanceId.value && !overviewLoading.value) {
        fetchOverview(true)
      }
    }, autoRefreshSec.value * 1000)
  }
}

const loadInstances = async (preferServerId?: string) => {
  instancesLoading.value = true
  try {
    if (serverStore.servers.length === 0) {
      await serverStore.loadServers().catch(() => {})
    }
    const res = await getJenkinsInstances()
    allInstances.value = res.data || []
    const scoped = instances.value
    const targetServer = preferServerId ?? props.serverId
    if (scoped.length > 0) {
      const bound = targetServer
        ? scoped.find((i) => i.serverId === targetServer)
        : null
      const stillValid = scoped.some((i) => i.id === selectedInstanceId.value)
      if (bound && !stillValid) {
        selectedInstanceId.value = bound.id
      } else if (!stillValid) {
        selectedInstanceId.value = scoped[0].id
      }
      await fetchOverview(false)
      setupAutoRefresh()
    } else {
      selectedInstanceId.value = ''
      overview.value = null
      overviewError.value = ''
      clearAutoRefresh()
    }
  } catch (err: any) {
    ElMessage.error(`加载 Jenkins 实例列表失败: ${err.message}`)
  } finally {
    instancesLoading.value = false
  }
}

const fetchOverview = async (silent = false) => {
  if (!selectedInstanceId.value) return
  if (!silent) overviewLoading.value = true
  overviewError.value = ''
  try {
    const res = await getJenkinsOverview(selectedInstanceId.value, activeView.value)
    overview.value = res.data
  } catch (err: any) {
    overviewError.value = err.message || '连接 Jenkins 失败'
  } finally {
    if (!silent) overviewLoading.value = false
  }
}

const handleInstanceChange = () => {
  activeView.value = 'all'
  statusFilter.value = 'all'
  jobSearch.value = ''
  fetchOverview(false)
  setupAutoRefresh()
}

const switchView = (viewName: string) => {
  if (activeView.value === viewName) return
  activeView.value = viewName
  fetchOverview(false)
}

const openCreateInstance = (preset?: { name?: string; url?: string; serverId?: string }) => {
  testResultMsg.value = ''
  testResultOk.value = false
  instanceForm.value = {
    name: preset?.name || (props.serverName ? `${props.serverName} Jenkins` : ''),
    url: preset?.url || (props.serverHost ? `http://${props.serverHost}:8080` : ''),
    username: 'admin',
    apiToken: '',
    insecureSkipVerify: false,
    serverId: preset?.serverId ?? props.serverId ?? ''
  }
  instanceModalVisible.value = true
}

const quickBindDetectedJenkins = () => {
  const port = props.detectedJenkins?.port || 8080
  openCreateInstance({
    name: props.serverName ? `${props.serverName} Jenkins` : 'Jenkins',
    url: props.serverHost ? `http://${props.serverHost}:${port}` : '',
    serverId: props.serverId || ''
  })
}

const openEditInstance = (inst: JenkinsInstanceItem) => {
  testResultMsg.value = ''
  testResultOk.value = false
  instanceForm.value = {
    id: inst.id,
    name: inst.name,
    url: inst.url,
    username: inst.username,
    apiToken: '',
    insecureSkipVerify: inst.insecureSkipVerify,
    serverId: inst.serverId || ''
  }
  instanceModalVisible.value = true
}

const handleTestInstance = async () => {
  if (!instanceForm.value.url.trim()) {
    ElMessage.warning('请先填写 Jenkins 地址')
    return
  }
  testingConnection.value = true
  testResultMsg.value = ''
  try {
    const res = await testJenkinsInstance(instanceForm.value)
    testResultOk.value = true
    testResultMsg.value = `连接成功！Jenkins v${res.data.version || '未知'} · 执行器 ${res.data.numExecutors} 个 · 视图 ${res.data.viewsCount} 个 · 延迟 ${res.data.latencyMs}ms`
  } catch (err: any) {
    testResultOk.value = false
    testResultMsg.value = `连接失败：${err.message}`
  } finally {
    testingConnection.value = false
  }
}

const handleSaveInstance = async () => {
  if (!instanceForm.value.name.trim() || !instanceForm.value.url.trim()) {
    ElMessage.warning('请填写实例名称与 Jenkins 地址')
    return
  }
  savingInstance.value = true
  try {
    const payload: SaveJenkinsInstancePayload = {
      ...instanceForm.value,
      serverId: props.serverId ? props.serverId : (instanceForm.value.serverId || '')
    }
    const res = await saveJenkinsInstance(payload)
    ElMessage.success(res.message || '保存成功')
    instanceModalVisible.value = false
    selectedInstanceId.value = res.data.id
    await loadInstances(props.serverId)
  } catch (err: any) {
    ElMessage.error(`保存失败: ${err.message}`)
  } finally {
    savingInstance.value = false
  }
}

const confirmDeleteInstance = async (inst: JenkinsInstanceItem) => {
  try {
    await ElMessageBox.confirm(
      `确定删除 Jenkins 实例「${inst.name}」的本地连接配置吗？（不会影响远端 Jenkins 服务本身）`,
      '删除实例配置',
      { type: 'warning', confirmButtonText: '确认删除', cancelButtonText: '取消' }
    )
    await deleteJenkinsInstance(inst.id)
    ElMessage.success('已删除实例配置')
    selectedInstanceId.value = ''
    await loadInstances(props.serverId)
  } catch {
    // 用户取消
  }
}

const handleTriggerJob = async (job: JenkinsJobItem) => {
  if (job.hasParameters && job.parameters && job.parameters.length > 0) {
    paramJob.value = job
    const init: Record<string, string> = {}
    for (const p of job.parameters) {
      if (p.type === 'choice' && !p.defaultValue && p.choices && p.choices.length > 0) {
        init[p.name] = p.choices[0]
      } else if (p.type === 'boolean') {
        init[p.name] = p.defaultValue === 'true' ? 'true' : 'false'
      } else {
        init[p.name] = p.defaultValue || ''
      }
    }
    paramValues.value = init
    paramModalVisible.value = true
    return
  }

  try {
    await ElMessageBox.confirm(
      `确认立即触发 Jenkins 构建任务「${job.fullName || job.name}」？`,
      '触发构建确认',
      { type: 'info', confirmButtonText: '确认触发', cancelButtonText: '取消' }
    )
    triggeringJob.value = job.fullName || job.name
    await triggerJenkinsBuild(selectedInstanceId.value, job.fullName || job.name)
    ElMessage.success(`已触发构建：${job.fullName || job.name}`)
    setTimeout(() => fetchOverview(true), 1200)
  } catch (err: any) {
    if (err && err !== 'cancel' && err !== 'close' && err.message) {
      ElMessage.error(`触发构建失败: ${err.message}`)
    }
  } finally {
    triggeringJob.value = ''
  }
}

const submitParamBuild = async () => {
  if (!paramJob.value) return
  const jobName = paramJob.value.fullName || paramJob.value.name
  triggeringJob.value = jobName
  try {
    await triggerJenkinsBuild(selectedInstanceId.value, jobName, paramValues.value)
    ElMessage.success(`已提交参数化构建：${jobName}`)
    paramModalVisible.value = false
    setTimeout(() => fetchOverview(true), 1200)
  } catch (err: any) {
    ElMessage.error(`触发构建失败: ${err.message}`)
  } finally {
    triggeringJob.value = ''
  }
}

const confirmStopBuild = async (jobName: string, buildNumber: number) => {
  try {
    await ElMessageBox.confirm(
      `确认中止正在执行的构建「${jobName} #${buildNumber}」？`,
      '中止构建确认',
      { type: 'warning', confirmButtonText: '确认中止', cancelButtonText: '取消' }
    )
    await stopJenkinsBuild(selectedInstanceId.value, jobName, buildNumber)
    ElMessage.success(`已发送中止请求：${jobName} #${buildNumber}`)
    setTimeout(() => fetchOverview(true), 1000)
  } catch (err: any) {
    if (err && err !== 'cancel' && err !== 'close' && err.message) {
      ElMessage.error(`中止构建失败: ${err.message}`)
    }
  }
}

const handleCancelQueue = async (q: JenkinsQueueItem) => {
  try {
    await ElMessageBox.confirm(
      `确认取消排队任务「${q.taskName}」？`,
      '取消排队',
      { type: 'warning', confirmButtonText: '确认取消', cancelButtonText: '保留' }
    )
    cancelingQueueId.value = q.id
    await cancelJenkinsQueueItem(selectedInstanceId.value, q.id, q.taskName)
    ElMessage.success(`已取消排队：${q.taskName}`)
    fetchOverview(true)
  } catch (err: any) {
    if (err && err !== 'cancel' && err !== 'close' && err.message) {
      ElMessage.error(`取消排队失败: ${err.message}`)
    }
  } finally {
    cancelingQueueId.value = null
  }
}

const stopConsolePolling = () => {
  if (consolePollTimer !== null) {
    window.clearInterval(consolePollTimer)
    consolePollTimer = null
  }
}

const openJobDrawer = async (job: JenkinsJobItem, preferredBuild?: number) => {
  drawerJobName.value = job.fullName || job.name
  jobDetail.value = null
  activeBuildNumber.value = preferredBuild || job.lastBuild?.number || null
  consoleText.value = ''
  consoleOffset.value = 0
  consoleHasMore.value = false
  jobDrawerVisible.value = true
  await reloadJobDetail(activeBuildNumber.value || undefined)
}

const openBuildConsoleFromExecutor = async (ex: JenkinsRunningExecutor) => {
  drawerJobName.value = ex.jobName
  jobDetail.value = null
  activeBuildNumber.value = ex.buildNumber
  consoleText.value = ''
  consoleOffset.value = 0
  consoleHasMore.value = true
  jobDrawerVisible.value = true
  await reloadJobDetail(ex.buildNumber)
}

const reloadJobDetail = async (preferredBuild?: number) => {
  if (!selectedInstanceId.value || !drawerJobName.value) return
  jobDetailLoading.value = true
  try {
    const res = await getJenkinsJobDetail(selectedInstanceId.value, drawerJobName.value)
    jobDetail.value = res.data
    const targetBuild =
      preferredBuild || activeBuildNumber.value || res.data.builds?.[0]?.number || null
    if (targetBuild) {
      await selectBuildForConsole(targetBuild)
    }
  } catch (err: any) {
    ElMessage.error(`加载任务详情失败: ${err.message}`)
  } finally {
    jobDetailLoading.value = false
  }
}

const selectBuildForConsole = async (buildNum: number) => {
  stopConsolePolling()
  activeBuildNumber.value = buildNum
  consoleText.value = ''
  consoleOffset.value = 0
  consoleHasMore.value = false
  await fetchConsoleChunk()
  if (consoleHasMore.value) {
    consolePollTimer = window.setInterval(() => {
      if (jobDrawerVisible.value && consoleHasMore.value && !consoleLoading.value) {
        fetchConsoleChunk()
      } else if (!consoleHasMore.value) {
        stopConsolePolling()
      }
    }, 2000)
  }
}

const fetchConsoleChunk = async () => {
  if (!selectedInstanceId.value || !drawerJobName.value || !activeBuildNumber.value) return
  consoleLoading.value = true
  try {
    const res = await getJenkinsBuildConsole(
      selectedInstanceId.value,
      drawerJobName.value,
      activeBuildNumber.value,
      consoleOffset.value
    )
    if (res.data.text) {
      consoleText.value += res.data.text
      if (res.data.truncated) {
        consoleText.value += '\n...(单次日志超过 256 KB，已截断)\n'
      }
    }
    consoleOffset.value = res.data.nextStart
    consoleHasMore.value = res.data.hasMore
    if (autoScrollConsole.value) {
      await nextTick()
      if (consolePreRef.value) {
        consolePreRef.value.scrollTop = consolePreRef.value.scrollHeight
      }
    }
  } catch (err: any) {
    consoleHasMore.value = false
    stopConsolePolling()
    if (!consoleText.value) {
      consoleText.value = `[读取控制台日志失败] ${err.message}`
    }
  } finally {
    consoleLoading.value = false
  }
}

const copyConsoleText = async () => {
  if (!consoleText.value) return
  try {
    await navigator.clipboard.writeText(consoleText.value)
    ElMessage.success('已复制控制台日志')
  } catch {
    ElMessage.warning('剪贴板写入失败，请手动选取复制')
  }
}

watch(
  () => [props.serverId, props.serverHost] as const,
  ([nextId]) => {
    selectedInstanceId.value = ''
    overview.value = null
    overviewError.value = ''
    clearAutoRefresh()
    loadInstances(nextId)
  }
)

onMounted(() => {
  loadInstances(props.serverId)
})

onBeforeUnmount(() => {
  clearAutoRefresh()
  stopConsolePolling()
})

defineExpose({
  openBindModal: (preset?: { name?: string; url?: string; serverId?: string }) => {
    openCreateInstance(preset)
  },
  refresh: () => loadInstances(props.serverId)
})
</script>

<style scoped>
.jenkins-panel {
  display: flex;
  flex-direction: column;
  gap: 12px;
  flex: 1;
  height: 100%;
  min-height: 0;
  overflow: hidden;
}

.guide-banner {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 12px;
  padding: 12px 16px;
  border-radius: var(--radius-lg);
  border: 1px solid var(--border-hairline);
  background: var(--bg-surface);
}

.guide-banner.detected {
  background: var(--status-ok-bg);
  border-color: var(--status-ok-border);
}

.guide-banner.missing {
  background: var(--status-warn-bg);
  border-color: var(--status-warn-border);
}

.guide-left {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  min-width: 0;
  flex: 1;
}

.guide-icon {
  margin-top: 2px;
  flex-shrink: 0;
}

.guide-icon.ok {
  color: var(--status-ok);
}

.guide-icon.warn {
  color: var(--status-warn);
}

.guide-text {
  display: flex;
  flex-direction: column;
  gap: 2px;
  font-size: 12.5px;
  color: var(--ink-secondary);
}

.guide-text strong {
  font-size: 13px;
  color: var(--ink-primary);
}

.guide-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;
}

.jk-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 10px;
  padding: 12px 16px;
  background: var(--bg-surface);
  border: 1px solid var(--border-hairline);
  border-radius: var(--radius-lg);
  box-shadow: var(--shadow-card);
  flex-shrink: 0;
}

.jk-header-left,
.jk-header-right {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}

.instance-selector-wrap {
  display: flex;
  align-items: center;
  gap: 8px;
}

.field-mini-label {
  font-size: 12px;
  font-weight: 500;
  color: var(--ink-muted);
  white-space: nowrap;
}

.inst-option {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.inst-option-url {
  font-size: 11px;
  color: var(--ink-muted);
}

.ver-pill,
.time-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 24px;
  padding: 0 9px;
  border-radius: var(--radius-pill);
  font-size: 11.5px;
  background: var(--bg-subtle);
  color: var(--ink-secondary);
  border: 1px solid var(--border-hairline);
}

.ver-pill.error {
  color: var(--status-danger);
  background: var(--status-danger-bg);
  border-color: var(--status-danger-border);
}

.status-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
}

.status-dot.ok {
  background: var(--status-ok);
}

.status-dot.err {
  background: var(--status-danger);
}

.empty-stage-card {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  padding: 56px 24px;
  background: var(--bg-surface);
  border: 1px dashed var(--border-strong);
  border-radius: var(--radius-lg);
  text-align: center;
  gap: 12px;
}

.empty-icon {
  width: 56px;
  height: 56px;
  border-radius: 14px;
  display: flex;
  align-items: center;
  justify-content: center;
  background: var(--accent-primary-soft);
  color: var(--accent-primary);
}

.empty-icon.detected-icon {
  background: var(--status-ok-bg);
  color: var(--status-ok);
  border: 1px solid var(--status-ok-border);
}

.detected-meta-pill {
  padding: 4px 12px;
  border-radius: var(--radius-pill);
  font-size: 12px;
  font-weight: 600;
  color: var(--status-ok);
  background: var(--status-ok-bg);
  border: 1px solid var(--status-ok-border);
}

.other-center-hint {
  margin-top: 4px;
}

.empty-title {
  font-size: 16px;
  font-weight: 600;
  color: var(--ink-primary);
}

.empty-desc {
  max-width: 480px;
  font-size: 13px;
  line-height: 1.6;
  color: var(--ink-secondary);
}

.empty-btns {
  display: flex;
  gap: 10px;
  margin-top: 6px;
}

.jk-workspace {
  display: grid;
  grid-template-columns: 272px minmax(0, 1fr);
  gap: 14px;
  align-items: stretch;
  flex: 1;
  min-height: 0;
  overflow: hidden;
}

@media (max-width: 980px) {
  .jk-workspace {
    grid-template-columns: 1fr;
    overflow-y: auto;
  }
}

.jk-side {
  display: flex;
  flex-direction: column;
  gap: 12px;
  min-height: 0;
  overflow-y: auto;
  padding-right: 2px;
}

.side-card {
  background: var(--bg-surface);
  border: 1px solid var(--border-hairline);
  border-radius: var(--radius-lg);
  box-shadow: var(--shadow-card);
  overflow: hidden;
}

.side-card-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 10px 14px;
  border-bottom: 1px solid var(--border-hairline);
  background: var(--bg-subtle);
}

.side-title {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--ink-primary);
}

.side-badge {
  font-size: 11px;
  font-weight: 600;
  padding: 1px 7px;
  border-radius: var(--radius-pill);
  background: var(--bg-surface);
  color: var(--ink-secondary);
  border: 1px solid var(--border-hairline);
}

.side-badge.accent {
  background: var(--accent-primary-soft);
  color: var(--accent-primary);
  border-color: var(--accent-primary);
}

.side-empty {
  padding: 18px 14px;
  font-size: 12px;
  color: var(--ink-muted);
  text-align: center;
}

.queue-list,
.exec-list {
  display: flex;
  flex-direction: column;
}

.queue-item {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 8px;
  padding: 10px 12px;
  border-bottom: 1px solid var(--border-hairline);
}

.queue-item:last-child {
  border-bottom: none;
}

.queue-main {
  min-width: 0;
  flex: 1;
}

.queue-name {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--ink-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.queue-why {
  font-size: 11px;
  color: var(--ink-muted);
  margin-top: 2px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.queue-time {
  font-size: 10.5px;
  color: var(--ink-muted);
  margin-top: 3px;
}

.exec-item {
  padding: 10px 12px;
  border-bottom: 1px solid var(--border-hairline);
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.exec-item:last-child {
  border-bottom: none;
}

.exec-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
}

.exec-link {
  display: flex;
  align-items: center;
  gap: 5px;
  min-width: 0;
  flex: 1;
  border: none;
  background: transparent;
  padding: 0;
  color: var(--accent-primary);
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
  text-align: left;
}

.exec-link:hover {
  text-decoration: underline;
}

.exec-name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.exec-num {
  color: var(--ink-secondary);
  flex-shrink: 0;
}

.exec-stop-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 20px;
  height: 20px;
  border-radius: 50%;
  border: 1px solid var(--status-danger-border);
  background: var(--status-danger-bg);
  color: var(--status-danger);
  cursor: pointer;
  flex-shrink: 0;
}

.exec-bar-track {
  height: 6px;
  border-radius: 999px;
  background: var(--bg-subtle);
  overflow: hidden;
}

.exec-bar-fill {
  height: 100%;
  border-radius: 999px;
  background: var(--accent-primary);
  transition: width 0.3s ease;
}

.exec-bar-fill.indeterminate {
  width: 42%;
  animation: jk-indeterminate 1.4s ease-in-out infinite;
}

@keyframes jk-indeterminate {
  0% { transform: translateX(-100%); }
  100% { transform: translateX(260%); }
}

.exec-meta {
  display: flex;
  justify-content: space-between;
  font-size: 11px;
  color: var(--ink-muted);
}

.side-warn {
  padding: 9px 12px;
  border-radius: var(--radius-md);
  border: 1px solid var(--status-warn-border);
  background: var(--status-warn-bg);
  color: var(--status-warn);
  font-size: 11.5px;
  line-height: 1.5;
}

.jk-main {
  display: flex;
  flex-direction: column;
  gap: 12px;
  min-width: 0;
  min-height: 0;
  height: 100%;
  overflow: hidden;
}

.error-banner {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 10px 14px;
  border-radius: var(--radius-md);
  border: 1px solid var(--status-danger-border);
  background: var(--status-danger-bg);
  color: var(--status-danger);
  font-size: 12.5px;
}

.error-left {
  display: flex;
  align-items: center;
  gap: 8px;
}

.views-bar {
  display: flex;
  align-items: center;
  gap: 6px;
  overflow-x: auto;
  padding: 4px;
  background: var(--seg-track-bg);
  border: 1px solid var(--seg-track-border);
  border-radius: var(--radius-md);
  flex-shrink: 0;
}

.view-tab {
  padding: 6px 13px;
  border-radius: 7px;
  border: 1px solid transparent;
  background: transparent;
  color: var(--ink-secondary);
  font-size: 12.5px;
  font-weight: 500;
  cursor: pointer;
  white-space: nowrap;
  transition: all 0.14s ease;
}

.view-tab:hover {
  color: var(--ink-primary);
}

.view-tab.active {
  background: var(--seg-active-bg);
  color: var(--seg-active-text);
  border-color: var(--seg-active-border);
  box-shadow: var(--seg-active-shadow);
  font-weight: 600;
}

.jobs-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 10px;
  flex-shrink: 0;
}

.status-filters {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.sf-chip {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 28px;
  padding: 0 11px;
  border-radius: var(--radius-pill);
  border: 1px solid var(--border-hairline);
  background: var(--bg-surface);
  color: var(--ink-secondary);
  font-size: 12px;
  cursor: pointer;
  transition: all 0.14s ease;
}

.sf-chip:hover {
  border-color: var(--border-strong);
  color: var(--ink-primary);
}

.sf-chip.active {
  background: var(--chip-active-bg);
  border-color: var(--chip-active-border);
  color: var(--chip-active-text);
}

.sf-count {
  font-size: 11px;
  opacity: 0.78;
}

.jobs-table-wrap {
  background: var(--bg-surface);
  border: 1px solid var(--border-hairline);
  border-radius: var(--radius-lg);
  overflow: hidden;
  box-shadow: var(--shadow-card);
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
}

.jobs-table-wrap :deep(.el-table) {
  flex: 1;
  min-height: 0;
}

.job-status-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 22px;
  height: 22px;
  border-radius: 50%;
}

.job-status-icon.success {
  color: var(--status-ok);
  background: var(--status-ok-bg);
}

.job-status-icon.failed {
  color: var(--status-danger);
  background: var(--status-danger-bg);
}

.job-status-icon.unstable {
  color: var(--status-warn);
  background: var(--status-warn-bg);
}

.job-status-icon.building {
  background: var(--accent-primary-soft);
}

.spin-dot {
  width: 11px;
  height: 11px;
  border-radius: 50%;
  border: 2px solid var(--accent-primary);
  border-top-color: transparent;
  animation: jk-spin 0.8s linear infinite;
}

@keyframes jk-spin {
  to { transform: rotate(360deg); }
}

.plain-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: var(--ink-muted);
}

.health-pill {
  font-size: 11px;
  font-weight: 600;
  padding: 1px 6px;
  border-radius: 5px;
}

.health-pill.good {
  color: var(--status-ok);
  background: var(--status-ok-bg);
}

.health-pill.warn {
  color: var(--status-warn);
  background: var(--status-warn-bg);
}

.health-pill.bad {
  color: var(--status-danger);
  background: var(--status-danger-bg);
}

.job-name-cell {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}

.job-name-link {
  border: none;
  background: transparent;
  padding: 0;
  color: var(--accent-primary);
  font-size: 12.5px;
  font-weight: 500;
  cursor: pointer;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.job-name-link:hover {
  text-decoration: underline;
}

.mini-tag {
  font-size: 10px;
  padding: 0 5px;
  line-height: 17px;
  border-radius: 4px;
  background: var(--bg-subtle);
  color: var(--ink-muted);
  border: 1px solid var(--border-hairline);
  flex-shrink: 0;
}

.mini-tag.warn {
  color: var(--status-warn);
  background: var(--status-warn-bg);
  border-color: var(--status-warn-border);
}

.mini-tag.running {
  color: var(--accent-primary);
  background: var(--accent-primary-soft);
  border-color: var(--accent-primary);
}

.time-build-cell {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  color: var(--ink-secondary);
}

.build-num-link {
  border: none;
  background: transparent;
  padding: 0;
  color: var(--accent-primary);
  font-size: 11.5px;
  font-weight: 600;
  cursor: pointer;
}

.build-num-link.danger {
  color: var(--status-danger);
}

.build-num-link:hover {
  text-decoration: underline;
}

.muted-cell {
  color: var(--ink-muted);
  font-size: 12px;
}

.duration-cell {
  color: var(--ink-secondary);
  font-size: 12px;
}

.row-actions {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 4px;
}

.trigger-icon-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 26px;
  height: 26px;
  border-radius: 6px;
  border: 1px solid var(--status-ok-border);
  background: var(--status-ok-bg);
  color: var(--status-ok);
  cursor: pointer;
  transition: all 0.14s ease;
}

.trigger-icon-btn:hover:not(:disabled) {
  background: var(--status-ok);
  color: #ffffff;
}

.trigger-icon-btn:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}

.form-tip {
  margin-top: 4px;
  font-size: 11.5px;
  color: var(--ink-muted);
  line-height: 1.45;
}

.test-result-box {
  margin-top: 8px;
  padding: 9px 12px;
  border-radius: 8px;
  font-size: 12px;
  line-height: 1.5;
}

.test-result-box.ok {
  background: var(--status-ok-bg);
  color: var(--status-ok);
  border: 1px solid var(--status-ok-border);
}

.test-result-box.err {
  background: var(--status-danger-bg);
  color: var(--status-danger);
  border: 1px solid var(--status-danger-border);
}

.dialog-footer-split {
  display: flex;
  align-items: center;
  justify-content: space-between;
  width: 100%;
}

.param-label-row {
  display: inline-flex;
  align-items: center;
  gap: 8px;
}

.param-type-pill {
  font-size: 10.5px;
  padding: 0 6px;
  border-radius: 4px;
  background: var(--bg-subtle);
  color: var(--ink-muted);
}

.drawer-layout {
  display: grid;
  grid-template-columns: 200px minmax(0, 1fr);
  gap: 12px;
  height: calc(100vh - 108px);
}

.builds-sidebar {
  display: flex;
  flex-direction: column;
  border: 1px solid var(--border-hairline);
  border-radius: var(--radius-md);
  background: var(--bg-canvas);
  overflow: hidden;
}

.builds-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 8px 10px;
  border-bottom: 1px solid var(--border-hairline);
  font-size: 12px;
  font-weight: 600;
  color: var(--ink-primary);
}

.builds-list {
  flex: 1;
  overflow-y: auto;
  padding: 6px;
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.build-hist-item {
  width: 100%;
  border: 1px solid transparent;
  background: transparent;
  border-radius: 7px;
  padding: 7px 8px;
  text-align: left;
  cursor: pointer;
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.build-hist-item:hover {
  background: var(--bg-hover);
}

.build-hist-item.active {
  background: var(--accent-primary-soft);
  border-color: var(--accent-primary);
}

.bh-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.bh-num {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--ink-primary);
}

.bh-status {
  font-size: 10.5px;
  font-weight: 600;
}

.bh-status.ok { color: var(--status-ok); }
.bh-status.err { color: var(--status-danger); }
.bh-status.warn { color: var(--status-warn); }
.bh-status.running { color: var(--accent-primary); }
.bh-status.muted { color: var(--ink-muted); }

.bh-meta {
  display: flex;
  justify-content: space-between;
  font-size: 10.5px;
  color: var(--ink-muted);
}

.console-pane {
  display: flex;
  flex-direction: column;
  min-width: 0;
  border: 1px solid var(--border-hairline);
  border-radius: var(--radius-md);
  background: var(--bg-canvas);
  overflow: hidden;
}

.console-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 8px;
  padding: 8px 12px;
  border-bottom: 1px solid var(--border-hairline);
  background: var(--bg-subtle);
}

.console-info,
.console-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}

.live-pill {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 11px;
  color: var(--status-ok);
  background: var(--status-ok-bg);
  padding: 1px 7px;
  border-radius: var(--radius-pill);
}

.live-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--status-ok);
  animation: jk-spin 1.2s linear infinite;
}

.done-pill {
  font-size: 11px;
  color: var(--ink-muted);
}

.console-output {
  flex: 1;
  margin: 0;
  padding: 12px;
  overflow: auto;
  background: #0d1117;
  color: #e6edf3;
  font-family: var(--font-mono);
  font-size: 11.5px;
  line-height: 1.55;
  white-space: pre-wrap;
  word-break: break-all;
}

.mono-val {
  font-family: var(--font-mono);
}
</style>
