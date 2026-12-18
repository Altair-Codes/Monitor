<template>
  <el-dialog
    v-model="dialogVisible"
    title="一键清理一周前未使用镜像"
    width="780px"
    top="6vh"
    destroy-on-close
    append-to-body
    :close-on-click-modal="!executing"
    :close-on-press-escape="!executing"
    :show-close="!executing"
  >
    <div class="smart-prune-body">
      <div class="safe-policy-banner">
        <AppIcon name="shield" :size="16" class="banner-icon" />
        <div class="banner-text">
          <strong>安全保护策略：</strong>
          所有正在被容器使用（含已停止容器）、当天起 7 天内构建的镜像，以及每个仓库用于回滚的「上一版本 / 最近构建」均自动受保护，仅清理其余超过一周的历史未使用镜像（不使用强制删除）。
        </div>
      </div>

      <div class="policy-control-row">
        <div class="cutoff-meta tabular-nums">
          <span class="meta-label">清理时间阈值：</span>
          <span class="meta-val">
            {{ plan?.cutoffDisplay ? `早于 ${plan.cutoffDisplay}（当天 00:00 往前 7 天）` : '正在计算时间阈值...' }}
          </span>
        </div>
        <div class="policy-actions">
          <el-switch
            v-model="keepUnusedRepoLatest"
            size="small"
            :disabled="loading || executing"
            active-text="无容器仓库保留最近 1 次构建"
            @change="loadPreview"
          />
          <el-button
            size="small"
            class="apple-btn"
            :icon="Refresh"
            :loading="loading"
            :disabled="executing"
            @click="loadPreview"
          >
            重新扫描
          </el-button>
        </div>
      </div>

      <div v-if="loading && !plan" class="surface-box loading-box">
        <el-skeleton :rows="5" animated />
      </div>

      <template v-else-if="plan">
        <div class="stats-grid tabular-nums">
          <div class="stat-card" :class="{ 'stat-warn': plan.deleteCount > 0 }">
            <span class="stat-k">待清理旧镜像</span>
            <span class="stat-v">{{ plan.deleteCount }} 个</span>
          </div>
          <div class="stat-card">
            <span class="stat-k" title="按待清理唯一镜像大小去重估算，实际释放空间受共享只读层影响">预计可释放空间</span>
            <span class="stat-v">{{ plan.estimatedReclaimable || '0 B' }}</span>
          </div>
          <div class="stat-card stat-ok">
            <span class="stat-k">受保护保留</span>
            <span class="stat-v">{{ plan.keepCount }} 个</span>
          </div>
          <div class="stat-card stat-primary">
            <span class="stat-k">回滚 / 最近构建保护</span>
            <span class="stat-v">{{ plan.rollbackProtectedCount }} 个</span>
          </div>
        </div>

        <el-alert
          v-if="execResult && execResult.failedCount > 0"
          type="warning"
          show-icon
          :closable="false"
          class="exec-result-alert"
        >
          <template #title>
            本次已清理 {{ execResult.deletedCount }} 个旧镜像，{{ execResult.failedCount }} 个未能删除
          </template>
          <div class="failed-list">
            <div
              v-for="item in failedItems"
              :key="item.deleteRef"
              class="failed-item"
            >
              <span class="mono-val">{{ formatDeleteRef(item.deleteRef) }}</span>
              <span class="failed-reason">{{ item.error || '删除失败' }}</span>
            </div>
          </div>
        </el-alert>

        <el-tabs v-model="activeTab" class="prune-tabs" v-loading="loading">
          <el-tab-pane :label="`待清理镜像 (${plan.deleteCount})`" name="delete">
            <el-empty
              v-if="plan.toDelete.length === 0"
              description="当前没有一周前且未受保护的闲置镜像，无需清理"
              :image-size="64"
            />
            <el-table
              v-else
              :data="plan.toDelete"
              size="small"
              max-height="290"
              stripe
              style="width: 100%;"
            >
              <el-table-column label="镜像仓库 : 标签" min-width="230" show-overflow-tooltip>
                <template #default="{ row }">
                  <span class="mono-val">{{ formatImageLabel(row) }}</span>
                </template>
              </el-table-column>
              <el-table-column prop="id" label="Image ID" width="118">
                <template #default="{ row }">
                  <span class="mono-val">{{ row.id }}</span>
                </template>
              </el-table-column>
              <el-table-column prop="size" label="大小" width="96">
                <template #default="{ row }">
                  <span class="tabular-nums">{{ row.size }}</span>
                </template>
              </el-table-column>
              <el-table-column label="创建时间" min-width="170">
                <template #default="{ row }">
                  <div class="time-cell">
                    <span class="time-abs tabular-nums">{{ formatDateTime(row.createdAt) || row.createdSince }}</span>
                  </div>
                </template>
              </el-table-column>
            </el-table>
          </el-tab-pane>

          <el-tab-pane :label="`受保护保留 (${plan.keepCount})`" name="keep">
            <el-empty
              v-if="plan.toKeep.length === 0"
              description="暂无保留镜像"
              :image-size="64"
            />
            <el-table
              v-else
              :data="plan.toKeep"
              size="small"
              max-height="290"
              stripe
              style="width: 100%;"
            >
              <el-table-column label="镜像仓库 : 标签" min-width="210" show-overflow-tooltip>
                <template #default="{ row }">
                  <span class="mono-val">{{ formatImageLabel(row) }}</span>
                </template>
              </el-table-column>
              <el-table-column prop="id" label="Image ID" width="114">
                <template #default="{ row }">
                  <span class="mono-val">{{ row.id }}</span>
                </template>
              </el-table-column>
              <el-table-column label="保留原因" min-width="175">
                <template #default="{ row }">
                  <el-tooltip
                    v-if="row.usedBy && row.usedBy.length > 0"
                    :content="`关联容器: ${row.usedBy.join(', ')}`"
                    placement="top"
                  >
                    <el-tag size="small" :type="getReasonTagType(row.reason)" effect="light">
                      {{ row.reasonLabel }} ({{ row.usedBy.length }})
                    </el-tag>
                  </el-tooltip>
                  <el-tag v-else size="small" :type="getReasonTagType(row.reason)" effect="light">
                    {{ row.reasonLabel }}
                  </el-tag>
                </template>
              </el-table-column>
              <el-table-column prop="size" label="大小" width="88">
                <template #default="{ row }">
                  <span class="tabular-nums">{{ row.size }}</span>
                </template>
              </el-table-column>
              <el-table-column label="创建时间" width="145">
                <template #default="{ row }">
                  <span class="tabular-nums time-abs">{{ formatDateTime(row.createdAt) || row.createdSince }}</span>
                </template>
              </el-table-column>
            </el-table>
          </el-tab-pane>
        </el-tabs>
      </template>
    </div>

    <template #footer>
      <div class="dialog-footer">
        <div class="footer-note">
          <span v-if="plan && plan.deleteCount > 0">
            实际释放空间以宿主机底层镜像共享层引用情况为准
          </span>
        </div>
        <div class="footer-btns">
          <el-button class="apple-btn" :disabled="executing" @click="dialogVisible = false">
            关闭
          </el-button>
          <el-button
            type="danger"
            :loading="executing"
            :disabled="loading || !plan || plan.deleteCount === 0"
            @click="handleExecute"
          >
            {{ plan && plan.deleteCount > 0 ? `一键清理 (${plan.deleteCount} 个旧镜像)` : '暂无可清理镜像' }}
          </el-button>
        </div>
      </div>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { Refresh } from '@element-plus/icons-vue'
import {
  previewSmartPruneImages,
  executeSmartPruneImages,
  SmartPruneImageItem,
  SmartPrunePlan,
  SmartPruneResult
} from '../api'
import { useSettingsStore } from '../store/settings'
import AppIcon from './AppIcon.vue'

const props = defineProps<{
  modelValue: boolean
  serverId: string
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', val: boolean): void
  (e: 'pruned'): void
}>()

const settingsStore = useSettingsStore()

const dialogVisible = computed({
  get: () => props.modelValue,
  set: (val) => emit('update:modelValue', val)
})

const loading = ref(false)
const executing = ref(false)
const keepUnusedRepoLatest = ref(true)
const activeTab = ref<'delete' | 'keep'>('delete')
const plan = ref<SmartPrunePlan | null>(null)
const execResult = ref<SmartPruneResult | null>(null)

const failedItems = computed(() => {
  if (!execResult.value?.items) return []
  return execResult.value.items.filter(item => !item.success)
})

const getClientTZOffsetMinutes = () => -new Date().getTimezoneOffset()

const formatImageLabel = (item: SmartPruneImageItem) => {
  const repo = settingsStore.maskRepo(item.repository)
  const tag = item.tag || '<none>'
  if (repo === '<none>' && tag === '<none>') {
    return `<none>:<none> (${item.id})`
  }
  return `${repo}:${tag}`
}

const formatDeleteRef = (refStr: string) => {
  if (!refStr) return '-'
  if (refStr.startsWith('sha256:')) {
    return refStr.slice(7, 19)
  }
  return settingsStore.maskImage(refStr)
}

const formatDateTime = (createdAt?: string) => {
  if (!createdAt) return ''
  const m = createdAt.trim().match(/^(\d{4}-\d{2}-\d{2})\s+(\d{2}:\d{2}:\d{2})\s+([+-]\d{4})/)
  let ts = NaN
  if (m) {
    const offset = `${m[3].slice(0, 3)}:${m[3].slice(3)}`
    ts = Date.parse(`${m[1]}T${m[2]}${offset}`)
  } else {
    ts = Date.parse(createdAt)
  }
  if (isNaN(ts)) return ''
  const d = new Date(ts)
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}

const getReasonTagType = (reason?: string): 'success' | 'primary' | 'warning' | 'info' => {
  switch (reason) {
    case 'in_use':
      return 'success'
    case 'rollback':
    case 'latest_build':
      return 'primary'
    case 'within_retention':
      return 'info'
    default:
      return 'warning'
  }
}

const loadPreview = async () => {
  if (!props.serverId) return
  loading.value = true
  try {
    const res: any = await previewSmartPruneImages(props.serverId, {
      retentionDays: 7,
      keepUnusedRepoLatest: keepUnusedRepoLatest.value,
      tzOffsetMinutes: getClientTZOffsetMinutes()
    })
    plan.value = res.data || null
    if (plan.value && plan.value.deleteCount === 0 && plan.value.keepCount > 0) {
      activeTab.value = 'keep'
    } else {
      activeTab.value = 'delete'
    }
  } catch (err: any) {
    ElMessage.error(`扫描旧镜像失败: ${err.message}`)
  } finally {
    loading.value = false
  }
}

const handleExecute = async () => {
  if (!props.serverId || !plan.value || plan.value.deleteCount === 0) return
  executing.value = true
  execResult.value = null
  try {
    const targets = plan.value.toDelete.map(item => item.deleteRef)
    const res: any = await executeSmartPruneImages(props.serverId, {
      retentionDays: 7,
      keepUnusedRepoLatest: keepUnusedRepoLatest.value,
      tzOffsetMinutes: getClientTZOffsetMinutes(),
      targets
    })
    const data: SmartPruneResult | undefined = res.data
    execResult.value = data || null
    emit('pruned')

    if (!data || data.failedCount === 0) {
      ElMessage.success(res.message || '旧镜像清理完成')
      dialogVisible.value = false
    } else {
      ElMessage.warning(res.message || '部分旧镜像未能删除，请查看详情')
      await loadPreview()
    }
  } catch (err: any) {
    ElMessage.error(`一键清理失败: ${err.message}`)
  } finally {
    executing.value = false
  }
}

watch(() => props.modelValue, (open) => {
  if (open) {
    execResult.value = null
    plan.value = null
    activeTab.value = 'delete'
    loadPreview()
  }
})
</script>

<style scoped>
.smart-prune-body {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.safe-policy-banner {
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

.banner-icon {
  margin-top: 2px;
  flex-shrink: 0;
}

.policy-control-row {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px;
  padding: 8px 12px;
  background: var(--bg-subtle);
  border: 1px solid var(--border-hairline);
  border-radius: var(--radius-sm);
}

.cutoff-meta {
  font-size: 12px;
  color: var(--ink-secondary);
}

.meta-label {
  color: var(--ink-muted);
}

.meta-val {
  font-weight: 500;
  color: var(--ink-primary);
}

.policy-actions {
  display: flex;
  align-items: center;
  gap: 12px;
}

.loading-box {
  padding: 16px;
}

.stats-grid {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  gap: 8px;
}

.stat-card {
  background: var(--bg-subtle);
  border: 1px solid var(--border-hairline);
  border-radius: var(--radius-sm);
  padding: 10px 12px;
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.stat-k {
  font-size: 11px;
  color: var(--ink-muted);
}

.stat-v {
  font-size: 15px;
  font-weight: 600;
  color: var(--ink-primary);
}

.stat-warn .stat-v {
  color: var(--status-danger);
}

.stat-ok .stat-v {
  color: var(--status-ok);
}

.stat-primary .stat-v {
  color: var(--accent, #0071e3);
}

.exec-result-alert {
  margin-top: 2px;
}

.failed-list {
  display: flex;
  flex-direction: column;
  gap: 4px;
  margin-top: 4px;
  max-height: 110px;
  overflow-y: auto;
}

.failed-item {
  display: flex;
  flex-direction: column;
  font-size: 12px;
  line-height: 1.4;
}

.failed-reason {
  color: var(--ink-secondary);
}

.prune-tabs {
  margin-top: 2px;
}

.time-abs {
  font-size: 12px;
  color: var(--ink-secondary);
}

.dialog-footer {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
}

.footer-note {
  font-size: 12px;
  color: var(--ink-muted);
}

.footer-btns {
  display: flex;
  gap: 8px;
}
</style>
