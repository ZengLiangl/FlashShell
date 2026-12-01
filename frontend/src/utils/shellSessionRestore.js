/**
 * 终端标签会话恢复的纯函数工具：
 * 把当前离线标签整理成可持久化 / 可恢复的条目。
 */

const defaultIsPending = () => false
const defaultIsLocal = () => false

/**
 * @param {Array<Record<string, any>>} tabs 当前打开的标签
 * @param {string[]} order 标签显示顺序（machineName 列表）
 * @param {{ isPending?: (id: string) => boolean, isLocal?: (id: string) => boolean }} [opts]
 * @returns {Array<{ sessionId: string, configName: string, kind: string, tabLabel: string, lastCwd: string }>}
 */
export function buildShellRestoreTabs(tabs, order, opts = {}) {
  const list = Array.isArray(tabs) ? tabs : []
  const isPending = typeof opts.isPending === 'function' ? opts.isPending : defaultIsPending
  const isLocal = typeof opts.isLocal === 'function' ? opts.isLocal : defaultIsLocal
  const byId = new Map(list.filter((t) => t?.machineName).map((t) => [t.machineName, t]))
  const ids = Array.isArray(order) && order.length ? order : list.map((t) => t?.machineName)
  const seen = new Set()
  const out = []
  for (const id of ids) {
    if (!id || seen.has(id)) continue
    seen.add(id)
    const tab = byId.get(id)
    if (!tab) continue
    if (isPending(tab.machineName)) continue
    // 只恢复真正打开过的会话；连接中的占位标签不写入
    if (!tab.connected && !tab.everConnected) continue
    out.push({
      sessionId: tab.machineName,
      configName: tab.configName || tab.machineName,
      kind: tab.kind || (isLocal(tab.machineName) ? 'local' : 'remote'),
      tabLabel: tab.tabLabel || tab.machineName,
      lastCwd: String(tab.lastCwd || '').trim(),
    })
  }
  return out
}
