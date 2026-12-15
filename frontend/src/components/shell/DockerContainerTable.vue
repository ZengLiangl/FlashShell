<template>
  <div class="docker-ct-table">
    <div class="docker-ct-head" role="row">
      <span class="c1">容器</span>
      <span class="c2">镜像</span>
      <span class="c3">CPU / 内存</span>
      <span class="c4">端口</span>
      <span class="c5">运行</span>
      <span class="c6">操作</span>
    </div>
    <div
      v-for="c in containers"
      :key="c.id"
      class="docker-ct-row"
      :class="{ 'is-busy': busyId === c.id }"
      role="row"
    >
      <div class="c1 ct-name-cell">
        <span class="ct-status-dot" :class="`is-${c.state}`" :title="stateLabel(c.state)" :aria-label="stateLabel(c.state)" />
        <div class="ct-name-wrap">
          <span class="ct-name" :title="c.name">{{ c.name || '—' }}</span>
          <div class="ct-meta">
            <span v-if="c.project" class="ct-project">{{ c.project }}</span>
            <span v-if="c.workDir" class="ct-dir" :title="c.workDir">{{ c.workDir }}</span>
          </div>
        </div>
      </div>
      <div class="c2 ct-mono" :title="c.image">{{ displayImage(c) }}</div>
      <div class="c3 ct-stats">
        <div class="ct-cpu">{{ cpuText(c.cpuPercent) || '—' }}</div>
        <div class="ct-mem">{{ c.memUsage || '—' }}</div>
      </div>
      <div class="c4 ct-ports" :title="portText(c.ports)">{{ portText(c.ports) || '—' }}</div>
      <div class="c5 ct-uptime">{{ isRunning(c.state) ? formatUptimeZh(c.uptimeSec) : stateLabel(c.state) }}</div>
      <div class="c6 ct-actions">
        <button type="button" class="ct-action" :disabled="busyId === c.id" @click="$emit('terminal', c)">终端</button>
        <button type="button" class="ct-action" :disabled="busyId === c.id" @click="$emit('logs', c)">日志</button>
        <button
          v-if="isRunning(c.state)"
          type="button"
          class="ct-action"
          :disabled="busyId === c.id"
          @click="$emit('action', c, 'restart')"
        >重启</button>
        <button
          v-else-if="['exited', 'created', 'dead'].includes(c.state)"
          type="button"
          class="ct-action"
          :disabled="busyId === c.id"
          @click="$emit('action', c, 'start')"
        >启动</button>
        <el-dropdown trigger="click" @command="(cmd) => onCommand(c, cmd)">
          <button type="button" class="ct-action ct-more" :disabled="busyId === c.id" aria-label="更多操作">
            <el-icon><MoreFilled /></el-icon>
          </button>
          <template #dropdown>
            <el-dropdown-menu>
              <template v-if="isRunning(c.state)">
                <el-dropdown-item command="stop">停止</el-dropdown-item>
                <el-dropdown-item command="pause">暂停</el-dropdown-item>
                <el-dropdown-item command="restart">重启</el-dropdown-item>
              </template>
              <template v-else-if="c.state === 'paused'">
                <el-dropdown-item command="unpause">继续</el-dropdown-item>
                <el-dropdown-item command="stop">停止</el-dropdown-item>
              </template>
              <template v-else-if="['exited', 'created', 'dead'].includes(c.state)">
                <el-dropdown-item command="start">启动</el-dropdown-item>
                <el-dropdown-item command="remove" divided>删除</el-dropdown-item>
              </template>
            </el-dropdown-menu>
          </template>
        </el-dropdown>
      </div>
    </div>
  </div>
</template>

<script>
import { MoreFilled } from '@element-plus/icons-vue'
import { stateLabel, isRunning, portText, cpuText, formatUptimeZh, shortImageId } from '../../utils/dockerFormat'

export default {
  name: 'DockerContainerTable',
  components: { MoreFilled },
  props: {
    containers: { type: Array, default: () => [] },
    busyId: { type: String, default: '' },
  },
  emits: ['action', 'logs', 'terminal'],
  setup() {
    return { stateLabel, isRunning, portText, cpuText, formatUptimeZh }
  },
  methods: {
    displayImage(c) {
      const img = c.image || ''
      // sha256:… 或被截断的镜像 ID 原样显示（截断显示更友好）
      if (img.startsWith('sha256:')) return shortImageId(img, 12) + '…'
      return img
    },
    onCommand(c, cmd) {
      this.$emit('action', c, cmd)
    },
  },
}
</script>

<style scoped>
.docker-ct-table {
  min-width: 960px;
  font-size: 13px;
}
.docker-ct-head,
.docker-ct-row {
  display: grid;
  grid-template-columns: minmax(180px, 2.2fr) minmax(120px, 1.3fr) minmax(96px, 1fr) minmax(120px, 1.2fr) minmax(64px, 0.6fr) auto;
  align-items: center;
  column-gap: 12px;
}
.docker-ct-head {
  padding: 0 12px;
  color: var(--fd-text-dim, #8a8f98);
  font-size: 12px;
  height: 34px;
  border-bottom: 1px solid var(--fd-border, rgba(255,255,255,0.08));
}
.docker-ct-row {
  padding: 10px 12px;
  border-bottom: 1px solid var(--fd-border, rgba(255,255,255,0.06));
}
.docker-ct-row:hover {
  background: var(--fd-hover, rgba(255,255,255,0.03));
}
.ct-name-cell {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}
.ct-status-dot {
  flex: none;
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: var(--fd-muted, #6b7280);
}
.ct-status-dot.is-running { background: #34d399; }
.ct-status-dot.is-restarting { background: #fbbf24; }
.ct-status-dot.is-paused { background: #f59e0b; }
.ct-status-dot.is-exited,
.ct-status-dot.is-created,
.ct-status-dot.is-dead { background: #6b7280; }
.ct-name-wrap { min-width: 0; }
.ct-name {
  display: block;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--fd-text, #e5e7eb);
}
.ct-meta {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-top: 3px;
  min-width: 0;
}
.ct-project {
  flex: none;
  padding: 0 5px;
  border: 1px solid #f59e0b;
  border-radius: 4px;
  color: #f59e0b;
  font-size: 11px;
  line-height: 16px;
}
.ct-dir {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--fd-text-dim, #8a8f98);
  font-size: 12px;
}
.ct-mono {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--fd-text, #e5e7eb);
  font-family: var(--fd-mono, ui-monospace, SFMono-Regular, Menlo, monospace);
  font-size: 12px;
}
.ct-stats { line-height: 1.5; }
.ct-cpu { color: #fb923c; font-variant-numeric: tabular-nums; }
.ct-mem { color: var(--fd-text-dim, #9ca3af); font-variant-numeric: tabular-nums; }
.ct-ports {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--fd-text-dim, #9ca3af);
  font-family: var(--fd-mono, ui-monospace, Menlo, monospace);
  font-size: 12px;
}
.ct-uptime {
  color: var(--fd-text, #e5e7eb);
  font-variant-numeric: tabular-nums;
}
.ct-actions {
  display: flex;
  align-items: center;
  gap: 4px;
  white-space: nowrap;
}
.ct-action {
  border: none;
  background: transparent;
  color: var(--fd-accent, #60a5fa);
  font-size: 12px;
  padding: 3px 6px;
  border-radius: 4px;
  cursor: pointer;
}
.ct-action:hover:not(:disabled) { background: var(--fd-hover, rgba(255,255,255,0.06)); }
.ct-action:disabled { color: var(--fd-text-dim, #6b7280); cursor: not-allowed; }
.ct-action.ct-more { display: inline-flex; align-items: center; }
</style>
