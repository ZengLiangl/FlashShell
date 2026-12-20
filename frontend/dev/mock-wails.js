/*
 * Browser-only preview harness.
 * Loaded by Vite when VITE_WAILS_MOCK=1 so the desktop UI can be reviewed
 * without booting the Go/Wails runtime. Never included in production builds.
 */
(() => {
  const listeners = new Map()
  const emit = (name, ...args) => {
    for (const fn of listeners.get(name) || []) fn(...args)
  }

  const projects = [
    { name: '生产发布', description: '构建产物、分发节点并平滑重载服务', subProjectCount: 3 },
    { name: '数据库巡检', description: '备份校验、容量统计与慢查询归档', subProjectCount: 2 },
    { name: '边缘节点维护', description: '同步 Nginx 配置并检查证书有效期', subProjectCount: 4 },
  ]

  const machines = [
    { id: 'm1', name: '核心网关', host: '10.24.8.16', port: 22, user: 'ops', group: '生产环境', tags: ['生产', 'Gateway'], pinned: true },
    { id: 'm2', name: '订单服务', host: '10.24.8.21', port: 22, user: 'deploy', group: '生产环境', tags: ['生产', 'API'], pinned: true },
    { id: 'm3', name: '数据节点', host: '10.24.12.7', port: 2222, user: 'dba', group: '数据层', tags: ['数据库', '只读'] },
    { id: 'm4', name: '构建镜像机', host: '192.168.20.11', port: 22, user: 'builder', group: '构建环境', tags: ['CI', '构建'] },
    { id: 'm5', name: '边缘节点·上海', host: '47.100.32.18', port: 22, user: 'edge', group: '边缘网络', tags: ['边缘', 'Nginx'] },
    { id: 'm6', name: '边缘节点·新加坡', host: '47.100.32.29', port: 22, user: 'edge', group: '边缘网络', tags: ['边缘', 'Nginx'] },
  ]

  const sessions = [
    { machineName: '核心网关', configName: '核心网关', tabLabel: '核心网关', connected: true, kind: 'remote', host: '10.24.8.16', user: 'ops' },
    { machineName: '订单服务', configName: '订单服务', tabLabel: '订单服务', connected: true, kind: 'remote', host: '10.24.8.21', user: 'deploy' },
  ]

  const history = [
    { machineName: '核心网关', connectedAt: '2026-12-20 18:42' },
    { machineName: '订单服务', connectedAt: '2026-12-20 17:10' },
    { machineName: '数据节点', connectedAt: '2026-12-19 22:08' },
  ]

  const responses = {
    GetProjectSummaries: () => projects,
    GetProject: (name) => {
      const p = projects.find((x) => x.name === name) || projects[0]
      return {
        ...p,
        subprojects: Array.from({ length: p.subProjectCount }, (_, i) => ({
          name: `子项目 ${i + 1}`,
          description: '预检、执行与结果校验',
          commands: [],
        })),
      }
    },
    GetMachines: () => machines,
    GetShellSessions: () => sessions,
    GetShellHistory: () => history,
    GetShellSessionRestore: () => [],
    GetProjectConfig: () => ({ projects }),
    GetProjectSummaries2: () => projects,
    GetConfig: () => ({ projects }),
    GetGlobalConfigForRefresh: () => ({}),
    GetConfigFiles: () => ['config.yaml'],
    GetCurrentConfigPath: () => 'config.yaml',
    GetThemeSettings: () => ({
      mode: window.localStorage.getItem('flashshell-preview-theme') || 'light',
      uiAccent: 'blue',
      terminalPreset: 'classic',
      uiFontFamily: 'system',
      uiFontSize: 14,
      shellFontFamily: 'consolas',
      shellFontSize: 13,
      shellLineHeight: 1.2,
    }),
    GetShortcutSettings: () => ({}),
    GetSystemSettings: () => ({ taskOutputMaxLines: 5000, shellAsciiInput: true, shellSessionRestore: false }),
    GetMCPStatus: () => ({ enabled: false, running: false }),
    GetVaultStatus: () => ({ hasMasterPassword: false, unlocked: true }),
    CheckForUpdates: () => ({ hasUpdate: false }),
    GetSkippedUpdateVersion: () => '',
    GetLastTaskProject: () => '',
    GetSessionInfo: () => ({ sessionId: 'preview-session' }),
    GetAppVersion: () => '1.1.65',
    GetCurrentAppIconPreview: () => '',
    GetShellTunnelStatus: () => [],
    GetMCPSettings: () => ({}),
    GetGlobalAccounts: () => ({}),
    GetGlobalConfig: () => ({}),
    GetKeyMapSettings: () => ({}),
    GetOutput: () => [],
    GetStatus: () => ({ isRunning: false }),
    GetSubProjectStatus: () => ({}),
    ConsumePendingConnectMachine: () => '',
    VaultTouchActivity: () => null,
    WindowIsChromeMaximised: () => false,
  }

  const genericApp = new Proxy(
    {},
    {
      get(_, method) {
        if (method === 'then') return undefined
        if (responses[method]) return (...args) => Promise.resolve(responses[method](...args))
        if (/^(Get|List|Query|Detect|Read|Search|Check)/.test(String(method))) {
          return () => Promise.resolve([])
        }
        return () => Promise.resolve(null)
      },
    },
  )

  const runtimeHandlers = {
    EventsOnMultiple(name, callback) {
      if (!listeners.has(name)) listeners.set(name, [])
      listeners.get(name).push(callback)
      return () => {
        const list = listeners.get(name) || []
        const index = list.indexOf(callback)
        if (index >= 0) list.splice(index, 1)
      }
    },
    EventsOff(name) {
      listeners.delete(name)
    },
    EventsOffAll() {
      listeners.clear()
    },
    EventsEmit(name, ...args) {
      emit(name, ...args)
    },
    WindowIsMaximised: () => false,
    WindowIsFullscreen: () => false,
    WindowGetSize: () => ({ w: window.innerWidth, h: window.innerHeight }),
    WindowGetPosition: () => ({ x: 0, y: 0 }),
    ClipboardSetText: () => Promise.resolve(true),
    OnFileDrop: () => {},
    OnFileDropOff: () => {},
    Quit: () => {},
  }
  const genericRuntime = new Proxy(
    {},
    {
      get(_, name) {
        if (runtimeHandlers[name]) return runtimeHandlers[name]
        return () => undefined
      },
    },
  )

  window.go = { app: { App: genericApp } }
  window.runtime = genericRuntime

  // Give listeners a moment to attach, then publish a live workspace snapshot.
  window.setTimeout(() => emit('shell:status', sessions), 350)

  window.__flashshellPreview = { machines, projects, sessions, emit }
})()
