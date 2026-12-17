<template>
  <el-dialog
    v-model="dialogVisible"
    :title="title"
    width="520px"
    :before-close="handleClose"
    align-center
    append-to-body
    class="confirm-dialog"
  >
    <!-- 第一重确认：核实目标、口令输入与风险勾选 -->
    <div v-if="confirmStep === 1" class="confirm-body">
      <div v-if="isDangerous" class="danger-header">
        <el-alert
          title="高危敏感运维操作警告"
          type="error"
          description="该操作将对目标对象产生不可逆影响，请务必再次核实确认。"
          show-icon
          :closable="false"
        />
      </div>

      <div v-if="extraWarning" class="extra-warning-box">
        <AppIcon name="warning" :size="16" class="warn-icon" />
        <span>{{ extraWarning }}</span>
      </div>

      <div class="content-box">
        <div class="info-row">
          <span class="label">操作类型</span>
          <el-tag :type="tagType" effect="dark" size="small">{{ actionLabel }}</el-tag>
        </div>
        <div class="info-row">
          <span class="label">目标对象</span>
          <span class="target-name">{{ targetName }}</span>
        </div>
        <div v-if="message" class="info-msg">
          {{ message }}
        </div>
      </div>

      <div v-if="isDangerous" class="input-verify-box">
        <p class="verify-tip">
          请输入确认口令 <strong class="keyword-pill">{{ expectedKeyword }}</strong> 以继续：
        </p>
        <el-input
          v-model="inputConfirm"
          :placeholder="`请输入 ${expectedKeyword}`"
          clearable
        />
        <div v-if="requireDoubleConfirm" class="risk-checkbox-row">
          <el-checkbox v-model="acknowledgedRisk">
            我已核实目标对象，知晓此操作不可逆
          </el-checkbox>
        </div>
      </div>
    </div>

    <!-- 第二重最终确认：高危红色终审 -->
    <div v-else class="confirm-body">
      <div class="final-confirm-banner">
        <div class="final-icon">
          <AppIcon name="warning" :size="24" />
        </div>
        <div class="final-title">最后一次确认：即将执行「{{ actionLabel }}」</div>
        <div class="final-target">{{ targetName }}</div>
        <p class="final-desc">
          {{ extraWarning || message || '请再次确认是否立即执行，执行后无法撤销。' }}
        </p>
      </div>
    </div>

    <template #footer>
      <div class="dialog-footer">
        <el-button v-if="confirmStep === 2" :disabled="loading" @click="confirmStep = 1">
          返回上一步
        </el-button>
        <el-button :disabled="loading" @click="handleClose">取消</el-button>
        <el-button
          v-if="confirmStep === 1"
          :type="isDangerous ? 'danger' : 'primary'"
          :disabled="stepOneDisabled"
          :loading="loading && !requireDoubleConfirm"
          @click="handleStepOneNext"
        >
          <span v-if="countdown > 0">倒计时 ({{ countdown }}s)</span>
          <span v-else>{{ requireDoubleConfirm ? '进入最终确认' : `确认${actionLabel}` }}</span>
        </el-button>
        <el-button
          v-else
          type="danger"
          :loading="loading"
          @click="handleConfirm"
        >
          确认执行{{ actionLabel }}
        </el-button>
      </div>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import { ref, computed, watch } from 'vue'
import AppIcon from './AppIcon.vue'

const props = defineProps<{
  modelValue: boolean
  title?: string
  actionType: string
  targetName: string
  isDangerous?: boolean
  message?: string
  loading?: boolean
  requireDoubleConfirm?: boolean
  confirmKeyword?: string
  extraWarning?: string
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', val: boolean): void
  (e: 'confirm'): void
  (e: 'cancel'): void
}>()

const dialogVisible = computed({
  get: () => props.modelValue,
  set: (val) => emit('update:modelValue', val)
})

const confirmStep = ref<1 | 2>(1)
const inputConfirm = ref('')
const acknowledgedRisk = ref(false)
const countdown = ref(0)
let timer: any = null

const expectedKeyword = computed(() => {
  return (props.confirmKeyword || props.targetName || '').trim()
})

const actionLabel = computed(() => {
  switch (props.actionType) {
    case 'start': return '启动容器'
    case 'restart': return '重启容器'
    case 'stop': return '停止容器'
    case 'batch_start': return '批量启动容器'
    case 'batch_restart': return '批量重启容器'
    case 'batch_stop': return '批量停止容器'
    case 'compose_start': return '启动编排栈'
    case 'compose_restart': return '重启编排栈'
    case 'compose_stop': return '停止编排栈'
    case 'delete': return '彻底删除'
    case 'prune': return '清理悬空镜像'
    case 'prune_volumes': return '清理未使用数据卷'
    case 'remove_volume': return '删除数据卷'
    case 'remove_network': return '删除网络'
    case 'delete_file': return '删除文件'
    case 'delete_dir': return '删除目录'
    case 'batch_delete_files': return '批量删除文件/目录'
    case 'backup': return '执行备份任务'
    case 'enable_firewall': return '开启系统防火墙'
    case 'disable_firewall': return '关闭系统防火墙'
    case 'block_ssh_port': return '变更 SSH 端口规则'
    default: return '操作'
  }
})

const tagType = computed(() => {
  if (
    props.isDangerous ||
    props.actionType === 'delete' ||
    props.actionType === 'delete_file' ||
    props.actionType === 'delete_dir' ||
    props.actionType === 'batch_delete_files' ||
    props.actionType === 'prune' ||
    props.actionType === 'prune_volumes' ||
    props.actionType === 'remove_volume' ||
    props.actionType === 'remove_network'
  ) {
    return 'danger'
  }
  if (
    props.actionType === 'stop' ||
    props.actionType === 'restart' ||
    props.actionType === 'batch_stop' ||
    props.actionType === 'batch_restart' ||
    props.actionType === 'compose_stop' ||
    props.actionType === 'compose_restart'
  ) {
    return 'warning'
  }
  return 'primary'
})

const stepOneDisabled = computed(() => {
  if (props.isDangerous) {
    if (inputConfirm.value.trim() !== expectedKeyword.value) {
      return true
    }
    if (props.requireDoubleConfirm && !acknowledgedRisk.value) {
      return true
    }
  }
  return countdown.value > 0
})

watch(() => props.modelValue, (newVal) => {
  if (newVal) {
    confirmStep.value = 1
    inputConfirm.value = ''
    acknowledgedRisk.value = false
    if (props.isDangerous) {
      countdown.value = 3
      if (timer) clearInterval(timer)
      timer = setInterval(() => {
        countdown.value--
        if (countdown.value <= 0) {
          clearInterval(timer)
        }
      }, 1000)
    } else {
      countdown.value = 0
    }
  } else {
    if (timer) clearInterval(timer)
  }
})

const handleClose = () => {
  if (props.loading) return
  emit('cancel')
  dialogVisible.value = false
}

const handleStepOneNext = () => {
  if (props.requireDoubleConfirm) {
    confirmStep.value = 2
    return
  }
  emit('confirm')
}

const handleConfirm = () => {
  emit('confirm')
}
</script>

<style scoped>
.confirm-body {
  padding: 6px 0;
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.extra-warning-box {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  padding: 10px 12px;
  background: var(--status-warn-bg);
  border: 1px solid var(--status-warn-border);
  color: var(--status-warn);
  border-radius: var(--radius-sm);
  font-size: 12.5px;
  line-height: 1.5;
  font-weight: 500;
}

.warn-icon {
  margin-top: 2px;
}

.content-box {
  background: var(--bg-subtle);
  border: 1px solid var(--border-hairline);
  border-radius: var(--radius-md);
  padding: 12px 14px;
}

.info-row {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-bottom: 8px;
}

.info-row:last-child {
  margin-bottom: 0;
}

.info-row .label {
  width: 72px;
  font-size: 12.5px;
  color: var(--ink-muted);
  font-weight: 500;
  flex-shrink: 0;
}

.target-name {
  font-family: var(--font-mono);
  font-weight: 600;
  color: var(--ink-primary);
  font-size: 13px;
  word-break: break-all;
}

.info-msg {
  margin-top: 10px;
  font-size: 12.5px;
  color: var(--ink-secondary);
  line-height: 1.55;
  white-space: pre-line;
  max-height: 160px;
  overflow-y: auto;
  word-break: break-all;
}

.input-verify-box {
  background: var(--status-danger-bg);
  border: 1px dashed var(--status-danger-border);
  border-radius: var(--radius-md);
  padding: 12px 14px;
}

.verify-tip {
  font-size: 12.5px;
  color: var(--status-danger);
  margin-bottom: 8px;
  line-height: 1.5;
}

.keyword-pill {
  font-family: var(--font-mono);
  background: var(--bg-surface);
  border: 1px solid var(--border-hairline);
  padding: 1px 6px;
  border-radius: 4px;
  user-select: all;
}

.risk-checkbox-row {
  margin-top: 10px;
}

.final-confirm-banner {
  background: var(--status-danger-bg);
  border: 1px solid var(--status-danger-border);
  border-radius: var(--radius-md);
  padding: 20px 18px;
  text-align: center;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 8px;
}

.final-icon {
  width: 44px;
  height: 44px;
  border-radius: 50%;
  background: rgba(207, 34, 46, 0.14);
  color: var(--status-danger);
  display: flex;
  align-items: center;
  justify-content: center;
}

.final-title {
  font-size: 15px;
  font-weight: 600;
  color: var(--status-danger);
}

.final-target {
  font-family: var(--font-mono);
  font-size: 13px;
  font-weight: 600;
  color: var(--ink-primary);
  background: var(--bg-surface);
  border: 1px solid var(--border-hairline);
  padding: 4px 10px;
  border-radius: var(--radius-sm);
  word-break: break-all;
}

.final-desc {
  font-size: 12.5px;
  color: var(--ink-secondary);
  line-height: 1.55;
}

.dialog-footer {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}
</style>
