<template>
  <el-dialog
    v-model="visibleProxy"
    title="设置"
    width="1120px"
    top="4vh"
    class="settings-hub-dialog"
    append-to-body
    destroy-on-close
    :close-on-press-escape="false"
    :before-close="handleClose"
  >
    <div class="settings-hub">
      <aside class="hub-nav">
        <div class="hub-search">
          <el-input
            v-model="searchQuery"
            clearable
            size="small"
            placeholder="搜索设置…"
          />
        </div>
        <div v-if="searchQuery.trim() && catalogHits.length" class="hub-hits">
          <button
            v-for="hit in catalogHits"
            :key="hit.id"
            type="button"
            class="hub-hit"
            :class="{ active: focusSetting === hit.id && section === hit.section }"
            @click="jumpTo(hit)"
          >
            <span class="hub-hit-label">{{ hit.label }}</span>
            <span class="hub-hit-sec">{{ sectionLabel(hit.section) }}</span>
          </button>
        </div>
        <template v-for="(group, gi) in filteredNavGroups" :key="group.id">
          <div v-if="gi > 0 && group.items.length" class="hub-nav-sep" role="separator" />
          <button
            v-for="item in group.items"
            :key="item.id"
            type="button"
            class="hub-nav-item"
            :class="{ active: section === item.id }"
            @click="section = item.id"
          >
            <el-icon :size="16"><component :is="item.icon" /></el-icon>
            <span>{{ item.label }}</span>
          </button>
        </template>
      </aside>

      <main class="hub-main">
        <div v-if="section !== 'mcp'" class="hub-main-title">{{ currentTitle }}</div>
        <div class="hub-main-body" :class="{ 'hub-main-body--scroll': section === 'mcp', 'hub-main-body--mcp': section === 'mcp' }">
          <SystemSettingsDialog
            v-if="mountedPanels.system"
            v-show="isSystemSection"
            embedded
            :active="isSystemSection"
            :panel="isSystemSection ? section : panelCache.system"
            :focus-setting="focusSetting"
            @saved="visibleProxy = false"
          />
          <MachineConfigDialog
            v-if="mountedPanels.machines"
            v-show="section === 'machines'"
            embedded
            :active="section === 'machines'"
            :edit-machine-id="editMachineId"
            @changed="(payload) => $emit('machines-changed', payload)"
            @closed="$emit('machines-closed')"
            @connect="onConnectMachine"
          />
          <WorkPathConfigDialog
            v-if="mountedPanels.env"
            v-show="section === 'env'"
            embedded
            :active="section === 'env'"
          />
          <ProxySettingsPanel
            v-if="mountedPanels.proxy"
            v-show="section === 'proxy'"
            :active="section === 'proxy'"
          />
          <PortForwardPanel
            v-if="mountedPanels.portforwards"
            v-show="section === 'portforwards'"
            :active="section === 'portforwards'"
          />
          <ShortcutSettingsPanel
            v-if="mountedPanels.shortcuts"
            v-show="section === 'shortcuts'"
            :active="section === 'shortcuts'"
          />
          <McpAccessView
            v-if="mountedPanels.mcp"
            v-show="section === 'mcp'"
            embedded
            :active="section === 'mcp'"
          />
        </div>
      </main>
    </div>
  </el-dialog>
</template>

<script>
import { computed, reactive, ref, watch } from 'vue'
import {
  Monitor,
  Key,
  Operation,
  Connection,
  Switch,
  Brush,
  Cpu,
  FolderOpened,
  Document,
  Lock,
  InfoFilled,
  Box,
  Link,
  Paperclip,
} from '@element-plus/icons-vue'
import MachineConfigDialog from './MachineConfigDialog.vue'
import WorkPathConfigDialog from './WorkPathConfigDialog.vue'
import SystemSettingsDialog from './SystemSettingsDialog.vue'
import ShortcutSettingsPanel from './ShortcutSettingsPanel.vue'
import ProxySettingsPanel from './ProxySettingsPanel.vue'
import PortForwardPanel from './PortForwardPanel.vue'
import McpAccessView from './McpAccessView.vue'
import { searchSettingsCatalog } from '../utils/settingsSearchCatalog'

/** 偏好设置（对齐 Netcatty：应用 / 外观 / 终端 / …） */
const PREFS_ITEMS = [
  { id: 'app', label: '应用', icon: Monitor },
  { id: 'appearance', label: '外观', icon: Brush },
  { id: 'terminal', label: '终端', icon: Cpu },
  { id: 'sftp', label: 'SFTP', icon: FolderOpened },
  { id: 'files', label: '文件关联', icon: Paperclip },
  { id: 'accounts', label: '密钥库', icon: Key },
  { id: 'credentials', label: '凭据安全', icon: Lock },
  { id: 'security', label: '主机密钥', icon: Document },
]

/** 运维资源 */
const OPS_ITEMS = [
  { id: 'machines', label: '机器配置', icon: Box },
  { id: 'env', label: '环境变量', icon: Document },
  { id: 'portforwards', label: '端口转发', icon: Switch },
  { id: 'proxy', label: 'HTTP 代理', icon: Connection },
  { id: 'shortcuts', label: '快捷键', icon: Operation },
  { id: 'mcp', label: 'MCP 接入', icon: Link },
]

const META_ITEMS = [
  { id: 'about', label: '关于', icon: InfoFilled },
]

const ALL_ITEMS = [...PREFS_ITEMS, ...OPS_ITEMS, ...META_ITEMS]
const SYSTEM_SECTION_IDS = new Set(['app', 'appearance', 'terminal', 'sftp', 'files', 'accounts', 'security', 'credentials', 'about', 'general'])

export default {
  name: 'SettingsHubDialog',
  components: {
    MachineConfigDialog,
    WorkPathConfigDialog,
    SystemSettingsDialog,
    ShortcutSettingsPanel,
    ProxySettingsPanel,
    PortForwardPanel,
    McpAccessView,
    Monitor,
    Key,
    Operation,
    Connection,
    Switch,
    Brush,
    Cpu,
    FolderOpened,
    Document,
    Lock,
    InfoFilled,
    Box,
    Link,
    Paperclip,
  },
  props: {
    modelValue: { type: Boolean, default: false },
    initialSection: { type: String, default: 'app' },
    editMachineId: { type: String, default: '' },
  },
  emits: ['update:modelValue', 'machines-changed', 'machines-closed', 'connect-machine'],
  setup(props, { emit }) {
    const navGroups = [
      { id: 'prefs', items: PREFS_ITEMS },
      { id: 'ops', items: OPS_ITEMS },
      { id: 'meta', items: META_ITEMS },
    ]

    const resolveSection = (id) => {
      const raw = String(id || '').trim()
      if (raw === 'general') return 'app'
      return ALL_ITEMS.some((i) => i.id === raw) ? raw : 'app'
    }

    const searchQuery = ref('')
    const focusSetting = ref('')
    const section = ref(resolveSection(props.initialSection))

    const catalogHits = computed(() => searchSettingsCatalog(searchQuery.value))

    const sectionLabel = (id) => ALL_ITEMS.find((i) => i.id === id)?.label || id

    const filteredNavGroups = computed(() => {
      const q = searchQuery.value.trim().toLowerCase()
      if (!q) return navGroups
      const hitSections = new Set(catalogHits.value.map((h) => h.section))
      return navGroups
        .map((g) => ({
          ...g,
          items: g.items.filter(
            (item) => item.label.toLowerCase().includes(q) || hitSections.has(item.id),
          ),
        }))
        .filter((g) => g.items.length)
    })

    const jumpTo = (hit) => {
      focusSetting.value = ''
      section.value = resolveSection(hit.section)
      markMounted(section.value)
      requestAnimationFrame(() => {
        focusSetting.value = hit.id
      })
    }

    const mountedPanels = reactive({
      system: false,
      machines: false,
      env: false,
      proxy: false,
      portforwards: false,
      shortcuts: false,
      mcp: false,
    })
    /** 离开 system 分区时保留上次 panel，避免 v-show 隐藏期间被误路由 */
    const panelCache = reactive({ system: 'app' })

    const markMounted = (id) => {
      if (SYSTEM_SECTION_IDS.has(id)) {
        mountedPanels.system = true
        panelCache.system = id === 'general' ? 'app' : id
        return
      }
      if (Object.prototype.hasOwnProperty.call(mountedPanels, id)) {
        mountedPanels[id] = true
      }
    }

    const visibleProxy = computed({
      get: () => props.modelValue,
      set: (v) => emit('update:modelValue', v),
    })

    const isSystemSection = computed(() => SYSTEM_SECTION_IDS.has(section.value))

    const currentTitle = computed(() => {
      return ALL_ITEMS.find((i) => i.id === section.value)?.label || '设置'
    })

    const onConnectMachine = (machineName) => {
      visibleProxy.value = false
      emit('connect-machine', machineName)
    }

    watch(
      () => [props.modelValue, props.initialSection],
      ([open, initial]) => {
        if (open) {
          section.value = resolveSection(initial)
          markMounted(section.value)
          searchQuery.value = ''
          focusSetting.value = ''
        } else {
          mountedPanels.system = false
          mountedPanels.machines = false
          mountedPanels.env = false
          mountedPanels.proxy = false
          mountedPanels.portforwards = false
          mountedPanels.shortcuts = false
          mountedPanels.mcp = false
        }
      },
      { immediate: true },
    )

    watch(section, (id) => markMounted(id))

    const handleClose = () => {
      visibleProxy.value = false
      emit('machines-closed')
    }

    return {
      visibleProxy,
      section,
      searchQuery,
      catalogHits,
      filteredNavGroups,
      focusSetting,
      jumpTo,
      sectionLabel,
      navGroups,
      currentTitle,
      isSystemSection,
      mountedPanels,
      panelCache,
      handleClose,
      onConnectMachine,
    }
  },
}
</script>

<style scoped>
.settings-hub {
  display: flex;
  height: min(78vh, 760px);
  min-height: 480px;
}

.hub-nav {
  width: var(--nav-width, 224px);
  flex-shrink: 0;
  padding: var(--space-5) var(--space-4);
  border-right: 1px solid var(--material-hairline, var(--border));
  background: color-mix(in oklch, var(--bg) 62%, var(--surface-2));
  display: flex;
  flex-direction: column;
  gap: var(--space-1);
  overflow-y: auto;
}

.hub-search {
  padding: 0 4px 8px;
}

.hub-hits {
  display: flex;
  flex-direction: column;
  gap: 2px;
  margin-bottom: 8px;
  max-height: 180px;
  overflow-y: auto;
}

.hub-hit {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 1px;
  width: 100%;
  padding: 6px 10px;
  border: none;
  border-radius: 8px;
  background: transparent;
  color: var(--fg);
  cursor: pointer;
  text-align: left;
}

.hub-hit:hover,
.hub-hit.active {
  background: var(--accent-soft);
}

.hub-hit-label {
  font-size: var(--type-body-size);
  line-height: var(--type-body-line);
  letter-spacing: var(--type-body-track);
  font-weight: 500;
}

.hub-hit-sec {
  font-size: var(--type-footnote-size);
  line-height: var(--type-footnote-line);
  letter-spacing: var(--type-footnote-track);
  color: var(--muted);
}

.hub-nav-sep {
  height: 1px;
  margin: 8px 8px;
  background: var(--border);
  flex-shrink: 0;
}

.hub-nav-item {
  display: flex;
  align-items: center;
  gap: var(--space-4);
  width: 100%;
  min-height: var(--hit-min);
  padding: var(--space-3) var(--space-4);
  border: none;
  border-radius: var(--radius-md);
  background: transparent;
  color: var(--fg-2);
  font-size: var(--type-body-size);
  line-height: var(--type-body-line);
  letter-spacing: var(--type-body-track);
  cursor: pointer;
  text-align: left;
  transition: background-color var(--motion-fast) var(--ease-standard),
    color var(--motion-instant) var(--ease-standard),
    transform var(--motion-fast) var(--ease-standard);
}

.hub-nav-item:hover {
  background: color-mix(in oklch, var(--fg) 6%, transparent);
  color: var(--fg);
}

.hub-nav-item:active {
  transform: scale(0.98);
}

.hub-nav-item.active {
  background: var(--accent-soft);
  color: var(--accent);
  font-weight: 600;
}

.hub-main {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  background: var(--surface);
}

.hub-main-title {
  flex-shrink: 0;
  padding: var(--space-6) var(--space-7) var(--space-5);
  font-size: var(--type-title2-size);
  line-height: var(--type-title2-line);
  letter-spacing: var(--type-title2-track);
  font-weight: 600;
  color: var(--fg);
  border-bottom: 1px solid var(--material-hairline, var(--border));
}

.hub-main-body {
  flex: 1;
  min-height: 0;
  overflow: hidden;
  padding: 4px 20px 12px;
  display: flex;
  flex-direction: column;
}

.hub-main-body > * {
  flex: 1;
  min-height: 0;
}

.hub-main-body--mcp {
  padding-top: 10px;
}

.hub-main-body--scroll {
  overflow: hidden;
  padding-right: 12px;
}

.hub-main-body--scroll > .mcp-hub {
  overflow-y: auto;
  overflow-x: hidden;
}
</style>

<style>
.settings-hub-dialog.el-dialog {
  overflow: hidden;
  display: flex;
  flex-direction: column;
  max-height: 92vh;
  /* 外框仅装饰，暗色下易在侧栏底角露出异色描边；靠阴影区分即可 */
  border: none;
  background: var(--surface);
  --el-dialog-bg-color: var(--surface);
  box-shadow: var(--shadow-lg);
}

.settings-hub-dialog .el-dialog__header {
  flex-shrink: 0;
  background: var(--surface);
  border-bottom: 1px solid var(--border);
}

.settings-hub-dialog .el-dialog__body {
  padding: 0;
  flex: 1;
  min-height: 0;
  overflow: hidden;
  background: var(--surface);
}
</style>
