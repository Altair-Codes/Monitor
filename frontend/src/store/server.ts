import { defineStore } from 'pinia'
import { checkHealth, getServers, reorderServers as reorderServersApi, ServerItem } from '../api'

const purgeLegacyCredentialStorage = () => {
  try {
    localStorage.removeItem('MONITOR_LOCAL_CREDS')
    localStorage.removeItem('MONITOR_OFFLINE_SERVERS')
    sessionStorage.removeItem('CURRENT_SERVER_SECRET')
  } catch (_) {}
}

export const useServerStore = defineStore('server', {
  state: () => {
    purgeLegacyCredentialStorage()
    return {
      servers: [] as ServerItem[],
      activeServerId: '' as string,
      reorderSeq: 0,
      bridgeStatus: {
        online: false,
        mode: '',
        checking: false,
        lastCheck: null as Date | null,
        error: ''
      }
    }
  },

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
      purgeLegacyCredentialStorage()
      const res: any = await getServers(true)
      this.servers = res.data || []

      if (!this.activeServerId && this.servers.length > 0) {
        this.activeServerId = this.servers[0].id
      }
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
    }
  }
})
