<template>
  <div class="shell-docker-panel">
    <div class="docker-topbar">
      <button type="button" class="docker-back" title="返回终端" @click="$emit('back')">
        <el-icon><ArrowLeft /></el-icon>
        <span>终端</span>
      </button>
      <span class="docker-machine" :title="machineName">{{ machineName || '—' }}</span>

      <div class="docker-tabs" role="tablist">
        <button
          v-for="t in tabDefs"
          :key="t.key"
          type="button"
          class="docker-tab"
          :class="{ active: activeTab === t.key }"
          role="tab"
          :aria-selected="activeTab === t.key"
          @click="activeTab = t.key"
        >
          {{ t.label }}
        </button>
      </div>
    </div>

    <div v-if="activeTab === 'containers'" class="docker-toolbar">
      <el-select v-model="stateFilter" class="tb-select" size="small">
        <el-option v-for="o in stateOptions()" :key="o.value" :label="o.label" :value="o.value" />
      </el-select>
      <el-select v-model="projectFilter" class="tb-select" size="small">
        <el-option label="全部项目" value="all" />
        <el-option v-for="p in projectOptions" :key="p" :label="p" :value="p" />
        <el-option v-if="hasUnassigned" label="未归属项目" :value="NO_PROJECT" />
      </el-select>
      <el-input
        v-model="query"
        class="tb-search"
        size="small"
        placeholder="过滤容器/镜像/端口..."
        clearable
      >
        <template #prefix><el-icon><Search /></el-icon></template>
      </el-input>
      <div class="tb-spacer" />
      <el-select v-model="intervalMs" class="tb-interval" size="small" @change="onIntervalChange">
        <el-option v-for="o in intervalOptions" :key="o.value" :label="o.label" :value="o.value" />
      </el-select>
      <el-button size="small" :loading="refreshing" @click="refreshNow">
        <el-icon><Refresh /></el-icon>
        <span class="tb-refresh-label">刷新</span>
      </el-button>
    </div>

    <div class="docker-body">
      <div v-if="!machineName" class="docker-state">本地终端不支持 Docker 管理，请切换到远程会话</div>

      <!-- 容器页签 -->
      <template v-else-if="activeTab === 'containers'">
        <div v-if="!connected" class="docker-state">未连接目标机器</div>
        <div v-else-if="containersError" class="docker-state docker-state-error">
          <p>{{ containersError }}</p>
          <el-button size="small" @click="refreshNow">重试</el-button>
        </div>
        <div v-else-if="!containersData && loading" class="docker-skeleton" aria-busy="true">
          <div v-for="n in 6" :key="n" class="docker-skel-row" />
        </div>
        <template v-else-if="containersData">
          <div v-if="staleContainers" class="docker-stale">数据可能已过期，正在重试…</div>
          <div v-if="filtered.length !== containersData.totalCount" class="docker-filtered">
            已筛选 {{ filtered.length }} 条
          </div>
          <DockerContainerTable
            v-if="filtered.length"
            :containers="filtered"
            :busy-id="busyId"
            @action="onAction"
            @logs="onLogs"
            @terminal="onTerminal"
          />
          <div v-else-if="containersData.totalCount === 0" class="docker-state">暂无容器</div>
          <div v-else class="docker-state">没有匹配的容器</div>
        </template>
      </template>

      <!-- 镜像页签 -->
      <template v-else-if="activeTab === 'images'">
        <div v-if="!connected" class="docker-state">未连接目标机器</div>
        <div v-else-if="imagesError" class="docker-state docker-state-error">
          <p>{{ imagesError }}</p>
          <el-button size="small" @click="refreshNow">重试</el-button>
        </div>
        <div v-else-if="!imagesData && loadingSection" class="docker-skeleton" aria-busy="true">
          <div v-for="n in 6" :key="n" class="docker-skel-row" />
        </div>
        <template v-else-if="imagesData">
          <DockerImageTable v-if="computedImages.length" :images="computedImages" />
          <div v-else class="docker-state">暂无镜像</div>
        </template>
      </template>

      <!-- 占用页签 -->
      <template v-else>
        <div v-if="!connected" class="docker-state">未连接目标机器</div>
        <div v-else-if="diskError" class="docker-state docker-state-error">
          <p>{{ diskError }}</p>
          <el-button size="small" @click="refreshNow">重试</el-button>
        </div>
        <div v-else-if="!diskData && loadingSection" class="docker-skeleton" aria-busy="true">
          <div v-for="n in 4" :key="n" class="docker-skel-row" />
        </div>
        <template v-else-if="diskData">
          <DockerDiskUsage v-if="diskData.rows.length" :rows="diskData.rows" />
          <div v-else class="docker-state">暂无占用数据</div>
        </template>
      </template>
    </div>

    <DockerLogDialog
      v-model="logVisible"
      :machine-name="machineName"
      :container="logContainer"
    />
  </div>
</template>

<script>
import { ref, computed, watch, onMounted, onUnmounted } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { ArrowLeft, Search, Refresh } from '@element-plus/icons-vue'
import * as App from '../../../wailsjs/go/app/App'
import DockerContainerTable from './DockerContainerTable.vue'
import DockerImageTable from './DockerImageTable.vue'
import DockerDiskUsage from './DockerDiskUsage.vue'
import DockerLogDialog from './DockerLogDialog.vue'
import {
  stateOptions,
  filterContainers,
  projectsFrom,
  hasUnassignedProject,
  NO_PROJECT,
  isRunning,
  stateLabel,
} from '../../utils/dockerFormat'

const INTERVAL_OPTIONS = [
  { value: 1000, label: '1s' },
  { value: 2000, label: '2s' },
  { value: 5000, label: '5s' },
  { value: 10000, label: '10s' },
  { value: 30000, label: '30s' },
  { value: 0, label: '手动' },
]
const SECTION_INTERVAL = 15000

export default {
  name: 'ShellDockerPanel',
  components: {
    ArrowLeft,
    Search,
    Refresh,
    DockerContainerTable,
    DockerImageTable,
    DockerDiskUsage,
    DockerLogDialog,
  },
  props: {
    machineName: { type: String, default: '' },
    connected: { type: Boolean, default: false },
    viewVisible: { type: Boolean, default: false },
  },
  emits: ['back', 'terminal-opened'],
  setup(props, { emit }) {
    const activeTab = ref('containers')
    const stateFilter = ref('all')
    const projectFilter = ref('all')
    const query = ref('')
    const intervalMs = ref(5000)

    const containersData = ref(null)
    const imagesData = ref(null)
    const diskData = ref(null)

    const loading = ref(false)
    const loadingSection = ref(false)
    const refreshing = ref(false)
    const staleContainers = ref(false)
    const staleSection = ref(false)
    const busyId = ref('')

    const logVisible = ref(false)
    const logContainer = ref(null)

    let containerTimer = null
    let sectionTimer = null
    let inFlightContainers = false
    let inFlightSection = false
    let failContainers = 0
    let failSection = 0

    const containersError = computed(() => {
      const d = containersData.value
      if (!d) return ''
      if (d.error && !d.available) return d.error
      return ''
    })
    const imagesError = computed(() => {
      const d = imagesData.value
      if (!d) return ''
      return d.error || d.warning || ''
    })
    const diskError = computed(() => {
      const d = diskData.value
      if (!d) return ''
      return d.error || d.warning || ''
    })

    const filtered = computed(() =>
      filterContainers(containersData.value?.containers, {
        state: stateFilter.value,
        project: projectFilter.value,
        query: query.value,
      }),
    )

    const projectOptions = computed(() => projectsFrom(containersData.value?.containers))
    const hasUnassigned = computed(() => hasUnassignedProject(containersData.value?.containers))

    const tabDefs = computed(() => {
      const c = containersData.value
      const i = imagesData.value
      const running = c?.runningCount ?? 0
      const total = c?.totalCount ?? 0
      const imgCount = i ? i.totalCount : (i === null ? '…' : 0)
      return [
        { key: 'containers', label: `容器 (${running}/${total})` },
        { key: 'images', label: i ? `镜像 (${imgCount})` : '镜像' },
        { key: 'disk', label: '占用' },
      ]
    })

    const computedImages = computed(() => {
      const imgs = (imagesData.value?.images || []).map((i) => ({ ...i, inUse: false, containers: [] }))
      const containers = containersData.value?.containers || []
      const exact = new Map()
      const short = new Map()
      imgs.forEach((i) => {
        const id = String(i.id || '').toLowerCase()
        exact.set(id, i)
        short.set(id.replace(/^sha256:/, '').slice(0, 12), i)
      })
      containers.forEach((c) => {
        const cid = String(c.imageId || '').toLowerCase()
        let img = exact.get(cid) || short.get(cid.replace(/^sha256:/, '').slice(0, 12))
        if (img) {
          img.inUse = true
          if (!img.containers.includes(c.name)) img.containers.push(c.name)
        }
      })
      return imgs
    })

    const pageHidden = ref(typeof document !== 'undefined' ? document.hidden : false)
    const shouldPoll = () => props.viewVisible && props.connected && !!props.machineName && !pageHidden.value

    const containersDelay = () => {
      if (failContainers > 0) return [10000, 20000, 30000][Math.min(failContainers - 1, 2)]
      return intervalMs.value
    }
    const sectionDelay = () => {
      if (failSection > 0) return [15000, 30000, 45000][Math.min(failSection - 1, 2)]
      return SECTION_INTERVAL
    }

    const fetchContainers = async () => {
      if (!shouldPoll()) return
      inFlightContainers = true
      const m = props.machineName
      if (!containersData.value) loading.value = true
      try {
        const res = await App.GetShellDockerContainers(m)
        if (props.machineName !== m) return // 机器已切换，丢弃迟到结果
        containersData.value = res || null
        failContainers = 0
        staleContainers.value = false
      } catch {
        failContainers++
        staleContainers.value = true
      } finally {
        inFlightContainers = false
        loading.value = false
        refreshing.value = false
      }
    }

    const fetchSection = async () => {
      if (!shouldPoll()) return
      if (activeTab.value === 'containers') return
      inFlightSection = true
      const m = props.machineName
      const tab = activeTab.value
      if (tab === 'images' && !imagesData.value) loadingSection.value = true
      if (tab === 'disk' && !diskData.value) loadingSection.value = true
      try {
        if (tab === 'images') {
          imagesData.value = (await App.GetShellDockerImages(m)) || null
        } else if (tab === 'disk') {
          diskData.value = (await App.GetShellDockerDiskUsage(m)) || null
        }
        if (props.machineName !== m) return
        failSection = 0
        staleSection.value = false
      } catch {
        failSection++
        staleSection.value = true
      } finally {
        inFlightSection = false
        loadingSection.value = false
      }
    }

    const tickContainers = () => {
      if (!shouldPoll() || inFlightContainers) return
      fetchContainers()
    }
    const tickSection = () => {
      if (!shouldPoll() || inFlightSection) return
      if (activeTab.value === 'containers') return
      fetchSection()
    }

    const restartTimers = () => {
      if (containerTimer) clearInterval(containerTimer)
      if (sectionTimer) clearInterval(sectionTimer)
      containerTimer = null
      sectionTimer = null

      if (intervalMs.value > 0) {
        containerTimer = setInterval(tickContainers, intervalMs.value)
      }
      sectionTimer = setInterval(tickSection, SECTION_INTERVAL)
    }

    const stopTimers = () => {
      if (containerTimer) clearInterval(containerTimer)
      if (sectionTimer) clearInterval(sectionTimer)
      containerTimer = null
      sectionTimer = null
    }

    const onIntervalChange = () => restartTimers()

    const refreshNow = async () => {
      if (!shouldPoll()) return
      refreshing.value = true
      if (activeTab.value === 'containers') {
        await fetchContainers()
      } else {
        await fetchSection()
      }
    }

    const onAction = async (container, action) => {
      const name = container.name || container.id
      if (action === 'stop' || action === 'remove') {
        const verb = action === 'remove' ? '删除' : '停止'
        try {
          await ElMessageBox.confirm(
            `确定要${verb}容器「${name}」吗？${action === 'remove' ? '删除不可恢复。' : ''}`,
            '确认操作',
            { type: 'warning', confirmButtonText: verb, cancelButtonText: '取消' },
          )
        } catch {
          return
        }
      }
      if (action === 'remove' && isRunning(container.state)) {
        ElMessage.error('运行中的容器不能删除，请先停止')
        return
      }
      busyId.value = container.id
      try {
        await App.ShellDockerAction(props.machineName, container.id, action)
        ElMessage.success(`${stateLabel(container.state)} → ${actionLabel(action)} 成功`)
      } catch (e) {
        ElMessage.error(String(e || '操作失败'))
      } finally {
        busyId.value = ''
      }
      // 动作完成后立即刷新（重启中容器可能短暂消失，下一轮快照校正）
      fetchContainers()
    }

    const actionLabel = (action) => {
      const map = { start: '启动', stop: '停止', restart: '重启', pause: '暂停', unpause: '继续', remove: '删除' }
      return map[action] || action
    }

    const onLogs = (container) => {
      logContainer.value = container
      logVisible.value = true
    }

    const onTerminal = async (container) => {
      try {
        const sessionId = await App.OpenContainerTerminal(props.machineName, container.id)
        if (sessionId) {
          emit('terminal-opened', sessionId)
        }
      } catch (e) {
        ElMessage.error(String(e || '无法打开容器终端'))
      }
    }

    // 切机器：清空缓存并重拉；切连接/切视图：保留缓存，仅恢复轮询并后台刷新。
    watch(
      () => props.machineName,
      () => {
        containersData.value = null
        imagesData.value = null
        diskData.value = null
        failContainers = 0
        failSection = 0
        if (shouldPoll()) {
          restartTimers()
          fetchContainers()
          fetchSection()
        } else {
          stopTimers()
        }
      },
    )

    watch(
      () => [props.connected, props.viewVisible],
      () => {
        if (!shouldPoll()) {
          stopTimers()
          return
        }
        restartTimers()
        fetchContainers()
        fetchSection()
      },
    )

    watch(activeTab, () => {
      if (activeTab.value !== 'containers') fetchSection()
    })

    const onVisibilityChange = () => {
      const hidden = typeof document !== 'undefined' && document.hidden
      if (hidden === pageHidden.value) return
      pageHidden.value = hidden
      if (hidden) {
        stopTimers()
        return
      }
      if (shouldPoll()) {
        restartTimers()
        fetchContainers()
        fetchSection()
      }
    }

    onMounted(() => {
      document.addEventListener('visibilitychange', onVisibilityChange)
      if (shouldPoll()) {
        restartTimers()
        fetchContainers()
      }
    })

    onUnmounted(() => {
      document.removeEventListener('visibilitychange', onVisibilityChange)
      stopTimers()
    })

    return {
      activeTab,
      stateFilter,
      projectFilter,
      query,
      intervalMs,
      containersData,
      imagesData,
      diskData,
      loading,
      loadingSection,
      refreshing,
      staleContainers,
      staleSection,
      busyId,
      logVisible,
      logContainer,
      containersError,
      imagesError,
      diskError,
      filtered,
      projectOptions,
      hasUnassigned,
      tabDefs,
      computedImages,
      stateOptions,
      NO_PROJECT,
      intervalOptions: INTERVAL_OPTIONS,
      onIntervalChange,
      refreshNow,
      onAction,
      onLogs,
      onTerminal,
    }
  },
}
</script>

<style scoped>
.shell-docker-panel {
  display: flex;
  flex-direction: column;
  height: 100%;
  color: var(--fd-text, #e5e7eb);
  background: var(--fd-bg, #16181d);
}
.docker-topbar {
  display: flex;
  align-items: center;
  gap: 12px;
  height: 40px;
  padding: 0 12px;
  border-bottom: 1px solid var(--fd-border, rgba(255,255,255,0.08));
  flex: none;
}
.docker-back {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  border: none;
  background: transparent;
  color: var(--fd-accent, #60a5fa);
  cursor: pointer;
  padding: 4px 8px;
  border-radius: 4px;
  font-size: 13px;
}
.docker-back:hover { background: var(--fd-hover, rgba(255,255,255,0.06)); }
.docker-machine {
  font-family: var(--fd-mono, ui-monospace, Menlo, monospace);
  font-size: 12px;
  color: var(--fd-text-dim, #9ca3af);
  max-width: 200px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.docker-tabs {
  display: flex;
  align-items: center;
  gap: 4px;
  margin-left: auto;
}
.docker-tab {
  border: 1px solid transparent;
  background: transparent;
  color: var(--fd-text-dim, #9ca3af);
  padding: 4px 12px;
  border-radius: 4px;
  cursor: pointer;
  font-size: 13px;
}
.docker-tab.active {
  border-color: #f59e0b;
  color: #f59e0b;
}
.docker-tab:hover:not(.active) { color: var(--fd-text, #e5e7eb); }

.docker-toolbar {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 12px;
  border-bottom: 1px solid var(--fd-border, rgba(255,255,255,0.06));
  flex: none;
}
.tb-select { width: 120px; }
.tb-search { width: 220px; }
.tb-interval { width: 76px; }
.tb-spacer { flex: 1; }
.tb-refresh-label { margin-left: 4px; }

.docker-body {
  flex: 1;
  overflow: auto;
  position: relative;
}
.docker-state {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 10px;
  padding: 48px 16px;
  color: var(--fd-text-dim, #8a8f98);
  font-size: 13px;
}
.docker-state-error p { margin: 0; color: #f87171; }
.docker-stale {
  padding: 6px 12px;
  color: #fbbf24;
  font-size: 12px;
  background: rgba(251, 191, 36, 0.08);
}
.docker-filtered {
  padding: 6px 12px;
  color: var(--fd-text-dim, #9ca3af);
  font-size: 12px;
}
.docker-skeleton {
  padding: 8px 12px;
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.docker-skel-row {
  height: 44px;
  border-radius: 6px;
  background: var(--fd-hover, rgba(255,255,255,0.04));
  animation: docker-pulse 1.2s ease-in-out infinite;
}
@keyframes docker-pulse {
  0%, 100% { opacity: 0.5; }
  50% { opacity: 1; }
}
</style>
