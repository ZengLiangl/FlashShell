<template>
  <div class="shell-landing">
    <div class="shell-landing-inner">
      <header class="shell-landing-hero">
        <h1 class="shell-landing-title">开始会话</h1>
        <p class="shell-landing-lead">从最近连接快速重连，或打开本机终端 / 机器列表</p>
      </header>

      <div class="app-toolbar shell-landing-toolbar">
        <el-input
          ref="searchInputRef"
          v-model="keyword"
          clearable
          size="large"
          class="app-toolbar-search"
          placeholder="搜索机器名 / 地址，回车连接第一条"
          @keydown.enter.prevent="connectFirst"
        >
          <template #prefix>
            <el-icon><Search /></el-icon>
          </template>
        </el-input>
      </div>

      <div class="shell-landing-actions">
        <button type="button" class="shell-landing-action" @click="$emit('add-local')">
          <span class="shell-landing-action-icon" aria-hidden="true">
            <el-icon :size="18"><Monitor /></el-icon>
          </span>
          <span class="shell-landing-action-copy">
            <b>本机终端</b>
            <span>打开本地 Shell</span>
          </span>
        </button>
        <button type="button" class="shell-landing-action" @click="$emit('open-picker', 'machines')">
          <span class="shell-landing-action-icon" aria-hidden="true">
            <el-icon :size="18"><Connection /></el-icon>
          </span>
          <span class="shell-landing-action-copy">
            <b>连接机器</b>
            <span>从主机列表选择</span>
          </span>
        </button>
        <button type="button" class="shell-landing-action" @click="$emit('add-machine')">
          <span class="shell-landing-action-icon" aria-hidden="true">
            <el-icon :size="18"><Plus /></el-icon>
          </span>
          <span class="shell-landing-action-copy">
            <b>新增机器</b>
            <span>添加 SSH 主机</span>
          </span>
        </button>
      </div>

      <div v-if="!records.length" class="app-empty shell-landing-empty">
        <p class="app-empty-title">暂无连接历史</p>
        <p class="app-empty-desc">连过的主机会出现在这里，方便下次一键重连</p>
        <el-button type="primary" @click="$emit('open-picker', 'machines')">打开连接</el-button>
      </div>

      <div v-else class="shell-landing-list">
        <ShellHistoryList
          embedded
          :records="records"
          :machines="machines"
          :sessions="sessions"
          :workspace-sessions="workspaceSessions"
          :keyword="keyword"
          @connect="onRowConnect"
          @edit-machine="(m) => $emit('edit-machine', m)"
          @clear="$emit('clear')"
          @remove="(row) => $emit('remove', row)"
        />
      </div>
    </div>
  </div>
</template>

<script>
import { nextTick, onMounted, ref, watch } from 'vue'
import { Search, Plus, Monitor, Connection } from '@element-plus/icons-vue'
import ShellHistoryList from './ShellHistoryList.vue'

function filterHistoryRecords(records, keyword) {
  const kw = String(keyword || '').trim().toLowerCase()
  const list = records || []
  if (!kw) return list
  return list.filter((row) => {
    const hay = `${row.machineName || ''} ${row.user || ''} ${row.host || ''} ${row.port || ''}`.toLowerCase()
    return hay.includes(kw)
  })
}

export default {
  name: 'ShellConnectionHistory',
  components: { Search, Plus, Monitor, Connection, ShellHistoryList },
  props: {
    records: { type: Array, default: () => [] },
    machines: { type: Array, default: () => [] },
    sessions: { type: Array, default: () => [] },
    workspaceSessions: { type: Array, default: () => [] },
    active: { type: Boolean, default: true },
  },
  emits: ['connect', 'open-picker', 'clear', 'remove', 'add-machine', 'add-local', 'edit-machine'],
  setup(props, { emit }) {
    const keyword = ref('')
    const searchInputRef = ref(null)

    const focusSearch = () => {
      const run = () => {
        const inst = searchInputRef.value
        if (inst && typeof inst.focus === 'function') {
          inst.focus()
          return
        }
        const el = inst?.$el?.querySelector?.('input') || inst?.input
        if (el && typeof el.focus === 'function') el.focus()
      }
      nextTick(() => {
        run()
        requestAnimationFrame(run)
      })
    }

    onMounted(focusSearch)
    watch(
      () => props.active,
      (v) => {
        if (v) focusSearch()
      },
    )

    const onRowConnect = (name) => emit('connect', name)

    const connectFirst = () => {
      const first = filterHistoryRecords(props.records, keyword.value)[0]
      if (first) onRowConnect(first.machineName)
    }

    return {
      keyword,
      searchInputRef,
      onRowConnect,
      connectFirst,
    }
  },
}
</script>

<style scoped>
.shell-landing {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  background: var(--app-bg);
  overflow: hidden;
}

.shell-landing-inner {
  flex: 1;
  min-height: 0;
  width: 100%;
  max-width: 780px;
  margin: 0 auto;
  padding: 40px 32px 28px;
  display: flex;
  flex-direction: column;
  gap: 18px;
  box-sizing: border-box;
}

.shell-landing-hero {
  flex-shrink: 0;
}

.shell-landing-title {
  margin: 0;
  font-size: var(--type-title1-size, 21px);
  line-height: var(--type-title1-line, 1.24);
  letter-spacing: var(--type-title1-track, -0.02em);
  font-weight: 650;
  color: var(--app-text);
}

.shell-landing-lead {
  margin: 6px 0 0;
  font-size: var(--type-body-size, 13px);
  line-height: var(--type-body-line, 1.42);
  letter-spacing: var(--type-body-track, -0.004em);
  color: var(--app-text-muted);
}

.shell-landing-toolbar {
  flex-shrink: 0;
}

.shell-landing-toolbar :deep(.el-input__wrapper) {
  height: 38px !important;
  min-height: 38px !important;
  padding: 0 14px;
  border-radius: 12px;
  background: var(--surface, var(--app-panel-bg));
  box-shadow:
    0 0 0 1px var(--border, var(--app-border)) inset,
    0 1px 0 var(--material-sheen, transparent) inset,
    var(--shadow-sm);
  transition: box-shadow var(--motion-fast, 150ms) var(--ease-out, ease);
}

.shell-landing-toolbar :deep(.el-input__wrapper.is-focus) {
  box-shadow: 0 0 0 1px var(--accent) inset, var(--focus-ring) !important;
}

.shell-landing-toolbar :deep(.el-input__inner) {
  height: 36px !important;
  line-height: 36px !important;
  font-size: var(--type-body-size, 13px);
}

.shell-landing-actions {
  flex-shrink: 0;
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: var(--space-5, 12px);
}

.shell-landing-action {
  display: flex;
  align-items: center;
  gap: var(--space-5, 12px);
  min-height: 66px;
  padding: 12px 14px;
  border: 1px solid color-mix(in oklch, var(--border, var(--app-border)) 88%, transparent);
  border-radius: 14px;
  background: var(--app-panel-bg);
  box-shadow: 0 1px 0 var(--material-sheen, transparent) inset, var(--shadow-sm);
  color: inherit;
  text-align: left;
  cursor: pointer;
  transition:
    background-color var(--motion-fast, 150ms) var(--ease-out, ease),
    border-color var(--motion-fast, 150ms) var(--ease-out, ease),
    box-shadow var(--motion-base, 200ms) var(--ease-out, ease),
    transform var(--motion-fast, 150ms) var(--ease-out, ease);
}

@media (hover: hover) and (pointer: fine) {
  .shell-landing-action:hover {
    border-color: color-mix(in oklch, var(--accent) 44%, var(--border));
    background: var(--app-panel-bg);
    box-shadow: 0 1px 0 var(--material-sheen, transparent) inset, var(--shadow-md);
    transform: translateY(-1.5px);
  }
}

.shell-landing-action:active {
  transform: translateY(0) scale(0.985);
}

.shell-landing-action-icon {
  width: 36px;
  height: 36px;
  border-radius: 10px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
  color: var(--app-accent-color);
  background: linear-gradient(145deg, color-mix(in oklch, var(--accent) 18%, var(--surface)), var(--accent-soft));
  border: 1px solid color-mix(in oklch, var(--accent) 22%, transparent);
}

.shell-landing-action-copy {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}

.shell-landing-action-copy b {
  font-size: var(--type-headline-size, 13px);
  line-height: var(--type-headline-line, 1.36);
  letter-spacing: var(--type-headline-track, -0.008em);
  font-weight: 600;
  color: var(--app-text);
}

.shell-landing-action-copy span {
  font-size: var(--type-callout-size, 12px);
  line-height: var(--type-callout-line, 1.36);
  color: var(--app-text-muted);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.shell-landing-empty {
  flex: 1;
  min-height: 180px;
}

.shell-landing-list {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
}

.shell-landing-list :deep(.history-list-wrap) {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
}

.shell-landing-list :deep(.history-scroll) {
  flex: 1;
}

@media (max-width: 640px) {
  .shell-landing-inner {
    padding: 24px 16px 20px;
  }

  .shell-landing-actions {
    grid-template-columns: 1fr;
  }
}
</style>
