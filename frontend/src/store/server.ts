import { defineStore } from 'pinia'
import { checkHealth, getServers, reorderServers as reorderServersApi, ServerItem } from '../api'

export const useServerStore = defineStore('server', {
  state: () => ({
    servers: [] as ServerItem[],
    activeServerId: '' as string,
    reorderSeq: 0,
    bridgeStatus: {
      online: false,
      mode: '',
      checking: false,
      lastCheck: null as Date | null,
      error: ''
    },
    // 浏览器本地持久化的凭证缓存（密码与私钥存在本地，绝不上云）
    localCredentials: JSON.parse(localStorage.getItem('MONITOR_LOCAL_CREDS') || '{}') as Record<string, { password?: string, privateKey?: string, passphrase?: string }>
  }),

  getters: {
    activeServer: (state): ServerItem | undefined => {
      return state.servers.find(s => s.id === state.activeServerId)
    }
  },

  actions: {
    async checkBridge() {
      this.bridgeStatus.checking = true
      try {
        const res: any = await checkHealth()
        this.bridgeStatus.online = res.status === 'ok'
        this.bridgeStatus.mode = res.mode || 'bridge'
        this.bridgeStatus.error = ''
        this.bridgeStatus.lastCheck = new Date()
      } catch (err: any) {
        this.bridgeStatus.online = false
        this.bridgeStatus.error = err.message
      } finally {
        this.bridgeStatus.checking = false
      }
    },

    async loadServers() {
      try {
        const res: any = await getServers(false)
        const remoteList: ServerItem[] = res.data || []
        
        // 与本地浏览器凭证缓存融合
        this.servers = remoteList.map(s => {
          const local = this.localCredentials[s.id]
          if (local) {
            return {
              ...s,
              password: s.password || local.password,
              privateKey: s.privateKey || local.privateKey,
              passphrase: s.passphrase || local.passphrase
            }
          }
          return s
        })

        if (!this.activeServerId && this.servers.length > 0) {
          this.activeServerId = this.servers[0].id
        }
      } catch (err) {
        // 如果无法连上后端，尝试从浏览器 LocalStorage 读取全量离线配置
        const offline = localStorage.getItem('MONITOR_OFFLINE_SERVERS')
        if (offline) {
          try {
            this.servers = JSON.parse(offline)
            if (!this.activeServerId && this.servers.length > 0) {
              this.activeServerId = this.servers[0].id
            }
          } catch (_) {}
        }
        throw err
      }
    },

    saveLocalCredential(id: string, creds: { password?: string, privateKey?: string, passphrase?: string }) {
      this.localCredentials[id] = { ...creds }
      localStorage.setItem('MONITOR_LOCAL_CREDS', JSON.stringify(this.localCredentials))
    },

    removeLocalCredential(id: string) {
      delete this.localCredentials[id]
      localStorage.setItem('MONITOR_LOCAL_CREDS', JSON.stringify(this.localCredentials))
    },

    async reorderServers(orderedIds: string[]) {
      if (!orderedIds || orderedIds.length === 0) return
      const seq = ++this.reorderSeq
      const prevSnapshot = [...this.servers]
      const byId = new Map(this.servers.map(s => [s.id, s]))

      const nextList: ServerItem[] = []
      const seen = new Set<string>()
      for (const id of orderedIds) {
        const srv = byId.get(id)
        if (srv && !seen.has(id)) {
          seen.add(id)
          nextList.push({ ...srv, sortOrder: nextList.length + 1 })
        }
      }
      for (const srv of this.servers) {
        if (!seen.has(srv.id)) {
          nextList.push({ ...srv, sortOrder: nextList.length + 1 })
        }
      }

      // 乐观更新 UI 顺序，避免等待网络往返导致卡片回弹闪烁
      this.servers = nextList

      try {
        const res: any = await reorderServersApi(nextList.map(s => s.id))
        if (seq !== this.reorderSeq) return
        if (Array.isArray(res?.data)) {
          const updatedMap = new Map((res.data as ServerItem[]).map(s => [s.id, s]))
          this.servers = nextList.map(localSrv => {
            const remote = updatedMap.get(localSrv.id)
            return remote ? { ...localSrv, sortOrder: remote.sortOrder } : localSrv
          })
        }
      } catch (err) {
        if (seq === this.reorderSeq) {
          this.servers = prevSnapshot
        }
        throw err
      }
    },

    exportConfigJson(): string {
      const data = this.servers.map(s => ({
        ...s,
        password: s.password || this.localCredentials[s.id]?.password || '',
        privateKey: s.privateKey || this.localCredentials[s.id]?.privateKey || '',
        passphrase: s.passphrase || this.localCredentials[s.id]?.passphrase || ''
      }))
      return JSON.stringify(data, null, 2)
    }
  }
})
