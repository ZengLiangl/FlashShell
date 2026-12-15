<template>
  <el-dialog
    :model-value="modelValue"
    class="docker-log-dialog"
    :title="title"
    width="760px"
    destroy-on-close
    @update:model-value="(v) => onVisible(v)"
    @closed="onClosed"
  >
    <div class="dlog-toolbar">
      <el-switch v-model="follow" active-text="跟随" @change="onFollowChange" />
      <div class="dlog-spacer" />
      <el-button size="small" @click="clear">清空</el-button>
      <el-button size="small" @click="copy">复制全部</el-button>
    </div>
    <pre ref="logRef" class="dlog-body" aria-label="容器日志">{{ text }}</pre>
    <div v-if="ended" class="dlog-ended">日志流已结束</div>
  </el-dialog>
</template>

<script>
import { ref, computed, watch, onMounted, onUnmounted, nextTick } from 'vue'
import { ElMessage } from 'element-plus'
import * as App from '../../../wailsjs/go/app/App'
import { EventsOn } from '../../../wailsjs/runtime/runtime'

const MAX_LINES = 5000

export default {
  name: 'DockerLogDialog',
  props: {
    modelValue: { type: Boolean, default: false },
    machineName: { type: String, default: '' },
    container: { type: Object, default: null },
  },
  emits: ['update:modelValue'],
  setup(props, { emit }) {
    const lines = ref([])
    const streamId = ref('')
    const follow = ref(false)
    const streamFollow = ref(false)
    const ended = ref(false)
    const logRef = ref(null)
    let offLogs = null
    let offLogEnd = null
    let initialScrollPending = false

    const title = computed(() => (props.container ? `日志 · ${props.container.name || ''}` : '日志'))
    const text = computed(() => lines.value.join('\n'))

    const appendLine = (line) => {
      lines.value.push(line)
      if (lines.value.length > MAX_LINES) {
        lines.value = lines.value.slice(lines.value.length - MAX_LINES)
      }
    }

    const scrollToBottom = (force = false) => {
      if (!follow.value && !force) return
      nextTick(() => {
        const el = logRef.value
        if (el) el.scrollTop = el.scrollHeight
      })
    }

    const stopStream = async () => {
      const id = streamId.value
      streamId.value = ''
      if (id) {
        try {
          await App.StopContainerLogs(id)
        } catch {
          // 忽略停止失败
        }
      }
    }

    const startStream = async (tail, followMode) => {
      if (!props.machineName || !props.container?.id) return
      // 同一时间只保留一条日志流，避免快速切换容器/跟随开关时叠加 docker logs 进程。
      await stopStream()
      try {
        const id = await App.StartContainerLogs(props.machineName, props.container.id, {
          tail,
          timestamps: false,
          follow: followMode,
        })
        streamId.value = id
        streamFollow.value = followMode
        initialScrollPending = tail > 0
        ended.value = false
      } catch (e) {
        ElMessage.error(String(e || '无法打开日志'))
      }
    }

    const onFollowChange = async (v) => {
      if (v) {
        // 打开弹窗时先一次性拉取；开启跟随时从当前时刻续流，避免重复加载头 200 行。
        await startStream(0, true)
      } else {
        await stopStream()
      }
    }

    const clear = () => {
      lines.value = []
    }

    const copy = async () => {
      try {
        await navigator.clipboard.writeText(text.value)
        ElMessage.success('已复制')
      } catch {
        ElMessage.error('复制失败')
      }
    }

    const onVisible = (v) => {
      emit('update:modelValue', v)
      if (!v) {
        follow.value = false
        stopStream()
      }
    }

    const onClosed = () => {
      follow.value = false
      stopStream()
      lines.value = []
      ended.value = false
      streamFollow.value = false
      initialScrollPending = false
    }

    const onVisibilityChange = () => {
      if (!document.hidden) return
      // 窗口最小化/切后台后不保留 docker logs -f，避免远端守护进程持续做日志跟随。
      if (streamId.value) {
        follow.value = false
        stopStream()
      }
    }

    onMounted(() => {
      document.addEventListener('visibilitychange', onVisibilityChange)
      offLogs = EventsOn('docker:logs', (payload) => {
        if (!payload || payload.streamId !== streamId.value) return
        appendLine(payload.line ?? '')
        scrollToBottom(initialScrollPending)
      })
      offLogEnd = EventsOn('docker:logs-end', (payload) => {
        if (!payload || payload.streamId !== streamId.value) return
        if (streamFollow.value) ended.value = true
        initialScrollPending = false
        streamId.value = ''
      })
    })

    onUnmounted(() => {
      document.removeEventListener('visibilitychange', onVisibilityChange)
      if (offLogs) offLogs()
      if (offLogEnd) offLogEnd()
      stopStream()
    })

    watch(
      () => [props.modelValue, props.container?.id],
      ([visible, id], [prevVisible, prevId]) => {
        if (visible && id) {
          if (prevId && prevId !== id) {
            lines.value = []
            ended.value = false
          }
          // 默认先一次性拉取 200 行；实时跟随由用户显式打开，避免打开弹窗即长期占用日志流。
          follow.value = false
          startStream(200, false)
        } else if (!visible) {
          follow.value = false
          stopStream()
        }
      },
      { immediate: false },
    )

    return {
      lines,
      follow,
      ended,
      logRef,
      title,
      text,
      onVisible,
      onClosed,
      onFollowChange,
      clear,
      copy,
    }
  },
}
</script>

<style scoped>
.dlog-toolbar {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 8px;
}
.dlog-spacer { flex: 1; }
.dlog-body {
  margin: 0;
  padding: 10px 12px;
  height: 360px;
  overflow: auto;
  background: var(--fd-bg-inset, rgba(0,0,0,0.25));
  border: 1px solid var(--fd-border, rgba(255,255,255,0.08));
  border-radius: 6px;
  color: var(--fd-text, #d1d5db);
  font-family: var(--fd-mono, ui-monospace, Menlo, monospace);
  font-size: 12px;
  line-height: 1.55;
  white-space: pre-wrap;
  word-break: break-all;
}
.dlog-ended {
  margin-top: 6px;
  color: var(--fd-text-dim, #8a8f98);
  font-size: 12px;
}
</style>
