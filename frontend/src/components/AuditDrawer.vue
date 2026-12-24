<template>
  <el-drawer
    v-model="drawerVisible"
    title="操作审计与回滚追踪日志"
    size="680px"
    destroy-on-close
  >
    <div class="audit-header">
      <span class="tip">记录所有 Docker 启停/删除/镜像清理与备份触发的高危操作记录</span>
      <el-button size="small" :loading="loading" @click="fetchLogs">刷新日志</el-button>
    </div>

    <div v-loading="loading" class="audit-list">
      <el-empty v-if="!loading && logs.length === 0" description="暂无操作审计记录" />
      <el-timeline v-else>
        <el-timeline-item
          v-for="log in logs"
          :key="log.id"
          :type="log.status === 'success' ? 'success' : 'danger'"
          :timestamp="formatTime(log.timestamp)"
          placement="top"
        >
          <el-card shadow="never" class="log-card">
            <div class="log-card-header">
              <div class="tags">
                <el-tag size="small" :type="getActionType(log.action)" effect="dark">
                  {{ getActionLabel(log.action) }}
                </el-tag>
                <el-tag size="small" effect="plain" style="margin-left: 6px;">{{ log.serverName }}</el-tag>
                <el-tag
                  size="small"
                  :type="log.status === 'success' ? 'success' : 'danger'"
                  style="margin-left: 6px;"
                >
                  {{ log.status === 'success' ? '成功' : '失败' }} ({{ log.durationMs }}ms)
                </el-tag>
              </div>
              <span class="operator">操作人: {{ log.operator }}</span>
            </div>

            <div class="target-row">
              <span class="label">目标对象:</span>
              <code>{{ log.target }}</code>
            </div>

            <div v-if="log.output" class="output-box">
              <span class="label">执行输出:</span>
              <pre class="out-pre">{{ log.output }}</pre>
            </div>

            <div v-if="log.error" class="error-box">
              <span class="label">错误信息:</span>
              <span class="err-text">{{ log.error }}</span>
            </div>
          </el-card>
        </el-timeline-item>
      </el-timeline>
    </div>
  </el-drawer>
</template>

<script setup lang="ts">
import { ref, computed, watch } from 'vue'
import { getAuditLogs, AuditLogItem } from '../api'

const props = defineProps<{
  modelValue: boolean
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', val: boolean): void
}>()

const drawerVisible = computed({
  get: () => props.modelValue,
  set: (val) => emit('update:modelValue', val)
})

const logs = ref<AuditLogItem[]>([])
const loading = ref(false)

const fetchLogs = async () => {
  loading.value = true
  try {
    const res: any = await getAuditLogs(100)
    logs.value = res.data || []
  } catch (err) {
    console.error('获取审计日志失败', err)
  } finally {
    loading.value = false
  }
}

const formatTime = (iso: string) => {
  if (!iso) return ''
  const d = new Date(iso)
  return d.toLocaleString('zh-CN', { hour12: false })
}

const getActionLabel = (act: string) => {
  switch (act) {
    case 'start': return '启动容器'
    case 'stop': return '停止容器'
    case 'restart': return '重启容器'
    case 'remove_container': return '删除容器'
    case 'remove_image': return '删除镜像'
    case 'delete_file': return '删除文件'
    case 'batch_delete_files': return '批量删除文件'
    case 'prune_images': return '清理无用镜像'
    case 'smart_prune_images': return '一键清理旧镜像'
    case 'save_image': return '导出镜像备份'
    case 'backup_task': return '触发备份脚本'
    case 'appstore_install': return '应用商店安装'
    case 'jenkins_build': return '触发 Jenkins 构建'
    case 'jenkins_stop_build': return '中止 Jenkins 构建'
    case 'jenkins_cancel_queue': return '取消 Jenkins 排队'
    default: return act
  }
}

const getActionType = (act: string) => {
  if (act.includes('remove') || act.includes('prune') || act.includes('delete') || act.includes('stop') || act.includes('cancel')) return 'danger'
  if (act.includes('restart') || act === 'appstore_install') return 'warning'
  return 'primary'
}

watch(() => props.modelValue, (val) => {
  if (val) {
    fetchLogs()
  }
})
</script>

<style scoped>
.audit-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding-bottom: 14px;
  border-bottom: 1px solid #f0f0f0;
  margin-bottom: 16px;
}
.tip {
  font-size: 13px;
  color: #64748b;
}
.audit-list {
  padding: 6px 0;
}
.log-card {
  border-radius: 8px;
  border: 1px solid var(--border-hairline);
  background: var(--bg-surface);
}
.log-card-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 10px;
}
.operator {
  font-size: 12px;
  color: var(--ink-muted);
}
.target-row {
  font-size: 13px;
  margin-bottom: 8px;
}
.target-row .label {
  color: var(--ink-secondary);
  margin-right: 6px;
}
.target-row code {
  background: var(--bg-subtle);
  padding: 2px 6px;
  border-radius: 4px;
  color: var(--ink-primary);
}
.output-box {
  margin-top: 8px;
  font-size: 12px;
}
.output-box .label {
  color: var(--ink-secondary);
  display: block;
  margin-bottom: 4px;
}
.out-pre {
  background: #1e1e1e;
  color: #4ade80;
  padding: 8px;
  border-radius: 4px;
  max-height: 150px;
  overflow-y: auto;
  font-family: monospace;
  margin: 0;
  white-space: pre-wrap;
  word-break: break-all;
}
.error-box {
  margin-top: 8px;
  font-size: 12px;
  color: #ef4444;
}
</style>
