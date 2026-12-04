<template>
  <el-dialog
    v-model="dialogVisible"
    :title="isEdit ? '编辑服务器配置' : '添加受控服务器'"
    width="620px"
    destroy-on-close
    class="server-config-dialog"
  >
    <el-form ref="formRef" :model="formData" :rules="rules" label-width="110px" size="default">
      <el-form-item label="服务器名称" prop="name">
        <el-input v-model="formData.name" placeholder="例如: 物管-主应用节点 / 团餐-数据库节点" />
      </el-form-item>

      <el-form-item label="归属分组">
        <el-select
          v-model="formData.group"
          filterable
          allow-create
          default-first-option
          clearable
          placeholder="选择或直接输入分组名（如：物管、团餐），同组主机自动归类"
          style="width: 100%;"
        >
          <el-option
            v-for="g in groupSuggestions"
            :key="g"
            :label="g"
            :value="g"
          />
        </el-select>
      </el-form-item>

      <el-form-item label="自定义标签">
        <el-select
          v-model="formData.tags"
          multiple
          filterable
          allow-create
          default-first-option
          clearable
          placeholder="可选添加业务或角色标签（如：核心、数据库、Nginx）"
          style="width: 100%;"
        >
          <el-option
            v-for="t in tagSuggestions"
            :key="t"
            :label="t"
            :value="t"
          />
        </el-select>
      </el-form-item>

      <el-form-item label="主机与端口" required>
        <div style="display: flex; gap: 12px; width: 100%;">
          <el-input
            v-model="formData.host"
            :type="settingsStore.hideSensitive ? 'password' : 'text'"
            :show-password="settingsStore.hideSensitive"
            placeholder="主机 IP/域名，例如: 192.168.1.100 (可直接粘贴带端口)"
            style="flex: 1;"
            clearable
            @input="handleHostInput"
          />
          <el-input
            v-model.number="formData.port"
            placeholder="22"
            style="width: 140px;"
            @input="handlePortInput"
          >
            <template #prepend>端口</template>
          </el-input>
        </div>
      </el-form-item>

      <el-form-item label="登录账号" prop="user">
        <el-input v-model="formData.user" placeholder="root 或 ubuntu" />
      </el-form-item>

      <el-form-item label="认证方式" prop="authType">
        <el-radio-group v-model="formData.authType">
          <el-radio label="password">密码认证</el-radio>
          <el-radio label="key">SSH 私钥认证</el-radio>
        </el-radio-group>
      </el-form-item>

      <el-form-item v-if="formData.authType === 'password'" label="SSH 密码" prop="password">
        <el-input
          v-model="formData.password"
          type="password"
          show-password
          :placeholder="isEdit && formData.hasPassword ? '已配置密码 (若不修改请留空)' : '请输入服务器 SSH 密码'"
        />
      </el-form-item>

      <template v-else>
        <el-form-item label="SSH 私钥" prop="privateKey">
          <el-input
            v-model="formData.privateKey"
            type="textarea"
            :rows="4"
            :placeholder="isEdit && formData.hasKey ? '已配置私钥 (若不修改请留空)' : '粘贴私钥内容 (-----BEGIN OPENSSH PRIVATE KEY-----)'"
          />
        </el-form-item>
        <el-form-item label="私钥密码口令">
          <el-input
            v-model="formData.passphrase"
            type="password"
            show-password
            placeholder="若私钥未加密可留空"
          />
        </el-form-item>
      </template>

      <el-form-item label="监控备份目录">
        <div class="paths-input-box">
          <el-tag
            v-for="(p, idx) in formData.backupPaths"
            :key="idx"
            closable
            @close="removePath(idx)"
          >
            {{ p }}
          </el-tag>
          <div class="new-path-row">
            <el-input
              v-model="newPath"
              size="small"
              placeholder="输入目录路径，例如 /data/backup"
              style="width: 280px;"
              @keyup.enter="addPath"
            />
            <el-button size="small" type="primary" plain @click="addPath">添加路径</el-button>
          </div>
        </div>
      </el-form-item>

      <el-form-item label="备份执行命令">
        <el-input
          v-model="formData.backupCommand"
          placeholder="例如: /opt/scripts/backup.sh (可选，用于在面板一键触发备份)"
        />
      </el-form-item>

      <el-form-item label="附件存储目录">
        <div class="paths-input-box">
          <el-tag
            v-for="(ap, idx) in (formData.attachmentPaths || [])"
            :key="ap.path + '_' + idx"
            closable
            @close="removeAttachmentPath(idx)"
          >
            {{ ap.name ? `${ap.name} · ` : '' }}{{ settingsStore.maskPath(ap.path) }}
          </el-tag>
          <div class="new-path-row">
            <el-input
              v-model="newAttachmentName"
              size="small"
              placeholder="别名(可选，如 FastDFS主库)"
              style="width: 155px;"
            />
            <el-input
              v-model="newAttachmentPath"
              size="small"
              placeholder="输入绝对路径，例如 /dataext/fastdfs/store_path/data/"
              style="width: 245px;"
              @keyup.enter="addAttachmentPath"
            />
            <el-button size="small" type="primary" plain @click="addAttachmentPath">添加附件目录</el-button>
          </div>
        </div>
      </el-form-item>

      <el-form-item label="连通性测试">
        <div class="test-connect-box">
          <el-button :loading="testing" type="info" plain @click="handleTestConnection">
            立即测试连接
          </el-button>
          <span v-if="testResult" class="test-res" :class="testResult.success ? 'success' : 'error'">
            {{ testResult.success ? `✅ 连接成功 (延迟 ${testResult.latency})` : `❌ 连接失败: ${testResult.error}` }}
          </span>
        </div>
      </el-form-item>
    </el-form>

    <template #footer>
      <span class="dialog-footer">
        <el-button class="mac-capsule-btn" @click="dialogVisible = false">取消</el-button>
        <el-button type="primary" class="mac-capsule-btn primary-capsule" :loading="saving" @click="handleSave">保存配置</el-button>
      </span>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import { ref, computed, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { ServerItem, saveServer, testConnection } from '../api'
import { useServerStore } from '../store/server'
import { useSettingsStore } from '../store/settings'

const handleHostInput = (val: string) => {
  if (!val) return
  const trimmed = val.trim()
  // 支持直接粘贴完整地址，如 ssh://192.168.1.100:2200 或 192.168.1.100:22
  const clean = trimmed.replace(/^(ssh|http|https):\/\//i, '')
  if (clean.includes(':')) {
    const parts = clean.split(':')
    formData.value.host = parts[0].trim()
    const p = parseInt(parts[1].trim(), 10)
    if (!isNaN(p) && p > 0 && p <= 65535) {
      formData.value.port = p
    }
  } else {
    formData.value.host = clean
  }
}

const handlePortInput = (val: any) => {
  if (val === undefined || val === null || val === '') return
  const clean = String(val).replace(/\D/g, '')
  if (clean) {
    const p = parseInt(clean, 10)
    if (!isNaN(p) && p > 0 && p <= 65535) {
      formData.value.port = p
    }
  }
}

const props = defineProps<{
  modelValue: boolean
  editData?: ServerItem | null
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', val: boolean): void
  (e: 'success'): void
}>()

const serverStore = useServerStore()
const settingsStore = useSettingsStore()
const formRef = ref()
const saving = ref(false)
const testing = ref(false)
const newPath = ref('')
const newAttachmentName = ref('')
const newAttachmentPath = ref('')
const testResult = ref<{ success: boolean, latency?: string, error?: string } | null>(null)

const groupSuggestions = computed(() => {
  const set = new Set<string>(['物管', '团餐', '生产环境', '测试环境', '基础设施'])
  for (const s of serverStore.servers) {
    if (s.group?.trim()) set.add(s.group.trim())
  }
  return Array.from(set)
})

const tagSuggestions = computed(() => {
  const set = new Set<string>(['核心', '数据库', '应用', '中间件', '网关'])
  for (const s of serverStore.servers) {
    for (const t of s.tags || []) {
      if (t.trim()) set.add(t.trim())
    }
  }
  return Array.from(set)
})

const dialogVisible = computed({
  get: () => props.modelValue,
  set: (val) => emit('update:modelValue', val)
})

const isEdit = computed(() => !!props.editData && !!props.editData.id)

const formData = ref<Partial<ServerItem>>({
  id: '',
  name: '',
  host: '',
  port: 22,
  user: 'root',
  authType: 'password',
  password: '',
  privateKey: '',
  passphrase: '',
  backupPaths: ['/data/backup', '/var/backups'],
  backupCommand: '',
  attachmentPaths: [],
  group: '',
  tags: []
})

const rules = {
  name: [{ required: true, message: '请输入服务器名称', trigger: 'blur' }],
  host: [{ required: true, message: '请输入主机地址', trigger: 'blur' }],
  port: [{ required: true, message: '请输入端口', trigger: 'blur' }],
  user: [{ required: true, message: '请输入用户名', trigger: 'blur' }]
}

watch(() => props.modelValue, (val) => {
  if (val) {
    testResult.value = null
    newPath.value = ''
    newAttachmentName.value = ''
    newAttachmentPath.value = ''
    if (props.editData) {
      formData.value = {
        ...props.editData,
        backupPaths: props.editData.backupPaths ? [...props.editData.backupPaths] : ['/data/backup'],
        attachmentPaths: props.editData.attachmentPaths ? props.editData.attachmentPaths.map(item => ({ ...item })) : [],
        group: props.editData.group || '',
        tags: props.editData.tags ? [...props.editData.tags] : []
      }
    } else {
      formData.value = {
        name: '',
        host: '',
        port: 22,
        user: 'root',
        authType: 'password',
        password: '',
        privateKey: '',
        passphrase: '',
        backupPaths: ['/data/backup', '/var/backups'],
        backupCommand: '',
        attachmentPaths: [],
        group: '',
        tags: []
      }
    }
  }
})

const addPath = () => {
  const p = newPath.value.trim()
  if (p && !formData.value.backupPaths?.includes(p)) {
    formData.value.backupPaths = formData.value.backupPaths || []
    formData.value.backupPaths.push(p)
    newPath.value = ''
  }
}

const removePath = (idx: number) => {
  formData.value.backupPaths?.splice(idx, 1)
}

const addAttachmentPath = () => {
  const raw = newAttachmentPath.value.trim().replace(/\/+$/, '') || (newAttachmentPath.value.trim() === '/' ? '/' : '')
  if (!raw) return
  if (!raw.startsWith('/')) {
    ElMessage.warning('附件存储目录必须是以 / 开头的绝对路径')
    return
  }
  const list = formData.value.attachmentPaths || []
  if (!list.some(item => item.path === raw)) {
    list.push({ name: newAttachmentName.value.trim(), path: raw })
    formData.value.attachmentPaths = list
  }
  newAttachmentName.value = ''
  newAttachmentPath.value = ''
}

const removeAttachmentPath = (idx: number) => {
  formData.value.attachmentPaths?.splice(idx, 1)
}

const handleTestConnection = async () => {
  if (!formData.value.host) {
    ElMessage.warning('请先输入主机 IP/域名')
    return
  }
  testing.value = true
  testResult.value = null
  try {
    const res: any = await testConnection(formData.value)
    testResult.value = res
  } catch (err: any) {
    testResult.value = { success: false, error: err.message }
  } finally {
    testing.value = false
  }
}

const handleSave = async () => {
  if (!formRef.value) return
  await formRef.value.validate(async (valid: boolean) => {
    if (!valid) return
    saving.value = true
    try {
      await saveServer(formData.value)
      
      // 同步缓存凭证至浏览器本地存储
      if (formData.value.id) {
        serverStore.saveLocalCredential(formData.value.id, {
          password: formData.value.password,
          privateKey: formData.value.privateKey,
          passphrase: formData.value.passphrase
        })
      }

      ElMessage.success('服务器配置保存成功')
      dialogVisible.value = false
      emit('success')
    } catch (err: any) {
      ElMessage.error(`保存失败: ${err.message}`)
    } finally {
      saving.value = false
    }
  })
}
</script>

<style scoped>
.paths-input-box {
  display: flex;
  flex-direction: column;
  gap: 8px;
  width: 100%;
}
.new-path-row {
  display: flex;
  gap: 8px;
  align-items: center;
}
.test-connect-box {
  display: flex;
  align-items: center;
  gap: 12px;
}
.test-res {
  font-size: 13px;
  font-weight: 500;
}
.test-res.success {
  color: #10b981;
}
.test-res.error {
  color: #ef4444;
}
.mac-capsule-btn {
  border-radius: 20px !important;
  font-weight: 500;
  height: 32px;
  padding: 0 16px;
  font-size: 13px;
  transition: all 0.2s cubic-bezier(0.4, 0, 0.2, 1);
}
.primary-capsule {
  background: #0071e3 !important;
  border-color: #0071e3 !important;
  color: #ffffff !important;
  box-shadow: 0 2px 6px rgba(0, 113, 227, 0.25);
}
.primary-capsule:hover {
  background: #0077ed !important;
  border-color: #0077ed !important;
  box-shadow: 0 4px 10px rgba(0, 113, 227, 0.35);
}
</style>
