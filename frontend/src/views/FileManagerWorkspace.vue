<template>
  <div class="fmw">
    <header class="fmw-top">
      <div class="fmw-tabs">
        <div
          v-for="t in tabs"
          :key="t.id"
          class="fmw-tab"
          :class="{ active: t.id === activeTabId }"
          :title="tabTitle(t)"
          @click="activeTabId = t.id"
          @mousedown.middle.prevent="closeTab(t.id)"
        >
          <span class="fmw-tab-dot" :class="{ on: !!t.session }" />
          <span class="fmw-tab-name">{{ tabTitle(t) }}</span>
          <button type="button" class="fmw-tab-close" aria-label="关闭标签" @click.stop="closeTab(t.id)">
            <el-icon><Close /></el-icon>
          </button>
        </div>
        <el-tooltip content="新标签" placement="bottom">
          <button type="button" class="fmw-tab-add" @click="addTab()">
            <el-icon><Plus /></el-icon>
          </button>
        </el-tooltip>
      </div>
      <div class="fmw-tools">
        <el-input
          v-model="filter"
          size="small"
          class="fmw-search"
          placeholder="筛选当前栏"
          clearable
          :prefix-icon="Search"
        />
        <div class="icon-actions icon-actions--sm">
          <el-tooltip content="文件夹同步" placement="bottom">
            <el-button size="small" text :disabled="!activeTab?.session" @click="openSync">
              <el-icon><Refresh /></el-icon>
            </el-button>
          </el-tooltip>
          <el-tooltip content="传输中心" placement="bottom">
            <el-button
              size="small"
              text
              data-transfer-anchor
              :type="transferVisible || transferActiveCount ? 'primary' : ''"
              @click="transferVisible = !transferVisible"
            >
              <el-badge :value="transferActiveCount" :hidden="!transferActiveCount" :max="99" class="fmw-badge">
                <el-icon><Sort /></el-icon>
              </el-badge>
            </el-button>
          </el-tooltip>
          <el-tooltip :content="showInspector ? '隐藏详细信息' : '显示详细信息'" placement="bottom">
            <el-button size="small" text :type="showInspector ? 'primary' : ''" @click="showInspector = !showInspector">
              <el-icon><InfoFilled /></el-icon>
            </el-button>
          </el-tooltip>
          <el-tooltip content="文件传输设置" placement="bottom">
            <el-button size="small" text @click="$emit('open-settings', 'sftp')">
              <el-icon><Setting /></el-icon>
            </el-button>
          </el-tooltip>
        </div>
      </div>
    </header>

    <div class="fmw-body">
      <FileManagerTab
        v-for="t in tabs"
        v-show="t.id === activeTabId"
        :key="t.id"
        :ref="(el) => setTabRef(t.id, el)"
        :active="active && t.id === activeTabId"
        :machines="machines"
        :filter="t.id === activeTabId ? filter : ''"
        :show-inspector="showInspector"
        @session-change="(s) => { t.session = s }"
        @toggle-inspector="(v) => { showInspector = v }"
      />
    </div>

    <ShellTransferPanel
      v-model="transferVisible"
      :auto-open="active"
      @active-change="(n) => { transferActiveCount = n }"
    />
  </div>
</template>

<script>
import { computed, nextTick, reactive, ref } from 'vue'
import {
  Close, InfoFilled, Plus, Refresh, Search, Setting, Sort,
} from '@element-plus/icons-vue'
import FileManagerTab from '../components/files/FileManagerTab.vue'
import ShellTransferPanel from '../components/shell/ShellTransferPanel.vue'

let tabSeq = 0
const newTab = () => reactive({ id: `fmt-${++tabSeq}`, session: null })

export default {
  name: 'FileManagerWorkspace',
  components: { FileManagerTab, ShellTransferPanel, Close, InfoFilled, Plus, Refresh, Setting, Sort },
  props: {
    active: { type: Boolean, default: false },
    machines: { type: Array, default: () => [] },
  },
  emits: ['open-settings'],
  setup(props, { expose }) {
    const tabs = ref([newTab()])
    const activeTabId = ref(tabs.value[0].id)
    const filter = ref('')
    const showInspector = ref(false)
    const transferVisible = ref(false)
    const transferActiveCount = ref(0)
    const tabRefs = new Map()

    const activeTab = computed(() => tabs.value.find((t) => t.id === activeTabId.value) || null)

    const setTabRef = (id, el) => {
      if (el) tabRefs.set(id, el)
      else tabRefs.delete(id)
    }

    const tabTitle = (t) => t.session?.label || '新标签'

    const addTab = () => {
      const t = newTab()
      tabs.value.push(t)
      activeTabId.value = t.id
      filter.value = ''
      return t
    }

    const closeTab = (id) => {
      const idx = tabs.value.findIndex((t) => t.id === id)
      if (idx < 0) return
      tabs.value.splice(idx, 1)
      if (!tabs.value.length) tabs.value.push(newTab())
      if (activeTabId.value === id) {
        activeTabId.value = tabs.value[Math.min(idx, tabs.value.length - 1)].id
      }
    }

    const openSync = () => tabRefs.get(activeTabId.value)?.openSync()

    /** 外部请求打开：优先复用空闲的当前标签，否则新开标签 */
    const openRequest = async (detail) => {
      const spec = {}
      if (detail?.serverId) spec.serverId = detail.serverId
      else if (detail?.machineName) spec.machineName = detail.machineName
      else return
      const target = activeTab.value && !activeTab.value.session ? activeTab.value : addTab()
      activeTabId.value = target.id
      await nextTick()
      await tabRefs.get(target.id)?.connect(spec)
    }

    expose({ openRequest })

    return {
      tabs,
      activeTabId,
      activeTab,
      filter,
      showInspector,
      transferVisible,
      transferActiveCount,
      setTabRef,
      tabTitle,
      addTab,
      closeTab,
      openSync,
      Search,
    }
  },
}
</script>

<style scoped>
.fmw {
  display: flex;
  flex-direction: column;
  flex: 1;
  min-width: 0;
  min-height: 0;
  background: var(--app-bg);
}

.fmw-top {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-shrink: 0;
  min-height: 40px;
  padding: 4px 10px 0;
  border-bottom: 1px solid color-mix(in oklch, var(--app-border) 80%, transparent);
  background: var(--app-panel-bg);
}

.fmw-tabs {
  display: flex;
  align-items: flex-end;
  gap: 2px;
  flex: 1;
  min-width: 0;
  overflow-x: auto;
  scrollbar-width: none;
}

.fmw-tabs::-webkit-scrollbar {
  display: none;
}

.fmw-tab {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
  max-width: 220px;
  height: 32px;
  padding: 0 6px 0 10px;
  border: 1px solid transparent;
  border-bottom: none;
  border-radius: var(--app-radius-md, 8px) var(--app-radius-md, 8px) 0 0;
  color: var(--app-text-secondary);
  font-size: 12.5px;
  cursor: default;
  transition: background-color 0.12s ease, color 0.12s ease;
}

.fmw-tab:hover {
  background: var(--app-accent-bg);
}

.fmw-tab.active {
  border-color: color-mix(in oklch, var(--app-border) 80%, transparent);
  background: var(--app-bg);
  color: var(--app-text);
  font-weight: 600;
}

.fmw-tab-dot {
  flex-shrink: 0;
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: color-mix(in oklch, var(--app-text) 22%, transparent);
}

.fmw-tab-dot.on {
  background: var(--el-color-success, #67c23a);
}

.fmw-tab-name {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.fmw-tab-close,
.fmw-tab-add {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
  width: 18px;
  height: 18px;
  padding: 0;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: var(--app-text-muted);
  cursor: pointer;
}

.fmw-tab-close {
  opacity: 0;
}

.fmw-tab:hover .fmw-tab-close,
.fmw-tab.active .fmw-tab-close {
  opacity: 1;
}

.fmw-tab-close:hover,
.fmw-tab-add:hover {
  background: color-mix(in oklch, var(--app-text) 10%, transparent);
  color: var(--app-text);
}

.fmw-tab-add {
  width: 26px;
  height: 26px;
  margin: 0 0 3px 4px;
}

.fmw-tools {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;
  padding-bottom: 4px;
}

.fmw-tools .el-button + .el-button {
  margin-left: 0;
}

.fmw-search {
  width: 180px;
}

.fmw-badge :deep(.el-badge__content) {
  transform: translate(60%, -40%) scale(0.85);
}

.fmw-body {
  display: flex;
  flex: 1;
  min-height: 0;
}

.fmw-body > * {
  flex: 1;
}
</style>
