import axios from 'axios'

export type NetworkMode = 'local' | 'server'

export const getNetworkMode = (): NetworkMode => {
  const saved = localStorage.getItem('MONITOR_NETWORK_MODE')
  if (saved === 'server' || saved === 'local') return saved
  return 'local' // 默认优先走本机 VPN / 本地网络
}

export const setNetworkMode = (mode: NetworkMode) => {
  localStorage.setItem('MONITOR_NETWORK_MODE', mode)
}

export const getBridgeBaseUrl = (): string => {
  const mode = getNetworkMode()
  if (mode === 'server') {
    return '' // 走远程服务端同源 /api
  }

  const saved = localStorage.getItem('MONITOR_BRIDGE_URL')
  if (saved) return saved

  // 如果是在本地打开页面（localhost 或 127.0.0.1）
  if (window.location.hostname === 'localhost' || window.location.hostname === '127.0.0.1') {
    return ''
  }

  // 部署在远程时，默认将请求引导至用户本机的 Local Bridge (127.0.0.1:28800)
  return 'http://127.0.0.1:28800'
}

export const setBridgeBaseUrl = (url: string) => {
  localStorage.setItem('MONITOR_BRIDGE_URL', url.trim())
}

const apiClient = axios.create({
  timeout: 30000,
})

// 请求拦截器：动态重定向到 Local Bridge 或服务端，并附加本地临时凭据
apiClient.interceptors.request.use((config) => {
  const bridgeUrl = getBridgeBaseUrl()
  if (bridgeUrl && config.url && config.url.startsWith('/api')) {
    config.url = `${bridgeUrl}${config.url}`
  }

  // 如果有本地服务器自定义凭据缓存（纯本地模式）
  const activeServerConfig = sessionStorage.getItem('CURRENT_SERVER_SECRET')
  if (activeServerConfig) {
    config.headers['X-Server-Config'] = activeServerConfig
  }

  return config
})

// 响应拦截器
apiClient.interceptors.response.use(
  (response) => response.data,
  (error) => {
    let msg = error.message
    if (error.response && error.response.data && error.response.data.error) {
      msg = error.response.data.error
    } else if (error.code === 'ERR_NETWORK') {
      const mode = getNetworkMode()
      if (mode === 'local') {
        msg = '无法连接本地中继网关 (127.0.0.1:28800)。如需通过本机 VPN 访问内网服务器，请在本机启动 monitor-server；或将顶部切换为「服务端网络」。'
      } else {
        msg = '网络连接异常，无法连接服务端 API。'
      }
    }
    return Promise.reject(new Error(msg))
  }
)

export default apiClient
