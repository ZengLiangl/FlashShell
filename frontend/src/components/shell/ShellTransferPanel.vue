<template>
  <Teleport to="body">
    <Transition name="transfer-popover">
      <div
        v-if="visibleProxy"
        ref="popoverRef"
        class="transfer-popover"
        :style="popoverStyle"
        role="dialog"
        aria-label="全局传输中心"
      >
        <div class="transfer-header">
          <span class="transfer-title">传输中心</span>
          <span v-if="activeCount > 0" class="transfer-count-pill">{{ activeCount }} 进行中</span>
          <div class="transfer-toolbar icon-actions">
            <el-tooltip content="打开下载目录" placement="top">
              <el-button size="small" text type="primary" @click="openDownloadDir">
                <el-icon><FolderOpened /></el-icon>
              </el-button>
            </el-tooltip>
            <el-tooltip v-if="activeCount > 0" content="全部暂停" placement="top">
              <el-button size="small" text type="warning" @click="pauseAll">
                <el-icon><VideoPause /></el-icon>
              </el-button>
            </el-tooltip>
            <el-tooltip v-if="hasPaused" content="全部继续" placement="top">
              <el-button size="small" text type="primary" @click="resumeAll">
                <el-icon><VideoPlay /></el-icon>
              </el-button>
            </el-tooltip>
            <el-tooltip v-if="hasFinished" content="清除已结束" placement="top">
              <el-button size="small" text @click="clearFinished">
                <el-icon><Delete /></el-icon>
              </el-button>
            </el-tooltip>
            <button type="button" class="popover-close-btn" title="收起 (Esc)" aria-label="收起" @click="close">×</button>
          </div>
        </div>

        <div class="transfer-body">
          <div v-if="records.length === 0" class="transfer-empty">暂无传输记录</div>
          <ul v-else class="transfer-list">
            <li v-for="item in records" :key="item.id" class="transfer-item">
              <div class="transfer-head">
                <span class="dir-tag" :class="item.direction">{{ directionLabel(item.direction) }}</span>
                <span class="name" :title="item.name">{{ item.name }}</span>
                <span class="status" :class="item.status">{{ statusLabel(item) }}</span>
              </div>
              <div class="meta" :title="itemMetaTitle(item)">
                {{ itemMetaText(item) }}
              </div>
              <el-progress
                v-if="item.status === 'running' || item.status === 'pending' || item.status === 'queued'"
                :percentage="Math.min(100, Math.round(item.percent || 0))"
                :stroke-width="4"
                :show-text="false"
              />
              <div class="progress-footer">
                <div class="progress-row">
                  <span v-if="item.status === 'queued'">排队中（优先级 {{ item.priority || 0 }}）</span>
                  <span v-else-if="item.status === 'running' || item.status === 'pending'">
                    {{ formatSize(item.transferred) }}
                    <template v-if="item.total > 0"> / {{ formatSize(item.total) }}</template>
                    <template v-if="item.speedBps > 0"> · <span class="transfer-speed">{{ formatSpeed(item.speedBps) }}</span></template>
                  </span>
                  <span v-else-if="item.status === 'done'">
                    {{ formatSize(item.total || item.transferred) }} · 完成
                    <template v-if="avgSpeedBps(item) > 0"> · 平均 {{ formatSpeed(avgSpeedBps(item)) }}</template>
                  </span>
                  <span v-else-if="item.status === 'paused'">已暂停 · {{ formatSize(item.transferred) }}</span>
                  <span v-else-if="item.status === 'error'" class="err" :title="item.error">{{ item.error || '失败' }}</span>
                </div>
                <div class="item-actions icon-actions">
                  <el-tooltip v-if="item.status === 'queued'" content="优先传输" placement="top">
                    <el-button size="small" text type="primary" @click="prioritizeItem(item)">优先</el-button>
                  </el-tooltip>
                  <el-tooltip v-if="item.status === 'running' || item.status === 'pending' || item.status === 'queued'" content="暂停" placement="top">
                    <el-button size="small" text type="warning" @click="pauseItem(item)">
                      <el-icon><VideoPause /></el-icon>
                    </el-button>
                  </el-tooltip>
                  <el-tooltip v-if="item.status === 'paused' || item.status === 'error'" content="继续" placement="top">
                    <el-button size="small" text type="primary" @click="resumeItem(item)">
                      <el-icon><VideoPlay /></el-icon>
                    </el-button>
                  </el-tooltip>
                  <el-tooltip content="删除" placement="top">
                    <el-button size="small" text type="danger" @click="removeItem(item)">
                      <el-icon><Delete /></el-icon>
                    </el-button>
                  </el-tooltip>
                </div>
              </div>
            </li>
          </ul>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>

<script>
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { FolderOpened, Delete, VideoPause, VideoPlay } from '@element-plus/icons-vue'
import * as App from '../../../wailsjs/go/app/App'
import { EventsOn } from '../../../wailsjs/runtime/runtime'

const POPOVER_WIDTH = 380

export default {
  name: 'ShellTransferPanel',
  components: { FolderOpened, Delete, VideoPause, VideoPlay },
  props: {
    modelValue: { type: Boolean, default: false },
    /** 新任务时自动弹出；多处挂载时仅当前可见视图开启 */
    autoOpen: { type: Boolean, default: true },
  },
  emits: ['update:modelValue', 'active-change', 'summary-change'],
  setup(props, { emit, expose }) {
    const visibleProxy = ref(props.modelValue)
    const popoverRef = ref(null)
    const popoverStyle = ref({ left: '16px', bottom: '46px' })
    const records = ref([])
    const EVENT = 'shell:transfer'

    const findVisibleTransferAnchor = () => {
      const anchors = document.querySelectorAll('[data-transfer-anchor]')
      for (const el of anchors) {
        const rect = el.getBoundingClientRect()
        if (rect.width > 0 && rect.height > 0) {
          return rect
        }
      }
      return null
    }

    const updatePopoverPosition = () => {
      if (typeof window === 'undefined') return
      const rect = findVisibleTransferAnchor()
      const vw = window.innerWidth
      const vh = window.innerHeight
      const pad = 14
      const topSafe = 52 // 40px 顶栏 + 12px 呼吸间距，绝不遮挡顶部标签栏
      // 任务模式等非 Shell 视图下，Shell 底栏锚点处于 v-show 隐藏态（rect 为 0x0），
      // 固定贴在右下角底部状态栏上方，避免误算到左上角遮挡侧边栏与任务标题
      if (!rect) {
        popoverStyle.value = {
          right: '16px',
          bottom: '52px',
          maxHeight: `${Math.min(380, Math.max(180, vh - topSafe - 68))}px`,
          transformOrigin: 'bottom right',
        }
        return
      }
      const width = Math.min(POPOVER_WIDTH, vw - pad * 2)
      const centeredLeft = rect.left + rect.width / 2 - width / 2
      const left = Math.max(pad, Math.min(centeredLeft, vw - width - pad))
      const spaceAbove = rect.top - topSafe - 10
      const spaceBelow = vh - rect.bottom - 16 - 10

      if (spaceAbove >= 200 || spaceAbove >= spaceBelow) {
        const bottom = Math.max(48, vh - rect.top + 10)
        const maxH = Math.min(380, Math.max(160, Math.floor(spaceAbove)))
        popoverStyle.value = {
          left: `${Math.round(left)}px`,
          bottom: `${Math.round(bottom)}px`,
          maxHeight: `${maxH}px`,
          transformOrigin: 'bottom center',
        }
      } else {
        const top = Math.max(topSafe, rect.bottom + 10)
        const maxH = Math.min(380, Math.max(160, Math.floor(spaceBelow)))
        popoverStyle.value = {
          left: `${Math.round(left)}px`,
          top: `${Math.round(top)}px`,
          maxHeight: `${maxH}px`,
          transformOrigin: 'top center',
        }
      }
    }

    const onOutsidePointerDown = (e) => {
      if (!visibleProxy.value) return
      const target = e.target
      if (popoverRef.value?.contains?.(target)) return
      if (target?.closest?.('[data-transfer-anchor]')) return
      if (target?.closest?.('.el-popper')) return
      visibleProxy.value = false
    }

    const onKeyDown = (e) => {
      if (e.key === 'Escape' && visibleProxy.value) {
        visibleProxy.value = false
      }
    }

    watch(() => props.modelValue, (v) => { visibleProxy.value = v })
    watch(visibleProxy, (v) => {
      emit('update:modelValue', v)
      if (v) {
        nextTick(updatePopoverPosition)
      }
    })

    const activeRecords = computed(() =>
      records.value.filter((r) => r.status === 'running' || r.status === 'pending' || r.status === 'queued'),
    )
    const activeCount = computed(() => activeRecords.value.length)
    const hasPaused = computed(() => records.value.some((r) => r.status === 'paused'))
    const hasFinished = computed(() =>
      records.value.some((r) => r.status === 'done' || r.status === 'error'),
    )

    watch(activeCount, (n) => emit('active-change', n), { immediate: true })

    const upsert = (rec) => {
      if (!rec?.id) return
      if (rec.status === 'removed') {
        records.value = records.value.filter((r) => r.id !== rec.id)
        return
      }
      const idx = records.value.findIndex((r) => r.id === rec.id)
      if (idx >= 0) {
        const cur = records.value[idx]
        // 忽略完成/失败后迟到的 running 进度事件，避免卡在「解压中」
        if ((cur.status === 'done' || cur.status === 'error') &&
            (rec.status === 'running' || rec.status === 'pending' || rec.status === 'queued')) {
          return
        }
        records.value.splice(idx, 1, { ...records.value[idx], ...rec })
      } else {
        records.value.unshift(rec)
      }
    }

    const callGo = async (name, ...args) => {
      const fromModule = App?.[name]
      const fromRuntime = typeof window !== 'undefined'
        ? window?.go?.app?.App?.[name]
        : null
      const fn = typeof fromModule === 'function' ? fromModule : fromRuntime
      if (typeof fn !== 'function') {
        throw new Error(`${name} 不可用：请完全退出并重新运行 wails dev（仅热更新前端不够）`)
      }
      return fn(...args)
    }

    const load = async () => {
      try {
        const list = await App.ListShellTransfers()
        records.value = list || []
      } catch {
        records.value = []
      }
    }

    const open = () => { visibleProxy.value = true }
    const close = () => { visibleProxy.value = false }

    const openDownloadDir = async () => {
      try {
        await App.OpenShellDownloadDir()
      } catch (e) {
        ElMessage.error('打开下载目录失败: ' + e)
      }
    }

    const clearFinished = async () => {
      try {
        await App.ClearFinishedShellTransfers()
        records.value = records.value.filter((r) =>
          r.status === 'running' || r.status === 'pending' || r.status === 'queued',
        )
      } catch (e) {
        ElMessage.error('清除失败: ' + e)
      }
    }

    const pauseAll = async () => {
      try {
        await callGo('PauseAllShellTransfers')
        await load()
      } catch (e) {
        ElMessage.error('全部暂停失败: ' + e)
      }
    }

    const resumeAll = async () => {
      try {
        await callGo('ResumeAllShellTransfers')
        await load()
      } catch (e) {
        ElMessage.error('全部继续失败: ' + e)
      }
    }

    const prioritizeItem = async (item) => {
      if (!item?.id) return
      try {
        await callGo('PrioritizeShellTransfer', item.id)
      } catch (e) {
        ElMessage.error('优先失败: ' + e)
      }
    }

    const pauseItem = async (item) => {
      if (!item?.id) return
      try {
        await callGo('PauseShellTransfer', item.id)
      } catch (e) {
        ElMessage.error('暂停失败: ' + e)
      }
    }

    const resumeItem = async (item) => {
      if (!item?.id) return
      try {
        await callGo('ResumeShellTransfer', item.id)
      } catch (e) {
        ElMessage.error('继续失败: ' + e)
      }
    }

    const removeItem = async (item) => {
      if (!item?.id) return
      try {
        await callGo('RemoveShellTransfer', item.id)
        records.value = records.value.filter((r) => r.id !== item.id)
      } catch (e) {
        ElMessage.error('删除失败: ' + e)
      }
    }

    const formatSize = (n) => {
      if (n == null || n <= 0) return '0 B'
      const units = ['B', 'KB', 'MB', 'GB', 'TB', 'PB']
      let v = n
      let i = 0
      while (v >= 1024 && i < units.length - 1) {
        v /= 1024
        i++
      }
      return i === 0 ? `${v} ${units[i]}` : `${v.toFixed(2)} ${units[i]}`
    }

    const formatSpeed = (bps) => {
      if (!bps || bps <= 0) return ''
      const units = ['B/s', 'KB/s', 'MB/s', 'GB/s', 'TB/s', 'PB/s']
      let v = bps
      let i = 0
      while (v >= 1024 && i < units.length - 1) {
        v /= 1024
        i++
      }
      return i === 0 ? `${Math.round(v)} ${units[i]}` : `${v.toFixed(2)} ${units[i]}`
    }

    const avgSpeedBps = (item) => {
      if (!item) return 0
      const bytes = item.total || item.transferred || 0
      const start = item.startedAt || 0
      const end = item.finishedAt || item.updatedAt || 0
      if (bytes > 0 && start > 0 && end > start) {
        return bytes / (end - start)
      }
      return item.speedBps > 0 ? item.speedBps : 0
    }

    const directionLabel = (direction) => {
      if (direction === 'download') return '下载'
      if (direction === 'upload') return '上传'
      if (direction === 'copy') return '复制'
      if (String(direction || '').startsWith('sync-')) return '同步'
      return direction || ''
    }

    const itemMetaText = (item) => {
      const kind = item?.isDir ? '目录' : '文件'
      if (item?.direction === 'copy') {
        const src = item.sourceMachineName || '?'
        const dst = item.machineName || '?'
        return `${src} → ${dst} · ${kind}`
      }
      return `${item?.sessionLabel || item?.machineName || ''} · ${kind}`
    }

    const itemMetaTitle = (item) => {
      if (item?.direction === 'copy') {
        const src = item.sourceRemotePath || ''
        const dst = item.remotePath || ''
        return src && dst ? `${src} → ${dst}` : (dst || src)
      }
      return item?.remotePath || ''
    }

    const statusLabel = (item) => {
      const s = typeof item === 'string' ? item : item?.status
      if (s === 'queued') return '排队'
      if (s === 'pending') return '等待'
      if (s === 'running') {
        const phase = typeof item === 'object' ? item?.phase : ''
        if (phase === 'compressing') return '压缩中'
        if (phase === 'downloading') return '下载中'
        if (phase === 'uploading') return '上传中'
        if (phase === 'extracting') return '解压中'
        return '进行中'
      }
      if (s === 'done') return '完成'
      if (s === 'error') return '失败'
      if (s === 'paused') return '已暂停'
      return s || ''
    }

    const formatCompactSpeed = (bps) => {
      if (!bps || bps <= 0) return ''
      const units = ['B/s', 'K/s', 'M/s', 'G/s', 'T/s', 'P/s']
      let v = bps
      let i = 0
      while (v >= 1024 && i < units.length - 1) {
        v /= 1024
        i++
      }
      return i === 0 ? `${Math.round(v)}${units[i]}` : `${v.toFixed(v >= 10 ? 0 : 1)}${units[i]}`
    }

    const transferSummary = computed(() => {
      const list = activeRecords.value
      if (!list.length) {
        return { activeCount: 0, percent: 0, speedText: '', direction: '' }
      }
      let totalBytes = 0
      let transferredBytes = 0
      let pctSum = 0
      let speedSum = 0
      for (const r of list) {
        if (r.total > 0) {
          totalBytes += r.total
          transferredBytes += Math.min(r.total, r.transferred || 0)
        } else {
          pctSum += Number(r.percent) || 0
        }
        if (r.status === 'running' && r.speedBps > 0) {
          speedSum += r.speedBps
        }
      }
      const percent = totalBytes > 0
        ? Math.min(100, Math.round((transferredBytes / totalBytes) * 100))
        : Math.min(100, Math.round(pctSum / list.length))
      const primary = list.find((r) => r.status === 'running') || list[0]
      return {
        activeCount: list.length,
        percent,
        speedText: formatCompactSpeed(speedSum),
        direction: primary?.direction || '',
      }
    })

    watch(transferSummary, (summary) => emit('summary-change', summary), { immediate: true })

    let offTransferEvent = null

    onMounted(async () => {
      await load()
      // 发起新传输任务时自动弹出非模态浮层，方便立即看到进度；用户手动收起后，同任务的后续进度不再重复弹出
      offTransferEvent = EventsOn(EVENT, (payload) => {
        if (!payload?.id) return
        const isNewTask = (payload.status === 'pending' || payload.status === 'queued' || payload.status === 'running')
          && !records.value.some((r) => r.id === payload.id)
        upsert(payload)
        if (isNewTask && props.autoOpen) {
          visibleProxy.value = true
        }
      })
      window.addEventListener('pointerdown', onOutsidePointerDown, true)
      window.addEventListener('keydown', onKeyDown)
      window.addEventListener('resize', updatePopoverPosition)
    })

    onUnmounted(() => {
      offTransferEvent?.()
      offTransferEvent = null
      window.removeEventListener('pointerdown', onOutsidePointerDown, true)
      window.removeEventListener('keydown', onKeyDown)
      window.removeEventListener('resize', updatePopoverPosition)
    })

    expose({ open, close, activeCount })

    return {
      visibleProxy,
      popoverRef,
      popoverStyle,
      records,
      activeCount,
      hasPaused,
      hasFinished,
      close,
      openDownloadDir,
      clearFinished,
      pauseAll,
      resumeAll,
      prioritizeItem,
      pauseItem,
      resumeItem,
      removeItem,
      formatSize,
      formatSpeed,
      avgSpeedBps,
      directionLabel,
      itemMetaText,
      itemMetaTitle,
      statusLabel,
    }
  },
}
</script>

<style scoped>
.transfer-popover {
  position: fixed;
  z-index: 2600;
  width: 380px;
  max-width: calc(100vw - 28px);
  display: flex;
  flex-direction: column;
  border-radius: var(--radius-lg, 12px);
  background: var(--material-popover-bg, var(--surface, #1c1f26));
  backdrop-filter: var(--material-popover-blur, blur(22px) saturate(180%));
  -webkit-backdrop-filter: var(--material-popover-blur, blur(22px) saturate(180%));
  border: 1px solid var(--material-hairline, var(--app-border));
  box-shadow:
    0 1px 0 var(--material-sheen, rgba(255, 255, 255, 0.08)) inset,
    0 18px 42px -12px rgba(0, 0, 0, 0.45);
  overflow: hidden;
  transform-origin: bottom center;
}

.transfer-popover-enter-active {
  transition:
    opacity 170ms var(--ease-standard, cubic-bezier(0.23, 1, 0.32, 1)),
    transform 170ms var(--ease-standard, cubic-bezier(0.23, 1, 0.32, 1));
}

.transfer-popover-leave-active {
  transition:
    opacity 110ms var(--ease-exit, cubic-bezier(0.32, 0, 0.67, 0)),
    transform 110ms var(--ease-exit, cubic-bezier(0.32, 0, 0.67, 0));
}

.transfer-popover-enter-from,
.transfer-popover-leave-to {
  opacity: 0;
  transform: translateY(8px) scale(0.97);
}

.transfer-header {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 10px 12px;
  border-bottom: 1px solid var(--material-hairline, var(--app-border));
  flex-shrink: 0;
}

.transfer-title {
  flex-shrink: 0;
  font-size: var(--type-body-size, 13px);
  font-weight: 600;
  color: var(--app-text, var(--el-text-color-primary));
  line-height: 1.3;
}

.transfer-count-pill {
  font-size: 11px;
  font-weight: 500;
  padding: 1px 7px;
  border-radius: 999px;
  background: var(--accent-soft, color-mix(in srgb, var(--app-accent-color) 14%, transparent));
  color: var(--accent, var(--app-accent-color));
  font-variant-numeric: tabular-nums;
}

.transfer-toolbar {
  display: inline-flex;
  align-items: center;
  justify-content: flex-end;
  flex-wrap: nowrap;
  gap: 0;
  margin-left: auto;
}

.popover-close-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 24px;
  height: 24px;
  margin-left: 2px;
  padding: 0;
  border: none;
  border-radius: 6px;
  background: transparent;
  color: var(--muted, var(--app-text-muted));
  font-size: 16px;
  line-height: 1;
  cursor: pointer;
}

.popover-close-btn:hover {
  background: color-mix(in oklch, var(--fg, #fff) 8%, transparent);
  color: var(--app-text);
}

.transfer-body {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 6px 8px;
}

.status.queued {
  color: var(--el-color-info);
}

.transfer-empty {
  padding: 24px 12px;
  text-align: center;
  color: var(--app-text-muted);
  font-size: 12.5px;
}

.transfer-list {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.transfer-item {
  padding: 7px 9px;
  border: none;
  border-radius: 8px;
  background: transparent;
  transition: background-color 120ms ease;
}

.transfer-item + .transfer-item {
  border-top: 1px solid color-mix(in oklch, var(--border, var(--app-border)) 55%, transparent);
  border-top-left-radius: 0;
  border-top-right-radius: 0;
}

.transfer-item:hover {
  background: color-mix(in oklch, var(--fg, var(--app-text)) 5%, transparent);
}

.progress-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-top: 4px;
}

.transfer-head {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 4px;
}

.dir-tag {
  flex-shrink: 0;
  font-size: var(--type-footnote-size, 11px);
  font-weight: 500;
  padding: 2px 6px;
  border-radius: var(--radius-xs, 4px);
  background: var(--accent-soft, color-mix(in srgb, var(--app-accent-color) 12%, transparent));
  color: var(--accent, var(--app-accent-color));
}

.dir-tag.upload {
  background: var(--success-soft, color-mix(in oklch, var(--success) 14%, transparent));
  color: var(--success, var(--el-color-success));
}

.dir-tag.copy {
  background: var(--warning-soft, color-mix(in oklch, var(--warning) 14%, transparent));
  color: var(--warning, var(--el-color-warning));
}

.name {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: var(--type-body-size, 13px);
  font-weight: 500;
}

.status {
  flex-shrink: 0;
  font-size: var(--type-callout-size, 12px);
  color: var(--muted, var(--app-text-muted));
  font-variant-numeric: tabular-nums;
}

.status.running,
.status.pending {
  color: var(--accent, var(--app-accent-color));
}

.status.done {
  color: var(--success, var(--el-color-success));
}

.status.error {
  color: var(--danger, var(--el-color-danger));
}

.status.paused {
  color: var(--warning, var(--el-color-warning));
}

.meta {
  font-size: var(--type-footnote-size, 11px);
  color: var(--muted, var(--app-text-muted));
  margin-bottom: 6px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-variant-numeric: tabular-nums;
}

.progress-row {
  flex: 1;
  min-width: 0;
  font-size: var(--type-footnote-size, 11px);
  color: var(--fg-2, var(--app-text-secondary));
  font-variant-numeric: tabular-nums;
}

.transfer-speed {
  color: var(--fg, var(--app-text, var(--el-text-color-primary)));
  font-weight: 500;
  font-variant-numeric: tabular-nums;
}

.progress-row .err {
  color: var(--danger, var(--el-color-danger));
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}

.item-actions {
  flex-shrink: 0;
  justify-content: flex-end;
  width: auto;
}
</style>
