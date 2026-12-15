// Docker 管理面板的纯函数（筛选 / 时长 / 端口 / 镜像引用），便于单测与复用。

/** 秒 → 中文相对时长（截图口径：7周 / 5天 / 41时 / 3分 / 30秒）。 */
export function formatUptimeZh(seconds) {
  const s = Math.max(0, Math.floor(Number(seconds) || 0))
  if (s < 60) return `${s}秒`
  const m = Math.floor(s / 60)
  if (m < 60) return `${m}分`
  const h = Math.floor(m / 60)
  if (h < 48) return `${h}时`
  const d = Math.floor(h / 24)
  if (d < 7) return `${d}天`
  return `${Math.floor(d / 7)}周`
}

/** 容器状态 → 中文。未知状态原样返回。 */
export function stateLabel(state) {
  switch (String(state || '').toLowerCase()) {
    case 'running':
      return '运行中'
    case 'exited':
      return '已停止'
    case 'created':
      return '已创建'
    case 'paused':
      return '已暂停'
    case 'restarting':
      return '重启中'
    case 'dead':
      return '已停止'
    default:
      return state || '未知'
  }
}

export function isRunning(state) {
  return String(state || '').toLowerCase() === 'running'
}

/** 端口 → `27017→27017` / `80→80, 443→443`；0.0.0.0 与 :: 视为通配省略，仅真实宿主 IP 才显示前缀。 */
export function portText(ports) {
  const list = (ports || []).map((p) => {
    const ip = p.hostIp || ''
    const isWildcard = ip === '0.0.0.0' || ip === '::' || ip === ''
    const prefix = isWildcard ? '' : `${ip}:`
    return `${prefix}${p.hostPort}→${p.containerPort}`
  })
  return list.join(', ')
}

/** 搜索只匹配容器名 / ID / 镜像 / 端口（含 host:container 组合），不匹配项目与目录。 */
export function searchMatches(container, query) {
  const q = String(query || '').trim().toLowerCase()
  if (!q) return true
  const name = String(container.name || '').toLowerCase()
  const id = String(container.id || '').toLowerCase()
  const image = String(container.image || '').toLowerCase()
  if (name.includes(q) || id.includes(q) || image.includes(q)) return true
  return (container.ports || []).some((p) => {
    const hp = String(p.hostPort ?? '')
    const cp = String(p.containerPort ?? '')
    const ip = String(p.hostIp || '').toLowerCase()
    return hp.includes(q) || cp.includes(q) || `${hp}:${cp}`.includes(q) || ip.includes(q)
  })
}

const STATE_OPTIONS = [
  { value: 'all', label: '全部状态' },
  { value: 'running', label: '运行中' },
  { value: 'exited', label: '已停止' },
  { value: 'paused', label: '已暂停' },
  { value: 'created', label: '已创建' },
  { value: 'restarting', label: '重启中' },
]

export function stateOptions() {
  return STATE_OPTIONS
}

const NO_PROJECT = '__none__'

/** 去重后的项目列表（不含未归属项目哨兵）。 */
export function projectsFrom(containers) {
  const set = new Set()
  ;(containers || []).forEach((c) => {
    if (c.project) set.add(c.project)
  })
  return [...set].sort((a, b) => a.localeCompare(b))
}

export function hasUnassignedProject(containers) {
  return (containers || []).some((c) => !c.project)
}

export { NO_PROJECT }

/** 按状态 / 项目 / 搜索组合过滤。state=all、project=all 表示不过滤。 */
export function filterContainers(containers, { state = 'all', project = 'all', query = '' } = {}) {
  return (containers || []).filter((c) => {
    if (state && state !== 'all' && String(c.state || '') !== state) return false
    if (project && project !== 'all') {
      const p = c.project || ''
      if (project === NO_PROJECT) {
        if (p) return false
      } else if (p !== project) {
        return false
      }
    }
    return searchMatches(c, query)
  })
}

/** CPU 百分比 → `0.08%`；-1 或非数返回空串（由调用方渲染「—」）。 */
export function cpuText(cpuPercent) {
  const v = Number(cpuPercent)
  if (!Number.isFinite(v) || v < 0) return ''
  return `${v.toFixed(2)}%`
}

/** 镜像 ID（sha256:…）截断显示。 */
export function shortImageId(imageId, len = 12) {
  const id = String(imageId || '').replace(/^sha256:/i, '')
  return id.length > len ? id.slice(0, len) : id
}
