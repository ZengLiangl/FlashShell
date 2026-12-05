<template>
  <div v-if="visible" class="shell-conn-overlay" :class="statusClass">
    <div class="conn-card">
      <div class="conn-icon" aria-hidden="true">
        <el-icon v-if="status === 'connecting' || status === 'reconnecting'" class="is-loading" :size="28"><Loading /></el-icon>
        <el-icon v-else-if="status === 'disconnected'" :size="28"><WarningFilled /></el-icon>
        <el-icon v-else :size="28"><Monitor /></el-icon>
      </div>
      <div class="conn-title">{{ title }}</div>
      <div v-if="subtitle" class="conn-sub">{{ subtitle }}</div>
      <div v-if="jumpHint" class="conn-jump">{{ jumpHint }}</div>
      <ol v-if="status === 'connecting' || status === 'reconnecting'" class="conn-stages">
        <li v-for="s in stages" :key="s.id" :class="{ active: s.id === activeStage, done: s.done }">
          {{ s.label }}
        </li>
      </ol>
      <div v-if="status === 'connecting' || status === 'reconnecting'" class="conn-progress">
        <div class="conn-progress-bar" />
      </div>
      <div v-if="status === 'disconnected'" class="conn-actions">
        <el-button type="primary" size="small" @click="$emit('reconnect')">重新连接</el-button>
        <span class="conn-hint">或按 Enter 重连</span>
      </div>
    </div>
  </div>
</template>

<script>
import { computed, ref, watch, onUnmounted } from 'vue'
import { Loading, WarningFilled, Monitor } from '@element-plus/icons-vue'

const STAGE_DEFS = [
  { id: 'resolve', label: '解析目标与跳板' },
  { id: 'dial', label: '建立 TCP / 代理' },
  { id: 'auth', label: 'SSH 认证' },
  { id: 'session', label: '打开终端会话' },
]

export default {
  name: 'ShellConnectionOverlay',
  components: { Loading, WarningFilled, Monitor },
  props: {
    status: { type: String, default: '' }, // connecting | reconnecting | disconnected | ''
    machineName: { type: String, default: '' },
    host: { type: String, default: '' },
    user: { type: String, default: '' },
    jumpChain: { type: Array, default: () => [] },
    proxyJump: { type: String, default: '' },
    reconnectAttempt: { type: Number, default: 0 },
    reconnectMax: { type: Number, default: 0 },
    reconnectDelaySec: { type: Number, default: 0 },
  },
  emits: ['reconnect'],
  setup(props) {
    const stageIndex = ref(0)
    let timer = null

    const clearTimer = () => {
      if (timer) {
        clearInterval(timer)
        timer = null
      }
    }

    watch(
      () => props.status,
      (st) => {
        clearTimer()
        stageIndex.value = 0
        if (st === 'connecting' || st === 'reconnecting') {
          timer = setInterval(() => {
            if (stageIndex.value < STAGE_DEFS.length - 1) stageIndex.value += 1
          }, 900)
        }
      },
      { immediate: true },
    )
    onUnmounted(clearTimer)

    const stages = computed(() =>
      STAGE_DEFS.map((s, i) => ({
        ...s,
        done: i < stageIndex.value,
      })),
    )
    const activeStage = computed(() => STAGE_DEFS[Math.min(stageIndex.value, STAGE_DEFS.length - 1)].id)

    const visible = computed(() =>
      props.status === 'connecting' ||
      props.status === 'reconnecting' ||
      props.status === 'disconnected',
    )
    const statusClass = computed(() => ({
      'is-connecting': props.status === 'connecting' || props.status === 'reconnecting',
      'is-disconnected': props.status === 'disconnected',
    }))
    const title = computed(() => {
      if (props.status === 'reconnecting') {
        const n = props.reconnectAttempt || 1
        const max = props.reconnectMax || 3
        return `重连中 第 ${n}/${max} 次`
      }
      if (props.status === 'connecting') return `正在连接 ${props.machineName || ''}`.trim()
      if (props.status === 'disconnected') return `已断开 ${props.machineName || ''}`.trim()
      return ''
    })
    const subtitle = computed(() => {
      if (props.status === 'reconnecting' && props.reconnectDelaySec > 0) {
        return `退避等待 ${props.reconnectDelaySec} 秒后重试`
      }
      const parts = []
      if (props.user) parts.push(props.user)
      if (props.host) parts.push(props.host)
      return parts.length ? parts.join('@') : ''
    })
    const jumpHint = computed(() => {
      const chain = (props.jumpChain || []).filter(Boolean)
      if (chain.length) return `跳板链：${chain.join(' → ')} → 目标`
      if (props.proxyJump) return `跳板：${props.proxyJump}`
      return ''
    })
    return { visible, statusClass, title, subtitle, jumpHint, stages, activeStage }
  },
}
</script>

<style scoped>
.shell-conn-overlay {
  position: absolute;
  inset: 0;
  z-index: 20;
  display: flex;
  align-items: center;
  justify-content: center;
  background: color-mix(in srgb, var(--shell-term-bg, #1e1e1e) 72%, transparent);
  backdrop-filter: blur(2px);
  pointer-events: auto;
}

.conn-card {
  min-width: 260px;
  max-width: 420px;
  padding: 28px 32px;
  border-radius: var(--radius-2xl, 16px);
  background: var(--app-card-bg, var(--surface));
  border: 1px solid var(--material-hairline, var(--app-border));
  box-shadow:
    0 1px 0 var(--material-sheen, transparent) inset,
    0 16px 48px -8px color-mix(in oklch, #000 30%, transparent);
  text-align: center;
  animation: fd-dialog-in var(--motion-base, 200ms) var(--ease-emphasized, cubic-bezier(0.32, 0.72, 0, 1)) both;
}

.conn-icon {
  margin-bottom: 12px;
  color: var(--app-accent-color, #409eff);
}

.is-disconnected .conn-icon {
  color: var(--el-color-warning, #e6a23c);
}

.conn-title {
  font-size: var(--type-title2-size);
  font-weight: 600;
  color: var(--app-text, var(--fg));
  line-height: var(--type-title2-line);
  letter-spacing: var(--type-title2-track);
}

.conn-sub,
.conn-jump {
  margin-top: 6px;
  font-size: 12px;
  color: var(--app-text-muted, #909399);
}

.conn-stages {
  list-style: none;
  margin: 14px 0 0;
  padding: 0;
  text-align: left;
  display: grid;
  gap: 6px;
}

.conn-stages li {
  font-size: 12px;
  color: var(--app-text-muted, #909399);
  padding-left: 14px;
  position: relative;
}

.conn-stages li::before {
  content: '';
  position: absolute;
  left: 0;
  top: 6px;
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--app-border, #dcdfe6);
}

.conn-stages li.active {
  color: var(--app-accent-color, #409eff);
  font-weight: 600;
}

.conn-stages li.active::before {
  background: var(--app-accent-color, #409eff);
}

.conn-stages li.done {
  color: var(--el-color-success, #67c23a);
}

.conn-stages li.done::before {
  background: var(--el-color-success, #67c23a);
}

.conn-progress {
  margin-top: 16px;
  height: 3px;
  border-radius: 2px;
  background: color-mix(in srgb, var(--app-accent-color, #409eff) 18%, transparent);
  overflow: hidden;
}

.conn-progress-bar {
  height: 100%;
  width: 40%;
  background: var(--app-accent-color, #409eff);
  animation: conn-slide 1.2s ease-in-out infinite;
}

@keyframes conn-slide {
  0% { transform: translateX(-120%); }
  100% { transform: translateX(320%); }
}

.conn-actions {
  margin-top: 16px;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: var(--space-5, 12px);
}

.conn-hint {
  font-size: 12px;
  color: var(--app-text-muted, #909399);
}
</style>
