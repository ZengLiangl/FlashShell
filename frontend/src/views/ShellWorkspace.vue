<template>
  <div class="shell-workspace" :class="{ 'has-left-chrome': showLeftPanel && !leftCollapsed, 'is-tab-snap': instantLayout }">
    <el-container class="shell-body main-container">
      <el-aside
        v-if="showLeftPanel"
        ref="leftAsideRef"
        :width="leftCollapsed ? '0px' : leftPanelWidth + 'px'"
        class="left-panel shell-left-panel"
        :class="{ collapsed: leftCollapsed, resizing: isResizing }"
        :style="{ '--shell-side-width': leftPanelWidth + 'px' }"
      >
        <div class="shell-left-inner">
          <ShellMonitorPanel
            v-if="monitorSession && (!leftCollapsed || sideHold)"
            :active-machine="monitorMachineName"
            :configured-host="monitorConfiguredHost"
            :active-connected="monitorConnected"
            :connecting="monitorConnecting"
            @toggle-connection="onToggleConnection"
          />
          <LocalFileTreePanel
            v-else-if="localFileSession && (!leftCollapsed || sideHold)"
            @path-change="onLocalPathChange"
          />
        </div>
        <!-- 右边框：拖拽改宽 + 悬停显示收起 -->
        <div
          v-if="!leftCollapsed"
          class="panel-edge-wrap"
          @mouseenter="edgeHover = true"
          @mouseleave="edgeHover = false"
        >
          <div class="resize-handle" @mousedown="$emit('start-resize', $event)"></div>
          <button
            type="button"
            class="panel-edge-btn"
            :class="{ 'is-hovered': edgeHover }"
            title="收起侧栏"
            @mousedown.stop
            @click.stop="toggleLeftPanel"
          >
            <el-icon><DArrowLeft /></el-icon>
          </button>
        </div>
      </el-aside>

      <el-main class="terminal-container shell-terminal-container">
        <!-- 侧栏收起后：悬停左缘显示展开按钮 -->
        <div
          v-if="showLeftPanel && leftCollapsed"
          class="panel-edge-wrap panel-edge-wrap--expand"
          @mouseenter="edgeHover = true"
          @mouseleave="edgeHover = false"
        >
          <button
            type="button"
            class="panel-edge-btn panel-edge-btn--expand"
            :class="{ 'is-hovered': edgeHover }"
            title="展开侧栏"
            @mousedown.stop
            @click.stop="toggleLeftPanel"
          >
            <el-icon><DArrowRight /></el-icon>
          </button>
        </div>
        <ShellDockerPanel
          v-show="dockerVisible"
          class="shell-docker-area"
          :machine-name="activeConfigName"
          :connected="activeConnected"
          :view-visible="dockerVisible"
          @back="closeDockerView"
          @terminal-opened="onDockerTerminal"
        />
        <ShellTerminalTabs
          ref="tabsRef"
          v-show="!dockerVisible"
          class="shell-tabs-area"
          :hide-app-chrome="hideAppChrome"
          :show-left-panel="showLeftPanel"
          :left-panel-open="showLeftPanel && !leftCollapsed"
          :left-panel-label="leftPanelExpandLabel"
          :file-panel-expanded="filePanelExpanded"
          :sessions="workspaceSessions"
          :machines="machines"
          :active-machine="activeMachine"
          :search-query="searchQuery"
          :view-visible="active"
          :transfer-active-count="transferActiveCount"
          v-model:compose-enabled="composeEnabled"
          :broadcast-enabled="broadcastEnabled"
          :broadcast-targets="broadcastTargets"
          :split-session-ids="splitSessionIds"
          :file-panel-layout-dragging="filePanelLayoutDragging"
          :has-task="hasTask"
          :has-projects="hasProjects"
          :has-machines="hasMachines"
          :task-running="taskRunning"
          :projects="projects"
          :selected-project-name="selectedProjectName"
          @update:active-machine="(name) => $emit('update:activeMachine', name)"
          @update:broadcast-enabled="(v) => $emit('update:broadcast-enabled', v)"
          @update:broadcast-targets="(v) => $emit('update:broadcast-targets', v)"
          @update:split-session-ids="(v) => $emit('update:split-session-ids', v)"
          @close-session="(name) => $emit('close-session', name)"
          @close-sessions="(names) => $emit('close-sessions', names)"
          @duplicate-session="(name) => $emit('duplicate-session', name)"
          @reconnect="onReconnect"
          @clear="clearTerminal"
          @open-picker="() => openPicker()"
          @add-local="onAddLocal"
          @back="$emit('back')"
          @open-search="openSearch"
          @search-result="onSearchResult"
          @open-transfer="transferVisible = true"
          @open-command-palette="commandPaletteVisible = true"
          @cwd-sync="onCwdSync"
          @reorder-tabs="(payload) => $emit('reorder-tabs', payload)"
          @toggle-left-panel="toggleLeftPanel"
          @toggle-files="toggleFilePanel"
          @toggle-search="toggleSearch"
          @toggle-docker="dockerVisible = !dockerVisible"
          @open-tunnels="tunnelDialogVisible = true"
          @change-view="(v) => $emit('change-view', v)"
          @select-project="(p) => $emit('select-project', p)"
          @focus-session="(id) => $emit('focus-session', id)"
        >
          <template #empty>
            <div v-if="connectingName" class="app-empty shell-connecting">
              <el-icon class="is-loading" :size="28"><Loading /></el-icon>
              <p class="app-empty-title">正在连接 {{ connectingName }}…</p>
            </div>
            <ShellConnectionHistory
              v-else
              :records="historyRecords"
              :machines="machines"
              :sessions="sessions"
              :workspace-sessions="workspaceSessions"
              :active="active"
              @connect="onHistoryConnect"
              @open-picker="(tab) => openPicker(tab)"
              @clear="clearHistory"
              @remove="removeHistory"
              @add-machine="$emit('add-machine')"
              @edit-machine="(m) => $emit('edit-machine', m)"
              @add-local="onAddLocal"
            />
          </template>
          <template #footer="{ activeMachine: am }">
            <ShellFilePanel
              v-if="am && !isLocalSessionName(am)"
              ref="filePanelRef"
              :machine-name="am"
              :cwd-hint="cwdHints[am] || ''"
              :search-visible="searchVisible"
              v-model:search-query="searchQuery"
              :match-summary="searchMatchSummary"
              :copy-to-other-targets="copyToOtherTargets"
              @update:expanded="(v) => { filePanelExpanded = !!v }"
              @layout-resize-start="onFilePanelLayoutResizeStart"
              @layout-resize-end="onFilePanelLayoutResizeEnd"
              @layout-change="onFilePanelLayout"
              @cwd-change="(dir) => onPanelCwdChange(am, dir)"
              @search-next="findNext"
              @search-prev="findPrevious"
              @close-search="closeSearch"
              @transfer-started="transferVisible = true"
            />
          </template>
          <template #terminal-dock>
            <Transition name="floating-search">
              <div
                v-if="searchVisible"
                class="terminal-floating-search"
                role="search"
                aria-label="搜索终端输出"
              >
                <svg class="tfs-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                  <circle cx="11" cy="11" r="7" />
                  <path d="M20 20l-3.5-3.5" />
                </svg>
                <input
                  ref="floatingSearchInputRef"
                  v-model="searchQuery"
                  type="text"
                  class="tfs-input"
                  placeholder="搜索终端…"
                  autocomplete="off"
                  spellcheck="false"
                  @keydown.enter.exact.prevent="findNext"
                  @keydown.enter.shift.exact.prevent="findPrevious"
                  @keydown.esc.prevent="closeSearch"
                />
                <span v-if="searchQuery" class="tfs-count">{{ searchMatchSummary }}</span>
                <div class="tfs-actions">
                  <button
                    type="button"
                    class="tfs-btn"
                    title="上一个 (Shift+Enter)"
                    aria-label="上一个"
                    @click="findPrevious"
                  >
                    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                      <path d="M18 15l-6-6-6 6" />
                    </svg>
                  </button>
                  <button
                    type="button"
                    class="tfs-btn"
                    title="下一个 (Enter)"
                    aria-label="下一个"
                    @click="findNext"
                  >
                    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                      <path d="M6 9l6 6 6-6" />
                    </svg>
                  </button>
                  <span class="tfs-sep" aria-hidden="true" />
                  <button
                    type="button"
                    class="tfs-btn tfs-close"
                    title="关闭 (Esc)"
                    aria-label="关闭搜索"
                    @click="closeSearch"
                  >
                    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" aria-hidden="true">
                      <path d="M18 6L6 18M6 6l12 12" />
                    </svg>
                  </button>
                </div>
              </div>
            </Transition>

            <ShellStatusBar
              :connected-count="connectedCount"
              :active-tab-label="activeTabLabel"
              :tunnels="tunnelStatuses"
              :app-info="appInfo"
              :show-toolbar="workspaceSessions.length > 0"
              :broadcast-enabled="broadcastEnabled"
              :compose-enabled="composeEnabled"
              :show-left-panel="showLeftPanel"
              :left-panel-open="showLeftPanel && !leftCollapsed"
              :left-panel-label="leftPanelExpandLabel"
              :files-expanded="filePanelExpanded"
              :active-is-local="isLocalSessionName(activeMachine)"
              :active-connected="activeConnected"
              :transfer-active-count="transferActiveCount"
              :transfer-summary="transferSummary"
              :search-visible="searchVisible"
              :transfer-visible="transferVisible"
              :command-palette-visible="commandPaletteVisible"
              :tunnel-dialog-visible="tunnelDialogVisible"
              @open-tunnels="tunnelDialogVisible = true"
              @toggle-files="toggleFilePanel"
              @toggle-search="toggleSearch"
              @clear="clearTerminal"
              @toggle-broadcast="toggleBroadcast"
              @toggle-compose="toggleCompose"
              @toggle-left-panel="toggleLeftPanel"
              @open-command-palette="commandPaletteVisible = true"
              @open-transfer="transferVisible = !transferVisible"
            />
          </template>
        </ShellTerminalTabs>
      </el-main>
    </el-container>

    <ShellTunnelDialog
      v-model="tunnelDialogVisible"
      :session-id="activeMachine"
      :config-name="activeConfigName"
      @changed="loadTunnels"
    />

    <ShellCommandPalette
      v-model="commandPaletteVisible"
      :session-id="activeMachine"
      :config-name="activeConfigName"
      :machines="machines"
      @insert="onCommandPaletteInsert"
      @connect="(name) => $emit('connect', name)"
    />

    <ShellTransferPanel
      v-model="transferVisible"
      :auto-open="active"
      @active-change="(n) => { transferActiveCount = n }"
      @summary-change="(s) => { transferSummary = s }"
    />

    <ShellMachinePickerDialog
      v-model="pickerVisible"
      :machines="machines"
      :sessions="sessions"
      :workspace-sessions="workspaceSessions"
      :connecting-name="connectingName"
      :history-records="historyRecords"
      :initial-tab="pickerInitialTab"
      @connect="onPickerConnect"
      @focus-session="onPickerFocusSession"
      @connect-machines="onPickerConnectMachines"
      @edit-machine="onPickerEditMachine"
      @copy-machine="(m) => $emit('copy-machine', m)"
      @delete-machine="(m) => $emit('delete-machine', m)"
      @add-machine="onPickerAddMachine"
      @add-local="onPickerAddLocal"
      @add-local-command="onPickerAddLocalCommand"
      @open-window="onOpenWindow"
      @clear-history="clearHistory"
      @remove-history="removeHistory"
      @open="loadHistory"
    />
  </div>
</template>

<script>
import { ref, reactive, computed, nextTick, onMounted, onUnmounted, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { DArrowLeft, DArrowRight } from '@element-plus/icons-vue'
import ShellMonitorPanel from '../components/shell/ShellMonitorPanel.vue'
import ShellDockerPanel from '../components/shell/ShellDockerPanel.vue'
import ShellTerminalTabs from '../components/shell/ShellTerminalTabs.vue'
import ShellStatusBar from '../components/shell/ShellStatusBar.vue'
import ShellConnectionHistory from '../components/shell/ShellConnectionHistory.vue'
import ShellMachinePickerDialog from '../components/shell/ShellMachinePickerDialog.vue'
import ShellFilePanel from '../components/shell/ShellFilePanel.vue'
import LocalFileTreePanel from '../components/shell/LocalFileTreePanel.vue'
import ShellTransferPanel from '../components/shell/ShellTransferPanel.vue'
import ShellTunnelDialog from '../components/shell/ShellTunnelDialog.vue'
import ShellCommandPalette from '../components/shell/ShellCommandPalette.vue'
import * as App from '../../wailsjs/go/app/App'
import { EventsOn, EventsOff } from '../../wailsjs/runtime/runtime'
import { remoteConfigName, buildKnownMachineNames } from '../utils/sessionId'
import { resolveCopyToOtherTargets } from '../utils/sftpCopyToOther'
import { onChromeTitleDblActivate, onChromeTitlePointerDown } from '../utils/windowChrome'
import {
  normalizeSnippets,
  findMatchingSnippet,
  buildSnippetPayload,
  isFormFieldTarget,
  isPlainModDigitChord,
} from '../utils/shortcuts'
import { runOnConnectSnippets, resetOnConnectSnippets } from '../utils/onConnectSnippets'

export default {
  name: 'ShellWorkspace',
  components: {
    DArrowLeft,
    DArrowRight,
    ShellMonitorPanel,
    ShellDockerPanel,
    ShellTerminalTabs,
    ShellStatusBar,
    ShellConnectionHistory,
    ShellMachinePickerDialog,
    ShellFilePanel,
    LocalFileTreePanel,
    ShellTransferPanel,
    ShellTunnelDialog,
    ShellCommandPalette,
  },
  props: {
    active: { type: Boolean, default: true },
    leftPanelWidth: { type: Number, default: 256 },
    isResizing: { type: Boolean, default: false },
    appInfo: { type: String, default: '' },
    machines: { type: Array, default: () => [] },
    sessions: { type: Array, default: () => [] },
    workspaceSessions: { type: Array, default: () => [] },
    connectedCount: { type: Number, default: 0 },
    openSessionCount: { type: Number, default: 0 },
    activeMachine: { type: String, default: '' },
    connectingName: { type: String, default: '' },
    testingName: { type: String, default: '' },
    broadcastEnabled: { type: Boolean, default: false },
    broadcastTargets: { type: Array, default: () => [] },
    splitSessionIds: { type: Array, default: () => [] },
    /** 系统设置等上层弹层打开时，禁用片段快捷键 */
    blockShortcuts: { type: Boolean, default: false },
    hasTask: { type: Boolean, default: false },
    hasProjects: { type: Boolean, default: false },
    hasMachines: { type: Boolean, default: false },
    taskRunning: { type: Boolean, default: false },
    projects: { type: Array, default: () => [] },
    selectedProjectName: { type: String, default: '' },
    hideAppChrome: { type: Boolean, default: false },
  },
  emits: [
    'back', 'connect', 'disconnect', 'close-session', 'close-sessions', 'duplicate-session', 'reconnect', 'test', 'add-machine', 'edit-machine',
    'copy-machine', 'delete-machine',
    'add-local', 'add-local-command', 'open-window', 'start-resize', 'update:activeMachine', 'history-changed',
    'update:broadcast-enabled', 'update:broadcast-targets', 'update:split-session-ids',
    'reorder-tabs', 'machines-changed', 'cwd-sync',
    'focus-session', 'connect-machines',
    'change-view', 'select-project',
  ],
  setup(props, { emit }) {
    const tabsRef = ref(null)
    const filePanelRef = ref(null)
    const leftAsideRef = ref(null)
    const filePanelExpanded = ref(false)
    const filePanelLayoutDragging = ref(false)
    const leftCollapsed = ref(false)
    const dockerVisible = ref(false)
    /** 手动收起侧栏时，等内容裁完再卸载 */
    const TAB_SWITCH_MS = 230
    const LEFT_PANEL_WIDTH_TRANSITION_MS = 260
    const instantLayout = ref(false)
    const sideHold = ref(false)
    let sideReady = false
    let fitTimer = null
    let leftPanelFitToken = 0

    /** 布局变动期间抑制终端 ResizeObserver fit，稳定后再统一 fit（与 SFTP 栏相同） */
    const beginTerminalLayoutLock = () => {
      filePanelLayoutDragging.value = true
    }

    const endTerminalLayoutLockAndFit = async () => {
      filePanelLayoutDragging.value = false
      await nextTick()
      requestAnimationFrame(() => {
        tabsRef.value?.fitActive?.()
      })
    }

    const waitLeftPanelWidthTransition = () => new Promise((resolve) => {
      const aside = leftAsideRef.value?.$el || leftAsideRef.value
      if (!(aside instanceof HTMLElement)) {
        setTimeout(resolve, LEFT_PANEL_WIDTH_TRANSITION_MS)
        return
      }
      const cs = window.getComputedStyle(aside)
      if (!cs.transitionDuration || cs.transitionDuration.split(',').every((d) => d.trim() === '0s')) {
        resolve()
        return
      }
      let settled = false
      const finish = () => {
        if (settled) return
        settled = true
        aside.removeEventListener('transitionend', onEnd)
        resolve()
      }
      const onEnd = (e) => {
        if (e.target !== aside) return
        if (e.propertyName && e.propertyName !== 'width') return
        finish()
      }
      aside.addEventListener('transitionend', onEnd)
      setTimeout(finish, LEFT_PANEL_WIDTH_TRANSITION_MS)
    })

    const scheduleCoordinatedFit = () => {
      beginTerminalLayoutLock()
      if (fitTimer) clearTimeout(fitTimer)
      fitTimer = setTimeout(() => {
        fitTimer = null
        void endTerminalLayoutLockAndFit()
      }, TAB_SWITCH_MS)
    }

    const snapTabLayout = () => {
      if (fitTimer) {
        clearTimeout(fitTimer)
        fitTimer = null
      }
      filePanelLayoutDragging.value = false
      instantLayout.value = true
      nextTick(() => {
        requestAnimationFrame(() => {
          instantLayout.value = false
          tabsRef.value?.fitActive?.()
        })
      })
    }

    const settleLeftPanelThenFit = async () => {
      if (fitTimer) return
      const token = ++leftPanelFitToken
      beginTerminalLayoutLock()
      await nextTick()
      await waitLeftPanelWidthTransition()
      if (token !== leftPanelFitToken) return
      await endTerminalLayoutLockAndFit()
    }
    const edgeHover = ref(false)
    const searchVisible = ref(false)
    const searchQuery = ref('')
    const searchMatchSummary = ref('')
    const floatingSearchInputRef = ref(null)
    const SEARCH_INPUT_DEBOUNCE_MS = 180
    let searchQueryTimer = null
    const pickerVisible = ref(false)
    const pickerInitialTab = ref('')
    const transferVisible = ref(false)
    const transferActiveCount = ref(0)
    const transferSummary = ref({ activeCount: 0, percent: 0, speedText: '', direction: '' })
    const composeEnabled = ref(false)
    const historyRecords = ref([])
    const cwdHints = reactive({})
    /** SFTP 面板手动浏览路径（与终端 cwd 分开，供跨会话复制目标） */
    const sftpCwds = reactive({})
    const ptyCwds = reactive({})
    const tunnelStatuses = ref([])
    const tunnelLoading = ref(false)
    const tunnelDialogVisible = ref(false)
    const commandPaletteVisible = ref(false)
    const snippetList = ref([])
    let tunnelTimer = null

    const loadSnippetList = async () => {
      try {
        const data = await App.GetShortcutSettings()
        snippetList.value = normalizeSnippets(data?.snippets)
      } catch {
        snippetList.value = []
      }
    }

    const onShortcutsChanged = (data) => {
      if (Array.isArray(data?.snippets)) {
        snippetList.value = normalizeSnippets(data.snippets)
      }
      loadSnippetList()
    }

    const knownMachineNames = computed(() => buildKnownMachineNames(props.machines))

    const resolveRemoteConfigName = (sessionID) =>
      remoteConfigName(sessionID, knownMachineNames.value)

    const activeSession = computed(() =>
      (props.workspaceSessions || []).find((s) => s.machineName === props.activeMachine),
    )

    const activeTabLabel = computed(() =>
      activeSession.value?.tabLabel || props.activeMachine || '',
    )

    const activeConfigName = computed(() => {
      const s = activeSession.value
      if (!s || isLocalSessionName(s.machineName)) return ''
      return s.configName || resolveRemoteConfigName(s.machineName)
    })

    const loadTunnels = async () => {
      const cfg = activeConfigName.value
      if (!cfg || !activeConnected.value) {
        tunnelStatuses.value = []
        tunnelLoading.value = false
        return
      }
      tunnelLoading.value = true
      try {
        tunnelStatuses.value = (await App.GetShellTunnelStatus(cfg)) || []
      } catch {
        tunnelStatuses.value = []
      } finally {
        tunnelLoading.value = false
      }
    }

    const isLocalSessionName = (name) => {
      const n = String(name || '')
      return n === 'local' || n.startsWith('local-')
    }

    const showMonitorPanel = computed(() => !!monitorSession.value)

    const showLeftPanel = computed(() => !!monitorSession.value || !!localFileSession.value)

    const localFileSession = computed(() => {
      const sessions = props.workspaceSessions || []
      const active = String(props.activeMachine || '')
      if (!active) return null
      const tab = sessions.find((s) => s.machineName === active)
      if (!tab) return null
      if (tab.kind !== 'local' && !isLocalSessionName(tab.machineName)) return null
      if (isPendingSessionName(tab.machineName)) return null
      return tab
    })

    const isPendingSessionName = (name) => String(name || '').startsWith('__pending__')

    const monitorSession = computed(() => {
      const sessions = props.workspaceSessions || []
      const active = String(props.activeMachine || '')
      if (!active) return null
      const tab = sessions.find((s) => s.machineName === active)
      if (!tab) return null
      if (tab.kind === 'local' || isLocalSessionName(tab.machineName)) return null
      return tab
    })

    const monitorMachineName = computed(() => {
      const tab = monitorSession.value
      if (!tab) return ''
      if (String(tab.machineName).startsWith('__pending__')) {
        return tab.configName || tab.tabLabel || ''
      }
      return tab.machineName
    })

    const monitorConnected = computed(() => {
      const tab = monitorSession.value
      return !!(tab?.connected && !tab?.connecting)
    })

    const monitorConfiguredHost = computed(() => {
      const tab = monitorSession.value
      if (!tab) return ''
      const cfg = String(tab.configName || resolveRemoteConfigName(tab.machineName) || '').trim()
      if (!cfg) return ''
      const machine = (props.machines || []).find((m) => m?.name === cfg)
      return String(machine?.host || machine?.list_host || '').trim()
    })

    const monitorConnecting = computed(() => !!monitorSession.value?.connecting)

    const leftPanelExpandLabel = computed(() => {
      if (monitorSession.value) return '监控'
      if (localFileSession.value) return '文件'
      return '侧栏'
    })

    const activeConnected = computed(() => {
      const name = props.activeMachine
      if (!name) return false
      return (props.workspaceSessions || []).some((s) => s.machineName === name && s.connected)
    })

    watch(showLeftPanel, () => {
      if (!sideReady || instantLayout.value) return
      void endTerminalLayoutLockAndFit()
    })

    watch(leftCollapsed, (collapsed, prev) => {
      if (!sideReady || prev !== false || !collapsed) return
      sideHold.value = true
      setTimeout(() => {
        if (leftCollapsed.value) sideHold.value = false
      }, TAB_SWITCH_MS)
    })

    const findMonitorMachineRecord = () => {
      // 必须用配置名（jz），不能用会话 ID（jz-2），否则二次连接读不到 shellMonitorOpen
      const key = String(activeConfigName.value || '').trim()
      if (!key) return null
      return (props.machines || []).find((m) => m?.name === key || m?.id === key) || null
    }

    const isMachineMonitorOpen = (m) => m?.shellMonitorOpen !== false

    const syncLeftCollapsedFromMachine = () => {
      if (!monitorSession.value) return
      const next = !isMachineMonitorOpen(findMonitorMachineRecord())
      if (next === leftCollapsed.value) return false
      leftCollapsed.value = next
      return true
    }

    watch(
      [
        activeConfigName,
        () => monitorSession.value?.machineName || '',
        () => {
          const m = findMonitorMachineRecord()
          return m ? isMachineMonitorOpen(m) : true
        },
      ],
      (cur, prev) => {
        const changed = syncLeftCollapsedFromMachine()
        if (!sideReady || !changed) return
        const tabChanged = !prev || cur[0] !== prev[0] || cur[1] !== prev[1]
        if (tabChanged) return
        void settleLeftPanelThenFit()
      },
      { immediate: true },
    )
    sideReady = true

    watch(localFileSession, (cur, prev) => {
      if (cur && !prev && !monitorSession.value) {
        leftCollapsed.value = false
      }
    })

    const formatSearchSummary = (result) => {
      if (!result) return '未找到'
      const total = Number(result.resultCount) || 0
      if (!total) return result.found ? '已定位' : '未找到'
      const idx = Number(result.resultIndex)
      const totalLabel = result.capped ? `${total}+` : String(total)
      if (idx >= 0) return `${idx + 1}/${totalLabel}`
      return result.capped ? `${total}+` : `共 ${total} 处`
    }

    const onSearchResult = (result) => {
      if (!searchVisible.value) return
      searchMatchSummary.value = formatSearchSummary(result)
    }

    const ensurePtyCwd = async (machineName) => {
      if (ptyCwds[machineName]) return ptyCwds[machineName]
      try {
        const home = await App.GetShellRemoteHome(machineName)
        ptyCwds[machineName] = home || '/'
      } catch {
        ptyCwds[machineName] = '/'
      }
      return ptyCwds[machineName]
    }

    const loadHistory = async () => {
      try {
        historyRecords.value = await App.GetShellHistory() || []
      } catch {
        historyRecords.value = []
      }
    }

    const clearTerminal = () => {
      tabsRef.value?.clearActive?.()
    }

    const toggleFilePanel = () => {
      filePanelRef.value?.toggle?.()
    }

    const onClear = (machineName) => {
      App.ClearShellOutput(machineName).catch(() => {})
    }

    const toggleSearch = () => {
      if (searchVisible.value) {
        closeSearch()
        return
      }
      openSearch()
    }

    const openSearch = (prefill) => {
      searchVisible.value = true
      // Vue 事件参数：右键查找会传入选中文本；快捷键无参时从终端读取选区
      let text = ''
      if (typeof prefill === 'string') {
        text = prefill
      } else if (Array.isArray(prefill)) {
        text = prefill[0] || ''
      }
      if (!text) {
        text = tabsRef.value?.getSelection?.() || ''
      }
      if (text) {
        searchQuery.value = text
      }
      nextTick(() => {
        const input = floatingSearchInputRef.value
        if (input) {
          input.focus()
          if (searchQuery.value) input.select?.()
        }
        // 打开时立刻搜一次；清掉输入防抖，避免 180ms 后再 findNext 跳到下一处
        if (searchQueryTimer != null) {
          clearTimeout(searchQueryTimer)
          searchQueryTimer = null
        }
        if (!searchQuery.value.trim()) return
        searchQueryTimer = setTimeout(() => {
          searchQueryTimer = null
          const result = tabsRef.value?.findNext?.()
          searchMatchSummary.value = formatSearchSummary(result)
        }, 16)
      })
    }

    watch([activeConfigName, activeConnected], () => {
      loadTunnels()
    })

    onMounted(() => {
      loadHistory()
      loadSnippetList()
      EventsOn('shell:cwd', onShellCwd)
      EventsOn('shortcuts:changed', onShortcutsChanged)
      loadTunnels()
      tunnelTimer = setInterval(loadTunnels, 5000)
    })

    onUnmounted(() => {
      EventsOff('shell:cwd')
      EventsOff('shortcuts:changed')
      if (tunnelTimer) clearInterval(tunnelTimer)
      if (searchQueryTimer != null) {
        clearTimeout(searchQueryTimer)
        searchQueryTimer = null
      }
    })

    /** 本机文件树点击目录 → 同步到本地会话的文件面板路径 */
    const onLocalPathChange = async (path) => {
      const p = String(path || '').trim()
      if (!p) return
      if (!localFileSession.value) return
      await nextTick()
      filePanelRef.value?.applyCwdHint?.(p)
    }

    /** 终端工作目录上报后同步 SFTP（直接驱动面板，不依赖 shell:cwd 事件） */
    const onCwdSync = async (payload) => {
      const machineName = payload?.machineName
      let cwd = payload?.cwd
      if (!machineName || !cwd) return
      cwd = String(cwd).trim()
      if (!cwd.startsWith('/')) return
      if (cwd.length > 1) cwd = cwd.replace(/\/+$/, '')
      ptyCwds[machineName] = cwd
      cwdHints[machineName] = cwd
      emit('cwd-sync', { machineName, cwd })
      if (machineName !== props.activeMachine) return
      await nextTick()
      filePanelRef.value?.applyCwdHint?.(cwd)
    }

    /** 终端真实工作目录变化（OSC 777/7）→ 同步 SFTP */
    const onShellCwd = async (payload) => {
      const machineName = payload?.machineName
      let cwd = payload?.cwd
      if (!machineName || !cwd) return
      cwd = String(cwd).trim()
      const marker = '777;cwd;'
      const idx = cwd.indexOf(marker)
      if (idx >= 0) cwd = cwd.slice(idx + marker.length)
      cwd = cwd.replace(/\x07/g, '')
      const esc = cwd.indexOf('\x1b')
      if (esc >= 0) cwd = cwd.slice(0, esc)
      if (!cwd.startsWith('/') || cwd.includes('777;cwd') || cwd.includes(']')) return
      if (cwd.length > 1) cwd = cwd.replace(/\/+$/, '')
      ptyCwds[machineName] = cwd
      cwdHints[machineName] = cwd
      emit('cwd-sync', { machineName, cwd })
      if (machineName !== props.activeMachine) return
      await nextTick()
      filePanelRef.value?.applyCwdHint?.(cwd)
    }

    const closeSearch = () => {
      if (searchQueryTimer != null) {
        clearTimeout(searchQueryTimer)
        searchQueryTimer = null
      }
      searchVisible.value = false
      searchQuery.value = ''
      tabsRef.value?.clearSearch?.()
      searchMatchSummary.value = ''
    }

    const findNext = () => {
      const result = tabsRef.value?.findNext?.()
      searchMatchSummary.value = formatSearchSummary(result)
    }

    const findPrevious = () => {
      const result = tabsRef.value?.findPrevious?.()
      searchMatchSummary.value = formatSearchSummary(result)
    }

    const toggleLeftPanel = async () => {
      beginTerminalLayoutLock()
      leftCollapsed.value = !leftCollapsed.value
      edgeHover.value = false
      const open = !leftCollapsed.value
      const fitPromise = settleLeftPanelThenFit()
      const m = findMonitorMachineRecord()
      if (m?.id || m?.name) {
        try {
          await App.SetMachineShellMonitorOpen(m.id || m.name, open)
          emit('machines-changed')
        } catch (e) {
          console.warn('保存监控栏展开状态失败:', e)
        }
      }
      await fitPromise
    }

    const closeDockerView = () => {
      dockerVisible.value = false
      nextTick(() => {
        tabsRef.value?.fitActive?.()
      })
    }

    const onDockerTerminal = (sessionId) => {
      // 切到新开的容器终端页签并退出 Docker 视图
      dockerVisible.value = false
      if (sessionId) emit('update:activeMachine', sessionId)
    }

    const onHistoryConnect = async (name) => {
      emit('connect', name)
      await nextTick()
      await loadHistory()
    }

    const onPickerConnect = async (name) => {
      emit('connect', name)
      pickerVisible.value = false
      await nextTick()
      await loadHistory()
    }

    const onPickerFocusSession = (sessionId) => {
      pickerVisible.value = false
      emit('focus-session', sessionId)
    }

    const onPickerConnectMachines = (names) => {
      pickerVisible.value = false
      emit('connect-machines', names)
    }

    const onReconnect = (name) => {
      emit('reconnect', name || props.activeMachine)
    }

    const onAddLocal = () => {
      emit('add-local')
    }

    const onPickerAddMachine = () => {
      pickerVisible.value = false
      emit('add-machine')
    }

    const onPickerEditMachine = async (machine) => {
      if (!machine) return
      pickerVisible.value = false
      await nextTick()
      emit('edit-machine', machine)
    }

    const onPickerAddLocal = () => {
      pickerVisible.value = false
      emit('add-local')
    }

    const onPickerAddLocalCommand = (command) => {
      pickerVisible.value = false
      emit('add-local-command', command)
    }

    const onOpenWindow = (machine) => {
      pickerVisible.value = false
      emit('open-window', machine)
    }

    const openPicker = (tab = '') => {
      pickerInitialTab.value = (tab === 'history' || tab === 'machines' || tab === 'sessions') ? tab : ''
      pickerVisible.value = true
    }

    const onToggleConnection = () => {
      const name = props.activeMachine
      if (!name) return
      if (activeConnected.value) {
        emit('disconnect', name)
      } else {
        emit('reconnect', name)
      }
    }

    const clearHistory = async () => {
      try {
        await ElMessageBox.confirm('确定清空连接历史？', '确认', { type: 'warning' })
        await App.ClearShellHistory()
        await loadHistory()
      } catch {
        // cancel
      }
    }

    const removeHistory = async (row) => {
      try {
        await App.RemoveShellHistory(row.machineId || '', row.machineName || '')
        await loadHistory()
      } catch (e) {
        ElMessage.error(String(e))
      }
    }

    const onPanelCwdChange = (machineName, dir) => {
      // SFTP 面板手动浏览不应覆盖终端 cwd 缓存，但需记住各会话最后浏览目录
      const id = String(machineName || '').trim()
      let cwd = String(dir || '').trim()
      if (!id || !cwd.startsWith('/')) return
      if (cwd.length > 1) cwd = cwd.replace(/\/+$/, '')
      sftpCwds[id] = cwd
    }

    const copyToOtherTargets = computed(() => {
      const sourceSessionId = String(props.activeMachine || '').trim()
      if (!sourceSessionId || isLocalSessionName(sourceSessionId)) return []
      const cwdBySession = {}
      for (const s of props.workspaceSessions || []) {
        const id = String(s?.machineName || '').trim()
        if (!id) continue
        cwdBySession[id] = sftpCwds[id] || cwdHints[id] || s.lastCwd || ''
      }
      return resolveCopyToOtherTargets({
        sourceSessionId,
        splitSessionIds: props.splitSessionIds || [],
        sessions: props.workspaceSessions || [],
        cwdBySession,
        isLocalSession: isLocalSessionName,
      })
    })

    const onFilePanelLayoutResizeStart = () => {
      beginTerminalLayoutLock()
    }

    const onFilePanelLayoutResizeEnd = () => {
      filePanelLayoutDragging.value = false
    }

    const onFilePanelLayout = async (animated) => {
      if (instantLayout.value || fitTimer) return
      if (animated) {
        scheduleCoordinatedFit()
        return
      }
      await endTerminalLayoutLockAndFit()
    }

    watch(() => props.activeMachine, (name) => {
      if (!name || isLocalSessionName(name)) {
        filePanelExpanded.value = false
      }
      if (sideReady) snapTabLayout()
    })

    watch(filePanelRef, (panel) => {
      if (!panel) filePanelExpanded.value = false
    })

    watch(() => props.workspaceSessions, async (sessions) => {
      const alive = new Set((sessions || []).map((s) => s?.machineName).filter(Boolean))
      for (const name of Object.keys(ptyCwds)) {
        if (!alive.has(name)) {
          delete ptyCwds[name]
          delete cwdHints[name]
          delete sftpCwds[name]
        }
      }
      for (const name of Object.keys(sftpCwds)) {
        if (!alive.has(name)) delete sftpCwds[name]
      }
      for (const s of sessions || []) {
        if (s?.machineName && s.connected && !ptyCwds[s.machineName]) {
          const home = await ensurePtyCwd(s.machineName)
          if (!cwdHints[s.machineName]) {
            cwdHints[s.machineName] = home
          }
        }
      }
    }, { immediate: true, deep: true })

    watch(() => props.openSessionCount, async () => {
      await loadHistory()
      await nextTick()
      tabsRef.value?.fitActive?.()
    })

    watch(() => props.leftPanelWidth, async () => {
      if (leftCollapsed.value) return
      if (props.isResizing || filePanelLayoutDragging.value) return
      await nextTick()
      requestAnimationFrame(() => {
        tabsRef.value?.fitActive?.()
      })
    })

    watch(() => props.isResizing, async (dragging) => {
      if (dragging) {
        beginTerminalLayoutLock()
        return
      }
      await endTerminalLayoutLockAndFit()
    })

    watch(() => props.active, async (visible) => {
      if (!visible) return
      await nextTick()
      tabsRef.value?.fitActive?.()
    })

    watch(searchQuery, (q) => {
      if (!searchVisible.value) return
      if (searchQueryTimer != null) {
        clearTimeout(searchQueryTimer)
        searchQueryTimer = null
      }
      if (!q.trim()) {
        searchMatchSummary.value = ''
        tabsRef.value?.clearSearch?.()
        return
      }
      // 输入防抖：避免每个字符都同步重建大量高亮装饰导致卡死
      searchQueryTimer = setTimeout(() => {
        searchQueryTimer = null
        const result = tabsRef.value?.findNext?.()
        searchMatchSummary.value = formatSearchSummary(result)
      }, SEARCH_INPUT_DEBOUNCE_MS)
    })

    const onCommandPaletteInsert = async (text) => {
      if (!props.activeMachine || !text) return
      try {
        await App.SendShellInput(props.activeMachine, text)
      } catch (e) {
        ElMessage.error('发送失败: ' + e)
      }
    }

    const recordInputHistory = async (text) => {
      const cmd = String(text || '').replace(/\r?\n/g, '').trim()
      if (!cmd) return
      const scope = activeConfigName.value || 'global'
      try {
        await App.RecordShellCommandHistory(scope, cmd)
      } catch {
        // ignore
      }
    }

    /** 代码片段快捷键：向当前会话（或广播目标）写入字符串 */
    const sendMappedInput = async (text) => {
      if (!text) return false
      try {
        // 未换行执行的插入也记入历史
        if (!String(text).includes('\n')) {
          await recordInputHistory(text)
        }
        if (props.broadcastEnabled) {
          const targets = (props.broadcastTargets || []).filter(Boolean)
          if (!targets.length) return false
          await App.BroadcastShellInput(targets, text)
          return true
        }
        if (!props.activeMachine) return false
        await App.SendShellInput(props.activeMachine, text)
        return true
      } catch (e) {
        ElMessage.error('发送失败: ' + e)
        return false
      }
    }

    /** 片段快捷键：Shell 视图内处理；shortcuts:changed 后立即用最新列表 */
    const onSnippetHotkey = async (e) => {
      if (!props.active || props.blockShortcuts) return
      if (commandPaletteVisible.value || tunnelDialogVisible.value || pickerVisible.value) return
      if (isFormFieldTarget(e.target)) return
      if (!snippetList.value.length) return
      const matched = findMatchingSnippet(e, snippetList.value)
      if (!matched) return
      // Ctrl/Cmd+0 会在 document 捕获阶段重置字号。
      // 片段占用 Ctrl/Cmd+数字时，必须在 window 捕获阶段先截下，否则两边都会执行。
      if (isPlainModDigitChord(e)) {
        e.preventDefault()
        e.stopPropagation()
      }
      const payload = await buildSnippetPayload(matched)
      if (payload == null || payload === '') return
      e.preventDefault()
      e.stopPropagation()
      void sendMappedInput(payload)
    }

    watch(
      () => (props.workspaceSessions || []).map((s) => `${s.machineName}:${s.connected}:${s.connecting}`).join('\0'),
      () => {
        for (const session of props.workspaceSessions || []) {
          if (session.connected && !session.connecting) {
            void runOnConnectSnippets(session, snippetList.value)
          }
        }
      },
      { immediate: true },
    )

    watch(
      () => props.workspaceSessions?.map((s) => s.machineName).join('\0') || '',
      (cur, prev) => {
        if (!prev) return
        const prevSet = new Set(prev.split('\0').filter(Boolean))
        const curSet = new Set(cur.split('\0').filter(Boolean))
        for (const id of prevSet) {
          if (!curSet.has(id)) resetOnConnectSnippets(id)
        }
      },
    )

    onMounted(() => {
      // window 捕获早于 document，才能赶在字号重置等系统处理之前截下
      window.addEventListener('keydown', onSnippetHotkey, true)
    })
    onUnmounted(() => {
      window.removeEventListener('keydown', onSnippetHotkey, true)
    })

    const openCommandPalette = () => {
      if (!props.workspaceSessions?.length) return
      commandPaletteVisible.value = true
    }

    const pasteClipboard = async () => {
      await tabsRef.value?.pasteClipboard?.()
    }

    const togglePaneZoom = (sessionId) => {
      tabsRef.value?.togglePaneZoom?.(sessionId || props.activeMachine)
    }

    const selectNextTab = (delta) => tabsRef.value?.selectNextTab?.(delta)
    const closeActiveTab = () => tabsRef.value?.closeActiveTab?.()
    const focusSplitNeighbor = (dir) => tabsRef.value?.focusSplitNeighbor?.(dir)
    const toggleBroadcast = () => {
      const next = !props.broadcastEnabled
      emit('update:broadcast-enabled', next)
      if (next && !(props.broadcastTargets || []).length) {
        const ids = (props.workspaceSessions || []).filter((s) => s.connected).map((s) => s.machineName)
        emit('update:broadcast-targets', ids)
      }
    }
    const toggleCompose = () => {
      composeEnabled.value = !composeEnabled.value
    }

    return {
      tabsRef,
      filePanelRef,
      leftAsideRef,
      filePanelExpanded,
      filePanelLayoutDragging,
      onLocalPathChange,
      leftCollapsed,
      instantLayout,
      sideHold,
      edgeHover,
      searchVisible,
      searchQuery,
      searchMatchSummary,
      floatingSearchInputRef,
      pickerVisible,
      onChromeTitleDblActivate,
      onChromeTitlePointerDown,
      pickerInitialTab,
      openPicker,
      transferVisible,
      transferActiveCount,
      transferSummary,
      composeEnabled,
      historyRecords,
      cwdHints,
      copyToOtherTargets,
      activeConnected,
      showMonitorPanel,
      showLeftPanel,
      dockerVisible,
      closeDockerView,
      onDockerTerminal,
      localFileSession,
      monitorSession,
      monitorMachineName,
      monitorConfiguredHost,
      monitorConnected,
      monitorConnecting,
      leftPanelExpandLabel,
      isLocalSessionName,
      clearTerminal,
      toggleFilePanel,
      onClear,
      toggleSearch,
      openSearch,
      closeSearch,
      findNext,
      findPrevious,
      toggleLeftPanel,
      toggleBroadcast,
      toggleCompose,
      onHistoryConnect,
      onPickerConnect,
      onPickerFocusSession,
      onPickerConnectMachines,
      onPickerAddMachine,
      onPickerEditMachine,
      onReconnect,
      onAddLocal,
      onPickerAddLocal,
      onPickerAddLocalCommand,
      onOpenWindow,
      onToggleConnection,
      onSearchResult,
      clearHistory,
      removeHistory,
      onPanelCwdChange,
      onFilePanelLayoutResizeStart,
      onFilePanelLayoutResizeEnd,
      onFilePanelLayout,
      onCwdSync,
      loadHistory,
      activeTabLabel,
      activeConfigName,
      tunnelStatuses,
      tunnelLoading,
      tunnelDialogVisible,
      commandPaletteVisible,
      openCommandPalette,
      pasteClipboard,
      togglePaneZoom,
      selectNextTab,
      closeActiveTab,
      focusSplitNeighbor,
      onCommandPaletteInsert,
      sendMappedInput,
      loadTunnels,
    }
  },
}
</script>

<style scoped>
.shell-workspace {
  position: relative;
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  background: var(--shell-chrome-bg);
}

.shell-connecting {
  flex: 1;
  min-height: 0;
  gap: var(--space-6, 16px);
}

.shell-body {
  flex: 1;
  min-height: 0;
  height: 100%;
  overflow: hidden;
}

.panel-edge-wrap {
  position: absolute;
  top: 0;
  right: 0;
  bottom: 0;
  width: 10px;
  z-index: 20;
  display: flex;
  align-items: center;
  justify-content: flex-end;
  /* 整条热区不抢终端选中；仅手柄/按钮接鼠标 */
  pointer-events: none;
}

.panel-edge-wrap--expand {
  left: 0;
  right: auto;
  width: 14px;
  justify-content: flex-start;
  z-index: 30;
}

.panel-edge-wrap .resize-handle {
  position: absolute;
  top: 0;
  right: 0;
  bottom: 0;
  left: auto;
  width: 5px; /* 与 SFTP .height-handle 同宽感 */
  height: auto;
  background: transparent;
  cursor: col-resize;
  z-index: 1;
  pointer-events: auto;
}

/* 拖动手柄轻微高亮 */
.shell-left-panel.resizing .panel-edge-wrap .resize-handle,
.panel-edge-wrap:hover .resize-handle,
.panel-edge-wrap .resize-handle:hover,
.panel-edge-wrap .resize-handle:active {
  background: color-mix(in srgb, var(--app-accent-color, #409eff) 8%, transparent);
}

.panel-edge-btn {
  position: relative;
  z-index: 2;
  width: 18px;
  height: 52px;
  border: 1px solid var(--app-border);
  border-radius: 8px 0 0 8px;
  background: var(--app-panel-bg);
  color: var(--app-text-secondary);
  cursor: pointer;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 0;
  box-shadow: -2px 0 8px color-mix(in srgb, #000 12%, transparent);
  opacity: 0.42;
  transition: opacity 0.14s ease, color 0.14s ease, border-color 0.14s ease, background 0.14s ease;
  pointer-events: auto;
}

.panel-edge-btn.is-hovered,
.panel-edge-btn:hover,
.panel-edge-wrap:hover .panel-edge-btn {
  opacity: 1;
}

.panel-edge-btn--expand {
  border-radius: 0 8px 8px 0;
  border-left: none;
  box-shadow: 2px 0 8px color-mix(in srgb, #000 12%, transparent);
}

.panel-edge-btn:hover {
  color: var(--app-accent-color);
  background: var(--app-card-bg);
  border-color: var(--app-accent-color);
}

.shell-left-panel {
  position: relative;
  overflow: visible;
  transition: width var(--motion-slow, 240ms) var(--ease-drawer, cubic-bezier(0.32, 0.72, 0, 1));
  flex-shrink: 0;
  border-right: 1px solid var(--app-border);
  background-color: var(--app-panel-bg);
  display: flex;
  flex-direction: column;
  min-height: 0;
}

.shell-left-inner {
  flex: 1;
  min-height: 0;
  width: 100%;
  overflow: hidden;
  display: flex;
  flex-direction: column;
  opacity: 1;
  transform: translateX(0);
  transition:
    opacity var(--motion-fast, 150ms) var(--ease-out, cubic-bezier(0.23, 1, 0.32, 1)),
    transform var(--motion-slow, 240ms) var(--ease-drawer, cubic-bezier(0.32, 0.72, 0, 1));
}

.shell-left-panel.collapsed .shell-left-inner {
  opacity: 0;
  transform: translateX(-8px);
  pointer-events: none;
}

.shell-workspace.is-tab-snap .shell-left-panel,
.shell-workspace.is-tab-snap .shell-left-inner,
.shell-workspace.is-tab-snap :deep(.file-body-clip) {
  transition: none !important;
}

.shell-left-panel.resizing,
.shell-left-panel.resizing .shell-left-inner {
  transition: none;
}

.shell-left-panel :deep(.shell-monitor),
.shell-left-panel :deep(.local-file-tree) {
  overflow: auto;
  height: auto;
  flex: 1;
  min-height: 0;
}

.shell-left-panel.collapsed {
  border-right: none;
  min-width: 0 !important;
  overflow: hidden;
}

.shell-terminal-container {
  position: relative;
  display: flex;
  flex-direction: column;
  min-height: 0;
  padding: 0 !important;
  overflow: hidden;
}

/* 终端右上角悬浮搜索胶囊：零布局挤压、不触发 xterm resize，自动适配深浅主题 */
.terminal-floating-search {
  position: absolute;
  top: 10px;
  right: 16px;
  z-index: 35;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  width: 316px;
  max-width: calc(100% - 32px);
  height: 34px;
  padding: 0 6px 0 10px;
  border-radius: 10px;
  background: var(--material-popover-bg, color-mix(in oklch, var(--surface) 90%, transparent));
  backdrop-filter: var(--material-popover-blur, blur(20px) saturate(175%));
  -webkit-backdrop-filter: var(--material-popover-blur, blur(20px) saturate(175%));
  border: 1px solid var(--material-hairline, var(--border));
  box-shadow:
    0 1px 0 var(--material-sheen, transparent) inset,
    0 10px 28px -8px color-mix(in oklch, #000 32%, transparent);
  color: var(--fg, var(--app-text));
  box-sizing: border-box;
}

.terminal-floating-search:focus-within {
  border-color: color-mix(in oklch, var(--accent, var(--app-accent-color)) 58%, var(--border));
  box-shadow:
    0 0 0 2px color-mix(in oklch, var(--accent, var(--app-accent-color)) 20%, transparent),
    0 10px 28px -8px color-mix(in oklch, #000 32%, transparent);
}

.tfs-icon {
  width: 14px;
  height: 14px;
  color: var(--muted, var(--app-text-muted));
  flex-shrink: 0;
}

.tfs-input {
  flex: 1;
  min-width: 0;
  height: 100%;
  border: none !important;
  outline: none !important;
  box-shadow: none !important;
  background: transparent;
  color: var(--fg, var(--app-text));
  font-family: var(--font-ui);
  font-size: 12.5px;
  padding: 0;
}

.tfs-input:focus,
.tfs-input:focus-visible {
  outline: none !important;
  box-shadow: none !important;
  border: none !important;
}

.tfs-input::placeholder {
  color: var(--muted, var(--app-text-muted));
  opacity: 0.78;
}

.tfs-count {
  flex-shrink: 0;
  font-size: 11px;
  color: var(--muted, var(--app-text-muted));
  font-variant-numeric: tabular-nums;
  padding: 0 2px;
  user-select: none;
}

.tfs-actions {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  flex-shrink: 0;
}

.tfs-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 22px;
  height: 22px;
  padding: 0;
  border: none;
  border-radius: 6px;
  background: transparent;
  color: var(--muted, var(--app-text-secondary));
  cursor: pointer;
  transition: background-color 120ms ease, color 120ms ease;
}

.tfs-btn svg {
  width: 13px;
  height: 13px;
}

.tfs-btn:hover {
  background: color-mix(in oklch, var(--fg, var(--app-text)) 9%, transparent);
  color: var(--fg, var(--app-text));
}

.tfs-close:hover {
  background: color-mix(in oklch, var(--danger, #f56c6c) 14%, transparent);
  color: var(--danger, #f56c6c);
}

.tfs-sep {
  width: 1px;
  height: 13px;
  margin: 0 2px;
  background: var(--border, var(--app-border));
}

.floating-search-enter-active {
  transition:
    opacity 150ms var(--ease-standard, cubic-bezier(0.23, 1, 0.32, 1)),
    transform 150ms var(--ease-standard, cubic-bezier(0.23, 1, 0.32, 1));
}

.floating-search-leave-active {
  transition:
    opacity 100ms var(--ease-exit, cubic-bezier(0.32, 0, 0.67, 0)),
    transform 100ms var(--ease-exit, cubic-bezier(0.32, 0, 0.67, 0));
}

.floating-search-enter-from,
.floating-search-leave-to {
  opacity: 0;
  transform: translateY(-6px) scale(0.98);
}

.shell-tabs-area {
  flex: 1;
  min-height: 0;
}

.shell-docker-area {
  flex: 1;
  min-height: 0;
}
</style>
