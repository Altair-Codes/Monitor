<template>
  <section class="appstore-panel">
    <div class="store-header">
      <div>
        <h1 class="panel-title">服务器应用商店</h1>
        <p class="panel-subtitle">
          预置常用 CI/CD、数据库、缓存与对象存储模板；所有下载与安装均需通过环境预检与<strong>双重确认</strong>后才执行。
        </p>
      </div>
      <div class="store-header-actions">
        <el-input
          v-model="searchQuery"
          size="small"
          clearable
          placeholder="搜索应用名称或用途..."
          style="width: 210px;"
        />
        <el-button
          size="small"
          class="apple-btn"
          :loading="loading"
          @click="fetchCatalog(true)"
        >
          <AppIcon name="refresh" :size="13" style="margin-right: 4px;" />
          刷新检测状态
        </el-button>
      </div>
    </div>

    <!-- 宿主机 Docker 引擎状态横幅 -->
    <div
      v-if="hostEnv"
      class="docker-env-banner"
      :class="hostEnv.dockerRunning ? 'ready' : hostEnv.dockerInstalled ? 'stopped' : 'missing'"
    >
      <div class="deb-info">
        <span class="deb-dot" />
        <template v-if="hostEnv.dockerRunning">
          <strong>Docker 引擎运行中</strong>
          <span v-if="hostEnv.dockerVersion" class="mono-val deb-ver">v{{ hostEnv.dockerVersion }}</span>
          <span v-if="hostEnv.composeVersion" class="mono-val deb-ver">Compose v{{ hostEnv.composeVersion }}</span>
          <span class="deb-desc">支持容器部署的应用将默认装入 Docker，所有安装均需双重确认。</span>
        </template>
        <template v-else-if="hostEnv.dockerInstalled">
          <strong>检测到 Docker 已安装但服务未启动</strong>
          <span class="deb-desc">请先启动 Docker 守护进程，方可将应用安装为 Docker 容器。</span>
        </template>
        <template v-else>
          <strong>尚未检测到 Docker 引擎</strong>
          <span class="deb-desc">可先通过双重确认安装 Docker CE + Compose v2，随后即可将全部应用一键装入 Docker 容器。</span>
        </template>
      </div>
      <div v-if="!hostEnv.dockerRunning" class="deb-actions">
        <el-button
          size="small"
          :type="hostEnv.dockerInstalled ? 'warning' : 'primary'"
          class="apple-btn"
          @click="openInstallForApp('docker')"
        >
          {{ hostEnv.dockerInstalled ? '修复并启动 Docker（双重确认）' : '一键安装 Docker 引擎' }}
        </el-button>
      </div>
    </div>

    <!-- 分类筛选条 -->
    <div class="cat-strip">
      <button
        v-for="cat in categories"
        :key="cat"
        type="button"
        class="cat-chip tabular-nums"
        :class="{ active: activeCategory === cat }"
        @click="activeCategory = cat"
      >
        {{ cat === 'all' ? `全部 (${catalog.length})` : `${cat} (${countByCategory(cat)})` }}
      </button>
    </div>

    <!-- 最近安装任务快捷栏 -->
    <div v-if="recentTasks.length > 0" class="tasks-strip">
      <span class="tasks-strip-label">最近安装记录：</span>
      <button
        v-for="t in recentTasks.slice(0, 4)"
        :key="t.id"
        type="button"
        class="task-pill tabular-nums"
        :class="t.status"
        @click="openTaskLogModal(t)"
      >
        <span class="tp-dot" />
        <span>{{ t.appName }} ({{ t.deployMode }})</span>
        <span class="tp-state">{{ taskStateLabel(t.status) }}</span>
      </button>
    </div>

    <!-- 应用卡片网格（独立滚动区，顶部搜索与分类筛选条冻结） -->
    <div class="app-grid-scroll" v-loading="loading">
      <div v-if="filteredCatalog.length > 0" class="app-grid">
      <article
        v-for="app in filteredCatalog"
        :key="app.id"
        class="app-card"
        :class="{ installed: app.installed }"
      >
        <div class="app-card-head">
          <div class="app-brand">
            <div class="app-badge" :class="`abbr-${app.id}`">
              {{ app.iconAbbr }}
            </div>
            <div class="app-meta">
              <div class="app-name">{{ app.name }}</div>
              <div class="app-sub">
                <span class="cat-label">{{ app.category }}</span>
                <span class="sep">·</span>
                <span class="ver-label mono-val">{{ app.version }}</span>
              </div>
            </div>
          </div>
          <span class="state-pill" :class="cardStateClass(app)">
            {{ cardStateText(app) }}
          </span>
        </div>

        <p class="app-desc">{{ app.description }}</p>

        <div class="app-specs">
          <div class="spec-row">
            <span class="spec-k">支持模式</span>
            <span class="spec-v">
              <el-tag
                v-for="m in app.deployModes"
                :key="m"
                size="small"
                effect="plain"
                :type="m === app.recommendedMode ? 'primary' : 'info'"
                style="margin-right: 4px;"
              >
                {{ m === 'docker' ? 'Docker 容器' : '宿主机原生' }}
              </el-tag>
              <el-tag
                v-if="hostEnv?.dockerRunning && app.deployModes.includes('docker')"
                size="small"
                effect="light"
                type="success"
              >
                可装入 Docker
              </el-tag>
            </span>
          </div>
          <div class="spec-row">
            <span class="spec-k">{{ app.noPort ? '服务类型' : '默认端口' }}</span>
            <span class="spec-v mono-val tabular-nums">{{ app.portsLabel }}</span>
          </div>
          <div v-if="app.id === 'docker' && app.installedLabel" class="spec-row">
            <span class="spec-k">引擎状态</span>
            <span class="spec-v mono-val" :class="app.installed ? 'ok-txt' : 'warn-txt'">
              {{ app.installedLabel }}
            </span>
          </div>
          <div v-else-if="app.installed && app.installedInstances && app.installedInstances.length > 0" class="spec-row">
            <span class="spec-k">已检测到</span>
            <span class="spec-v mono-val ok-txt tabular-nums">
              {{ app.installedInstances.map((i) => `${i.deployMode}:${i.port}`).join(' / ') }}
            </span>
          </div>
        </div>

        <div class="app-card-footer">
          <el-button
            size="small"
            :type="app.installed ? 'default' : 'primary'"
            :class="app.installed ? 'apple-btn' : 'apple-btn primary-btn'"
            @click="openInstallWizard(app)"
          >
            {{ cardPrimaryBtnText(app) }}
          </el-button>
          <el-button
            v-if="app.id === 'jenkins' && app.installed"
            size="small"
            type="primary"
            plain
            class="apple-btn"
            @click="emit('openJenkinsPanel')"
          >
            进入 Jenkins 面板
          </el-button>
        </div>
      </article>
      </div>

      <div v-if="filteredCatalog.length === 0 && !loading" class="empty-box">
        <el-empty description="没有找到匹配的应用模板" />
      </div>
    </div>

    <!-- 强制 3 步双重确认安装向导弹窗 -->
    <el-dialog
      v-model="wizardVisible"
      :title="`安装向导：${activeApp?.name || ''}`"
      width="680px"
      align-center
      append-to-body
      :close-on-click-modal="false"
      :before-close="handleWizardBeforeClose"
    >
      <!-- 步骤指示条 -->
      <div class="wizard-steps">
        <div class="w-step" :class="{ active: wizardStep === 1, done: wizardStep > 1 }">
          <span class="w-num">1</span>
          <span>配置参数</span>
        </div>
        <div class="w-line" :class="{ done: wizardStep > 1 }" />
        <div class="w-step" :class="{ active: wizardStep === 2, done: wizardStep > 2 }">
          <span class="w-num">2</span>
          <span>第一重：预检与口令核验</span>
        </div>
        <div class="w-line" :class="{ done: wizardStep > 2 }" />
        <div class="w-step" :class="{ active: wizardStep === 3 }">
          <span class="w-num">3</span>
          <span>第二重：最终确认下载安装</span>
        </div>
      </div>

      <!-- 第 1 步：配置参数 -->
      <div v-if="wizardStep === 1 && activeApp" class="wizard-body">
        <div class="target-banner">
          目标主机：<strong>{{ serverName }}</strong>
          <span class="mono-val">({{ settingsStore.maskHost(serverHost) }})</span>
        </div>

        <div
          v-if="installForm.deployMode === 'docker' && hostEnv && !hostEnv.dockerRunning"
          class="docker-missing-inline"
        >
          <span>
            {{ hostEnv.dockerInstalled ? '检测到 Docker 服务未启动，容器模式无法直接执行。' : '当前主机未安装 Docker，无法直接部署容器模式。' }}
          </span>
          <el-button size="small" type="warning" plain @click="openInstallForApp('docker')">
            {{ hostEnv.dockerInstalled ? '修复并启动 Docker' : '先安装 Docker 引擎' }}
          </el-button>
        </div>

        <el-form label-width="118px" size="default">
          <el-form-item label="部署方式">
            <el-radio-group v-model="installForm.deployMode">
              <el-radio-button
                v-for="m in activeApp.deployModes"
                :key="m"
                :label="m"
              >
                {{ m === 'docker' ? (hostEnv?.dockerRunning ? 'Docker 容器（推荐）' : 'Docker 容器') : '宿主机原生服务' }}
              </el-radio-button>
            </el-radio-group>
          </el-form-item>

          <template v-if="installForm.deployMode === 'docker'">
            <el-form-item label="容器名称" required>
              <el-input v-model="installForm.containerName" placeholder="仅支持字母、数字、点、下划线与中划线" />
            </el-form-item>
            <el-form-item label="镜像地址" required>
              <el-input v-model="installForm.image" placeholder="可替换为内网镜像仓库地址" />
            </el-form-item>
          </template>

          <el-form-item v-if="!activeApp.noPort" :label="activeApp.secondaryPort ? '主监听端口' : '映射端口'" required>
            <div class="port-row">
              <el-input-number v-model="installForm.port" :min="1" :max="65535" controls-position="right" />
              <template v-if="activeApp.secondaryPort">
                <span class="port-sep">{{ activeApp.secondaryPortLabel || '辅助端口' }}：</span>
                <el-input-number v-model="installForm.secondaryPort" :min="1" :max="65535" controls-position="right" />
              </template>
            </div>
          </el-form-item>

          <template v-if="installForm.deployMode === 'docker'">
            <el-form-item label="数据目录" required>
              <el-input v-model="installForm.dataDir" placeholder="/opt/monitor-apps/..." />
            </el-form-item>
            <el-form-item label="内存上限">
              <el-input v-model="installForm.memoryLimit" placeholder="例如：512m / 1g / 2g" style="width: 180px;" />
            </el-form-item>
          </template>

          <el-form-item
            v-for="f in activeApp.fields || []"
            :key="f.key"
            :label="f.label"
            :required="f.required"
          >
            <div class="param-input-row">
              <el-select
                v-if="f.type === 'select'"
                v-model="installForm.params[f.key]"
                style="width: 100%;"
              >
                <el-option
                  v-for="opt in f.options || []"
                  :key="opt.value"
                  :label="opt.label"
                  :value="opt.value"
                />
              </el-select>
              <el-input
                v-else
                v-model="installForm.params[f.key]"
                :type="f.type === 'password' ? 'password' : 'text'"
                :show-password="f.type === 'password'"
                autocomplete="off"
                :placeholder="f.placeholder || ''"
              />
              <el-button
                v-if="f.type === 'password'"
                size="small"
                @click="generateStrongPassword(f.key)"
              >
                随机生成
              </el-button>
            </div>
            <div v-if="f.helpText" class="field-help">{{ f.helpText }}</div>
          </el-form-item>
        </el-form>
      </div>

      <!-- 第 2 步：第一重确认（环境预检 + 透明命令预览 + 手动口令 + 风险勾选 + 3s 倒计时） -->
      <div v-else-if="wizardStep === 2 && preflightResult" class="wizard-body">
        <div class="summary-grid">
          <div class="sum-item">
            <span class="sk">目标主机</span>
            <span class="sv">{{ serverName }}</span>
          </div>
          <div class="sum-item">
            <span class="sk">应用 / 模式</span>
            <span class="sv">{{ preflightResult.appName }} · {{ preflightResult.deployMode === 'docker' ? 'Docker' : '宿主机' }}</span>
          </div>
          <div v-if="preflightResult.port > 0" class="sum-item">
            <span class="sk">监听端口</span>
            <span class="sv mono-val tabular-nums">
              {{ preflightResult.port }}{{ preflightResult.secondaryPort ? ` / ${preflightResult.secondaryPort}` : '' }}
            </span>
          </div>
          <div v-else class="sum-item">
            <span class="sk">服务类型</span>
            <span class="sv">系统引擎服务（无监听端口）</span>
          </div>
          <div class="sum-item">
            <span class="sk">下载来源</span>
            <span class="sv mono-val">{{ preflightResult.downloadSource }}</span>
          </div>
        </div>

        <div class="checks-panel">
          <div class="checks-title">环境预检结果</div>
          <div
            v-for="chk in preflightResult.checks"
            :key="chk.key"
            class="check-row"
            :class="chk.status"
          >
            <span class="chk-icon">
              <AppIcon v-if="chk.status === 'pass'" name="check" :size="12" :stroke-width="2.4" />
              <AppIcon v-else-if="chk.status === 'warn'" name="warning" :size="12" />
              <AppIcon v-else name="close" :size="12" :stroke-width="2.4" />
            </span>
            <div class="chk-text">
              <strong>{{ chk.label }}</strong>
              <span>{{ chk.detail }}</span>
            </div>
          </div>
        </div>

        <el-collapse class="cmd-collapse">
          <el-collapse-item title="查看即将执行的透明安装命令（已自动脱敏密码）" name="cmd">
            <pre class="cmd-preview">{{ preflightResult.commandPreview }}</pre>
          </el-collapse-item>
        </el-collapse>

        <div v-if="!preflightResult.canProceed" class="blocker-alert">
          <div class="blocker-text">
            预检存在红色阻塞项，请点击「返回修改参数」调整端口、容器名或部署方式后再试。
          </div>
          <el-button
            v-if="preflightHasDockerBlocker"
            size="small"
            type="danger"
            plain
            style="margin-top: 8px;"
            @click="openInstallForApp('docker')"
          >
            立即安装 Docker 引擎（双重确认）
          </el-button>
        </div>

        <div v-else class="verify-gate">
          <p class="verify-tip">
            第一重安全核验：请输入确认口令
            <strong class="keyword-pill">{{ preflightResult.expectedPhrase }}</strong>
            以进入最终确认：
          </p>
          <el-input
            v-model="confirmPhraseInput"
            :placeholder="`请输入 ${preflightResult.expectedPhrase}`"
            clearable
          />
          <el-checkbox v-model="acknowledgedRisk" class="risk-checkbox">
            我已核实目标服务器、下载源、开放端口与磁盘空间，知晓此操作将在目标主机下载并启动软件
          </el-checkbox>
        </div>
      </div>

      <!-- 第 3 步：第二重最终确认 -->
      <div v-else-if="wizardStep === 3 && preflightResult" class="wizard-body">
        <div class="final-banner">
          <div class="final-icon-wrap">
            <AppIcon name="warning" :size="26" />
          </div>
          <div class="final-title">
            最后一次确认：即将在主机「{{ serverName }}」下载并安装「{{ preflightResult.appName }}」
          </div>
          <div class="final-meta mono-val">
            <span>方式：{{ preflightResult.deployMode === 'docker' ? 'Docker 容器' : '宿主机原生' }}</span>
            <span v-if="preflightResult.port > 0">端口：{{ preflightResult.port }}{{ preflightResult.secondaryPort ? ` / ${preflightResult.secondaryPort}` : '' }}</span>
            <span v-if="preflightResult.dataDir">数据目录：{{ preflightResult.dataDir }}</span>
          </div>
          <p class="final-source">
            下载源：{{ preflightResult.downloadSource }}
          </p>
          <p class="final-note">
            点击下方按钮后将立即通过 SSH 启动远程下载与安装，并记录至全局操作审计日志；安装过程中可随时点击「中止安装」终止远端进程。
          </p>
        </div>
      </div>

      <template #footer>
        <div class="dialog-footer-split">
          <div>
            <el-button v-if="wizardStep === 2" @click="wizardStep = 1">返回修改参数</el-button>
            <el-button v-else-if="wizardStep === 3" :disabled="startingInstall" @click="wizardStep = 2">返回上一步</el-button>
          </div>
          <div class="footer-right-btns">
            <el-button :disabled="startingInstall || preflightLoading" @click="wizardVisible = false">取消</el-button>
            <el-button
              v-if="wizardStep === 1"
              type="primary"
              class="apple-btn primary-btn"
              :loading="preflightLoading"
              @click="runPreflight"
            >
              下一步：环境预检与确认
            </el-button>
            <el-button
              v-else-if="wizardStep === 2"
              type="warning"
              :disabled="stepTwoDisabled"
              @click="wizardStep = 3"
            >
              <span v-if="countdown > 0">请核对 ({{ countdown }}s)</span>
              <span v-else>进入第二重最终确认</span>
            </el-button>
            <el-button
              v-else
              type="danger"
              :loading="startingInstall"
              @click="confirmExecuteInstall"
            >
              确认下载并立即安装
            </el-button>
          </div>
        </div>
      </template>
    </el-dialog>

    <!-- 实时安装进度与日志弹窗 -->
    <el-dialog
      v-model="taskModalVisible"
      :title="`安装进度：${activeTask?.appName || ''}（${activeTask ? taskStateLabel(activeTask.status) : ''}）`"
      width="740px"
      align-center
      append-to-body
      :close-on-click-modal="false"
      @closed="stopTaskPolling"
    >
      <div v-if="activeTask" class="task-modal-body">
        <div class="task-meta-bar tabular-nums">
          <span class="state-pill" :class="activeTask.status === 'success' ? 'ok' : activeTask.status === 'running' ? 'running' : 'err'">
            {{ taskStateLabel(activeTask.status) }}
          </span>
          <span>部署：{{ activeTask.deployMode === 'docker' ? 'Docker' : '宿主机' }}</span>
          <span v-if="activeTask.port > 0">端口：{{ activeTask.port }}</span>
          <span>耗时：{{ formatDuration(activeTask.durationMs) }}</span>
        </div>

        <pre ref="taskLogPreRef" class="task-log-output">{{ activeTask.logs || '正在等待远端输出...' }}</pre>

        <div v-if="activeTask.status === 'failed' && activeTask.error" class="task-err-bar">
          异常信息：{{ activeTask.error }}
        </div>

        <!-- Docker 引擎安装成功引导区 -->
        <div v-if="activeTask.status === 'success' && activeTask.appId === 'docker'" class="jenkins-post-box">
          <div class="jp-title">Docker 引擎已安装并启动成功</div>
          <div class="field-help" style="margin-top: 0;">
            侧栏的「Docker 容器管理」「镜像仓库」「Compose 编排栈」「数据卷」与「网络管理」已自动解锁，现在可将应用商店中所有支持容器的应用安装到 Docker 中。
          </div>
          <div class="jp-actions">
            <el-button
              size="small"
              type="primary"
              class="apple-btn primary-btn"
              @click="taskModalVisible = false"
            >
              返回商店部署容器应用
            </el-button>
          </div>
        </div>

        <!-- Jenkins 安装成功后的快捷操作区 -->
        <div v-if="activeTask.status === 'success' && activeTask.appId === 'jenkins'" class="jenkins-post-box">
          <div class="jp-title">Jenkins 已启动，下一步快捷操作：</div>
          <div class="jp-actions">
            <el-button size="small" :loading="readingInitPwd" @click="fetchJenkinsInitPwd">
              读取初始管理员密码
            </el-button>
            <el-button
              size="small"
              type="primary"
              class="apple-btn primary-btn"
              @click="handleBindInstalledJenkins"
            >
              立即绑定并打开 Jenkins 面板
            </el-button>
          </div>
          <div v-if="jenkinsInitPwd" class="init-pwd-row">
            <code class="mono-val">{{ jenkinsInitPwd }}</code>
            <el-button size="small" text @click="copyText(jenkinsInitPwd)">复制密码</el-button>
          </div>
          <div v-if="jenkinsInitPwdErr" class="init-pwd-err">
            {{ jenkinsInitPwdErr }}
          </div>
        </div>
      </div>

      <template #footer>
        <div class="dialog-footer-split">
          <el-button
            v-if="activeTask?.status === 'running'"
            type="danger"
            plain
            :loading="cancelingTask"
            @click="handleCancelActiveTask"
          >
            中止安装
          </el-button>
          <span v-else />
          <el-button type="primary" class="apple-btn primary-btn" @click="taskModalVisible = false">
            {{ activeTask?.status === 'running' ? '转至后台运行' : '完成并关闭' }}
          </el-button>
        </div>
      </template>
    </el-dialog>
  </section>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import AppIcon from './AppIcon.vue'
import {
  type AppStoreHostEnv,
  type AppStoreInstallTask,
  type AppStoreItem,
  type AppStorePreflightResult,
  cancelAppStoreTask,
  executeAppStoreInstall,
  getAppStoreCatalog,
  getAppStoreTaskDetail,
  getAppStoreTasks,
  preflightAppStoreInstall,
  readJenkinsInitialPassword
} from '../api'
import { useSettingsStore } from '../store/settings'

const props = defineProps<{
  serverId: string
  serverName: string
  serverHost: string
}>()

const emit = defineEmits<{
  (e: 'installed', payload: { appId: string; deployMode: 'docker' | 'host'; containerName?: string; port: number }): void
  (e: 'openJenkinsPanel'): void
  (e: 'bindInstalledJenkins', payload: { port: number; deployMode: 'docker' | 'host'; containerName?: string }): void
}>()

const settingsStore = useSettingsStore()

const catalog = ref<AppStoreItem[]>([])
const hostEnv = ref<AppStoreHostEnv | null>(null)
const recentTasks = ref<AppStoreInstallTask[]>([])
const loading = ref(false)
const activeCategory = ref('all')
const searchQuery = ref('')

// 安装向导状态
const wizardVisible = ref(false)
const wizardStep = ref<1 | 2 | 3>(1)
const activeApp = ref<AppStoreItem | null>(null)
const preflightLoading = ref(false)
const preflightResult = ref<AppStorePreflightResult | null>(null)
const confirmPhraseInput = ref('')
const acknowledgedRisk = ref(false)
const countdown = ref(0)
const startingInstall = ref(false)
let countdownTimer: number | null = null

const installForm = ref({
  deployMode: 'docker' as 'docker' | 'host',
  containerName: '',
  image: '',
  port: 8080,
  secondaryPort: 0,
  dataDir: '',
  memoryLimit: '',
  params: {} as Record<string, string>
})

// 实时任务弹窗
const taskModalVisible = ref(false)
const activeTask = ref<AppStoreInstallTask | null>(null)
const cancelingTask = ref(false)
const taskLogPreRef = ref<HTMLElement | null>(null)
let taskPollTimer: number | null = null

const readingInitPwd = ref(false)
const jenkinsInitPwd = ref('')
const jenkinsInitPwdErr = ref('')

const categories = computed(() => {
  const seen = new Set<string>()
  const list = ['all']
  for (const item of catalog.value) {
    if (item.category && !seen.has(item.category)) {
      seen.add(item.category)
      list.push(item.category)
    }
  }
  return list
})

const countByCategory = (cat: string) =>
  catalog.value.filter((i) => i.category === cat).length

const filteredCatalog = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  return catalog.value.filter((item) => {
    if (activeCategory.value !== 'all' && item.category !== activeCategory.value) return false
    if (q) {
      const text = `${item.name} ${item.id} ${item.category} ${item.description}`.toLowerCase()
      if (!text.includes(q)) return false
    }
    return true
  })
})

const stepTwoDisabled = computed(() => {
  if (!preflightResult.value || !preflightResult.value.canProceed) return true
  if (confirmPhraseInput.value.trim() !== preflightResult.value.expectedPhrase) return true
  if (!acknowledgedRisk.value) return true
  return countdown.value > 0
})

const preflightHasDockerBlocker = computed(() =>
  Boolean(preflightResult.value?.checks?.some((c) => c.key === 'docker' && c.status === 'error'))
)

const cardStateClass = (app: AppStoreItem) => {
  if (app.id === 'docker' && hostEnv.value?.dockerInstalled && !hostEnv.value.dockerRunning) {
    return 'warn'
  }
  return app.installed ? 'ok' : 'idle'
}

const cardStateText = (app: AppStoreItem) => {
  if (app.id === 'docker') {
    if (app.installedLabel) return app.installedLabel
    return app.installed ? '运行中' : '未安装'
  }
  return app.installed ? '已安装' : '未安装'
}

const cardPrimaryBtnText = (app: AppStoreItem) => {
  if (app.id === 'docker') {
    if (app.installed) return '更新配置 / 重装'
    return hostEnv.value?.dockerInstalled ? '修复并启动 Docker' : '安装 Docker 引擎'
  }
  return app.installed ? '重新 / 额外实例安装' : '一键安装'
}

const clearCountdown = () => {
  if (countdownTimer !== null) {
    window.clearInterval(countdownTimer)
    countdownTimer = null
  }
}

const startCountdown = () => {
  clearCountdown()
  countdown.value = 3
  countdownTimer = window.setInterval(() => {
    countdown.value--
    if (countdown.value <= 0) {
      clearCountdown()
    }
  }, 1000)
}

const taskStateLabel = (st: string) => {
  switch (st) {
    case 'running': return '安装中'
    case 'success': return '已完成'
    case 'failed': return '失败'
    case 'canceled': return '已中止'
    default: return st
  }
}

const formatDuration = (ms: number) => {
  if (!ms || ms < 0) return '0s'
  const sec = Math.floor(ms / 1000)
  if (sec < 60) return `${sec}s`
  return `${Math.floor(sec / 60)}m ${sec % 60}s`
}

const fetchCatalog = async (force = false) => {
  if (!props.serverId) return
  loading.value = true
  try {
    const [catRes, taskRes] = await Promise.all([
      getAppStoreCatalog(props.serverId, force),
      getAppStoreTasks(props.serverId).catch(() => ({ data: [] as AppStoreInstallTask[] }))
    ])
    catalog.value = catRes.data || []
    hostEnv.value = catRes.env || null
    recentTasks.value = taskRes.data || []
  } catch (err: any) {
    ElMessage.error(`加载应用商店目录失败: ${err.message}`)
  } finally {
    loading.value = false
  }
}

const openInstallWizard = (app: AppStoreItem) => {
  clearCountdown()
  activeApp.value = app
  preflightResult.value = null
  confirmPhraseInput.value = ''
  acknowledgedRisk.value = false
  wizardStep.value = 1

  const params: Record<string, string> = {}
  for (const f of app.fields || []) {
    params[f.key] = f.defaultValue || ''
  }
  let defaultMode: 'docker' | 'host' = app.recommendedMode || app.deployModes[0] || 'docker'
  if (hostEnv.value?.dockerRunning && app.deployModes.includes('docker')) {
    defaultMode = 'docker'
  } else if (hostEnv.value && !hostEnv.value.dockerRunning && app.deployModes.includes('host')) {
    defaultMode = 'host'
  }
  installForm.value = {
    deployMode: defaultMode,
    containerName: app.defaultContainerName,
    image: app.defaultImage,
    port: app.noPort ? 0 : app.defaultPort,
    secondaryPort: app.noPort ? 0 : (app.secondaryPort || 0),
    dataDir: app.defaultDataDir,
    memoryLimit: app.defaultMemoryLimit || '',
    params
  }
  wizardVisible.value = true
}

const generateStrongPassword = (key: string) => {
  const chars = 'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789!@#$%'
  const arr = new Uint32Array(16)
  window.crypto.getRandomValues(arr)
  let pwd = ''
  for (let i = 0; i < arr.length; i++) {
    pwd += chars[arr[i] % chars.length]
  }
  installForm.value.params[key] = pwd
}

const runPreflight = async () => {
  if (!activeApp.value) return
  preflightLoading.value = true
  try {
    const res = await preflightAppStoreInstall(props.serverId, {
      appId: activeApp.value.id,
      deployMode: installForm.value.deployMode,
      containerName: installForm.value.containerName,
      image: installForm.value.image,
      port: activeApp.value.noPort ? 0 : installForm.value.port,
      secondaryPort: !activeApp.value.noPort && activeApp.value.secondaryPort ? installForm.value.secondaryPort : undefined,
      dataDir: installForm.value.dataDir,
      memoryLimit: installForm.value.memoryLimit,
      params: installForm.value.params
    })
    preflightResult.value = res.data
    confirmPhraseInput.value = ''
    acknowledgedRisk.value = false
    wizardStep.value = 2
    if (res.data.canProceed) {
      startCountdown()
    } else {
      clearCountdown()
      countdown.value = 0
    }
  } catch (err: any) {
    ElMessage.error(`环境预检失败: ${err.message}`)
  } finally {
    preflightLoading.value = false
  }
}

const confirmExecuteInstall = async () => {
  if (!activeApp.value || !preflightResult.value?.confirmToken) return
  startingInstall.value = true
  try {
    const res = await executeAppStoreInstall(props.serverId, {
      appId: activeApp.value.id,
      deployMode: installForm.value.deployMode,
      containerName: installForm.value.containerName,
      image: installForm.value.image,
      port: activeApp.value.noPort ? 0 : installForm.value.port,
      secondaryPort: !activeApp.value.noPort && activeApp.value.secondaryPort ? installForm.value.secondaryPort : undefined,
      dataDir: installForm.value.dataDir,
      memoryLimit: installForm.value.memoryLimit,
      params: installForm.value.params,
      confirmToken: preflightResult.value.confirmToken,
      confirmPhrase: confirmPhraseInput.value.trim(),
      doubleConfirmed: true
    })
    clearCountdown()
    wizardVisible.value = false
    ElMessage.success(res.message || '安装任务已启动')
    openTaskLogModal(res.data)
    recentTasks.value = [res.data, ...recentTasks.value.filter((t) => t.id !== res.data.id)]
  } catch (err: any) {
    ElMessage.error(`启动安装失败: ${err.message}`)
  } finally {
    startingInstall.value = false
  }
}

const handleWizardBeforeClose = (done: () => void) => {
  if (startingInstall.value || preflightLoading.value) return
  clearCountdown()
  done()
}

const stopTaskPolling = () => {
  if (taskPollTimer !== null) {
    window.clearInterval(taskPollTimer)
    taskPollTimer = null
  }
}

const openTaskLogModal = (task: AppStoreInstallTask) => {
  stopTaskPolling()
  jenkinsInitPwd.value = ''
  jenkinsInitPwdErr.value = ''
  activeTask.value = { ...task }
  taskModalVisible.value = true

  const poll = async () => {
    if (!activeTask.value) return
    try {
      const res = await getAppStoreTaskDetail(
        props.serverId,
        activeTask.value.id,
        activeTask.value.nextOffset
      )
      const prevStatus = activeTask.value.status
      activeTask.value = {
        ...res.data,
        logs: activeTask.value.logs + (res.data.logs || '')
      }
      await nextTick()
      if (taskLogPreRef.value) {
        taskLogPreRef.value.scrollTop = taskLogPreRef.value.scrollHeight
      }
      if (res.data.status !== 'running') {
        stopTaskPolling()
        fetchCatalog(true)
        if (prevStatus === 'running' && res.data.status === 'success') {
          emit('installed', {
            appId: res.data.appId,
            deployMode: res.data.deployMode,
            containerName: res.data.containerName,
            port: res.data.port
          })
        }
      }
    } catch {
      stopTaskPolling()
    }
  }

  if (task.status === 'running') {
    taskPollTimer = window.setInterval(poll, 1200)
  } else {
    // 完整拉取历史任务日志
    getAppStoreTaskDetail(props.serverId, task.id, 0)
      .then((res) => {
        activeTask.value = res.data
      })
      .catch(() => {})
  }
}

const handleCancelActiveTask = async () => {
  if (!activeTask.value) return
  try {
    await ElMessageBox.confirm(
      '确认中止当前安装任务并终止远端下载/启动进程吗？',
      '中止安装确认',
      { type: 'warning', confirmButtonText: '确认中止', cancelButtonText: '继续安装' }
    )
    cancelingTask.value = true
    await cancelAppStoreTask(props.serverId, activeTask.value.id)
    ElMessage.info('已发送中止信号')
  } catch {
    // 用户取消
  } finally {
    cancelingTask.value = false
  }
}

const fetchJenkinsInitPwd = async () => {
  if (!activeTask.value) return
  readingInitPwd.value = true
  jenkinsInitPwdErr.value = ''
  try {
    const res = await readJenkinsInitialPassword(props.serverId, {
      deployMode: activeTask.value.deployMode,
      containerName: activeTask.value.containerName
    })
    jenkinsInitPwd.value = res.data.password
  } catch (err: any) {
    jenkinsInitPwdErr.value = err.message
  } finally {
    readingInitPwd.value = false
  }
}

const handleBindInstalledJenkins = () => {
  if (!activeTask.value) return
  taskModalVisible.value = false
  emit('bindInstalledJenkins', {
    port: activeTask.value.port,
    deployMode: activeTask.value.deployMode,
    containerName: activeTask.value.containerName
  })
}

const copyText = async (txt: string) => {
  try {
    await navigator.clipboard.writeText(txt)
    ElMessage.success('已复制初始管理员密码')
  } catch {
    ElMessage.warning('剪贴板写入失败，请手动复制')
  }
}

const openInstallForApp = async (appId: string) => {
  if (catalog.value.length === 0) {
    await fetchCatalog(false)
  }
  const target = catalog.value.find((i) => i.id === appId)
  if (target) {
    openInstallWizard(target)
  } else {
    ElMessage.warning(`未在应用商店中找到应用: ${appId}`)
  }
}

watch(
  () => props.serverId,
  () => {
    fetchCatalog(false)
  }
)

onMounted(() => {
  fetchCatalog(false)
})

onBeforeUnmount(() => {
  clearCountdown()
  stopTaskPolling()
})

defineExpose({
  openInstallForApp,
  refresh: () => fetchCatalog(true)
})
</script>

<style scoped>
.appstore-panel {
  display: flex;
  flex-direction: column;
  gap: 12px;
  flex: 1;
  height: 100%;
  min-height: 0;
  overflow: hidden;
}

.store-header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 12px;
  flex-shrink: 0;
}

.panel-title {
  font-size: 18px;
  font-weight: 600;
  color: var(--ink-primary);
}

.panel-subtitle {
  margin-top: 4px;
  font-size: 12.5px;
  color: var(--ink-secondary);
}

.store-header-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}

.cat-strip {
  display: flex;
  flex-wrap: wrap;
  gap: 7px;
  flex-shrink: 0;
}

.docker-env-banner {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 10px;
  padding: 10px 14px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-hairline);
  background: var(--bg-subtle);
  font-size: 12.5px;
  flex-shrink: 0;
}

.docker-env-banner.ready {
  background: var(--status-ok-bg);
  border-color: var(--status-ok-border);
}

.docker-env-banner.stopped {
  background: var(--status-warn-bg);
  border-color: var(--status-warn-border);
}

.docker-env-banner.missing {
  background: var(--accent-primary-soft);
  border-color: var(--border-strong);
}

.deb-info {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  color: var(--ink-primary);
}

.deb-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: var(--ink-muted);
  flex-shrink: 0;
}

.docker-env-banner.ready .deb-dot { background: var(--status-ok); }
.docker-env-banner.stopped .deb-dot { background: var(--status-warn); }
.docker-env-banner.missing .deb-dot { background: var(--accent-primary); }

.deb-ver {
  padding: 1px 6px;
  border-radius: 4px;
  background: var(--bg-surface);
  border: 1px solid var(--border-hairline);
  font-size: 11px;
  color: var(--ink-secondary);
}

.deb-desc {
  color: var(--ink-secondary);
  font-size: 12px;
}

.docker-missing-inline {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 8px;
  padding: 9px 12px;
  border-radius: 8px;
  background: var(--status-warn-bg);
  border: 1px solid var(--status-warn-border);
  color: var(--ink-primary);
  font-size: 12px;
}

.warn-txt {
  color: var(--status-warn);
  font-weight: 600;
}

.cat-chip {
  height: 29px;
  padding: 0 12px;
  border-radius: var(--radius-pill);
  border: 1px solid var(--border-hairline);
  background: var(--bg-surface);
  color: var(--ink-secondary);
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  transition: all 0.14s ease;
}

.cat-chip:hover {
  border-color: var(--border-strong);
  color: var(--ink-primary);
}

.cat-chip.active {
  background: var(--chip-active-bg);
  border-color: var(--chip-active-border);
  color: var(--chip-active-text);
}

.tasks-strip {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  padding: 9px 12px;
  border-radius: var(--radius-md);
  background: var(--bg-subtle);
  border: 1px solid var(--border-hairline);
  font-size: 12px;
  flex-shrink: 0;
}

.tasks-strip-label {
  color: var(--ink-muted);
  font-weight: 500;
}

.task-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 24px;
  padding: 0 9px;
  border-radius: var(--radius-pill);
  border: 1px solid var(--border-strong);
  background: var(--bg-surface);
  color: var(--ink-primary);
  font-size: 11.5px;
  cursor: pointer;
}

.tp-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--ink-muted);
}

.task-pill.running .tp-dot { background: var(--accent-primary); }
.task-pill.success .tp-dot { background: var(--status-ok); }
.task-pill.failed .tp-dot { background: var(--status-danger); }
.task-pill.canceled .tp-dot { background: var(--status-warn); }

.tp-state {
  font-size: 10.5px;
  color: var(--ink-muted);
}

.app-grid-scroll {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  overflow-x: hidden;
  padding-right: 2px;
  padding-bottom: 12px;
}

.app-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(310px, 1fr));
  gap: 14px;
}

.app-card {
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding: 16px;
  border-radius: var(--radius-lg);
  background: var(--bg-surface);
  border: 1px solid var(--border-hairline);
  box-shadow: var(--shadow-card);
  transition: border-color 0.16s ease, box-shadow 0.16s ease;
}

.app-card:hover {
  border-color: var(--border-strong);
  box-shadow: var(--shadow-hover);
}

.app-card.installed {
  border-color: var(--status-ok-border);
}

.app-card-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 10px;
}

.app-brand {
  display: flex;
  align-items: center;
  gap: 11px;
  min-width: 0;
}

.app-badge {
  width: 40px;
  height: 40px;
  border-radius: 10px;
  display: flex;
  align-items: center;
  justify-content: center;
  font-weight: 700;
  font-size: 13px;
  background: var(--accent-primary-soft);
  color: var(--accent-primary);
  flex-shrink: 0;
}

.app-meta {
  min-width: 0;
}

.app-name {
  font-size: 14.5px;
  font-weight: 600;
  color: var(--ink-primary);
}

.app-sub {
  margin-top: 2px;
  font-size: 11.5px;
  color: var(--ink-muted);
  display: flex;
  align-items: center;
  gap: 5px;
}

.state-pill {
  font-size: 11px;
  font-weight: 600;
  padding: 2px 8px;
  border-radius: var(--radius-pill);
  white-space: nowrap;
}

.state-pill.ok {
  color: var(--status-ok);
  background: var(--status-ok-bg);
  border: 1px solid var(--status-ok-border);
}

.state-pill.idle {
  color: var(--ink-muted);
  background: var(--bg-subtle);
  border: 1px solid var(--border-hairline);
}

.state-pill.warn {
  color: var(--status-warn);
  background: var(--status-warn-bg);
  border: 1px solid var(--status-warn-border);
}

.state-pill.running {
  color: var(--accent-primary);
  background: var(--accent-primary-soft);
}

.state-pill.err {
  color: var(--status-danger);
  background: var(--status-danger-bg);
}

.app-desc {
  font-size: 12.5px;
  line-height: 1.55;
  color: var(--ink-secondary);
  min-height: 38px;
}

.app-specs {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 10px 11px;
  border-radius: var(--radius-md);
  background: var(--bg-subtle);
  font-size: 12px;
}

.spec-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.spec-k {
  color: var(--ink-muted);
  flex-shrink: 0;
}

.spec-v {
  color: var(--ink-primary);
  text-align: right;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ok-txt {
  color: var(--status-ok);
  font-weight: 600;
}

.app-card-footer {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: auto;
}

.wizard-steps {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-bottom: 16px;
  padding: 10px 14px;
  border-radius: var(--radius-md);
  background: var(--bg-subtle);
}

.w-step {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  color: var(--ink-muted);
  white-space: nowrap;
}

.w-step.active {
  color: var(--accent-primary);
  font-weight: 600;
}

.w-step.done {
  color: var(--status-ok);
}

.w-num {
  width: 20px;
  height: 20px;
  border-radius: 50%;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  font-size: 11px;
  font-weight: 700;
  background: var(--bg-surface);
  border: 1px solid var(--border-strong);
}

.w-step.active .w-num {
  background: var(--accent-primary);
  color: var(--accent-on-primary);
  border-color: var(--accent-primary);
}

.w-step.done .w-num {
  background: var(--status-ok);
  color: #ffffff;
  border-color: var(--status-ok);
}

.w-line {
  flex: 1;
  height: 1px;
  background: var(--border-strong);
}

.w-line.done {
  background: var(--status-ok);
}

.wizard-body {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.target-banner {
  padding: 8px 12px;
  border-radius: 8px;
  background: var(--accent-primary-soft);
  color: var(--ink-primary);
  font-size: 12.5px;
}

.port-row {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}

.port-sep {
  font-size: 12px;
  color: var(--ink-secondary);
}

.param-input-row {
  display: flex;
  gap: 8px;
  width: 100%;
}

.field-help {
  margin-top: 4px;
  font-size: 11.5px;
  color: var(--ink-muted);
}

.summary-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 8px;
}

.sum-item {
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding: 8px 10px;
  border-radius: 8px;
  background: var(--bg-subtle);
  border: 1px solid var(--border-hairline);
}

.sk {
  font-size: 11px;
  color: var(--ink-muted);
}

.sv {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--ink-primary);
  overflow-wrap: anywhere;
}

.checks-panel {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.checks-title {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--ink-primary);
}

.check-row {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  padding: 8px 10px;
  border-radius: 8px;
  border: 1px solid var(--border-hairline);
  font-size: 12px;
}

.check-row.pass {
  background: var(--status-ok-bg);
  border-color: var(--status-ok-border);
}

.check-row.warn {
  background: var(--status-warn-bg);
  border-color: var(--status-warn-border);
}

.check-row.error {
  background: var(--status-danger-bg);
  border-color: var(--status-danger-border);
}

.chk-icon {
  margin-top: 2px;
  flex-shrink: 0;
}

.check-row.pass .chk-icon { color: var(--status-ok); }
.check-row.warn .chk-icon { color: var(--status-warn); }
.check-row.error .chk-icon { color: var(--status-danger); }

.chk-text {
  display: flex;
  flex-direction: column;
  gap: 2px;
  color: var(--ink-secondary);
}

.chk-text strong {
  color: var(--ink-primary);
}

.cmd-preview {
  margin: 0;
  padding: 10px 12px;
  border-radius: 8px;
  background: #0d1117;
  color: #e6edf3;
  font-family: var(--font-mono);
  font-size: 11px;
  line-height: 1.5;
  overflow-x: auto;
  white-space: pre-wrap;
  word-break: break-all;
}

.blocker-alert {
  padding: 10px 12px;
  border-radius: 8px;
  background: var(--status-danger-bg);
  border: 1px solid var(--status-danger-border);
  color: var(--status-danger);
  font-size: 12.5px;
  font-weight: 500;
}

.verify-gate {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 12px;
  border-radius: 9px;
  border: 1px solid var(--status-warn-border);
  background: var(--status-warn-bg);
}

.verify-tip {
  font-size: 12.5px;
  color: var(--ink-primary);
}

.keyword-pill {
  padding: 1px 7px;
  border-radius: 5px;
  background: var(--bg-surface);
  border: 1px solid var(--status-danger-border);
  color: var(--status-danger);
  font-family: var(--font-mono);
}

.risk-checkbox {
  white-space: normal;
  height: auto;
}

.final-banner {
  display: flex;
  flex-direction: column;
  align-items: center;
  text-align: center;
  gap: 10px;
  padding: 24px 18px;
  border-radius: var(--radius-lg);
  background: var(--status-danger-bg);
  border: 1px solid var(--status-danger-border);
}

.final-icon-wrap {
  width: 52px;
  height: 52px;
  border-radius: 50%;
  background: var(--bg-surface);
  color: var(--status-danger);
  display: flex;
  align-items: center;
  justify-content: center;
}

.final-title {
  font-size: 15px;
  font-weight: 700;
  color: var(--ink-primary);
}

.final-meta {
  display: flex;
  flex-wrap: wrap;
  justify-content: center;
  gap: 10px;
  font-size: 12px;
  color: var(--ink-secondary);
}

.final-source {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--status-danger);
}

.final-note {
  max-width: 480px;
  font-size: 12px;
  line-height: 1.55;
  color: var(--ink-secondary);
}

.dialog-footer-split {
  display: flex;
  align-items: center;
  justify-content: space-between;
  width: 100%;
}

.footer-right-btns {
  display: flex;
  gap: 8px;
}

.task-modal-body {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.task-meta-bar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 12px;
  font-size: 12px;
  color: var(--ink-secondary);
}

.task-log-output {
  margin: 0;
  height: 320px;
  padding: 12px;
  border-radius: 8px;
  background: #0d1117;
  color: #e6edf3;
  font-family: var(--font-mono);
  font-size: 11.5px;
  line-height: 1.5;
  overflow: auto;
  white-space: pre-wrap;
  word-break: break-all;
}

.task-err-bar {
  padding: 8px 10px;
  border-radius: 7px;
  background: var(--status-danger-bg);
  color: var(--status-danger);
  font-size: 12px;
}

.jenkins-post-box {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 12px;
  border-radius: 9px;
  background: var(--status-ok-bg);
  border: 1px solid var(--status-ok-border);
}

.jp-title {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--ink-primary);
}

.jp-actions {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
}

.init-pwd-row {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 6px 10px;
  border-radius: 6px;
  background: var(--bg-surface);
  border: 1px solid var(--border-strong);
}

.init-pwd-err {
  font-size: 12px;
  color: var(--status-warn);
}

.mono-val {
  font-family: var(--font-mono);
}
</style>
