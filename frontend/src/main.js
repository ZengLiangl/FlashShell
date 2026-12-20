import { createApp } from 'vue'
import { ElLoading } from 'element-plus'
import ElTooltip from 'element-plus/es/components/tooltip/index.mjs'
import 'element-plus/theme-chalk/dark/css-vars.css'
import 'element-plus/es/components/message/style/css'
import 'element-plus/es/components/message-box/style/css'
import 'element-plus/es/components/overlay/style/css'
import 'element-plus/es/components/loading/style/css'
import './styles/design-system.css'
import './styles/theme.css'
import './styles/design-bridge.css'
import './styles/design-components.css'
import './styles/machine-list.css'
import './styles/machine-form.css'
import './styles/scrollbar-hover.css'
import './styles/apple-hig.css'
import './styles/command-center.css'
import App from './App.vue'
import { installPopperAutoClose } from './utils/popperAutoClose'
import { registerAppIcons } from './utils/registerIcons'
import { isMacPlatform, isWindowsPlatform } from './utils/platform'
import { installVaultSafeInvoke } from './utils/vaultSafeInvoke'
import { installCrashReporter } from './utils/crashReporter'

// 按钮点击获得焦点后，Enter/Space 会再次 toggle tooltip；图标按钮场景关闭该行为
if (ElTooltip?.props?.triggerKeys) {
  ElTooltip.props.triggerKeys.default = () => []
}

// macOS 隐藏标题栏 / Windows 无边框：顶栏让位系统按钮并启用拖拽
if (isMacPlatform()) {
  document.documentElement.classList.add('is-mac-hidden-titlebar')
}
if (isWindowsPlatform()) {
  document.documentElement.classList.add('is-windows-frameless')
}

const app = createApp(App)
installCrashReporter(app)

app.use(ElLoading)
registerAppIcons(app)

app.mount('#app')
installPopperAutoClose()
installVaultSafeInvoke().catch(() => {})
