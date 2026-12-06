import { ref } from 'vue'
import * as App from '../../wailsjs/go/app/App'
import { EventsOn } from '../../wailsjs/runtime/runtime'

const appIconPreview = ref('')
let initialized = false

const fetchCurrentAppIcon = async () => {
  try {
    const fn = App?.GetCurrentAppIconPreview || window?.go?.app?.App?.GetCurrentAppIconPreview
    if (typeof fn !== 'function') return
    const url = await fn()
    if (typeof url === 'string') {
      appIconPreview.value = url
    }
  } catch {
    // 忽略绑定未就绪时的瞬时异常
  }
}

/**
 * 全局共享的当前应用图标预览（data URL），监听 `app-icon:changed` 实时同步顶栏与关于页图标。
 */
export function useAppIcon() {
  if (!initialized) {
    initialized = true
    void fetchCurrentAppIcon()
    try {
      EventsOn('app-icon:changed', () => {
        void fetchCurrentAppIcon()
      })
    } catch {
      // ignore in non-wails test env
    }
  }
  return {
    appIconPreview,
    refreshAppIcon: fetchCurrentAppIcon,
  }
}
