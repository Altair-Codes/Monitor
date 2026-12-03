import apiClient, { getBridgeBaseUrl } from './client'

export interface ServerItem {
  id: string
  name: string
  host: string
  port: number
  user: string
  authType: 'password' | 'key'
  password?: string
  privateKey?: string
  passphrase?: string
  hasPassword?: boolean
  hasKey?: boolean
  backupPaths: string[]
  backupCommand?: string
  tags?: string[]
  createdAt?: string
  updatedAt?: string
}

export interface SystemMetrics {
  timestamp: string
  hostname: string
  os: string
  kernel: string
  arch: string
  uptimeSec: number
  uptimeStr: string
  cpu: {
    usagePercent: number
    cores: number
    load1: number
    load5: number
    load15: number
  }
  memory: {
    totalBytes: number
    usedBytes: number
    freeBytes: number
    availBytes: number
    buffersBytes: number
    cachedBytes: number
    usagePercent: number
  }
  disks: Array<{
    filesystem: string
    mountPoint: string
    totalBytes: number
    usedBytes: number
    availBytes: number
    usagePercent: number
  }>
  dockerTotal: number
  dockerRun: number
  dockerImages?: number
}

export interface ContainerItem {
  id: string
  names: string
  image: string
  command: string
  createdAt: string
  runningFor: string
  ports: string
  state: string
  status: string
  cpuPerc?: string
  memUsage?: string
  memPerc?: string
  netIO?: string
  blockIO?: string
  pids?: string
}

export interface ImageItem {
  id: string
  repository: string
  tag: string
  createdSince: string
  createdAt: string
  size: string
}

export interface BackupFile {
  name: string
  path: string
  directory: string
  sizeBytes: number
  sizeHuman: string
  modTime: string
  modTimeStr: string
  ext: string
  isToday: boolean
  ageHours: number
  ageHuman: string
  status: 'healthy' | 'warning' | 'stale'
}

export interface BackupReport {
  timestamp: string
  pathsScanned: string[]
  totalFiles: number
  totalSizeBytes: number
  totalSizeHuman: string
  latestBackup?: BackupFile
  files: BackupFile[]
}

export interface AuditLogItem {
  id: string
  timestamp: string
  serverId: string
  serverName: string
  action: string
  target: string
  operator: string
  status: string
  durationMs: number
  output: string
  error?: string
}

export const checkHealth = () => apiClient.get('/api/health')
export const getServers = (safe = true) => apiClient.get(`/api/servers?safe=${safe}`)
export const getServer = (id: string) => apiClient.get(`/api/servers/${id}`)
export const saveServer = (data: Partial<ServerItem>) => apiClient.post('/api/servers', data)
export const deleteServer = (id: string) => apiClient.delete(`/api/servers/${id}`)
export const testConnection = (data: Partial<ServerItem>) => apiClient.post('/api/servers/test', data)
export const importServers = (data: ServerItem[]) => apiClient.post('/api/servers/import', data)

export const getMetrics = (id: string) => apiClient.get(`/api/servers/${id}/metrics`)
export const checkDocker = (id: string) => apiClient.get(`/api/servers/${id}/docker/check`)
export const getContainers = (id: string, stats = true) => apiClient.get(`/api/servers/${id}/docker/containers?stats=${stats}`)
export const startContainer = (id: string, containerId: string) => apiClient.post(`/api/servers/${id}/docker/containers/start`, { containerId })
export const stopContainer = (id: string, containerId: string) => apiClient.post(`/api/servers/${id}/docker/containers/stop`, { containerId })
export const restartContainer = (id: string, containerId: string) => apiClient.post(`/api/servers/${id}/docker/containers/restart`, { containerId })
export const removeContainer = (id: string, containerId: string, force = false) => apiClient.post(`/api/servers/${id}/docker/containers/remove`, { containerId, force })
export const getContainerLogs = (id: string, containerId: string, tail = 200) => apiClient.get(`/api/servers/${id}/docker/containers/${containerId}/logs?tail=${tail}`)

export interface RollbackPreview {
  containerId: string
  containerName: string
  currentImage: string
  targetImage: string
  networkMode: string
  extraNetworks: string[]
  restartPolicy: string
  mountCount: number
  portCount: number
  envCount: number
  commandPreview: string
  notes: string[]
}

export interface RollbackResult {
  containerName: string
  previousImage: string
  targetImage: string
  newContainerId: string
  output: string
}

export const getImages = (id: string) => apiClient.get(`/api/servers/${id}/docker/images`)
export const removeImage = (id: string, imageId: string, force = false) => apiClient.post(`/api/servers/${id}/docker/images/remove`, { imageId, force })
export const pruneImages = (id: string) => apiClient.post(`/api/servers/${id}/docker/images/prune`)
export const saveImage = (id: string, imageTag: string, targetPath: string) => apiClient.post(`/api/servers/${id}/docker/images/save`, { imageTag, targetPath })
export const previewContainerRollback = (id: string, containerId: string, targetImage: string) => apiClient.post(`/api/servers/${id}/docker/containers/rollback-preview`, { containerId, targetImage })
export const rollbackContainer = (id: string, containerId: string, targetImage: string) => apiClient.post(`/api/servers/${id}/docker/containers/rollback`, { containerId, targetImage })

export const getBackups = (id: string, paths?: string[]) => {
  const query = paths && paths.length ? `?paths=${encodeURIComponent(paths.join(','))}` : ''
  return apiClient.get(`/api/servers/${id}/backups${query}`)
}
export const executeBackup = (id: string, command?: string) => apiClient.post(`/api/servers/${id}/backups/execute`, { command })

export interface MiddlewareItem {
  id: string
  type: string
  name: string
  category: string
  port: number
  ports: string
  bindAddress: string
  isPublic: boolean
  deployMode: 'docker' | 'host'
  containerId?: string
  containerName?: string
  image?: string
  pid?: string
  process?: string
  version?: string
  status: string
}

export const getAuditLogs = (limit = 100) => apiClient.get(`/api/audit?limit=${limit}`)
export const getMiddlewares = (id: string) => apiClient.get(`/api/servers/${id}/middlewares`)

export interface NginxConfigFile {
  path: string
  name: string
  dir: string
  group: string
  sizeHuman: string
  modTime: string
}

export interface NginxSyntaxResult {
  ok: boolean
  output: string
}

export interface NginxConfigsResult {
  mainConfig: string
  syntax: NginxSyntaxResult
  files: NginxConfigFile[]
  totalFiles: number
}

export interface NginxFileContent {
  path: string
  content: string
  lines: number
  size: number
}

export interface ServiceLogFile {
  name: string
  path: string
  sizeHuman: string
  modTime: string
}

export const getNginxConfigs = (id: string) => apiClient.get(`/api/servers/${id}/nginx/configs`)
export const getNginxConfigContent = (id: string, path: string) => apiClient.get(`/api/servers/${id}/nginx/config-content?path=${encodeURIComponent(path)}`)
export const getServiceLogsList = (id: string, serviceType = 'nginx') => apiClient.get(`/api/servers/${id}/service-logs/list?type=${encodeURIComponent(serviceType)}`)

export const getHostLogsWsUrl = (id: string, path: string, tail = 200): string => {
  const bridgeUrl = getBridgeBaseUrl()
  let baseWs = ''
  if (bridgeUrl) {
    baseWs = bridgeUrl.replace(/^http/, 'ws')
  } else {
    const loc = window.location
    baseWs = (loc.protocol === 'https:' ? 'wss://' : 'ws://') + loc.host
  }
  return `${baseWs}/api/servers/${id}/service-logs/ws?path=${encodeURIComponent(path)}&tail=${tail}`
}

export const getTerminalWsUrl = (id: string): string => {
  const bridgeUrl = getBridgeBaseUrl()
  let baseWs = ''
  if (bridgeUrl) {
    baseWs = bridgeUrl.replace(/^http/, 'ws')
  } else {
    const loc = window.location
    baseWs = (loc.protocol === 'https:' ? 'wss://' : 'ws://') + loc.host
  }
  return `${baseWs}/api/servers/${id}/terminal/ws`
}

export interface UpdateInfo {
  version: string
  frontendVersion: string
  commit: string
  buildTime: string
  os: string
  arch: string
  platform: string
  hasWebOverride: boolean
  manifestUrl: string
  repo: string
  dataDir: string
  updateSupported: boolean
}

export interface UpdateAssetInfo {
  url: string
  sha256: string
  size: number
}

export interface UpdateCheckResult {
  currentVersion: string
  currentFrontendVersion: string
  latestVersion: string
  latestFrontendVersion: string
  hasCoreUpdate: boolean
  hasFrontendUpdate: boolean
  releaseNotes: string
  publishedAt: string
  platform: string
  coreAsset?: UpdateAssetInfo
  frontendAsset?: UpdateAssetInfo
}

export interface UpdateApplyResult {
  target: 'frontend' | 'core'
  newVersion: string
  restartRequired: boolean
  message: string
}

export const getUpdateInfo = () => apiClient.get('/api/update/info')
export const checkUpdate = () => apiClient.get('/api/update/check')
export const applyUpdate = (target: 'frontend' | 'core') => apiClient.post('/api/update/apply', { target })
export const rollbackFrontendUpdate = () => apiClient.post('/api/update/rollback-frontend')
