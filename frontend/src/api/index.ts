import apiClient, { getBridgeBaseUrl } from './client'

export interface AttachmentPath {
  name?: string
  path: string
}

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
  attachmentPaths?: AttachmentPath[]
  group?: string
  tags?: string[]
  sortOrder?: number
  createdAt?: string
  updatedAt?: string
}

export interface CPUCoreUsage {
  core: number
  label: string
  usagePercent: number
  userPercent: number
  systemPercent: number
  iowaitPercent: number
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
    perCore?: CPUCoreUsage[]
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
    fsType?: string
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
  usedBy?: string[]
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
export const reorderServers = (orderedIds: string[]) => apiClient.put('/api/servers/reorder', { orderedIds })
export const testConnection = (data: Partial<ServerItem>) => apiClient.post('/api/servers/test', data)

export interface ExportServersPayload {
  mode: 'safe' | 'full'
  maskHost?: boolean
  serverIds?: string[]
  includeSettings?: boolean
  settings?: Record<string, any>
  passphrase?: string
  allowPlaintext?: boolean
}

export interface ImportPreviewPayload {
  rawJson: string
  passphrase?: string
}

export interface ImportPreviewServerItem {
  id?: string
  name?: string
  host?: string
  port?: number
  user?: string
  authType?: string
  group?: string
  tags?: string[]
  hasCreds: boolean
  exists: boolean
}

export interface ImportServersPayload {
  mode: 'merge' | 'replace'
  servers?: Partial<ServerItem>[]
  rawJson?: string
  passphrase?: string
}

export const exportServersConfig = (data: ExportServersPayload) => apiClient.post('/api/servers/export', data)
export const previewImportServers = (data: ImportPreviewPayload) => apiClient.post('/api/servers/import-preview', data)
export const importServers = (data: Partial<ServerItem>[] | ImportServersPayload) => apiClient.post('/api/servers/import', data)

export const getMetrics = (id: string, force = false) =>
  apiClient.get(`/api/servers/${id}/metrics${force ? '?force=1' : ''}`)
export const checkDocker = (id: string) => apiClient.get(`/api/servers/${id}/docker/check`)
export const getContainers = (id: string, stats = true, force = false) =>
  apiClient.get(`/api/servers/${id}/docker/containers?stats=${stats}${force ? '&force=1' : ''}`)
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

export const getImages = (id: string, force = false) =>
  apiClient.get(`/api/servers/${id}/docker/images${force ? '?force=1' : ''}`)
export const removeImage = (id: string, imageId: string, force = false) => apiClient.post(`/api/servers/${id}/docker/images/remove`, { imageId, force })
export const pruneImages = (id: string) => apiClient.post(`/api/servers/${id}/docker/images/prune`)

export interface SmartPruneOptions {
  retentionDays?: number
  keepUnusedRepoLatest?: boolean
  tzOffsetMinutes?: number
  targets?: string[]
  pruneBuildCache?: boolean
}

export interface DockerStorageSummary {
  rootDir?: string
  mountPoint?: string
  mountTotalBytes?: number
  mountUsedBytes?: number
  mountAvailBytes?: number
  mountUsagePercent?: number
  imagesTotalCount?: number
  imagesActiveCount?: number
  imagesSizeBytes?: number
  imagesSize?: string
  imagesReclaimableBytes?: number
  imagesReclaimable?: string
  buildCacheCount?: number
  buildCacheActiveCount?: number
  buildCacheSizeBytes?: number
  buildCacheSize?: string
  buildCacheReclaimableBytes?: number
  buildCacheReclaimable?: string
  hasSystemDf?: boolean
  systemDfTimedOut?: boolean
}

export interface SmartPruneImageItem {
  id: string
  fullId: string
  repository: string
  tag: string
  deleteRef: string
  size: string
  sizeBytes: number
  createdAt: string
  createdSince: string
  usedBy?: string[]
  reason?: string
  reasonLabel?: string
  withinRetention: boolean
  isRollback: boolean
}

export interface SmartPrunePlan {
  retentionDays: number
  keepUnusedRepoLatest: boolean
  cutoffAt: string
  cutoffDisplay: string
  totalImages: number
  deleteCount: number
  keepCount: number
  inUseCount: number
  withinRetentionCount: number
  rollbackProtectedCount: number
  estimatedReclaimableBytes: number
  estimatedReclaimable: string
  virtualReclaimableBytes?: number
  virtualReclaimable?: string
  uniqueReclaimableBytes?: number
  uniqueReclaimable?: string
  estimatedReclaimableCapped?: boolean
  estimatedReclaimableNote?: string
  dockerStorage?: DockerStorageSummary
  toDelete: SmartPruneImageItem[]
  toKeep: SmartPruneImageItem[]
}

export interface SmartPruneExecItem {
  deleteRef: string
  shortId: string
  repository: string
  tag: string
  size: string
  success: boolean
  output?: string
  error?: string
}

export interface SmartPruneResult {
  plan: SmartPrunePlan
  attempted: number
  deletedCount: number
  failedCount: number
  estimatedReclaimable: string
  actualReclaimedBytes?: number
  actualReclaimed?: string
  hasActualReclaimed?: boolean
  buildCachePruned?: boolean
  buildCacheReclaimedBytes?: number
  buildCacheReclaimed?: string
  buildCacheOutput?: string
  buildCacheError?: string
  dockerStorageAfter?: DockerStorageSummary
  items: SmartPruneExecItem[]
  output: string
}

export const previewSmartPruneImages = (id: string, data: SmartPruneOptions = {}) =>
  apiClient.post(`/api/servers/${id}/docker/images/smart-prune-preview`, data, { timeout: 60000 })
export const executeSmartPruneImages = (id: string, data: SmartPruneOptions = {}) =>
  apiClient.post(`/api/servers/${id}/docker/images/smart-prune`, data, { timeout: 300000 })

export const saveImage = (id: string, imageTag: string, targetPath: string) => apiClient.post(`/api/servers/${id}/docker/images/save`, { imageTag, targetPath })
export const pullImage = (id: string, image: string) => apiClient.post(`/api/servers/${id}/docker/images/pull`, { image }, { timeout: 180000 })
export const previewContainerRollback = (id: string, containerId: string, targetImage: string) => apiClient.post(`/api/servers/${id}/docker/containers/rollback-preview`, { containerId, targetImage })
export const rollbackContainer = (id: string, containerId: string, targetImage: string) => apiClient.post(`/api/servers/${id}/docker/containers/rollback`, { containerId, targetImage })

export interface EnvEntry {
  key: string
  value: string
  maskedValue: string
  sensitive: boolean
}

export interface ContainerInspectDetail {
  id: string
  shortId: string
  name: string
  image: string
  imageId: string
  created: string
  platform: string
  driver: string
  logPath?: string
  state: {
    status: string
    running: boolean
    paused: boolean
    restarting: boolean
    oomKilled: boolean
    pid: number
    exitCode: number
    startedAt: string
    finishedAt: string
    restartCount: number
  }
  config: {
    hostname: string
    user: string
    workingDir: string
    entrypoint: string[]
    cmd: string[]
    env: EnvEntry[]
    labels: Record<string, string>
  }
  hostConfig: {
    networkMode: string
    restartPolicy: string
    privileged: boolean
    memoryLimit: number
    nanoCpus: number
    logDriver: string
    extraHosts: string[]
  }
  mounts: Array<{
    type: string
    name?: string
    source: string
    destination: string
    mode: string
    rw: boolean
  }>
  ports: Array<{
    containerPort: string
    hostIp: string
    hostPort: string
  }>
  networks: Array<{
    name: string
    ipAddress: string
    gateway: string
    macAddress: string
    aliases: string[]
  }>
}

export interface BatchActionResult {
  action: string
  total: number
  succeeded: number
  failed: number
  items: Array<{
    containerId: string
    success: boolean
    output?: string
    error?: string
  }>
}

export interface CreateContainerPayload {
  name?: string
  image: string
  ports?: string[]
  volumes?: string[]
  envs?: string[]
  network?: string
  restartPolicy?: string
  cmd?: string
  workingDir?: string
  privileged?: boolean
}

export interface ComposeServiceContainer {
  id: string
  name: string
  service: string
  image: string
  state: string
  status: string
}

export interface ComposeStackInfo {
  project: string
  workingDir: string
  configFiles: string
  totalServices: number
  runningServices: number
  stoppedServices: number
  status: 'running' | 'partial' | 'stopped'
  services: ComposeServiceContainer[]
}

export interface VolumeInfo {
  name: string
  driver: string
  mountpoint: string
  scope: string
  usedBy: string[]
  inUse: boolean
}

export interface NetworkInfo {
  id: string
  shortId: string
  name: string
  driver: string
  scope: string
  internal: boolean
  subnet: string
  gateway: string
  containers: string[]
  containerCount: number
  isSystem: boolean
}

export interface CreateNetworkPayload {
  name: string
  driver?: string
  subnet?: string
  gateway?: string
  internal?: boolean
}

export const inspectContainer = (id: string, cid: string) => apiClient.get(`/api/servers/${id}/docker/containers/${encodeURIComponent(cid)}/inspect`)
export const batchOperateContainers = (id: string, containerIds: string[], action: 'start' | 'stop' | 'restart') =>
  apiClient.post(`/api/servers/${id}/docker/containers/batch`, { containerIds, action }, { timeout: 90000 })
export const createContainer = (id: string, payload: CreateContainerPayload) =>
  apiClient.post(`/api/servers/${id}/docker/containers/create`, payload, { timeout: 60000 })
export const getComposeStacks = (id: string) => apiClient.get(`/api/servers/${id}/docker/compose`)
export const operateComposeStack = (id: string, project: string, action: 'start' | 'stop' | 'restart') =>
  apiClient.post(`/api/servers/${id}/docker/compose/action`, { project, action }, { timeout: 60000 })
export const getDockerVolumes = (id: string) => apiClient.get(`/api/servers/${id}/docker/volumes`)
export const removeDockerVolume = (id: string, name: string) => apiClient.post(`/api/servers/${id}/docker/volumes/remove`, { name })
export const pruneDockerVolumes = (id: string) => apiClient.post(`/api/servers/${id}/docker/volumes/prune`)
export const getDockerNetworks = (id: string) => apiClient.get(`/api/servers/${id}/docker/networks`)
export const createDockerNetwork = (id: string, payload: CreateNetworkPayload) => apiClient.post(`/api/servers/${id}/docker/networks/create`, payload)
export const removeDockerNetwork = (id: string, networkId: string) => apiClient.post(`/api/servers/${id}/docker/networks/remove`, { networkId })

export type ContainerLogSourceType = 'host_mount' | 'docker_json' | 'container_internal'

export interface ContainerLogFile {
  id: string
  name: string
  sourceType: ContainerLogSourceType
  hostPath?: string
  containerPath?: string
  mountSource?: string
  mountDest?: string
  sizeBytes: number
  sizeHuman: string
  modTimeUnix: number
  modTimeStr: string
  isToday: boolean
  openedByProcess: boolean
  recentModified: boolean
  isCompressed: boolean
}

export interface ContainerMountLogSummary {
  type: string
  name?: string
  source: string
  destination: string
  rw: boolean
  logCount: number
  latestModTimeStr?: string
  hasRecentWrite: boolean
}

export interface ContainerLogDiagnosis {
  level: 'healthy' | 'warn' | 'info'
  title: string
  detail: string
  mountedLogDirs: string[]
  activeProcessFiles: string[]
  unmountedLogPaths: string[]
}

export interface ContainerHostLogsReport {
  containerId: string
  containerName: string
  image: string
  running: boolean
  pid: number
  workingDir: string
  logDriver: string
  dockerLogPath?: string
  dockerLogSizeBytes: number
  dockerLogSizeHuman?: string
  dockerLogModTimeStr?: string
  mounts: ContainerMountLogSummary[]
  files: ContainerLogFile[]
  diagnosis: ContainerLogDiagnosis
}

export const getWsBaseUrl = (): string => {
  const bridgeUrl = getBridgeBaseUrl()
  if (bridgeUrl) {
    return bridgeUrl.replace(/^http/, 'ws')
  }
  const loc = window.location
  return (loc.protocol === 'https:' ? 'wss://' : 'ws://') + loc.host
}

export const getContainerHostLogs = (id: string, cid: string): Promise<{ data: ContainerHostLogsReport }> =>
  apiClient.get(`/api/servers/${id}/docker/containers/${encodeURIComponent(cid)}/host-logs`, { timeout: 25000 }) as unknown as Promise<{ data: ContainerHostLogsReport }>

export const getContainerLogsWsUrl = (id: string, cid: string, tail = 200): string =>
  `${getWsBaseUrl()}/api/servers/${id}/docker/containers/${encodeURIComponent(cid)}/logs/ws?tail=${tail}`

export const getContainerHostLogWsUrl = (
  id: string,
  cid: string,
  sourceType: ContainerLogSourceType,
  path: string,
  tail = 200
): string =>
  `${getWsBaseUrl()}/api/servers/${id}/docker/containers/${encodeURIComponent(cid)}/host-logs/ws?sourceType=${encodeURIComponent(sourceType)}&path=${encodeURIComponent(path)}&tail=${tail}`

export const getContainerExecWsUrl = (id: string, cid: string, shell = 'auto'): string =>
  `${getWsBaseUrl()}/api/servers/${id}/docker/containers/${encodeURIComponent(cid)}/exec/ws?shell=${encodeURIComponent(shell)}`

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
  source?: string
  installDir?: string
  containerId?: string
  containerName?: string
  image?: string
  pid?: string
  process?: string
  version?: string
  status: string
}

export const getAuditLogs = (limit = 100) => apiClient.get(`/api/audit?limit=${limit}`)
export const getMiddlewares = (id: string, force = false) =>
  apiClient.get(`/api/servers/${id}/middlewares${force ? '?force=1' : ''}`)

export interface PortSummaryStats {
  listeningTotal: number
  publicListening: number
  loopbackListening: number
  dockerMappedListening: number
  activeEstablished: number
  inboundCount: number
  outboundCount: number
  outboundTargetCount: number
  timeWaitCount: number
  closeWaitCount: number
  connectionsTruncated: boolean
}

export interface ListeningPortItem {
  protocol: string
  protoFamily: 'tcp' | 'udp'
  bindAddress: string
  port: number
  pid?: string
  processName?: string
  processCommand?: string
  serviceHint?: string
  containerId?: string
  containerName?: string
  image?: string
  exposure: 'public' | 'loopback'
  firewallStatus: 'allowed' | 'blocked' | 'inactive' | 'unknown'
  firewallNote?: string
  establishedCount: number
  totalConnCount: number
}

export interface SocketConnItem {
  direction: 'inbound' | 'outbound'
  protocol: string
  protoFamily: 'tcp' | 'udp'
  state: string
  rawState?: string
  localAddress: string
  localPort: number
  remoteAddress: string
  remotePort: number
  scope: 'loopback' | 'lan' | 'wan'
  pid?: string
  processName?: string
  processCommand?: string
  serviceHint?: string
}

export interface OutboundTargetAgg {
  protocol: string
  protoFamily: 'tcp' | 'udp'
  remoteAddress: string
  remotePort: number
  serviceHint?: string
  processName?: string
  pid?: string
  scope: 'loopback' | 'lan' | 'wan'
  totalCount: number
  establishedCount: number
  statesSummary: string
}

export interface ConnStateCount {
  state: string
  count: number
}

export interface FirewallRuleItem {
  portSpec: string
  protocol: string
  direction: 'in' | 'out'
  action: 'allow' | 'deny'
  source?: string
  zoneOrChain?: string
}

export interface FirewallSnapshot {
  engine: string
  active: boolean
  manageable: boolean
  availableEngines?: string[]
  activeZone?: string
  permissionDenied: boolean
  defaultInbound?: string
  defaultOutbound?: string
  allowedServices?: string[]
  allowedPorts?: FirewallRuleItem[]
  outboundRules?: FirewallRuleItem[]
  rawRules?: string[]
  summary: string
}

export interface PortOverviewReport {
  collectedAt: string
  toolUsed: string
  summary: PortSummaryStats
  listeningPorts: ListeningPortItem[]
  connections: SocketConnItem[]
  outboundTargets: OutboundTargetAgg[]
  stateCounts: ConnStateCount[]
  firewall: FirewallSnapshot
}

export interface FirewallToggleRequest {
  engine?: string
  enabled: boolean
}

export interface FirewallPortRuleRequest {
  operation: 'add' | 'remove'
  engine?: string
  portSpec: string
  protocol: 'tcp' | 'udp' | 'both' | 'any'
  direction: 'in' | 'out'
  action: 'allow' | 'deny'
  source?: string
  zoneOrChain?: string
  serviceName?: string
  confirmSshLock?: boolean
  enableFirewall?: boolean
}

export const getServerPorts = (id: string, force = false) =>
  apiClient.get(`/api/servers/${id}/ports${force ? '?force=1' : ''}`)

export const toggleServerFirewall = (id: string, data: FirewallToggleRequest) =>
  apiClient.post(`/api/servers/${id}/ports/firewall/toggle`, data)

export const applyFirewallPortRule = (id: string, data: FirewallPortRuleRequest) =>
  apiClient.post(`/api/servers/${id}/ports/firewall/rule`, data)

export interface RuntimeSshPoolStats {
  activeConnections: number
  idleConnections: number
  inFlightCommands: number
  coalescedHits: number
  cacheHits: number
  reapedConnections: number
  cacheEntries: number
  idleTimeoutSec: number
  maxPerHost: number
}

export interface RuntimeStatsPayload {
  version: string
  eventDriven: boolean
  budgetBytes: number
  memoryLimitBytes: number
  heapAllocBytes: number
  heapInuseBytes: number
  stackInuseBytes: number
  sysBytes: number
  heapReleasedBytes: number
  coreFootprintBytes: number
  numGoroutine: number
  numGC: number
  releasedConnections?: number
  sshPool: RuntimeSshPoolStats
}

export const getRuntimeStats = () => apiClient.get('/api/system/runtime-stats')
export const trimRuntimeMemory = () => apiClient.post('/api/system/low-power/trim', {})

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

export const getHostLogsWsUrl = (id: string, path: string, tail = 200): string =>
  `${getWsBaseUrl()}/api/servers/${id}/service-logs/ws?path=${encodeURIComponent(path)}&tail=${tail}`

export const getTerminalWsUrl = (id: string): string =>
  `${getWsBaseUrl()}/api/servers/${id}/terminal/ws`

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

export interface UpdateReleaseEntry {
  version: string
  date?: string
  notes: string
}

export interface UpdateCheckResult {
  currentVersion: string
  currentFrontendVersion: string
  latestVersion: string
  latestFrontendVersion: string
  hasCoreUpdate: boolean
  hasFrontendUpdate: boolean
  releaseNotes: string
  recentReleases?: UpdateReleaseEntry[]
  publishedAt: string
  platform: string
  coreAsset?: UpdateAssetInfo
  frontendAsset?: UpdateAssetInfo
}

export interface UpdateApplyResult {
  target: 'all' | 'frontend' | 'core'
  newVersion: string
  restartRequired: boolean
  message: string
}

export const getUpdateInfo = () => apiClient.get('/api/update/info')
export const checkUpdate = () => apiClient.get('/api/update/check', { timeout: 30000 })
export const applyUpdate = (target: 'all' | 'frontend' | 'core') =>
  apiClient.post('/api/update/apply', { target }, { timeout: 300000 })
export const rollbackFrontendUpdate = () => apiClient.post('/api/update/rollback-frontend')

export interface AttachmentDirStat {
  name: string
  path: string
  exists: boolean
  sizeBytes: number
  sizeHuman: string
  sizeTimedOut: boolean
  fileCount: number
  recent24hCount: number
  diskTotalBytes: number
  diskUsedBytes: number
  diskAvailBytes: number
  diskUsagePercent: number
  mountPoint: string
}

export interface AttachmentFileItem {
  name: string
  path: string
  relPath: string
  rootPath: string
  type: 'dir' | 'file'
  sizeBytes: number
  sizeHuman: string
  modTime: string
  modTimeStr: string
  ageHuman: string
  isToday: boolean
  ext: string
}

export interface AttachmentOverviewReport {
  timestamp: string
  directories: AttachmentDirStat[]
  recentFiles: AttachmentFileItem[]
  totalSizeBytes: number
  totalSizeHuman: string
  totalFiles: number
  recent24hTotal: number
}

export interface AttachmentBrowseResult {
  rootPath: string
  currentPath: string
  subPath: string
  query: string
  truncated: boolean
  items: AttachmentFileItem[]
}

export const updateAttachmentPaths = (id: string, attachmentPaths: AttachmentPath[]) =>
  apiClient.put(`/api/servers/${id}/attachments/paths`, { attachmentPaths })

export const getAttachmentsOverview = (id: string, limit = 30) =>
  apiClient.get(`/api/servers/${id}/attachments/overview`, { params: { limit } })

export const browseAttachments = (
  id: string,
  params: { root: string; subpath?: string; q?: string; limit?: number }
) => apiClient.get(`/api/servers/${id}/attachments/browse`, { params })

const buildServerHeaders = (): Record<string, string> => ({})

const downloadStreamBlob = async (
  endpointUrl: string,
  fallbackName: string
): Promise<{ blob: Blob; filename: string; contentType: string }> => {
  const bridgeUrl = getBridgeBaseUrl()
  const resp = await fetch(`${bridgeUrl}${endpointUrl}`, { headers: buildServerHeaders() })
  if (!resp.ok) {
    let errMsg = `下载失败 (HTTP ${resp.status})`
    try {
      const json = await resp.json()
      if (json?.error) errMsg = json.error
    } catch {
      // 忽略非 JSON 错误体
    }
    throw new Error(errMsg)
  }
  const blob = await resp.blob()
  const disp = resp.headers.get('content-disposition') || ''
  let filename = fallbackName
  const starMatch = disp.match(/filename\*=UTF-8''([^;]+)/i)
  if (starMatch && starMatch[1]) {
    try {
      filename = decodeURIComponent(starMatch[1])
    } catch {
      // fallback
    }
  }
  const contentType = resp.headers.get('content-type') || blob.type || 'application/octet-stream'
  return { blob, filename, contentType }
}

export const fetchAttachmentBlob = async (
  id: string,
  root: string,
  targetPath: string,
  inline = false
): Promise<{ blob: Blob; filename: string; contentType: string }> => {
  const qs = new URLSearchParams({
    root,
    path: targetPath,
    inline: inline ? '1' : '0'
  }).toString()
  return downloadStreamBlob(
    `/api/servers/${id}/attachments/download?${qs}`,
    targetPath.split('/').pop() || 'attachment'
  )
}

export interface ServerFileEntry {
  name: string
  path: string
  relPath?: string
  type: 'dir' | 'file' | 'link'
  mode: string
  owner: string
  sizeBytes: number
  sizeHuman: string
  modTime: string
  modTimeStr: string
  linkTarget?: string
  ext: string
  canDelete: boolean
}

export interface ServerFileListResult {
  path: string
  parentPath: string
  showHidden: boolean
  truncated: boolean
  entries: ServerFileEntry[]
}

export interface ServerFileSearchResult {
  path: string
  query: string
  recursive: boolean
  showHidden: boolean
  maxDepth: number
  truncated: boolean
  timedOut?: boolean
  entries: ServerFileEntry[]
}

export const listServerFiles = (
  id: string,
  params: { path?: string; showHidden?: boolean; limit?: number }
) =>
  apiClient.get(`/api/servers/${id}/files/list`, {
    params: {
      path: params.path || '/',
      showHidden: params.showHidden ? '1' : '0',
      limit: params.limit || 500
    }
  })

export const searchServerFiles = (
  id: string,
  params: {
    path?: string
    query: string
    recursive?: boolean
    showHidden?: boolean
    maxDepth?: number
    limit?: number
  }
) =>
  apiClient.get(`/api/servers/${id}/files/search`, {
    params: {
      path: params.path || '/',
      query: params.query,
      recursive: params.recursive ? '1' : '0',
      showHidden: params.showHidden ? '1' : '0',
      maxDepth: params.maxDepth || 5,
      limit: params.limit || 300
    },
    timeout: 25000
  })

export const fetchServerFileBlob = async (
  id: string,
  targetPath: string,
  inline = false
): Promise<{ blob: Blob; filename: string; contentType: string }> => {
  const qs = new URLSearchParams({
    path: targetPath,
    inline: inline ? '1' : '0'
  }).toString()
  return downloadStreamBlob(
    `/api/servers/${id}/files/download?${qs}`,
    targetPath.split('/').pop() || 'file'
  )
}

export const uploadServerFile = async (
  id: string,
  dir: string,
  file: File,
  overwrite = false
): Promise<{ message: string; path: string; size: number }> => {
  const bridgeUrl = getBridgeBaseUrl()
  const form = new FormData()
  form.append('dir', dir)
  form.append('overwrite', overwrite ? '1' : '0')
  form.append('file', file)

  const resp = await fetch(`${bridgeUrl}/api/servers/${id}/files/upload`, {
    method: 'POST',
    headers: buildServerHeaders(),
    body: form
  })
  const data = await resp.json().catch(() => ({}))
  if (!resp.ok) {
    throw new Error(data?.error || `上传失败 (HTTP ${resp.status})`)
  }
  return data
}

export const createServerDir = (id: string, dir: string, name: string) =>
  apiClient.post(`/api/servers/${id}/files/mkdir`, { dir, name })

export const renameServerPath = (id: string, path: string, newName: string) =>
  apiClient.post(`/api/servers/${id}/files/rename`, { path, newName })

export const chmodServerPath = (
  id: string,
  payload: { path: string; mode?: string; owner?: string; recursive?: boolean }
) => apiClient.post(`/api/servers/${id}/files/chmod`, payload)

export const batchDownloadServerFiles = async (
  id: string,
  baseDir: string,
  names: string[]
): Promise<{ blob: Blob; filename: string; contentType: string }> => {
  const bridgeUrl = getBridgeBaseUrl()
  const resp = await fetch(`${bridgeUrl}/api/servers/${id}/files/batch-download`, {
    method: 'POST',
    headers: buildServerHeaders({ 'Content-Type': 'application/json' }),
    body: JSON.stringify({ baseDir, names })
  })
  if (!resp.ok) {
    let errMsg = `批量下载失败 (HTTP ${resp.status})`
    try {
      const json = await resp.json()
      if (json?.error) errMsg = json.error
    } catch {
      // 忽略非 JSON 错误体
    }
    throw new Error(errMsg)
  }
  const blob = await resp.blob()
  const disp = resp.headers.get('content-disposition') || ''
  let filename = 'files.zip'
  const starMatch = disp.match(/filename\*=UTF-8''([^;]+)/i)
  if (starMatch && starMatch[1]) {
    try {
      filename = decodeURIComponent(starMatch[1])
    } catch {
      // fallback
    }
  }
  const contentType = resp.headers.get('content-type') || blob.type || 'application/zip'
  return { blob, filename, contentType }
}

export const fetchAttachmentDirZipBlob = async (
  id: string,
  root: string,
  targetPath: string
): Promise<{ blob: Blob; filename: string; contentType: string }> => {
  const bridgeUrl = getBridgeBaseUrl()
  const resp = await fetch(`${bridgeUrl}/api/servers/${id}/attachments/download-dir`, {
    method: 'POST',
    headers: buildServerHeaders({ 'Content-Type': 'application/json' } as any),
    body: JSON.stringify({ root, path: targetPath })
  })
  if (!resp.ok) {
    let errMsg = `打包下载目录失败 (HTTP ${resp.status})`
    try {
      const json = await resp.json()
      if (json?.error) errMsg = json.error
    } catch {
      // 忽略非 JSON 错误体
    }
    throw new Error(errMsg)
  }
  const blob = await resp.blob()
  const disp = resp.headers.get('content-disposition') || ''
  const rawName = targetPath.split('/').filter(Boolean).pop() || 'archive'
  let filename = `${rawName}.zip`
  const starMatch = disp.match(/filename\*=UTF-8''([^;]+)/i)
  if (starMatch && starMatch[1]) {
    try {
      filename = decodeURIComponent(starMatch[1])
    } catch {
      // fallback
    }
  }
  const contentType = resp.headers.get('content-type') || blob.type || 'application/zip'
  return { blob, filename, contentType }
}

export interface BatchDeleteFailureItem {
  name: string
  reason: string
}

export interface BatchDeleteFilesResult {
  baseDir: string
  deleted: string[]
  missing?: string[]
  failed?: BatchDeleteFailureItem[]
}

export const deleteServerPath = (id: string, path: string, confirmName: string) =>
  apiClient.post(`/api/servers/${id}/files/delete`, { path, confirmName })

export const batchDeleteServerPaths = (
  id: string,
  baseDir: string,
  names: string[],
  confirmToken: string
): Promise<{ message: string; data: BatchDeleteFilesResult }> =>
  apiClient.post(`/api/servers/${id}/files/batch-delete`, {
    baseDir,
    names,
    confirmToken
  }) as unknown as Promise<{ message: string; data: BatchDeleteFilesResult }>

// ---- 本机下载目录偏好与原生保存落盘 ----
export interface LocalPreferencesStatus {
  downloadDir: string
  downloadDirExists: boolean
  lastDownloadDir: string
  systemDownloadsDir: string
  os: string
}

export interface LocalPreferencesResponse {
  supported: boolean
  data?: LocalPreferencesStatus
}

export interface LocalPickResult {
  cancelled: boolean
  path?: string
}

export interface LocalPickedFileMeta {
  token: string
  name: string
  size: number
}

export interface LocalPickFilesResult {
  cancelled: boolean
  files: LocalPickedFileMeta[]
}

export interface LocalSaveResult {
  savedPath: string
  dir: string
  fileName: string
  size: number
  sizeHuman: string
}

export const getLocalPreferences = (): Promise<LocalPreferencesResponse> =>
  apiClient.get('/api/local/preferences', { timeout: 5000 }) as unknown as Promise<LocalPreferencesResponse>

export const updateLocalPreferences = (downloadDir: string): Promise<LocalPreferencesResponse> =>
  apiClient.put('/api/local/preferences', { downloadDir }, { timeout: 5000 }) as unknown as Promise<LocalPreferencesResponse>

export const pickLocalSavePath = (payload: { suggestedName: string; initialDir?: string }): Promise<{ data: LocalPickResult }> =>
  apiClient.post('/api/local/pick-save-path', payload, { timeout: 0 }) as unknown as Promise<{ data: LocalPickResult }>

export const pickLocalDirectory = (payload: { initialDir?: string; prompt?: string }): Promise<{ data: LocalPickResult }> =>
  apiClient.post('/api/local/pick-directory', payload, { timeout: 0 }) as unknown as Promise<{ data: LocalPickResult }>

export const pickLocalFiles = (payload: {
  initialDir?: string
  prompt?: string
  multiple?: boolean
}): Promise<{ data: LocalPickFilesResult }> =>
  apiClient.post('/api/local/pick-files', payload, { timeout: 0 }) as unknown as Promise<{ data: LocalPickFilesResult }>

export const releasePickedLocalFiles = (tokens: string[]) =>
  apiClient.post('/api/local/release-picked', { tokens }, { timeout: 5000 })

export const uploadPickedServerFile = (
  id: string,
  payload: { token: string; dir: string; overwrite?: boolean }
): Promise<{ message: string; path: string; size: number }> =>
  apiClient.post(`/api/servers/${id}/files/upload-picked`, payload, { timeout: 0 }) as unknown as Promise<{
    message: string
    path: string
    size: number
  }>

export const revealLocalPath = (path: string) =>
  apiClient.post('/api/local/reveal', { path }, { timeout: 5000 })

export const saveLocalContent = (payload: {
  fileName: string
  content: string
  savePath?: string
  saveDir?: string
}): Promise<{ data: LocalSaveResult }> =>
  apiClient.post('/api/local/save-content', payload, { timeout: 0 }) as unknown as Promise<{ data: LocalSaveResult }>

export const downloadServerFileToLocal = (
  id: string,
  payload: { path: string; savePath?: string; saveDir?: string }
): Promise<{ data: LocalSaveResult }> =>
  apiClient.post(`/api/servers/${id}/files/download-local`, payload, { timeout: 0 }) as unknown as Promise<{ data: LocalSaveResult }>

export const batchDownloadServerFilesToLocal = (
  id: string,
  payload: { baseDir: string; names: string[]; savePath?: string; saveDir?: string }
): Promise<{ data: LocalSaveResult }> =>
  apiClient.post(`/api/servers/${id}/files/batch-download-local`, payload, { timeout: 0 }) as unknown as Promise<{ data: LocalSaveResult }>

export const downloadAttachmentToLocal = (
  id: string,
  payload: { root: string; path: string; savePath?: string; saveDir?: string }
): Promise<{ data: LocalSaveResult }> =>
  apiClient.post(`/api/servers/${id}/attachments/download-local`, payload, { timeout: 0 }) as unknown as Promise<{ data: LocalSaveResult }>

export const downloadAttachmentDirToLocal = (
  id: string,
  payload: { root: string; path: string; savePath?: string; saveDir?: string }
): Promise<{ data: LocalSaveResult }> =>
  apiClient.post(`/api/servers/${id}/attachments/download-dir-local`, payload, { timeout: 0 }) as unknown as Promise<{ data: LocalSaveResult }>

// ---- 分段拆包与断点续传传输任务 ----
export type TransferTaskKind = 'file' | 'attachment' | 'batch_zip' | 'attachment_dir_zip'
export type TransferTaskStatus = 'running' | 'paused' | 'failed' | 'completed'
export type TransferTaskStage = 'scanning' | 'downloading' | 'packing' | 'completed'

export interface TransferTask {
  id: string
  fingerprint: string
  serverId: string
  serverName: string
  kind: TransferTaskKind
  status: TransferTaskStatus
  stage: TransferTaskStage
  fileName: string
  targetPath: string
  targetDir: string
  resumable: boolean
  totalBytes: number
  completedBytes: number
  totalChunks: number
  completedChunks: number
  totalFiles: number
  completedFiles: number
  speedBytesPerSec: number
  etaSeconds: number
  progressPercent: number
  packingPercent: number
  error?: string
  createdAt: string
  updatedAt: string
  completedAt?: string
  remotePath?: string
  remoteRoot?: string
  remoteBaseDir?: string
  remoteNames?: string[]
}

export interface TransferListResponse {
  supported: boolean
  data: TransferTask[]
}

export interface StartTransferPayload {
  serverId: string
  kind: TransferTaskKind
  path?: string
  root?: string
  baseDir?: string
  names?: string[]
  savePath?: string
  saveDir?: string
}

export const listTransfers = (): Promise<TransferListResponse> =>
  apiClient.get('/api/transfers', { timeout: 5000 }) as unknown as Promise<TransferListResponse>

export const startTransfer = (payload: StartTransferPayload): Promise<{ data: TransferTask; resumed: boolean }> =>
  apiClient.post('/api/transfers/start', payload, { timeout: 0 }) as unknown as Promise<{ data: TransferTask; resumed: boolean }>

export const pauseTransfer = (taskId: string): Promise<{ data: TransferTask }> =>
  apiClient.post(`/api/transfers/${encodeURIComponent(taskId)}/pause`, {}, { timeout: 10000 }) as unknown as Promise<{ data: TransferTask }>

export const resumeTransfer = (taskId: string): Promise<{ data: TransferTask }> =>
  apiClient.post(`/api/transfers/${encodeURIComponent(taskId)}/resume`, {}, { timeout: 10000 }) as unknown as Promise<{ data: TransferTask }>

export const deleteTransfer = (taskId: string) =>
  apiClient.delete(`/api/transfers/${encodeURIComponent(taskId)}`, { timeout: 10000 })

export const clearCompletedTransfers = () =>
  apiClient.post('/api/transfers/clear-completed', {}, { timeout: 5000 })

// ---- 容器标准输出 / 宿主机关联日志文件流式下载 ----
export const fetchContainerLogsBlob = async (
  id: string,
  cid: string,
  opts: { tail?: number; since?: string; gzip?: boolean; fileName?: string } = {}
): Promise<{ blob: Blob; filename: string; contentType: string }> => {
  const params = new URLSearchParams()
  if (opts.tail && opts.tail > 0) params.set('tail', String(opts.tail))
  if (opts.since) params.set('since', opts.since)
  if (opts.gzip) params.set('gzip', '1')
  if (opts.fileName) params.set('fileName', opts.fileName)
  const qs = params.toString()
  return downloadStreamBlob(
    `/api/servers/${id}/docker/containers/${encodeURIComponent(cid)}/logs/download${qs ? `?${qs}` : ''}`,
    opts.fileName || `${cid}-stdout.log`
  )
}

export const downloadContainerLogsToLocal = (
  id: string,
  cid: string,
  payload: { tail?: number; since?: string; gzip?: boolean; fileName?: string; savePath?: string; saveDir?: string }
): Promise<{ data: LocalSaveResult }> =>
  apiClient.post(`/api/servers/${id}/docker/containers/${encodeURIComponent(cid)}/logs/download-local`, payload, { timeout: 0 }) as unknown as Promise<{ data: LocalSaveResult }>

export const fetchContainerHostLogBlob = async (
  id: string,
  cid: string,
  opts: { sourceType: ContainerLogSourceType; path: string; tail?: number; gzip?: boolean; fileName?: string }
): Promise<{ blob: Blob; filename: string; contentType: string }> => {
  const params = new URLSearchParams({
    sourceType: opts.sourceType,
    path: opts.path
  })
  if (opts.tail && opts.tail > 0) params.set('tail', String(opts.tail))
  if (opts.gzip) params.set('gzip', '1')
  if (opts.fileName) params.set('fileName', opts.fileName)
  return downloadStreamBlob(
    `/api/servers/${id}/docker/containers/${encodeURIComponent(cid)}/host-logs/download?${params.toString()}`,
    opts.fileName || opts.path.split('/').pop() || 'container.log'
  )
}

export const downloadContainerHostLogToLocal = (
  id: string,
  cid: string,
  payload: {
    sourceType: ContainerLogSourceType
    path: string
    tail?: number
    gzip?: boolean
    fileName?: string
    savePath?: string
    saveDir?: string
  }
): Promise<{ data: LocalSaveResult }> =>
  apiClient.post(`/api/servers/${id}/docker/containers/${encodeURIComponent(cid)}/host-logs/download-local`, payload, { timeout: 0 }) as unknown as Promise<{ data: LocalSaveResult }>

// ---- Office 文档结构化预览 ----
export interface OfficeSheetData {
  name: string
  rows: string[][]
  totalRows: number
  totalCols: number
  truncated?: boolean
}

export interface OfficeTextRun {
  text: string
  bold?: boolean
  italic?: boolean
  underline?: boolean
  strike?: boolean
  color?: string
}

export interface OfficeDocBlock {
  type: 'heading' | 'paragraph' | 'list_item' | 'table'
  level?: number
  text?: string
  runs?: OfficeTextRun[]
  rows?: string[][]
}

export interface OfficePreviewResult {
  kind: 'excel' | 'word'
  formatLabel: string
  sheets?: OfficeSheetData[]
  blocks?: OfficeDocBlock[]
  paragraphs?: number
  truncated?: boolean
  notice?: string
}

export const parseOfficePreviewBlob = (
  fileName: string,
  blob: Blob
): Promise<{ data: OfficePreviewResult }> =>
  apiClient.post(`/api/tools/office-preview?filename=${encodeURIComponent(fileName)}`, blob, {
    headers: { 'Content-Type': 'application/octet-stream' },
    timeout: 30000
  }) as unknown as Promise<{ data: OfficePreviewResult }>

// ---- Jenkins CI/CD 实例与构建管理 ----
export interface JenkinsInstanceItem {
  id: string
  name: string
  url: string
  username: string
  hasToken: boolean
  insecureSkipVerify: boolean
  serverId?: string
  defaultView?: string
  createdAt?: string
  updatedAt?: string
}

export interface SaveJenkinsInstancePayload {
  id?: string
  name: string
  url: string
  username: string
  apiToken?: string
  insecureSkipVerify?: boolean
  serverId?: string
  defaultView?: string
}

export interface JenkinsTestResult {
  ok: boolean
  version: string
  mode: string
  nodeDescription: string
  numExecutors: number
  viewsCount: number
  latencyMs: number
}

export interface JenkinsViewSummary {
  name: string
  url: string
  active: boolean
}

export interface JenkinsBuildSummary {
  number: number
  url: string
  result: string
  building: boolean
  timestamp: number
  duration: number
  estimatedDuration: number
  displayName?: string
}

export interface JenkinsJobParameter {
  name: string
  type: 'string' | 'boolean' | 'choice' | 'password' | 'text'
  description?: string
  defaultValue?: string
  choices?: string[]
}

export interface JenkinsJobItem {
  name: string
  fullName: string
  url: string
  color: string
  status: 'success' | 'failed' | 'unstable' | 'building' | 'aborted' | 'disabled' | 'notbuilt'
  building: boolean
  inQueue: boolean
  buildable: boolean
  healthScore: number
  healthDesc?: string
  lastBuild?: JenkinsBuildSummary
  lastSuccessfulBuild?: JenkinsBuildSummary
  lastFailedBuild?: JenkinsBuildSummary
  hasParameters: boolean
  parameters?: JenkinsJobParameter[]
}

export interface JenkinsQueueItem {
  id: number
  taskName: string
  taskUrl?: string
  inQueueSince: number
  why?: string
  stuck: boolean
  blocked: boolean
}

export interface JenkinsRunningExecutor {
  computerName: string
  executorNumber: number
  jobName: string
  fullDisplayName: string
  buildNumber: number
  progress: number
  timestamp: number
  estimatedDuration: number
  url: string
}

export interface JenkinsOverview {
  instanceId: string
  instanceName: string
  version: string
  activeView: string
  views: JenkinsViewSummary[]
  jobs: JenkinsJobItem[]
  queue: JenkinsQueueItem[]
  executors: {
    busyExecutors: number
    totalExecutors: number
    running: JenkinsRunningExecutor[]
  }
  collectedAt: string
  warnings?: string[]
}

export interface JenkinsJobDetail {
  name: string
  fullName: string
  url: string
  description?: string
  color: string
  status: string
  buildable: boolean
  inQueue: boolean
  parameters: JenkinsJobParameter[]
  builds: JenkinsBuildSummary[]
}

export interface JenkinsConsoleChunk {
  text: string
  nextStart: number
  hasMore: boolean
  truncated?: boolean
}

export const getJenkinsInstances = (): Promise<{ data: JenkinsInstanceItem[] }> =>
  apiClient.get('/api/jenkins/instances') as unknown as Promise<{ data: JenkinsInstanceItem[] }>

export const saveJenkinsInstance = (
  payload: SaveJenkinsInstancePayload
): Promise<{ data: JenkinsInstanceItem; message: string }> =>
  apiClient.post('/api/jenkins/instances', payload) as unknown as Promise<{
    data: JenkinsInstanceItem
    message: string
  }>

export const deleteJenkinsInstance = (id: string): Promise<{ message: string }> =>
  apiClient.delete(`/api/jenkins/instances/${encodeURIComponent(id)}`) as unknown as Promise<{
    message: string
  }>

export const testJenkinsInstance = (
  payload: Partial<SaveJenkinsInstancePayload>
): Promise<{ data: JenkinsTestResult }> =>
  apiClient.post('/api/jenkins/instances/test', payload, {
    timeout: 20000
  }) as unknown as Promise<{ data: JenkinsTestResult }>

export const getJenkinsOverview = (
  id: string,
  view?: string
): Promise<{ data: JenkinsOverview }> => {
  const q = view ? `?view=${encodeURIComponent(view)}` : ''
  return apiClient.get(`/api/jenkins/instances/${encodeURIComponent(id)}/overview${q}`, {
    timeout: 20000
  }) as unknown as Promise<{ data: JenkinsOverview }>
}

export const getJenkinsJobDetail = (
  id: string,
  job: string
): Promise<{ data: JenkinsJobDetail }> =>
  apiClient.get(
    `/api/jenkins/instances/${encodeURIComponent(id)}/jobs/detail?job=${encodeURIComponent(job)}`,
    { timeout: 20000 }
  ) as unknown as Promise<{ data: JenkinsJobDetail }>

export const triggerJenkinsBuild = (
  id: string,
  job: string,
  params?: Record<string, string>
): Promise<{ message: string; location?: string }> =>
  apiClient.post(`/api/jenkins/instances/${encodeURIComponent(id)}/jobs/build`, {
    job,
    params
  }) as unknown as Promise<{ message: string; location?: string }>

export const stopJenkinsBuild = (
  id: string,
  job: string,
  build: number
): Promise<{ message: string }> =>
  apiClient.post(`/api/jenkins/instances/${encodeURIComponent(id)}/jobs/stop`, {
    job,
    build
  }) as unknown as Promise<{ message: string }>

export const cancelJenkinsQueueItem = (
  id: string,
  queueId: number,
  taskName?: string
): Promise<{ message: string }> =>
  apiClient.post(`/api/jenkins/instances/${encodeURIComponent(id)}/queue/cancel`, {
    queueId,
    taskName
  }) as unknown as Promise<{ message: string }>

export const getJenkinsBuildConsole = (
  id: string,
  job: string,
  build: number,
  start = 0
): Promise<{ data: JenkinsConsoleChunk }> =>
  apiClient.get(
    `/api/jenkins/instances/${encodeURIComponent(id)}/builds/console?job=${encodeURIComponent(
      job
    )}&build=${build}&start=${start}`,
    { timeout: 20000 }
  ) as unknown as Promise<{ data: JenkinsConsoleChunk }>

// ---- 服务器应用商店与双重确认安装 ----
export interface AppStoreParamOption {
  label: string
  value: string
}

export interface AppStoreParamField {
  key: string
  label: string
  type: 'text' | 'password' | 'select'
  required: boolean
  defaultValue?: string
  placeholder?: string
  helpText?: string
  options?: AppStoreParamOption[]
}

export interface AppStoreHostEnv {
  dockerInstalled: boolean
  dockerRunning: boolean
  dockerVersion?: string
  composeVersion?: string
  osName?: string
  pkgManager?: string
}

export interface AppStoreItem {
  id: string
  name: string
  category: string
  description: string
  iconAbbr: string
  version: string
  defaultImage: string
  deployModes: Array<'docker' | 'host'>
  recommendedMode: 'docker' | 'host'
  noPort?: boolean
  defaultPort: number
  secondaryPort?: number
  secondaryPortLabel?: string
  defaultContainerName: string
  defaultDataDir: string
  defaultMemoryLimit?: string
  minDiskMB: number
  minMemMB: number
  portsLabel: string
  fields?: AppStoreParamField[]
  postInstallHints?: string[]
  installed: boolean
  installedLabel?: string
  installedInstances?: MiddlewareItem[]
}

export interface AppStoreInstallRequest {
  appId: string
  deployMode: 'docker' | 'host'
  containerName?: string
  image?: string
  port: number
  secondaryPort?: number
  dataDir?: string
  memoryLimit?: string
  params?: Record<string, string>
}

export interface AppStorePreflightCheck {
  key: string
  label: string
  status: 'pass' | 'warn' | 'error'
  detail: string
}

export interface AppStorePreflightResult {
  appId: string
  appName: string
  deployMode: 'docker' | 'host'
  containerName?: string
  port: number
  secondaryPort?: number
  dataDir?: string
  downloadSource: string
  commandPreview: string
  checks: AppStorePreflightCheck[]
  canProceed: boolean
  confirmToken?: string
  expectedPhrase: string
  expiresAt?: string
  osName?: string
  pkgManager?: string
  dockerReady: boolean
  diskAvailMB: number
  memAvailMB: number
}

export interface AppStoreInstallTask {
  id: string
  serverId: string
  serverName: string
  appId: string
  appName: string
  deployMode: 'docker' | 'host'
  containerName?: string
  port: number
  status: 'running' | 'success' | 'failed' | 'canceled'
  error?: string
  startedAt: string
  finishedAt?: string
  durationMs: number
  logs: string
  nextOffset: number
  truncated?: boolean
}

export const getAppStoreCatalog = (
  serverId: string,
  force = false
): Promise<{ data: AppStoreItem[]; env?: AppStoreHostEnv }> =>
  apiClient.get(
    `/api/servers/${encodeURIComponent(serverId)}/appstore/catalog${force ? '?force=1' : ''}`,
    { timeout: 20000 }
  ) as unknown as Promise<{ data: AppStoreItem[]; env?: AppStoreHostEnv }>

export const preflightAppStoreInstall = (
  serverId: string,
  payload: AppStoreInstallRequest
): Promise<{ data: AppStorePreflightResult }> =>
  apiClient.post(`/api/servers/${encodeURIComponent(serverId)}/appstore/preflight`, payload, {
    timeout: 25000
  }) as unknown as Promise<{ data: AppStorePreflightResult }>

export const executeAppStoreInstall = (
  serverId: string,
  payload: AppStoreInstallRequest & {
    confirmToken: string
    confirmPhrase: string
    doubleConfirmed: boolean
  }
): Promise<{ data: AppStoreInstallTask; message: string }> =>
  apiClient.post(`/api/servers/${encodeURIComponent(serverId)}/appstore/install`, payload, {
    timeout: 30000
  }) as unknown as Promise<{ data: AppStoreInstallTask; message: string }>

export const getAppStoreTasks = (
  serverId: string
): Promise<{ data: AppStoreInstallTask[] }> =>
  apiClient.get(
    `/api/servers/${encodeURIComponent(serverId)}/appstore/tasks`
  ) as unknown as Promise<{ data: AppStoreInstallTask[] }>

export const getAppStoreTaskDetail = (
  serverId: string,
  taskId: string,
  offset = 0
): Promise<{ data: AppStoreInstallTask }> =>
  apiClient.get(
    `/api/servers/${encodeURIComponent(serverId)}/appstore/tasks/${encodeURIComponent(
      taskId
    )}?offset=${offset}`
  ) as unknown as Promise<{ data: AppStoreInstallTask }>

export const cancelAppStoreTask = (
  serverId: string,
  taskId: string
): Promise<{ message: string }> =>
  apiClient.post(
    `/api/servers/${encodeURIComponent(serverId)}/appstore/tasks/${encodeURIComponent(taskId)}/cancel`
  ) as unknown as Promise<{ message: string }>

export const readJenkinsInitialPassword = (
  serverId: string,
  payload: { deployMode: 'docker' | 'host'; containerName?: string }
): Promise<{ data: { password: string } }> =>
  apiClient.post(
    `/api/servers/${encodeURIComponent(serverId)}/appstore/jenkins-init-password`,
    payload,
    { timeout: 15000 }
  ) as unknown as Promise<{ data: { password: string } }>
