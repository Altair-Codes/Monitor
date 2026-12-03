<template>
  <el-dialog
    v-model="dialogVisible"
    title="部署 / 新建 Docker 容器"
    width="680px"
    top="6vh"
    destroy-on-close
    append-to-body
  >
    <el-form label-width="96px" size="default" class="create-form">
      <div class="two-col-row">
        <el-form-item label="容器名称" style="flex: 1;">
          <el-input v-model="form.name" placeholder="可选，留空自动生成" clearable />
        </el-form-item>
        <el-form-item label="重启策略" style="width: 240px;">
          <el-select v-model="form.restartPolicy" style="width: 100%;">
            <el-option label="unless-stopped (推荐)" value="unless-stopped" />
            <el-option label="always" value="always" />
            <el-option label="on-failure" value="on-failure" />
            <el-option label="no (不自动重启)" value="no" />
          </el-select>
        </el-form-item>
      </div>

      <el-form-item label="镜像名称" required>
        <el-input
          v-model="form.image"
          placeholder="例如: nginx:alpine 或 repo/service:v1.0"
          clearable
        />
      </el-form-item>

      <div class="two-col-row">
        <el-form-item label="接入网络" style="flex: 1;">
          <el-select
            v-model="form.network"
            filterable
            allow-create
            clearable
            placeholder="默认 bridge，可下拉选择现有网络"
            style="width: 100%;"
          >
            <el-option
              v-for="net in networks"
              :key="net.id || net.name"
              :label="`${net.name} (${net.driver})`"
              :value="net.name"
            />
          </el-select>
        </el-form-item>
        <el-form-item label="工作目录" style="width: 240px;">
          <el-input v-model="form.workingDir" placeholder="例如: /app" clearable />
        </el-form-item>
      </div>

      <!-- 端口映射列表 -->
      <el-form-item label="端口映射">
        <div class="dynamic-list">
          <div v-for="(item, idx) in form.ports" :key="`port-${idx}`" class="dynamic-row">
            <el-input v-model="form.ports[idx]" placeholder="宿主机端口:容器端口，如 8080:80" />
            <el-button size="small" type="danger" plain @click="form.ports.splice(idx, 1)">移除</el-button>
          </div>
          <el-button size="small" class="apple-btn" @click="form.ports.push('')">+ 添加端口映射</el-button>
        </div>
      </el-form-item>

      <!-- 挂载卷列表 -->
      <el-form-item label="目录 / 卷挂载">
        <div class="dynamic-list">
          <div v-for="(item, idx) in form.volumes" :key="`vol-${idx}`" class="dynamic-row">
            <el-input v-model="form.volumes[idx]" placeholder="宿主机路径或卷名:容器路径[:ro]，如 /data/app:/app" />
            <el-button size="small" type="danger" plain @click="form.volumes.splice(idx, 1)">移除</el-button>
          </div>
          <el-button size="small" class="apple-btn" @click="form.volumes.push('')">+ 添加挂载卷</el-button>
        </div>
      </el-form-item>

      <!-- 环境变量列表 -->
      <el-form-item label="环境变量">
        <div class="dynamic-list">
          <div v-for="(item, idx) in form.envs" :key="`env-${idx}`" class="dynamic-row">
            <el-input v-model="form.envs[idx]" placeholder="KEY=VALUE，如 TZ=Asia/Shanghai" />
            <el-button size="small" type="danger" plain @click="form.envs.splice(idx, 1)">移除</el-button>
          </div>
          <el-button size="small" class="apple-btn" @click="form.envs.push('')">+ 添加环境变量</el-button>
        </div>
      </el-form-item>

      <div class="two-col-row">
        <el-form-item label="启动命令" style="flex: 1;">
          <el-input v-model="form.cmd" placeholder="可选覆盖默认 Cmd，按空格分隔参数" clearable />
        </el-form-item>
        <el-form-item label="特权模式" style="width: 180px;">
          <el-switch v-model="form.privileged" />
        </el-form-item>
      </div>
    </el-form>

    <template #footer>
      <div class="dialog-footer">
        <el-button class="apple-btn" :disabled="submitting" @click="dialogVisible = false">取消</el-button>
        <el-button
          type="primary"
          class="apple-btn primary-btn"
          :loading="submitting"
          :disabled="!form.image.trim()"
          @click="handleSubmit"
        >
          确认创建并启动
        </el-button>
      </div>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import { reactive, ref, computed, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { createContainer, NetworkInfo } from '../api'

const props = defineProps<{
  modelValue: boolean
  serverId: string
  defaultImage?: string
  networks?: NetworkInfo[]
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', val: boolean): void
  (e: 'created'): void
}>()

const dialogVisible = computed({
  get: () => props.modelValue,
  set: (v) => emit('update:modelValue', v)
})

const submitting = ref(false)
const form = reactive({
  name: '',
  image: '',
  restartPolicy: 'unless-stopped',
  network: '',
  workingDir: '',
  ports: [] as string[],
  volumes: [] as string[],
  envs: [] as string[],
  cmd: '',
  privileged: false
})

const resetForm = () => {
  form.name = ''
  form.image = props.defaultImage || ''
  form.restartPolicy = 'unless-stopped'
  form.network = ''
  form.workingDir = ''
  form.ports = []
  form.volumes = []
  form.envs = []
  form.cmd = ''
  form.privileged = false
}

watch(
  () => [props.modelValue, props.defaultImage],
  ([visible]) => {
    if (visible) {
      resetForm()
    }
  }
)

const handleSubmit = async () => {
  if (!form.image.trim()) {
    ElMessage.warning('请填写要部署的镜像名称')
    return
  }
  submitting.value = true
  try {
    await createContainer(props.serverId, {
      name: form.name.trim(),
      image: form.image.trim(),
      restartPolicy: form.restartPolicy,
      network: form.network.trim(),
      workingDir: form.workingDir.trim(),
      ports: form.ports.map(s => s.trim()).filter(Boolean),
      volumes: form.volumes.map(s => s.trim()).filter(Boolean),
      envs: form.envs.map(s => s.trim()).filter(Boolean),
      cmd: form.cmd.trim(),
      privileged: form.privileged
    })
    ElMessage.success('容器已创建并在后台启动')
    dialogVisible.value = false
    emit('created')
  } catch (err: any) {
    ElMessage.error(`创建容器失败: ${err.message}`)
  } finally {
    submitting.value = false
  }
}
</script>

<style scoped>
.create-form {
  max-height: 66vh;
  overflow-y: auto;
  padding-right: 6px;
}

.two-col-row {
  display: flex;
  gap: 12px;
  align-items: flex-start;
}

.dynamic-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
  width: 100%;
}

.dynamic-row {
  display: flex;
  gap: 8px;
  align-items: center;
}
</style>
