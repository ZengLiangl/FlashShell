<template>
    <el-dialog
        v-model="visibleProxy"
        class="about-dialog"
        :title="promptMode ? '发现新版本' : '关于 FlashShell'"
        width="720px"
        align-center
        :before-close="handleClose"
    >
        <div class="about-container">
            <div class="brand">
                <img class="brand-mark" :src="appIconPreview || defaultAppIcon" alt="" aria-hidden="true" />
                <div>
                    <h2>FlashShell</h2>
                    <p class="subtitle">多会话 SSH / SFTP 桌面终端</p>
                </div>
            </div>

            <el-divider />

            <div v-if="!promptMode" class="intro" v-html="projectIntro"></div>
            <el-divider v-if="!promptMode" />

            <div class="meta">
                <p><strong>版本</strong>：{{ versionLabel }}</p>
                <p v-if="!promptMode"><strong>框架</strong>：Wails v2 + Vue 3 + Element Plus + xterm.js</p>
                <p v-if="!promptMode"><strong>开源协议</strong>：MIT</p>
            </div>

            <div class="update-block" v-loading="checking">
                <div v-if="updateResult?.hasUpdate" class="update-banner">
                    <div class="update-banner-title">发现新版本 {{ updateResult.latestVersion }}</div>
                    <div class="update-banner-sub">当前 {{ updateResult.currentVersion }}</div>
                    <div v-if="updateResult.assetName" class="asset-line">
                        适配安装包：{{ updateResult.assetName }}
                    </div>
                    <div class="update-actions">
                        <el-select
                            v-model="selectedDownloadSource"
                            size="small"
                            class="source-select"
                            :disabled="downloading || installing"
                            placeholder="下载源"
                        >
                            <el-option
                                v-for="src in downloadSources"
                                :key="src.label"
                                :label="src.label"
                                :value="src.label"
                            />
                        </el-select>
                        <el-button
                            type="primary"
                            size="small"
                            :loading="downloading"
                            :disabled="!canDownload"
                            @click="downloadUpdate"
                        >
                            {{ downloadButtonLabel }}
                        </el-button>
                        <el-button
                            v-if="readyToInstall"
                            type="success"
                            size="small"
                            :loading="installing"
                            :disabled="downloading"
                            @click="installUpdate"
                        >
                            安装并重启
                        </el-button>
                        <el-button
                            v-if="readyToInstall"
                            size="small"
                            :disabled="downloading || installing"
                            @click="openPackage"
                        >
                            打开安装包
                        </el-button>
                        <el-button
                            v-if="downloading"
                            size="small"
                            @click="pauseDownload"
                        >
                            暂停
                        </el-button>
                        <el-button size="small" @click="openRelease">查看 Release</el-button>
                    </div>
                    <el-progress
                        v-if="downloading || downloadPercent > 0 || downloadPaused"
                        :percentage="downloadPercent"
                        :stroke-width="10"
                        style="margin-top: var(--space-5, 12px)"
                    />
                    <div v-if="downloadMessage" class="download-msg" :class="{ err: downloadFailed, paused: downloadPaused }">
                        {{ downloadMessage }}
                    </div>
                </div>
                <div v-else-if="updateResult" class="update-ok">
                    已是最新版本{{ updateResult.latestVersion ? ` ${updateResult.latestVersion}` : '' }}
                </div>

                <div v-if="updateResult?.releaseNotes" class="release-section">
                    <div class="release-section-title">
                        <span>{{ updateResult.hasUpdate ? '更新说明' : '最新 Release' }}</span>
                        <div class="release-section-actions">
                            <el-button
                                v-if="!promptMode"
                                size="small"
                                text
                                :loading="checking"
                                @click="() => checkUpdate(true)"
                            >
                                检查更新
                            </el-button>
                            <el-button
                                v-if="updateResult.releaseURL && !updateResult.hasUpdate"
                                size="small"
                                text
                                @click="openRelease"
                            >
                                查看 Release
                            </el-button>
                        </div>
                    </div>
                    <div
                        class="update-notes markdown-body"
                        v-html="renderReleaseNotes(updateResult.releaseNotes)"
                        @click="onNotesClick"
                    ></div>
                </div>

                <el-button
                    v-else-if="!promptMode"
                    size="small"
                    text
                    class="check-update-lone"
                    :loading="checking"
                    @click="() => checkUpdate(true)"
                >
                    检查更新
                </el-button>
            </div>
        </div>
        <template v-if="promptMode && updateResult?.hasUpdate" #footer>
            <span class="dialog-footer">
                <el-button @click="skipThisVersion">跳过此版本</el-button>
            </span>
        </template>
    </el-dialog>
</template>

<script>
import { ref, watch, computed, onMounted, onUnmounted } from 'vue'
import { marked } from 'marked'
import { ElMessage } from 'element-plus'
import * as App from '../../wailsjs/go/app/App'
import { EventsOn } from '../../wailsjs/runtime/runtime'
import {
    getCachedUpdateCheck,
    setCachedUpdateCheck,
    isUsableUpdateResult,
} from '../utils/updateCheckCache'
import { resolveUpdateDownloadSources } from '../utils/updateDownloadSources'
import { useAppIcon } from '../composables/useAppIcon'
import defaultAppIcon from '../assets/appicon.png'

marked.setOptions({
    breaks: true,
    gfm: true,
})

export default {
    name: 'AboutDialog',
    props: {
        modelValue: { type: Boolean, required: true },
        introHtml: { type: String, default: '' },
        /** 启动/首页更新提示模式：显示「跳过此版本」 */
        promptMode: { type: Boolean, default: false },
        /** 外部预检查结果，避免重复请求 */
        initialUpdateResult: { type: Object, default: null },
    },
    emits: ['update:modelValue', 'skipped', 'dismissed'],
    setup(props, { emit }) {
        const { appIconPreview } = useAppIcon()
        const visibleProxy = ref(props.modelValue)
        const versionLabel = ref('…')
        const checking = ref(false)
        const updateResult = ref(null)
        const downloading = ref(false)
        const installing = ref(false)
        const readyToInstall = ref(false)
        const downloadPaused = ref(false)
        const downloadPercent = ref(0)
        const downloadMessage = ref('')
        const downloadFailed = ref(false)
        const selectedDownloadSource = ref('GitHub')

        watch(() => props.modelValue, v => (visibleProxy.value = v))
        watch(visibleProxy, v => emit('update:modelValue', v))

        const downloadSources = computed(() => resolveUpdateDownloadSources(updateResult.value))

        const canDownload = computed(() =>
            !!(updateResult.value?.hasUpdate && updateResult.value?.downloadURL && !downloading.value && !installing.value)
        )

        const downloadButtonLabel = computed(() => {
            if (downloading.value) return `下载中 ${downloadPercent.value}%`
            if (downloadPaused.value) return '继续下载'
            if (readyToInstall.value) return '重新下载'
            return '下载安装包'
        })

        watch(downloadSources, (list) => {
            if (!list.length) return
            if (!list.some((s) => s.label === selectedDownloadSource.value)) {
                selectedDownloadSource.value = list[0].label
            }
        })

        const renderReleaseNotes = (md) => {
            const text = String(md || '').trim()
            if (!text) return ''
            try {
                return marked.parse(text)
            } catch {
                return text
                    .replace(/&/g, '&amp;')
                    .replace(/</g, '&lt;')
                    .replace(/>/g, '&gt;')
                    .replace(/\n/g, '<br>')
            }
        }

        const defaultIntro = `
      <p><strong>FlashShell</strong>：跨平台桌面 Shell 工作台，多会话终端为主，任务流水线为辅。</p>
      <ul>
        <li><strong>任务模式</strong>：YAML 驱动本地 / 远程命令，一键执行并实时回传</li>
        <li><strong>Shell 模式</strong>：多会话 SSH、SFTP，支持导入 Xshell / FinalShell</li>
        <li><strong>并行使用</strong>：任务与 Shell 互不打断，首页随时切换</li>
        <li><strong>配置与安全</strong>：机器 / 环境变量 / 主题可配，敏感信息加密存储</li>
      </ul>
    `

        const projectIntro = computed(() => props.introHtml || defaultIntro)

        const loadVersion = async () => {
            try {
                versionLabel.value = await App.GetAppVersion() || 'v—'
            } catch {
                versionLabel.value = 'v—'
            }
        }

        const applyUpdateResult = (result) => {
            if (isUsableUpdateResult(result)) {
                updateResult.value = result
                setCachedUpdateCheck(result)
                readyToInstall.value = !!(result.downloaded && result.downloadPath)
                if (readyToInstall.value && !downloadMessage.value) {
                    downloadMessage.value = `安装包已就绪：${result.downloadPath}`
                    downloadPercent.value = 100
                }
            } else {
                updateResult.value = null
                readyToInstall.value = false
            }
        }

        const checkUpdate = async (force = false) => {
            if (!force) {
                const hit = getCachedUpdateCheck()
                if (hit) {
                    updateResult.value = hit
                    return
                }
            }
            checking.value = true
            downloadPercent.value = 0
            downloadMessage.value = ''
            downloadFailed.value = false
            downloadPaused.value = false
            try {
                const result = await App.CheckForUpdates()
                applyUpdateResult(result)
            } catch {
                updateResult.value = null
            } finally {
                checking.value = false
            }
        }

        const openRelease = () => {
            const url = updateResult.value?.releaseURL
            if (url) App.OpenReleaseURL(url)
        }

        const onNotesClick = (e) => {
            const a = e.target?.closest?.('a')
            if (!a) return
            const href = a.getAttribute('href') || ''
            if (!/^https?:\/\//i.test(href)) return
            e.preventDefault()
            App.OpenReleaseURL(href)
        }

        const onDownloadProgress = (payload) => {
            if (!payload) return
            // 丢弃 done 之后迟到的 downloading，避免卡在「下载中 100%」且按钮失灵
            if (payload.status === 'downloading' && readyToInstall.value && !downloading.value) {
                return
            }
            const pct = Number(payload.percent)
            if (!Number.isNaN(pct)) {
                downloadPercent.value = Math.max(0, Math.min(100, pct))
            }
            if (payload.status === 'start' || payload.status === 'downloading') {
                downloading.value = true
                downloadPaused.value = false
                downloadFailed.value = false
                readyToInstall.value = false
                downloadMessage.value = payload.message || (payload.status === 'start' ? '开始下载…' : '正在下载…')
            } else if (payload.status === 'done') {
                downloading.value = false
                downloadPaused.value = false
                downloadPercent.value = 100
                downloadFailed.value = false
                readyToInstall.value = true
                downloadMessage.value = '下载完成，可安装并重启'
            } else if (payload.status === 'paused') {
                downloading.value = false
                downloadPaused.value = true
                downloadFailed.value = false
                downloadMessage.value = payload.message || '已暂停，可更换下载源后继续'
            } else if (payload.status === 'error') {
                downloading.value = false
                downloadPaused.value = false
                downloadFailed.value = true
                downloadMessage.value = payload.message || '下载失败'
            }
        }

        const pauseDownload = async () => {
            if (!downloading.value) return
            try {
                await App.PauseUpdateDownload()
            } catch (e) {
                ElMessage.error('暂停失败: ' + e)
            }
        }

        const downloadUpdate = async () => {
            if (!canDownload.value) return
            downloading.value = true
            installing.value = false
            downloadPaused.value = false
            downloadFailed.value = false
            readyToInstall.value = false
            downloadMessage.value = '准备下载…'
            downloadPercent.value = 0
            try {
                const result = await App.DownloadUpdate(selectedDownloadSource.value || '')
                if (result?.success) {
                    readyToInstall.value = !!(result.readyToInstall || result.filePath)
                    ElMessage.success(result.message || '下载完成')
                    downloadMessage.value = result.message || '下载完成，可安装并重启'
                    downloadPercent.value = 100
                    downloadPaused.value = false
                    if (result.filePath && updateResult.value) {
                        updateResult.value = {
                            ...updateResult.value,
                            downloaded: true,
                            downloadPath: result.filePath,
                        }
                        setCachedUpdateCheck(updateResult.value)
                    }
                } else if (result?.paused) {
                    downloadPaused.value = true
                    downloadFailed.value = false
                    downloadMessage.value = result.message || '已暂停，可更换下载源后继续'
                } else {
                    downloadFailed.value = true
                    downloadPaused.value = false
                    downloadMessage.value = result?.message || '下载失败'
                    ElMessage.error(downloadMessage.value)
                }
            } catch (e) {
                downloadFailed.value = true
                downloadPaused.value = false
                downloadMessage.value = String(e)
                ElMessage.error(downloadMessage.value)
            } finally {
                downloading.value = false
            }
        }

        const installUpdate = async () => {
            if (!readyToInstall.value || installing.value || downloading.value) return
            installing.value = true
            try {
                const result = await App.InstallUpdateAndRestart()
                if (result?.success) {
                    ElMessage.success(result.message || '正在安装并重启…')
                    downloadMessage.value = result.message || '正在安装并重启…'
                } else {
                    ElMessage.error(result?.message || '安装失败')
                    downloadMessage.value = result?.message || '安装失败'
                    downloadFailed.value = true
                }
            } catch (e) {
                downloadFailed.value = true
                downloadMessage.value = String(e)
                ElMessage.error(downloadMessage.value)
            } finally {
                installing.value = false
            }
        }

        const openPackage = async () => {
            try {
                await App.OpenDownloadedUpdatePackage()
            } catch (e) {
                ElMessage.error('打开安装包失败: ' + e)
            }
        }

        const skipThisVersion = async () => {
            const ver = updateResult.value?.latestVersion
            if (!ver) {
                handleClose()
                return
            }
            try {
                await App.SkipUpdateVersion(ver)
                ElMessage.success(`已跳过 ${ver}，有更新版本时再提醒`)
            } catch (e) {
                ElMessage.error('跳过失败: ' + e)
                return
            }
            emit('skipped', ver)
            visibleProxy.value = false
        }

        watch(visibleProxy, async (open) => {
            if (!open) return
            downloadPercent.value = 0
            downloadMessage.value = ''
            downloadFailed.value = false
            downloadPaused.value = false
            readyToInstall.value = false
            await loadVersion()
            if (props.initialUpdateResult) {
                applyUpdateResult(props.initialUpdateResult)
            } else {
                await checkUpdate(false)
            }
        }, { immediate: true })

        const handleClose = () => {
            if (downloading.value) {
                App.PauseUpdateDownload().catch(() => {})
            }
            if (props.promptMode) emit('dismissed')
            visibleProxy.value = false
        }

        let offDownloadProgress = null
        onMounted(() => {
            offDownloadProgress = EventsOn('update:download-progress', onDownloadProgress)
        })
        onUnmounted(() => {
            offDownloadProgress?.()
            offDownloadProgress = null
        })

        return {
            visibleProxy,
            handleClose,
            projectIntro,
            versionLabel,
            checking,
            updateResult,
            checkUpdate,
            openRelease,
            renderReleaseNotes,
            onNotesClick,
            canDownload,
            downloading,
            installing,
            readyToInstall,
            downloadPaused,
            downloadPercent,
            downloadMessage,
            downloadFailed,
            downloadSources,
            selectedDownloadSource,
            downloadButtonLabel,
            downloadUpdate,
            installUpdate,
            openPackage,
            pauseDownload,
            skipThisVersion,
            appIconPreview,
            defaultAppIcon,
            promptMode: computed(() => props.promptMode),
        }
    }
}
</script>

<style scoped>
.about-container {
    padding: 0;
    min-height: 0;
    flex: 1;
    display: flex;
    flex-direction: column;
}

.about-container :deep(.el-divider) {
    margin: 12px 0;
}

.brand {
    display: flex;
    align-items: center;
    gap: var(--space-6, 16px);
}

.brand-mark {
    width: 48px;
    height: 48px;
    border-radius: 12px;
    object-fit: cover;
    flex-shrink: 0;
    display: block;
}

.brand h2 {
    margin: 0;
    font-size: var(--type-title1-size);
    line-height: var(--type-title1-line);
    letter-spacing: var(--type-title1-track);
    font-weight: 650;
}

.brand .cn {
    margin-left: var(--space-3);
    font-size: var(--type-title3-size);
    line-height: var(--type-title3-line);
    letter-spacing: var(--type-title3-track);
    font-weight: 600;
    color: var(--app-text-muted, var(--muted));
}

.subtitle {
    margin: 6px 0 0;
    color: var(--app-text-muted, #909399);
    font-size: 13px;
}

.intro {
    line-height: 1.75;
    color: var(--app-text-secondary, #606266);
}

.intro ul {
    margin: var(--space-5, 12px) 0 0 18px;
    padding: 0;
}

.intro li {
    margin: 4px 0;
}

.meta {
    color: var(--app-text-muted, #909399);
    font-size: 12px;
}

.meta p {
    margin: 4px 0;
}

.update-block {
    margin-top: 12px;
    min-height: 0;
    flex: 1;
    display: flex;
    flex-direction: column;
}

.update-banner {
    padding: 12px 14px;
    margin-bottom: 8px;
    border-radius: var(--radius-lg, 10px);
    border: 1px solid color-mix(in oklch, var(--warning) 42%, var(--border));
    background: color-mix(in oklch, var(--warning) 9%, transparent);
}

.update-banner-title {
    font-size: 14px;
    font-weight: 650;
    color: var(--app-text, #303133);
}

.update-banner-sub {
    margin-top: 2px;
    font-size: 12px;
    color: var(--app-text-muted, #909399);
}

.asset-line {
    margin: 8px 0 4px;
    font-size: 12px;
    color: var(--app-text-muted, #909399);
}

.update-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
    align-items: center;
    margin-top: var(--space-5, 12px);
}

.source-select {
    width: 200px;
}

.download-msg {
    margin-top: 8px;
    font-size: var(--type-callout-size, 12px);
    color: var(--success, var(--el-color-success));
    line-height: 1.4;
    word-break: break-all;
}

.download-msg.err {
    color: var(--danger, var(--el-color-danger));
}

.download-msg.paused {
    color: var(--warning, var(--el-color-warning));
}

.release-section {
    margin: var(--space-5, 12px) 0 0;
    min-height: 0;
    flex: 1;
    display: flex;
    flex-direction: column;
}

.release-section-title {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    flex-shrink: 0;
    margin-bottom: 8px;
    font-size: 13px;
    font-weight: 650;
    color: var(--app-text, #303133);
}

.release-section-actions {
    display: inline-flex;
    align-items: center;
    gap: 2px;
}

.update-notes {
    margin: 0;
    flex: 1 1 auto;
    min-height: 0;
    max-height: min(36vh, 320px);
    overflow: auto;
    overscroll-behavior: contain;
    padding: 0 2px 4px 0;
    border: none;
    background: transparent;
    font-size: 12px;
    line-height: 1.6;
    word-break: break-word;
    color: var(--app-text-secondary, #606266);
}

.check-update-lone {
    align-self: flex-start;
    margin-top: 4px;
}

.update-notes :deep(h1),
.update-notes :deep(h2),
.update-notes :deep(h3) {
    margin: 0.65em 0 0.35em;
    font-size: 13px;
    font-weight: 650;
    color: var(--app-text, #303133);
    line-height: 1.35;
}

.update-notes :deep(h1:first-child),
.update-notes :deep(h2:first-child),
.update-notes :deep(h3:first-child) {
    margin-top: 0;
}

.update-notes :deep(p),
.update-notes :deep(ul),
.update-notes :deep(ol) {
    margin: 0.35em 0;
}

.update-notes :deep(ul),
.update-notes :deep(ol) {
    padding-left: 1.35em;
}

.update-notes :deep(li) {
    margin: 0.2em 0;
}

.update-notes :deep(hr) {
    margin: 0.75em 0;
    border: none;
    border-top: 1px solid var(--app-border, #e4e7ed);
}

.update-notes :deep(a) {
    color: var(--app-accent-color, #409eff);
    text-decoration: none;
}

.update-notes :deep(a:hover) {
    text-decoration: underline;
}

.update-notes :deep(code) {
    padding: 0 4px;
    border-radius: 3px;
    background: color-mix(in srgb, var(--app-text-muted, #909399) 14%, transparent);
    font-size: 0.95em;
}

.update-notes :deep(strong) {
    color: var(--app-text, #303133);
    font-weight: 650;
}

.update-ok {
    margin-bottom: 2px;
    font-size: var(--type-body-size, 13px);
    color: var(--success, var(--el-color-success));
}

.dialog-footer {
    display: inline-flex;
    gap: 8px;
}
</style>
