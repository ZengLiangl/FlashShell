<template>
  <div
    v-if="showToolbar"
    class="shell-floating-bar-wrap"
  >
    <div
      class="shell-floating-dock"
      :class="{ 'is-engaged': isEngaged }"
    >
      <ShellActionToolbar
        :connected-count="connectedCount"
        :broadcast-enabled="broadcastEnabled"
        :compose-enabled="composeEnabled"
        :show-left-panel="showLeftPanel"
        :left-panel-open="leftPanelOpen"
        :left-panel-label="leftPanelLabel"
        :file-panel-expanded="filesExpanded"
        :active-is-local="activeIsLocal"
        :tunnel-dialog-visible="tunnelDialogVisible"
        :has-active-tunnel="hasActiveTunnel"
        :transfer-active-count="transferActiveCount"
        :transfer-summary="transferSummary"
        :search-visible="searchVisible"
        :transfer-visible="transferVisible"
        :command-palette-visible="commandPaletteVisible"
        @toggle-broadcast="$emit('toggle-broadcast')"
        @toggle-compose="$emit('toggle-compose')"
        @toggle-left-panel="$emit('toggle-left-panel')"
        @toggle-files="$emit('toggle-files')"
        @open-tunnels="$emit('open-tunnels')"
        @toggle-search="$emit('toggle-search')"
        @open-command-palette="$emit('open-command-palette')"
        @open-transfer="$emit('open-transfer')"
        @clear="$emit('clear')"
      />
    </div>
  </div>
</template>

<script>
import { computed } from 'vue'
import ShellActionToolbar from './ShellActionToolbar.vue'

export default {
  name: 'ShellStatusBar',
  components: { ShellActionToolbar },
  emits: [
    'open-tunnels',
    'toggle-files',
    'toggle-search',
    'clear',
    'toggle-broadcast',
    'toggle-compose',
    'toggle-left-panel',
    'open-command-palette',
    'open-transfer',
  ],
  props: {
    connectedCount: { type: Number, default: 0 },
    activeTabLabel: { type: String, default: '' },
    tunnels: { type: Array, default: () => [] },
    appInfo: { type: String, default: 'FlashShell · Shell' },
    showToolbar: { type: Boolean, default: false },
    broadcastEnabled: { type: Boolean, default: false },
    composeEnabled: { type: Boolean, default: false },
    showLeftPanel: { type: Boolean, default: false },
    leftPanelOpen: { type: Boolean, default: false },
    leftPanelLabel: { type: String, default: '监控' },
    filesExpanded: { type: Boolean, default: false },
    activeIsLocal: { type: Boolean, default: false },
    activeConnected: { type: Boolean, default: false },
    transferActiveCount: { type: Number, default: 0 },
    transferSummary: {
      type: Object,
      default: () => ({ activeCount: 0, percent: 0, speedText: '', direction: '' }),
    },
    searchVisible: { type: Boolean, default: false },
    transferVisible: { type: Boolean, default: false },
    commandPaletteVisible: { type: Boolean, default: false },
    tunnelDialogVisible: { type: Boolean, default: false },
  },
  setup(props) {
    const hasActiveTunnel = computed(() => (props.tunnels || []).some((t) => t.active))
    const isEngaged = computed(() => (
      props.transferActiveCount > 0 ||
      props.transferVisible ||
      props.broadcastEnabled ||
      props.searchVisible ||
      props.composeEnabled
    ))

    return { hasActiveTunnel, isEngaged }
  },
}
</script>

<style scoped>
.shell-floating-bar-wrap {
  position: absolute;
  left: 0;
  right: 0;
  bottom: 12px;
  z-index: 30;
  display: flex;
  justify-content: center;
  padding: 0 16px;
  pointer-events: none;
}

.shell-floating-dock {
  pointer-events: auto;
  display: inline-flex;
  align-items: center;
  gap: 0;
  max-width: 100%;
  height: 36px;
  padding: 0 6px;
  border-radius: 12px;
  background: var(--material-popover-bg, color-mix(in oklch, var(--surface) 88%, transparent));
  backdrop-filter: var(--material-popover-blur, blur(20px) saturate(175%));
  -webkit-backdrop-filter: var(--material-popover-blur, blur(20px) saturate(175%));
  border: 1px solid var(--material-hairline, var(--border));
  box-shadow:
    0 1px 0 var(--material-sheen, transparent) inset,
    0 8px 24px -8px color-mix(in oklch, #000 22%, transparent);
  color: var(--fg, var(--app-text));
  opacity: 0.84;
  transition:
    opacity 180ms var(--ease-standard, cubic-bezier(0.23, 1, 0.32, 1)),
    transform 180ms var(--ease-standard, cubic-bezier(0.23, 1, 0.32, 1)),
    background-color 180ms var(--ease-standard, cubic-bezier(0.23, 1, 0.32, 1)),
    border-color 180ms var(--ease-standard, cubic-bezier(0.23, 1, 0.32, 1)),
    box-shadow 180ms var(--ease-standard, cubic-bezier(0.23, 1, 0.32, 1));
}

.shell-floating-dock:hover,
.shell-floating-dock:focus-within,
.shell-floating-dock.is-engaged {
  opacity: 1;
  background: var(--surface, var(--app-panel-bg));
  border-color: var(--border-strong, var(--app-border));
  box-shadow:
    0 1px 0 var(--material-sheen, transparent) inset,
    0 10px 28px -8px color-mix(in oklch, #000 28%, transparent);
}

.shell-floating-dock:hover {
  transform: translateY(-1px);
}

.dock-session-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  max-width: 140px;
  font-family: var(--font-ui);
  font-size: 12px;
  font-weight: 500;
  color: var(--fg, var(--app-text));
  user-select: none;
  flex-shrink: 0;
}

.dock-session-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--muted, var(--app-text-muted));
  opacity: 0.55;
  flex-shrink: 0;
}

.dock-session-dot.is-online {
  opacity: 1;
  background: var(--success, #34c759);
  box-shadow: 0 0 6px color-mix(in srgb, var(--success, #34c759) 55%, transparent);
}

.dock-session-name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.dock-sep {
  width: 1px;
  height: 15px;
  background: var(--border, var(--app-border));
  flex-shrink: 0;
}

/* 融入玻璃胶囊：去掉工具栏内层重复边框与背景，完全跟随深浅主题变量 */
.shell-floating-dock :deep(.shell-action-toolbar) {
  background: transparent;
  border: none;
  padding: 0;
  height: 28px;
}

.shell-floating-dock :deep(.tool-btn) {
  color: var(--muted, var(--app-text-secondary));
}

.shell-floating-dock :deep(.tool-btn:hover) {
  color: var(--fg, var(--app-text));
  background: color-mix(in oklch, var(--fg, var(--app-text)) 8%, transparent);
}

.shell-floating-dock :deep(.tool-btn.active) {
  color: var(--accent, var(--app-accent-color));
  background: var(--accent-soft, color-mix(in oklch, var(--accent) 14%, transparent));
}

.shell-floating-dock :deep(.tool-divider) {
  background: var(--border, var(--app-border));
}
</style>
