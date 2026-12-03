<template>
  <el-dialog
    v-model="dialogVisible"
    :title="title"
    width="500px"
    :before-close="handleClose"
    align-center
    append-to-body
    class="confirm-dialog"
  >
    <div class="confirm-body">
      <div v-if="isDangerous" class="danger-header">
        <el-alert
          title="⚠️ 高危敏感运维操作警告"
          type="error"
          description="该操作将对生产容器或镜像产生破坏性影响（如彻底销毁或强制终止），请务必再次核实目标对象！"
          show-icon
          :closable="false"
        />
      </div>

      <div class="content-box">
        <div class="info-row">
          <span class="label">操作类型:</span>
          <el-tag :type="tagType" effect="dark" size="small">{{ actionLabel }}</el-tag>
        </div>
        <div class="info-row">
          <span class="label">目标对象:</span>
          <span class="target-name">{{ targetName }}</span>
        </div>
        <div v-if="message" class="info-msg">
          {{ message }}
        </div>
      </div>

      <div v-if="isDangerous" class="input-verify-box">
        <p class="verify-tip">请输入目标对象名称 <strong>{{ targetName }}</strong> 以确认执行：</p>
        <el-input
          v-model="inputConfirm"
          :placeholder="`请输入 ${targetName}`"
          clearable
        />
      </div>
    </div>

    <template #footer>
      <span class="dialog-footer">
        <el-button @click="handleClose">取消</el-button>
        <el-button
          :type="isDangerous ? 'danger' : 'primary'"
          :disabled="confirmDisabled"
          :loading="loading"
          @click="handleConfirm"
        >
          <span v-if="countdown > 0">倒计时 ({{ countdown }}s)</span>
          <span v-else>确认{{ actionLabel }}</span>
        </el-button>
      </span>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import { ref, computed, watch } from 'vue'

const props = defineProps<{
  modelValue: boolean
  title?: string
  actionType: string // "start" | "restart" | "stop" | "delete" | "prune" | "backup"
  targetName: string
  isDangerous?: boolean
  message?: string
  loading?: boolean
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

const inputConfirm = ref('')
const countdown = ref(0)
let timer: any = null

const actionLabel = computed(() => {
  switch (props.actionType) {
    case 'start': return '启动容器'
    case 'restart': return '重启容器'
    case 'stop': return '停止容器'
    case 'delete': return '彻底删除'
    case 'prune': return '清理无用镜像'
    case 'backup': return '执行备份任务'
    default: return '操作'
  }
})

const tagType = computed(() => {
  if (props.isDangerous || props.actionType === 'delete') return 'danger'
  if (props.actionType === 'stop') return 'warning'
  if (props.actionType === 'restart') return 'warning'
  return 'primary'
})

const confirmDisabled = computed(() => {
  if (props.isDangerous) {
    if (inputConfirm.value.trim() !== props.targetName.trim()) {
      return true
    }
  }
  return countdown.value > 0
})

watch(() => props.modelValue, (newVal) => {
  if (newVal) {
    inputConfirm.value = ''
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
  emit('cancel')
  dialogVisible.value = false
}

const handleConfirm = () => {
  emit('confirm')
}
</script>

<style scoped>
.confirm-body {
  padding: 10px 0;
}
.danger-header {
  margin-bottom: 16px;
}
.content-box {
  background: #f8fafc;
  border: 1px solid #e2e8f0;
  border-radius: 8px;
  padding: 14px 18px;
  margin-bottom: 16px;
}
.info-row {
  display: flex;
  align-items: center;
  margin-bottom: 8px;
}
.info-row:last-child {
  margin-bottom: 0;
}
.info-row .label {
  width: 90px;
  font-size: 13px;
  color: #64748b;
  font-weight: 500;
}
.target-name {
  font-family: monospace;
  font-weight: 600;
  color: #1e293b;
  font-size: 14px;
}
.info-msg {
  margin-top: 10px;
  font-size: 13px;
  color: #475569;
  line-height: 1.5;
}
.input-verify-box {
  background: #fff5f5;
  border: 1px dashed #feb2b2;
  border-radius: 8px;
  padding: 12px 16px;
}
.verify-tip {
  font-size: 13px;
  color: #c53030;
  margin-bottom: 10px;
}
</style>
