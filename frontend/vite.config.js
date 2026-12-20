import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import AutoImport from 'unplugin-auto-import/vite'
import Components from 'unplugin-vue-components/vite'
import { ElementPlusResolver } from 'unplugin-vue-components/resolvers'

const wailsMock = () => ({
    name: 'flashshell-wails-mock',
    transformIndexHtml(html) {
        return {
            html,
            tags: [{
                tag: 'script',
                attrs: { src: '/dev/mock-wails.js' },
                injectTo: 'head-prepend',
            }],
        }
    },
})

export default defineConfig({
    plugins: [
        ...(process.env.VITE_WAILS_MOCK === '1' ? [wailsMock()] : []),
        vue(),
        AutoImport({
            resolvers: [ElementPlusResolver({ importStyle: 'css' })],
            dts: 'src/auto-imports.d.ts',
        }),
        Components({
            resolvers: [ElementPlusResolver({ importStyle: 'css' })],
            excludeNames: [
                'AboutDialog',
                'AuditLogView',
                'ConfigEditorDialog',
                'SettingsHubDialog',
                'HostKeyTrustDialog',
                'MachineAsidePanel',
                'SftpMonacoEditor',
                'StatusBar',
                'SubProjectList',
                'TerminalHeader',
                'TerminalOutput',
            ],
            dts: 'src/components.d.ts',
        }),
    ],
    build: {
        outDir: 'dist',
        assetsDir: 'assets',
        rollupOptions: {
            external: [],
        },
    },
    server: {
        // 必须与 wails.json 的 frontend:dev:serverUrl 端口一致
        port: 3000,
        strictPort: true,
    },
})
