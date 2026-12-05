<template>
  <div v-if="enabled" class="shell-compose-bar">
    <div class="compose-main">
      <div class="compose-head">
        <span class="compose-label">撰写</span>
        <span class="compose-hint">Ctrl/⌘+Enter 发送 · Shift+Enter 换行</span>
      </div>
      <textarea
        ref="inputRef"
        v-model="draft"
        class="compose-input"
        spellcheck="false"
        placeholder="在此编辑多行命令，确认后再发送到终端…"
        @keydown="onKeydown"
      />
    </div>

    <div class="aux-bar-actions">
      <el-tooltip content="发送 (Ctrl/⌘+Enter)" placement="top">
        <button
          type="button"
          class="aux-action-btn is-send"
          aria-label="发送多行命令"
          :disabled="!draft.trim() || !sessionId"
          @click="send"
        >
          <el-icon :size="14"><Promotion /></el-icon>
        </button>
      </el-tooltip>
      <el-tooltip content="关闭撰写栏" placement="top">
        <button type="button" class="aux-action-btn is-close" aria-label="关闭撰写栏" @click="close">
          <el-icon :size="14"><Close /></el-icon>
        </button>
      </el-tooltip>
    </div>
  </div>
</template>

<script>
import { ref, watch, nextTick } from 'vue'
import { Close, Promotion } from '@element-plus/icons-vue'
import * as App from '../../../wailsjs/go/app/App'

export default {
  name: 'ShellComposeBar',
  components: { Close, Promotion },
  props: {
    enabled: { type: Boolean, default: false },
    sessionId: { type: String, default: '' },
    broadcastEnabled: { type: Boolean, default: false },
    broadcastTargets: { type: Array, default: () => [] },
  },
  emits: ['update:enabled'],
  setup(props, { emit }) {
    const draft = ref('')
    const inputRef = ref(null)

    const close = () => emit('update:enabled', false)

    const send = async () => {
      const text = draft.value
      if (!text.trim()) return
      const payload = text.endsWith('\n') ? text : `${text}\n`
      try {
        if (props.broadcastEnabled && (props.broadcastTargets || []).length) {
          await App.BroadcastShellInput(props.broadcastTargets, payload)
        } else if (props.sessionId) {
          await App.SendShellInput(props.sessionId, payload)
        } else {
          return
        }
        draft.value = ''
      } catch (e) {
        console.warn('compose send failed', e)
      }
    }

    const onKeydown = (e) => {
      if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) {
        e.preventDefault()
        send()
        return
      }
      if (e.key === 'Escape') {
        e.preventDefault()
        close()
      }
    }

    watch(
      () => props.enabled,
      (on) => {
        if (on) nextTick(() => inputRef.value?.focus?.())
        else draft.value = ''
      },
    )

    return { draft, inputRef, close, send, onKeydown }
  },
}
</script>

<style scoped>
.shell-compose-bar {
  flex-shrink: 0;
  display: flex;
  align-items: flex-start;
  gap: var(--space-5, 12px);
  border-bottom: 1px solid var(--border, var(--app-border));
  background: var(--surface, var(--app-card-bg));
  padding: 8px 12px;
  box-sizing: border-box;
  font-size: var(--type-callout-size, 12px);
}

.compose-main {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.compose-head {
  display: flex;
  align-items: center;
  gap: 8px;
  min-height: 24px;
}

.compose-label {
  font-size: var(--type-callout-size, 12px);
  font-weight: 600;
  color: var(--fg, var(--app-text));
}

.compose-hint {
  font-size: var(--type-footnote-size, 11px);
  color: var(--muted, var(--app-text-muted));
  flex: 1;
  min-width: 0;
}

.compose-input {
  width: 100%;
  min-height: 72px;
  max-height: 180px;
  resize: vertical;
  border: 1px solid var(--border, var(--app-border));
  border-radius: var(--radius-md, 8px);
  background: var(--surface-2, var(--app-panel-bg));
  color: var(--fg, var(--app-text));
  font-family: var(--font-mono, ui-monospace, SFMono-Regular, Menlo, Consolas, monospace);
  font-size: var(--type-body-size, 13px);
  line-height: 1.48;
  padding: 8px 10px;
  box-sizing: border-box;
  transition: border-color var(--motion-fast, 140ms) var(--ease-standard, ease),
    box-shadow var(--motion-fast, 140ms) var(--ease-standard, ease);
}

.compose-input:focus {
  outline: none;
  border-color: var(--accent, var(--app-accent-color));
  box-shadow: var(--focus-ring);
}

.compose-input::placeholder {
  color: var(--muted, var(--app-text-muted));
}

.aux-bar-actions {
  flex-shrink: 0;
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 28px;
  margin-top: 0;
  justify-content: flex-end;
}

.aux-action-btn {
  box-sizing: border-box;
  width: var(--hit-min, 28px);
  height: var(--hit-min, 28px);
  padding: 0;
  margin: 0;
  border: none;
  border-radius: var(--radius-sm, 6px);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  color: var(--muted, var(--app-text-muted));
  background: transparent;
  transition: color var(--motion-fast, 140ms) var(--ease-standard, ease),
    background-color var(--motion-fast, 140ms) var(--ease-standard, ease),
    transform var(--motion-fast, 140ms) var(--ease-standard, ease);
}

.aux-action-btn:active:not(:disabled) {
  transform: scale(0.95);
}

.aux-action-btn.is-send {
  color: var(--on-accent, #fff);
  background: var(--accent, var(--app-accent-color));
}

.aux-action-btn.is-send:hover:not(:disabled) {
  background: var(--accent-strong, var(--app-accent-color));
}

.aux-action-btn.is-send:disabled {
  opacity: 0.4;
  cursor: not-allowed;
}

.aux-action-btn.is-close:hover {
  color: var(--fg, var(--app-text));
  background: color-mix(in oklch, var(--fg, var(--app-text)) 8%, transparent);
}
</style>
