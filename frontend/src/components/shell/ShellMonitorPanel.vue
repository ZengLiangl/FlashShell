<template>
  <div class="shell-monitor">
    <div class="monitor-header" @dblclick="onChromeTitleDblActivate" @mousedown="onChromeTitlePointerDown">
      <h3>机器监控</h3>
      <div class="monitor-header-spacer" aria-hidden="true" />
      <el-button v-if="activeMachine" class="conn-toggle" size="small" :type="activeConnected ? 'danger' : 'primary'"
        plain :title="activeConnected ? '断开连接（保留终端）' : '重新连接'" :loading="connecting"
        @click="$emit('toggle-connection')">
        <el-icon :size="14">
          <SwitchButton v-if="activeConnected" />
          <Connection v-else />
        </el-icon>
      </el-button>
    </div>

    <div v-if="!activeMachine" class="empty">连接机器后显示监控信息</div>
    <template v-else>
      <el-tabs v-model="monitorTab" class="monitor-tabs" @tab-change="onTabChange">
        <el-tab-pane label="概览" name="overview">
      <div class="machine-title">{{ activeMachine }}</div>

      <div class="field">
        <div class="label">IP</div>
        <div class="value-row">
          <span class="mono">{{ displayHost || '-' }}</span>
          <el-tooltip content="复制" placement="top">
            <el-button size="small" text type="primary" :disabled="!displayHost" @click="copyHost">
              <el-icon>
                <CopyDocument />
              </el-icon>
            </el-button>
          </el-tooltip>
        </div>
      </div>

      <div v-if="showOverviewSkeleton" class="mon-skeleton" aria-busy="true" aria-label="监控数据加载中">
        <div class="field">
          <div class="label">运行时长</div>
          <div class="mon-skel-line" style="width: 44%" />
        </div>

        <div class="metric">
          <div class="metric-head">
            <span>CPU</span>
            <span class="mon-skel-pill" style="width: 34px" />
          </div>
          <div class="mon-skel-bar" />
        </div>

        <div class="metric">
          <div class="metric-head">
            <span>内存</span>
            <span class="mon-skel-pill" style="width: 78px" />
          </div>
          <div class="mon-skel-bar" />
        </div>

        <div class="top-block">
          <div class="label">CPU 占用 TOP5</div>
          <div class="top-head">
            <span class="top-pid">PID</span>
            <span class="top-mem">内存</span>
            <span class="top-cpu">CPU</span>
            <span class="top-cmd">命令</span>
          </div>
          <div v-for="n in 5" :key="n" class="mon-skel-top-row">
            <span class="mon-skel-cell" style="width: 30px" />
            <span class="mon-skel-cell" style="width: 28px" />
            <span class="mon-skel-cell" style="width: 28px" />
            <span class="mon-skel-cell" :style="{ width: `${55 + ((n * 13) % 35)}%` }" />
          </div>
        </div>
      </div>

      <template v-else>
      <div v-if="activeConnected" class="sysinfo-block">
        <button type="button" class="sysinfo-toggle" :aria-expanded="sysinfoOpen" @click="sysinfoOpen = !sysinfoOpen">
          <span>系统信息</span>
          <el-icon :class="{ rotated: sysinfoOpen }">
            <ArrowDown />
          </el-icon>
        </button>
        <div class="fd-collapse-grid" :class="{ 'is-open': sysinfoOpen }" :inert="!sysinfoOpen || undefined">
          <div class="fd-collapse-inner">
            <div class="sysinfo-body">
              <div v-if="sysinfoLoading && !sysinfo" class="mon-skel-sysinfo" aria-busy="true">
                <div v-for="n in 4" :key="n" class="mon-skel-sysinfo-row">
                  <span class="mon-skel-cell" style="width: 38px" />
                  <span class="mon-skel-cell" :style="{ width: `${46 + ((n * 15) % 40)}%` }" />
                </div>
              </div>
              <div v-else-if="sysinfoError" class="error-sm">{{ sysinfoError }}</div>
              <template v-else-if="sysinfo">
                <div v-for="row in sysinfoRows" :key="row.label" class="sysinfo-row">
                  <span class="sysinfo-label">{{ row.label }}</span>
                  <span class="sysinfo-value">{{ row.value || '-' }}</span>
                </div>
              </template>
            </div>
          </div>
        </div>
      </div>

      <div class="field">
        <div class="label">运行时长</div>
        <div class="value">{{ snapshot?.uptimeText || '0' }}</div>
      </div>

      <div class="metric" :class="{ 'is-high': isHighUsage(snapshot?.cpuPercent) }">
        <div class="metric-head">
          <span>CPU</span>
          <span class="metric-value" :class="{ 'is-danger': isHighUsage(snapshot?.cpuPercent) }">
            {{ formatPct(snapshot?.cpuPercent) }}
          </span>
        </div>
        <el-progress :percentage="clampPct(snapshot?.cpuPercent)" :stroke-width="6"
          :status="progressStatus(snapshot?.cpuPercent)" :show-text="false" />
      </div>

      <div class="metric" :class="{ 'is-high': isHighUsage(snapshot?.memPercent) }">
        <div class="metric-head">
          <span>内存</span>
          <span class="metric-value" :class="{ 'is-danger': isHighUsage(snapshot?.memPercent) }">
            {{ formatPct(snapshot?.memPercent) }} · {{ snapshot?.memUsed || '0' }}/{{ snapshot?.memTotal || '0' }}
          </span>
        </div>
        <el-progress :percentage="clampPct(snapshot?.memPercent)" :stroke-width="6"
          :status="progressStatus(snapshot?.memPercent)" :show-text="false" />
      </div>

      <div
        v-if="hasSwap"
        class="metric"
        :class="{ 'is-high': isHighUsage(snapshot?.swapPercent) }"
      >
        <div class="metric-head">
          <span>交换</span>
          <span class="metric-value" :class="{ 'is-danger': isHighUsage(snapshot?.swapPercent) }">
            {{ formatPct(snapshot?.swapPercent) }} · {{ snapshot?.swapUsed || '0' }}/{{ snapshot?.swapTotal || '0' }}
          </span>
        </div>
        <el-progress :percentage="clampPct(snapshot?.swapPercent)" :stroke-width="6"
          :status="progressStatus(snapshot?.swapPercent)" :show-text="false" />
      </div>

      <div class="top-block">
        <div class="label">CPU 占用 TOP5</div>
        <div class="top-head">
          <span class="top-pid">PID</span>
          <span class="top-mem">内存</span>
          <span class="top-cpu">CPU</span>
          <span class="top-cmd">命令</span>
        </div>
        <div v-if="!(snapshot?.topMem || []).length" class="empty-sm">暂无数据</div>
        <div v-for="(p, idx) in (snapshot?.topMem || [])" :key="p.pid + idx" class="top-row">
          <div class="top-pid">{{ p.pid }}</div>
          <div class="top-mem" :class="{ 'is-danger': isHighUsage(p.mem) }">{{ formatPct1(p.mem) }}</div>
          <div class="top-cpu" :class="{ 'is-danger': isHighUsage(p.cpu) }">{{ formatPct1(p.cpu) }}</div>
          <div class="top-cmd">
            <el-tooltip
              :disabled="!p.command"
              placement="top"
              :show-after="250"
              :hide-after="0"
              popper-class="shell-monitor-cmd-tip"
            >
              <template #content>
                <div class="top-cmd-tip">{{ p.command }}</div>
              </template>
              <span class="top-cmd-text">{{ p.command }}</span>
            </el-tooltip>
          </div>
        </div>
      </div>

      <div v-if="netIfaces.length" class="net-block">
        <div class="net-head">
          <span class="net-up">↑ {{ snapshot?.netTxText || '0B/s' }}</span>
          <span class="net-down">↓ {{ snapshot?.netRxText || '0B/s' }}</span>
          <el-select v-model="selectedNetIface" class="net-iface-select" size="small" :disabled="!activeConnected"
            @change="onNetIfaceChange">
            <el-option v-for="iface in netIfaces" :key="iface" :label="iface" :value="iface" />
          </el-select>
        </div>
        <div class="net-chart">
          <div class="net-chart-y">
            <span>{{ netChartMaxText }}</span>
            <span>{{ netChartMidText }}</span>
            <span>0</span>
          </div>
          <div class="net-chart-bars">
            <div v-for="(pt, idx) in netHistory" :key="idx" class="net-bar-group">
              <div class="net-bar net-bar-tx" :style="{ height: barHeight(pt.tx) }"
                :title="`上行 ${formatRate(pt.tx)}`" />
              <div class="net-bar net-bar-rx" :style="{ height: barHeight(pt.rx) }"
                :title="`下行 ${formatRate(pt.rx)}`" />
            </div>
          </div>
        </div>
      </div>

      <div v-if="displayError" class="error">{{ displayError }}</div>
      </template>
        </el-tab-pane>

        <el-tab-pane label="磁盘" name="disks">
          <div class="tab-toolbar">
            <span class="tab-toolbar-label">磁盘挂载</span>
            <el-button size="small" text type="primary" :loading="diskLoading" @click="loadDisks">刷新</el-button>
          </div>
          <div v-if="diskError" class="error-sm">{{ diskError }}</div>
          <div v-else-if="diskLoading && !diskList.length" class="mon-skel-table" aria-busy="true">
            <div v-for="n in 5" :key="n" class="mon-skel-table-row">
              <span class="mon-skel-cell" :style="{ width: `${45 + ((n * 11) % 35)}%` }" />
              <span class="mon-skel-cell" style="width: 36px" />
              <span class="mon-skel-cell" style="width: 32px" />
            </div>
          </div>
          <div v-else-if="!diskList.length" class="empty-sm">暂无数据</div>
          <div v-else class="data-table-wrap">
            <div class="data-head disk-head">
              <span>路径</span><span>可用</span><span>大小</span><span>已用</span>
            </div>
            <div v-for="(d, idx) in diskList" :key="d.path + idx" class="data-row disk-row">
              <span class="data-cmd" :title="d.path">{{ d.path }}</span>
              <span>{{ d.avail || '-' }}</span>
              <span>{{ d.size || '-' }}</span>
              <span :class="{ 'is-danger': isHighUsage(d.usePercent) }">{{ d.usePct || '-' }}</span>
            </div>
          </div>
        </el-tab-pane>

        <el-tab-pane label="进程" name="processes">
          <div class="tab-toolbar">
            <span class="tab-toolbar-label">进程列表</span>
            <el-button size="small" text type="primary" :loading="processLoading" @click="loadProcesses">刷新</el-button>
          </div>
          <div v-if="processError" class="error-sm">{{ processError }}</div>
          <div v-else-if="processLoading && !processList.length" class="mon-skel-table" aria-busy="true">
            <div v-for="n in 6" :key="n" class="mon-skel-table-row">
              <span class="mon-skel-cell" style="width: 32px" />
              <span class="mon-skel-cell" style="width: 28px" />
              <span class="mon-skel-cell" :style="{ width: `${45 + ((n * 13) % 40)}%` }" />
            </div>
          </div>
          <div v-else-if="!processList.length" class="empty-sm">暂无数据</div>
          <div v-else class="data-table-wrap">
            <div class="data-head proc-head">
              <span>PID</span><span>用户</span><span>CPU</span><span>内存</span><span>命令</span>
            </div>
            <div v-for="(p, idx) in processList" :key="p.pid + idx" class="data-row proc-row">
              <span>{{ p.pid }}</span>
              <span>{{ p.user || '-' }}</span>
              <span :class="{ 'is-danger': isHighUsage(p.cpu) }">{{ formatPct1(p.cpu) }}</span>
              <span :class="{ 'is-danger': isHighUsage(p.mem) }">{{ formatPct1(p.mem) }}</span>
              <span class="data-cmd" :title="p.command">{{ p.command }}</span>
            </div>
          </div>
        </el-tab-pane>

        <el-tab-pane label="端口" name="ports">
          <div class="tab-toolbar">
            <span class="tab-toolbar-label">监听端口</span>
            <el-button size="small" text type="primary" :loading="portsLoading" @click="loadPorts">刷新</el-button>
          </div>
          <div v-if="portsError" class="error-sm">{{ portsError }}</div>
          <div v-else-if="portsLoading && !portList.length" class="mon-skel-table" aria-busy="true">
            <div v-for="n in 5" :key="n" class="mon-skel-table-row">
              <span class="mon-skel-cell" style="width: 28px" />
              <span class="mon-skel-cell" style="width: 48px" />
              <span class="mon-skel-cell" :style="{ width: `${40 + ((n * 14) % 40)}%` }" />
            </div>
          </div>
          <div v-else-if="!portList.length" class="empty-sm">暂无数据</div>
          <div v-else class="data-table-wrap">
            <div class="data-head port-head">
              <span>协议</span><span>地址</span><span>端口</span><span>PID</span><span>进程</span>
            </div>
            <div v-for="(p, idx) in portList" :key="p.proto + p.port + idx" class="data-row port-row">
              <span>{{ p.proto }}</span>
              <span>{{ p.address || '*' }}</span>
              <span>{{ p.port }}</span>
              <span>{{ p.pid || '-' }}</span>
              <span class="data-cmd" :title="p.process">{{ p.process || '-' }}</span>
            </div>
          </div>
        </el-tab-pane>
      </el-tabs>
    </template>
  </div>
</template>

<script>
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { Connection, SwitchButton, ArrowDown } from '@element-plus/icons-vue'
import { EventsOn } from '../../../wailsjs/runtime/runtime'
import * as App from '../../../wailsjs/go/app/App'
import { onChromeTitleDblActivate, onChromeTitlePointerDown } from '../../utils/windowChrome'
import {
  hasUsefulMonitorSnapshot,
  shouldDiscardMonitorResult,
  shouldKeepCurrentMonitorSnapshot,
  shouldReplaceMonitorCache,
} from '../../utils/shellTabViewCache'

const isAuxMissingError = (msg) => /辅助连接(未建立|不存在)/.test(String(msg || ''))
const DEFAULT_INTERVAL_MS = 1000
const NET_CHART_DEFAULT_MAX = 200 * 1024

const clampIntervalMs = (ms) => {
  const n = Number(ms)
  if (!Number.isFinite(n) || n < 200) return DEFAULT_INTERVAL_MS
  return Math.min(60000, Math.round(n))
}

export default {
  name: 'ShellMonitorPanel',
  components: { Connection, SwitchButton, ArrowDown },
  props: {
    activeMachine: { type: String, default: '' },
    configuredHost: { type: String, default: '' },
    activeConnected: { type: Boolean, default: false },
    connecting: { type: Boolean, default: false },
  },
  emits: ['toggle-connection'],
  setup(props) {
    const snapshot = ref(null)
    const loading = ref(false)
    const intervalMs = ref(DEFAULT_INTERVAL_MS)
    const netHistory = ref([])
    const selectedNetIface = ref('')
    const netIfaces = ref([])
    const sysinfoOpen = ref(false)
    const sysinfoLoading = ref(false)
    const sysinfo = ref(null)
    const sysinfoError = ref('')
    const monitorTab = ref('overview')
    const processList = ref([])
    const processLoading = ref(false)
    const processError = ref('')
    const portList = ref([])
    const portsLoading = ref(false)
    const portsError = ref('')
    const diskList = ref([])
    const diskLoading = ref(false)
    const diskError = ref('')
    let timer = null
    const NET_HISTORY_LEN = 24
    /** 按会话记住上次监控画面，切 tab 先展示缓存再后台刷新 */
    const cacheByMachine = Object.create(null)

    /** 占用 ≥80% 视为过高，标红提示 */
    const HIGH_USAGE = 80

    const loadInterval = async () => {
      try {
        const config = await App.GetSystemSettings()
        intervalMs.value = clampIntervalMs(config?.shellMonitorIntervalMs)
      } catch {
        intervalMs.value = DEFAULT_INTERVAL_MS
      }
    }

    const zeroSnapshot = (name, host = '') => ({
      machineName: name || '',
      host: host || '',
      uptimeText: '0',
      cpuPercent: 0,
      memPercent: 0,
      memUsed: '0',
      memTotal: '0',
      swapPercent: 0,
      swapUsed: '0',
      swapTotal: '0',
      topMem: [],
      netIface: '',
      netIfaces: [],
      netRxRate: 0,
      netTxRate: 0,
      netRxText: '0B/s',
      netTxText: '0B/s',
      error: '',
    })

    /** 连接中 / 未连接：不拉监控，全部归零 */
    const isIdle = () => !props.activeConnected || props.connecting

    const hasUsefulSnapshot = hasUsefulMonitorSnapshot

    const captureMonitorCache = (name) => {
      const key = String(name || '').trim()
      if (!key) return
      if (!shouldReplaceMonitorCache({
        current: snapshot.value,
        hasExisting: !!cacheByMachine[key],
      })) return
      cacheByMachine[key] = {
        snapshot: snapshot.value,
        netHistory: netHistory.value.slice(),
        selectedNetIface: selectedNetIface.value,
        netIfaces: netIfaces.value.slice(),
        sysinfo: sysinfo.value,
        sysinfoError: sysinfoError.value,
        processList: processList.value.slice(),
        processError: processError.value,
        portList: portList.value.slice(),
        portsError: portsError.value,
        diskList: diskList.value.slice(),
        diskError: diskError.value,
      }
    }

    const restoreMonitorCache = (name) => {
      const key = String(name || '').trim()
      const cached = key ? cacheByMachine[key] : null
      if (!cached || !hasUsefulSnapshot(cached.snapshot)) return false
      snapshot.value = cached.snapshot
      netHistory.value = cached.netHistory.slice()
      selectedNetIface.value = cached.selectedNetIface
      netIfaces.value = cached.netIfaces.slice()
      sysinfo.value = cached.sysinfo
      sysinfoError.value = cached.sysinfoError
      processList.value = cached.processList.slice()
      processError.value = cached.processError
      portList.value = cached.portList.slice()
      portsError.value = cached.portsError
      diskList.value = cached.diskList.slice()
      diskError.value = cached.diskError
      return true
    }

    const configuredHostText = () => String(props.configuredHost || '').trim()

    const displayHost = computed(() => {
      const configured = configuredHostText()
      if (configured) return configured
      const snap = snapshot.value
      if (!snap) return ''
      if (String(snap.machineName || '') !== String(props.activeMachine || '')) return ''
      return String(snap.host || '').trim()
    })

    const resetToZero = () => {
      stopTimer()
      netHistory.value = []
      selectedNetIface.value = ''
      netIfaces.value = []
      sysinfo.value = null
      sysinfoError.value = ''
      if (!props.activeMachine) {
        snapshot.value = null
        return
      }
      const sameMachine = snapshot.value?.machineName === props.activeMachine
      const carried = sameMachine ? String(snapshot.value?.host || '').trim() : ''
      snapshot.value = zeroSnapshot(props.activeMachine, configuredHostText() || carried)
    }

    const displayError = computed(() => {
      const err = snapshot.value?.error
      if (!err || isAuxMissingError(err)) return ''
      return err
    })

    /** 连接中或刚连上尚未拿到首帧有效监控数据时展示骨架屏，避免 0% / 0/0 / 暂无数据 突然跳变 */
    const showOverviewSkeleton = computed(() => {
      if (!props.activeMachine) return false
      if (displayError.value) return false
      if (props.connecting) return true
      if (props.activeConnected && !hasUsefulSnapshot(snapshot.value)) return true
      return false
    })

    /** 有交换分区（total>0）才展示；无 Swap 的机器不占位 */
    const hasSwap = computed(() => {
      const total = String(snapshot.value?.swapTotal || '').trim()
      if (!total || total === '0' || total === '0 B' || total === '0B') return false
      const pct = Number(snapshot.value?.swapPercent)
      // 后端仅在 swap total>0 时写入；再兜底排除纯零串
      return Number.isFinite(pct) || /[1-9]/.test(total)
    })

    const clampPct = (v) => {
      const n = Number(v) || 0
      return Math.max(0, Math.min(100, Math.round(n)))
    }
    const formatPct = (v) => `${clampPct(v)}%`
    const formatPct1 = (v) => {
      const n = Number(v)
      if (!Number.isFinite(n)) return '0.0%'
      return `${n.toFixed(1)}%`
    }
    const isHighUsage = (v) => {
      const n = Number(v)
      return Number.isFinite(n) && n >= HIGH_USAGE
    }
    const progressStatus = (v) => (isHighUsage(v) ? 'exception' : undefined)

    const formatRate = (bps) => {
      const n = Number(bps) || 0
      if (n < 1024) return `${Math.round(n)}B/s`
      if (n < 1024 * 1024) return `${Math.round(n / 1024)}K/s`
      return `${(n / 1024 / 1024).toFixed(1)}M/s`
    }

    const pushNetHistory = (rx, tx) => {
      const next = [...netHistory.value, { rx: Number(rx) || 0, tx: Number(tx) || 0 }]
      netHistory.value = next.slice(-NET_HISTORY_LEN)
    }

    const netChartMax = computed(() => {
      let max = NET_CHART_DEFAULT_MAX
      for (const pt of netHistory.value) {
        max = Math.max(max, pt.rx, pt.tx)
      }
      return max
    })

    const netChartMaxText = computed(() => formatRate(netChartMax.value).replace('/s', ''))
    const netChartMidText = computed(() => formatRate(netChartMax.value / 2).replace('/s', ''))

    const barHeight = (v) => {
      const max = netChartMax.value || 1
      const n = Number(v) || 0
      if (n <= 0) return '0'
      const pct = (n / max) * 100
      return `${Math.max(2, Math.min(100, pct))}%`
    }

    const sysinfoRows = computed(() => {
      const i = sysinfo.value
      if (!i) return []
      return [
        { label: '主机名', value: i.hostname },
        { label: '操作系统', value: i.os },
        { label: '内核', value: i.kernel },
        { label: '架构', value: i.arch },
        { label: 'CPU', value: i.cpuModel },
        { label: '磁盘', value: i.diskSummary },
      ]
    })

    const loadSystemInfo = async () => {
      if (!props.activeMachine || isIdle()) {
        if (!sysinfo.value) sysinfoError.value = ''
        return
      }
      const machineAtStart = props.activeMachine
      const had = !!(sysinfo.value && sysinfo.value.machineName === props.activeMachine)
      sysinfoLoading.value = !had
      if (!had) sysinfoError.value = ''
      try {
        const data = await App.GetShellSystemInfo(props.activeMachine)
        if (shouldDiscardMonitorResult({
          idle: isIdle(),
          activeMachine: props.activeMachine,
          machineAtStart,
        })) return
        if (data?.error) {
          // 辅助通道短暂缺失：不直接刷红，稍后由连接态变化 / 展开时重试
          if (isAuxMissingError(data.error)) {
            sysinfoError.value = ''
            if (!had) sysinfo.value = null
          } else {
            sysinfoError.value = data.error
            sysinfo.value = data
          }
        } else {
          sysinfo.value = data
        }
      } catch (e) {
        if (shouldDiscardMonitorResult({
          idle: isIdle(),
          activeMachine: props.activeMachine,
          machineAtStart,
        })) return
        if (isAuxMissingError(e)) {
          sysinfoError.value = ''
          if (!had) sysinfo.value = null
        } else {
          sysinfoError.value = String(e)
          if (!had) sysinfo.value = null
        }
      } finally {
        sysinfoLoading.value = false
      }
    }

    const syncNetIfaces = (snap) => {
      const list = Array.isArray(snap?.netIfaces) ? snap.netIfaces.filter(Boolean) : []
      if (list.length) netIfaces.value = list
      const iface = snap?.netIface || list[0] || ''
      if (iface && (!selectedNetIface.value || !netIfaces.value.includes(selectedNetIface.value))) {
        selectedNetIface.value = iface
      }
    }

    const onNetIfaceChange = () => {
      netHistory.value = []
      refresh()
    }

    const loadProcesses = async () => {
      if (!props.activeMachine || isIdle()) {
        processList.value = []
        processError.value = ''
        return
      }
      processLoading.value = true
      processError.value = ''
      const machineAtStart = props.activeMachine
      try {
        const data = await App.GetShellProcessList(props.activeMachine)
        if (shouldDiscardMonitorResult({
          idle: isIdle(),
          activeMachine: props.activeMachine,
          machineAtStart,
        })) return
        if (isAuxMissingError(data?.error)) return
        if (data?.error) {
          processError.value = data.error
          processList.value = []
        } else {
          processList.value = data?.processes || []
        }
      } catch (e) {
        if (shouldDiscardMonitorResult({
          idle: isIdle(),
          activeMachine: props.activeMachine,
          machineAtStart,
        })) return
        if (!isAuxMissingError(e)) processError.value = String(e)
        processList.value = []
      } finally {
        processLoading.value = false
      }
    }

    const loadPorts = async () => {
      if (!props.activeMachine || isIdle()) {
        portList.value = []
        portsError.value = ''
        return
      }
      portsLoading.value = true
      portsError.value = ''
      const machineAtStart = props.activeMachine
      try {
        const data = await App.GetShellListenPorts(props.activeMachine)
        if (shouldDiscardMonitorResult({
          idle: isIdle(),
          activeMachine: props.activeMachine,
          machineAtStart,
        })) return
        if (isAuxMissingError(data?.error)) return
        if (data?.error) {
          portsError.value = data.error
          portList.value = []
        } else {
          portList.value = data?.ports || []
        }
      } catch (e) {
        if (shouldDiscardMonitorResult({
          idle: isIdle(),
          activeMachine: props.activeMachine,
          machineAtStart,
        })) return
        if (!isAuxMissingError(e)) portsError.value = String(e)
        portList.value = []
      } finally {
        portsLoading.value = false
      }
    }

    const loadDisks = async () => {
      if (!props.activeMachine || isIdle()) {
        diskList.value = []
        diskError.value = ''
        return
      }
      diskLoading.value = true
      diskError.value = ''
      const machineAtStart = props.activeMachine
      try {
        const data = await App.GetShellDiskList(props.activeMachine)
        if (shouldDiscardMonitorResult({
          idle: isIdle(),
          activeMachine: props.activeMachine,
          machineAtStart,
        })) return
        if (isAuxMissingError(data?.error)) return
        if (data?.error) {
          diskError.value = data.error
          diskList.value = []
        } else {
          diskList.value = data?.disks || []
        }
      } catch (e) {
        if (shouldDiscardMonitorResult({
          idle: isIdle(),
          activeMachine: props.activeMachine,
          machineAtStart,
        })) return
        if (!isAuxMissingError(e)) diskError.value = String(e)
        diskList.value = []
      } finally {
        diskLoading.value = false
      }
    }

    const onTabChange = (name) => {
      if (name === 'processes') loadProcesses()
      if (name === 'ports') loadPorts()
      if (name === 'disks') loadDisks()
    }

    const refresh = async () => {
      if (!props.activeMachine) {
        snapshot.value = null
        return
      }
      if (isIdle()) {
        resetToZero()
        return
      }
      loading.value = true
      const machineAtStart = props.activeMachine
      try {
        const snap = await App.GetShellMonitor(props.activeMachine, selectedNetIface.value || '')
        // 轮询返回时若已断开/改切机器，丢弃结果，切勿把当前画面清零
        if (shouldDiscardMonitorResult({
          idle: isIdle(),
          activeMachine: props.activeMachine,
          machineAtStart,
        })) {
          return
        }
        const nextSnap = {
          ...zeroSnapshot(props.activeMachine),
          ...snap,
          uptimeText: snap?.uptimeText || '0',
          memUsed: snap?.memUsed || '0',
          memTotal: snap?.memTotal || '0',
          swapPercent: snap?.swapPercent || 0,
          swapUsed: snap?.swapUsed || '0',
          swapTotal: snap?.swapTotal || '0',
          topMem: snap?.topMem || [],
          netIface: snap?.netIface || '',
          netIfaces: snap?.netIfaces || [],
          netRxText: snap?.netRxText || '0B/s',
          netTxText: snap?.netTxText || '0B/s',
          error: isAuxMissingError(snap?.error) ? '' : (snap?.error || ''),
        }
        // 辅助通道短暂缺失或空快照：只保住当前这台机器的上次有效画面
        if (shouldKeepCurrentMonitorSnapshot({
          current: snapshot.value,
          activeMachine: props.activeMachine,
          incoming: nextSnap,
          auxMissing: isAuxMissingError(snap?.error),
        })) {
          return
        }
        if (isAuxMissingError(snap?.error) || !hasUsefulSnapshot(nextSnap)) {
          snapshot.value = {
            ...zeroSnapshot(props.activeMachine, snap?.host || ''),
            host: snap?.host || '',
          }
          return
        }
        snapshot.value = nextSnap
        syncNetIfaces(snap)
        if (snap?.netIface) {
          pushNetHistory(snap.netRxRate, snap.netTxRate)
        }
        captureMonitorCache(props.activeMachine)
      } catch (e) {
        if (shouldDiscardMonitorResult({
          idle: isIdle(),
          activeMachine: props.activeMachine,
          machineAtStart,
        })) {
          return
        }
        if (isAuxMissingError(e)) {
          if (shouldKeepCurrentMonitorSnapshot({
            current: snapshot.value,
            activeMachine: props.activeMachine,
            incoming: null,
            auxMissing: true,
          })) return
          snapshot.value = zeroSnapshot(props.activeMachine, snapshot.value?.host || '')
        } else {
          snapshot.value = {
            ...zeroSnapshot(props.activeMachine, snapshot.value?.host || ''),
            error: String(e),
          }
        }
      } finally {
        loading.value = false
      }
    }

    const copyHost = async () => {
      const host = displayHost.value
      if (!host) return
      try {
        await navigator.clipboard.writeText(host)
      } catch {
        // 静默失败：复制 IP 不弹轻提示
      }
    }

    const stopTimer = () => {
      if (timer) {
        clearInterval(timer)
        timer = null
      }
    }

    const startTimer = () => {
      stopTimer()
      if (!props.activeMachine) {
        snapshot.value = null
        return
      }
      if (isIdle()) {
        resetToZero()
        return
      }
      refresh()
      timer = setInterval(refresh, intervalMs.value)
    }

    const onSettingsChanged = (payload) => {
      const next = clampIntervalMs(payload?.shellMonitorIntervalMs)
      if (next === intervalMs.value) return
      intervalMs.value = next
      if (props.activeMachine && !isIdle()) {
        startTimer()
      }
    }

    watch(
      () => [props.activeMachine, props.activeConnected, props.connecting],
      ([name], prevTuple) => {
        const prevName = prevTuple?.[0]
        if (prevName && prevName !== name) captureMonitorCache(prevName)
        if (isIdle()) {
          resetToZero()
          return
        }
        if (name && name !== prevName) {
          if (!restoreMonitorCache(name)) {
            snapshot.value = zeroSnapshot(name)
            netHistory.value = []
            selectedNetIface.value = ''
            netIfaces.value = []
            sysinfo.value = null
            sysinfoError.value = ''
            processList.value = []
            processError.value = ''
            portList.value = []
            portsError.value = ''
            diskList.value = []
            diskError.value = ''
          }
        }
        loadSystemInfo()
        startTimer()
        if (monitorTab.value === 'processes') loadProcesses()
        if (monitorTab.value === 'ports') loadPorts()
        if (monitorTab.value === 'disks') loadDisks()
      },
      { immediate: true },
    )

    watch(sysinfoOpen, (open) => {
      if (open && !isIdle() && !sysinfo.value && !sysinfoLoading.value) {
        loadSystemInfo()
      }
    })
    let offSystemSettingsChanged = null
    onMounted(async () => {
      await loadInterval()
      // 用返回的取消函数解绑，避免 EventsOff 清掉其它组件（如 ShellTerminal）的同名监听
      offSystemSettingsChanged = EventsOn('system-settings:changed', onSettingsChanged)
      startTimer()
    })
    onUnmounted(() => {
      stopTimer()
      offSystemSettingsChanged?.()
      offSystemSettingsChanged = null
    })

    return {
      snapshot,
      onChromeTitleDblActivate,
      onChromeTitlePointerDown,
      loading,
      displayError,
      displayHost,
      showOverviewSkeleton,
      hasSwap,
      netHistory,
      netIfaces,
      selectedNetIface,
      sysinfoOpen,
      sysinfoLoading,
      sysinfo,
      sysinfoError,
      sysinfoRows,
      monitorTab,
      processList,
      processLoading,
      processError,
      portList,
      portsLoading,
      portsError,
      diskList,
      diskLoading,
      diskError,
      loadProcesses,
      loadPorts,
      loadDisks,
      onTabChange,
      onNetIfaceChange,
      netChartMaxText,
      netChartMidText,
      clampPct,
      formatPct,
      formatPct1,
      formatRate,
      barHeight,
      isHighUsage,
      progressStatus,
      copyHost,
    }
  },
}
</script>

<style scoped>
.shell-monitor {
  display: flex;
  flex-direction: column;
  height: 100%;
  width: var(--shell-side-width, auto);
  min-width: var(--shell-side-width, 0);
  max-width: var(--shell-side-width, none);
  padding: var(--space-5, 12px);
  box-sizing: border-box;
  background: var(--app-panel-bg);
  color: var(--app-text);
  overflow: auto;
}

.monitor-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  min-height: 30px;
  margin-bottom: var(--space-4, 8px);
}

.monitor-header-spacer {
  flex: 1;
  min-width: 8px;
  align-self: stretch;
}

.monitor-header h3 {
  margin: 0;
  font-size: var(--type-headline-size, 13px);
  line-height: var(--type-headline-line, 1.36);
  letter-spacing: var(--type-headline-track, -0.008em);
  font-weight: 600;
}

.conn-toggle {
  flex-shrink: 0;
  gap: 4px;
}

.machine-title {
  font-size: var(--type-title3-size, 15px);
  line-height: var(--type-title3-line, 1.32);
  letter-spacing: var(--type-title3-track, -0.011em);
  font-weight: 600;
  margin-bottom: var(--space-4, 8px);
}

.field,
.metric,
.top-block {
  margin-bottom: var(--space-5, 12px);
}

.label {
  font-size: var(--type-footnote-size, 11.5px);
  line-height: var(--type-footnote-line, 1.3);
  color: var(--app-text-muted);
  margin-bottom: 3px;
}

.top-block {
  padding-top: var(--space-3, 6px);
  border-top: 1px solid color-mix(in oklch, var(--app-border) 75%, transparent);
}

.top-block .label {
  font-size: var(--type-callout-size, 12px);
  font-weight: 600;
  color: var(--app-text);
  margin-bottom: 6px;
}

.value-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.mono,
.value {
  font-family: var(--font-mono, ui-monospace, SFMono-Regular, Menlo, Consolas, monospace);
  font-size: var(--type-callout-size, 12.5px);
  font-variant-numeric: tabular-nums;
}

.metric {
  padding: 8px 10px;
  border-radius: var(--radius-lg, 10px);
  background: color-mix(in oklch, var(--surface-2, var(--app-inset-bg)) 72%, transparent);
  border: 1px solid color-mix(in oklch, var(--border, var(--app-border)) 65%, transparent);
  margin-bottom: 8px;
}

.metric-head {
  display: flex;
  justify-content: space-between;
  align-items: baseline;
  font-size: var(--type-callout-size, 12px);
  font-weight: 600;
  margin-bottom: 6px;
}

.metric-head span:first-child {
  color: var(--app-text-secondary, var(--app-text));
  letter-spacing: 0.01em;
}

.metric-value {
  font-family: var(--font-mono, ui-monospace, SFMono-Regular, Menlo, Consolas, monospace);
  font-size: var(--type-callout-size, 12px);
  font-weight: 600;
  font-variant-numeric: tabular-nums;
  color: var(--app-text);
}

.metric :deep(.el-progress-bar__outer) {
  height: 6px !important;
  border-radius: 999px;
  background: color-mix(in srgb, var(--app-border) 72%, transparent);
}

.metric :deep(.el-progress-bar__inner) {
  border-radius: 999px;
  transition: width 260ms var(--ease-out, cubic-bezier(0.23, 1, 0.32, 1)) !important;
}

.metric.is-high .metric-head span:first-child {
  color: var(--el-color-danger);
  font-weight: 600;
}

.metric-value.is-danger,
.top-mem.is-danger,
.top-cpu.is-danger {
  color: var(--el-color-danger);
  font-weight: 700;
}

.top-head,
.top-row {
  display: grid;
  grid-template-columns: 46px 46px 50px minmax(0, 1fr);
  gap: 6px;
  align-items: center;
  padding: 5px 4px;
  font-size: var(--type-footnote-size, 11.5px);
  font-variant-numeric: tabular-nums;
}

.top-head {
  color: var(--app-text-muted);
  border-bottom: 1px solid color-mix(in oklch, var(--app-border) 75%, transparent);
  padding-bottom: 4px;
  margin-bottom: 2px;
  font-weight: 600;
}

.top-row {
  border-radius: var(--radius-xs, 4px);
  border-bottom: 1px solid color-mix(in oklch, var(--app-border) 50%, transparent);
  transition: background-color var(--motion-instant, 90ms) var(--ease-out, ease);
}

.top-row:last-child {
  border-bottom: none;
}

@media (hover: hover) and (pointer: fine) {
  .top-row:hover {
    background: color-mix(in oklch, var(--fg, var(--app-text)) 5%, transparent);
  }
}

.top-pid,
.top-mem,
.top-cpu {
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  color: var(--app-text-secondary);
}

.top-cmd {
  min-width: 0;
  max-width: 100%;
  overflow: hidden;
}

.top-cmd-text,
.top-cmd :deep(.el-tooltip__trigger) {
  display: block;
  min-width: 0;
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  cursor: default;
}

.top-cmd-tip {
  max-width: min(420px, 70vw);
  word-break: break-all;
  white-space: pre-wrap;
  line-height: 1.45;
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  font-size: 12px;
}

.empty,
.empty-sm {
  color: var(--app-text-muted);
  font-size: 12px;
  padding: 16px 0;
  text-align: center;
}

.empty-sm {
  padding: 8px 0;
  text-align: left;
}

.error {
  color: var(--terminal-error);
  font-size: 12px;
  margin-top: 8px;
}

.net-block {
  margin-bottom: var(--space-5, 12px);
  padding-top: 4px;
  border-top: 1px solid var(--app-border);
}

.net-head {
  display: flex;
  align-items: center;
  gap: var(--space-5, 12px);
  font-size: 11px;
  margin-bottom: 4px;
  color: var(--app-text-muted);
}

.net-up {
  color: var(--warning, var(--el-color-warning));
  font-variant-numeric: tabular-nums;
}

.net-down {
  color: var(--success, var(--el-color-success));
  font-variant-numeric: tabular-nums;
}

.net-iface {
  margin-left: auto;
  color: var(--app-text-muted);
  font-size: 11px;
}

.net-chart {
  display: flex;
  gap: 4px;
  height: 52px;
  align-items: stretch;
}

.net-chart-y {
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  font-size: 10px;
  color: var(--app-text-muted);
  width: 28px;
  flex-shrink: 0;
  font-variant-numeric: tabular-nums;
}

.net-chart-bars {
  flex: 1;
  display: flex;
  align-items: flex-end;
  gap: 2px;
  border-bottom: 1px solid color-mix(in srgb, var(--app-border) 80%, transparent);
  padding-bottom: 1px;
  min-width: 0;
}

.net-bar-group {
  flex: 1 1 0;
  min-width: 0;
  height: 100%;
  display: flex;
  flex-direction: row;
  align-items: flex-end;
  justify-content: center;
  gap: 1px;
}

.net-bar {
  flex: 1 1 0;
  min-width: 0;
  max-width: 6px;
  min-height: 0;
  border-radius: 2px 2px 0 0;
  opacity: 0.88;
  transition: height 220ms var(--ease-out, cubic-bezier(0.23, 1, 0.32, 1));
}

.net-bar-tx {
  background: color-mix(in oklch, var(--warning, #d97706) 72%, var(--muted));
}

.net-bar-rx {
  background: color-mix(in oklch, var(--success, #16a34a) 72%, var(--muted));
}

.sysinfo-block {
  margin-bottom: var(--space-6, 16px);
}

.sysinfo-toggle {
  width: 100%;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 6px 8px;
  margin: 0 -8px;
  width: calc(100% + 16px);
  border: none;
  border-radius: var(--radius-sm, 6px);
  background: transparent;
  color: var(--app-text);
  font-size: var(--type-callout-size, 12px);
  font-weight: 600;
  cursor: pointer;
  transition: background-color var(--motion-fast, 140ms) var(--ease-standard, ease);
}

.sysinfo-toggle:hover {
  background: color-mix(in oklch, var(--fg, var(--app-text)) 5%, transparent);
}

.sysinfo-toggle .el-icon {
  transition: transform var(--motion-base, 200ms) var(--ease-emphasized, cubic-bezier(0.32, 0.72, 0, 1));
  color: var(--app-text-muted);
}

.sysinfo-toggle .el-icon.rotated {
  transform: rotate(180deg);
}

.sysinfo-body {
  padding: 4px 0 8px;
}

.sysinfo-row {
  display: flex;
  flex-direction: column;
  gap: 2px;
  margin-bottom: 8px;
}

.sysinfo-label {
  font-size: 11px;
  color: var(--app-text-muted);
}

.sysinfo-value {
  font-size: 12px;
  line-height: 1.4;
  word-break: break-word;
}

.error-sm {
  color: var(--terminal-error);
  font-size: 12px;
}

.net-iface-select {
  margin-left: auto;
  width: 88px;
  flex-shrink: 0;
}

.net-iface-select :deep(.el-input__wrapper) {
  padding: 0 6px;
}

.net-iface-select :deep(.el-input__inner) {
  font-size: 11px;
}

.monitor-tabs :deep(.el-tabs__header) {
  margin-bottom: 8px;
}

.monitor-tabs :deep(.el-tabs__item) {
  font-size: 12px;
  padding: 0 var(--space-5, 12px);
  height: var(--control-size, 32px);
}

.tab-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 8px;
}

.tab-toolbar-label {
  font-size: 12px;
  font-weight: 600;
}

.data-table-wrap {
  display: flex;
  flex-direction: column;
  gap: 0;
}

.data-head,
.data-row {
  display: grid;
  gap: 6px;
  align-items: center;
  font-size: var(--type-footnote-size, 11.5px);
  font-variant-numeric: tabular-nums;
  padding: 5px 4px;
}

.data-head {
  color: var(--app-text-muted);
  font-weight: 600;
  border-bottom: 1px solid color-mix(in oklch, var(--app-border) 75%, transparent);
}

.data-row {
  border-radius: var(--radius-xs, 4px);
  border-bottom: 1px solid color-mix(in oklch, var(--app-border) 45%, transparent);
  transition: background-color var(--motion-instant, 90ms) var(--ease-out, ease);
}

@media (hover: hover) and (pointer: fine) {
  .data-row:hover {
    background: color-mix(in oklch, var(--fg, var(--app-text)) 5%, transparent);
  }
}

.proc-head,
.proc-row {
  grid-template-columns: 48px 52px 44px 44px minmax(0, 1fr);
}

.port-head,
.port-row {
  grid-template-columns: 44px minmax(0, 1fr) 44px 44px minmax(0, 1fr);
}

.disk-head,
.disk-row {
  grid-template-columns: minmax(0, 1.4fr) 64px 64px 48px;
}

.data-head {
  color: var(--app-text-muted);
  border-bottom: 1px solid var(--app-border);
}

.data-row {
  border-bottom: 1px solid color-mix(in srgb, var(--app-border) 70%, transparent);
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
}

.data-cmd {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

/* 监控面板骨架屏（与真实内容等高，避免首帧数据到达时跳变） */
.mon-skeleton {
  display: flex;
  flex-direction: column;
}

.mon-skel-line,
.mon-skel-pill,
.mon-skel-bar,
.mon-skel-cell {
  display: inline-block;
  border-radius: 4px;
  background: linear-gradient(
    90deg,
    color-mix(in srgb, var(--app-text-muted, #8e8e93) 12%, transparent) 25%,
    color-mix(in srgb, var(--app-text-muted, #8e8e93) 22%, transparent) 50%,
    color-mix(in srgb, var(--app-text-muted, #8e8e93) 12%, transparent) 75%
  );
  background-size: 200% 100%;
  animation: mon-skel-shimmer 1.35s ease-in-out infinite;
}

.mon-skel-line {
  height: 14px;
  margin: 4px 0 2px;
}

.mon-skel-pill {
  height: 12px;
}

.mon-skel-bar {
  display: block;
  width: 100%;
  height: 6px;
  border-radius: 999px;
}

.mon-skel-top-row {
  display: grid;
  grid-template-columns: 44px 40px 40px minmax(0, 1fr);
  align-items: center;
  gap: 6px;
  padding: 5px 2px;
  border-bottom: 1px solid color-mix(in srgb, var(--app-border) 40%, transparent);
}

.mon-skel-cell {
  height: 11px;
}

.mon-skel-sysinfo {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 4px 0;
}

.mon-skel-sysinfo-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.mon-skel-table {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding-top: 4px;
}

.mon-skel-table-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 6px 4px;
  border-bottom: 1px solid color-mix(in srgb, var(--app-border) 40%, transparent);
}

@keyframes mon-skel-shimmer {
  0% {
    background-position: 200% 0;
  }
  100% {
    background-position: -200% 0;
  }
}

@media (prefers-reduced-motion: reduce) {
  .mon-skel-line,
  .mon-skel-pill,
  .mon-skel-bar,
  .mon-skel-cell {
    animation: none;
    background-position: 0 0;
  }
}
</style>

<style>
.shell-monitor-cmd-tip {
  max-width: min(420px, 70vw) !important;
}
</style>
