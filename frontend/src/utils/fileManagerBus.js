/**
 * 跨组件打开独立文件管理（主机右键「仅用 SFTP 文件管理打开」等），避免逐层透传事件。
 */
const EVENT = 'flashshell:open-file-manager'

/** @param {{ machineName?: string, serverId?: string }} detail */
export function requestOpenFileManager(detail) {
  window.dispatchEvent(new CustomEvent(EVENT, { detail: detail || {} }))
}

/** @returns {() => void} 取消监听 */
export function onOpenFileManagerRequest(handler) {
  const fn = (e) => handler(e?.detail || {})
  window.addEventListener(EVENT, fn)
  return () => window.removeEventListener(EVENT, fn)
}
