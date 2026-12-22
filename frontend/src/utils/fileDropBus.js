/**
 * 系统文件拖入分发：Wails OnFileDrop 全局只能注册一次（重复注册被忽略、Off 会清掉全部监听），
 * 由此统一注册并按订阅分发，各组件自行用坐标判断落点。
 */
import { OnFileDrop } from '../../wailsjs/runtime/runtime'

const subscribers = new Set()
let registered = false

function ensureRegistered() {
  if (registered) return
  try {
    // useDropTarget=false：Windows 上仅依赖 CSS 目标时常收不到回调；改为坐标判断落点
    OnFileDrop((x, y, paths) => {
      for (const fn of [...subscribers]) {
        try {
          fn(x, y, paths || [])
        } catch (e) {
          console.warn('文件拖入处理失败:', e)
        }
      }
    }, false)
    registered = true
  } catch (e) {
    console.warn('OnFileDrop 绑定失败:', e)
  }
}

/**
 * @param {(x: number, y: number, paths: string[]) => void} handler
 * @returns {() => void} 取消订阅
 */
export function subscribeFileDrop(handler) {
  if (typeof handler !== 'function') return () => {}
  ensureRegistered()
  subscribers.add(handler)
  return () => subscribers.delete(handler)
}
