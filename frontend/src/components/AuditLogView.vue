<template>
  <div class="audit-page" v-loading="loading && mainTab === 'audit'">
    <header class="audit-head">
      <div class="head-left">
        <h1>审计与凭据</h1>
        <p class="sub">
          AI 工具调用审计、出口脱敏敏感库与服务凭据台账。
        </p>
      </div>
      <div v-if="mainTab === 'audit'" class="head-actions">
        <el-button size="small" :loading="loading" @click="reload">
          <el-icon><Refresh /></el-icon>
          全刷
        </el-button>
        <span class="count-pill">{{ total }} 条</span>
        <el-button size="small" @click="settingsOpen = true">
          <el-icon><Setting /></el-icon>
          安全设置
        </el-button>
        <el-button size="small" @click="openOutboundDialog">出站白名单</el-button>
        <el-button size="small" @click="openDangerDialog">危险黑名单</el-button>
        <el-button size="small" @click="onExport('csv')">导出 CSV</el-button>
      </div>
      <div v-else-if="mainTab === 'sensitive'" class="head-actions">
        <el-button size="small" :loading="svLoading" @click="svReload">
          <el-icon><Refresh /></el-icon>
          全刷
        </el-button>
        <span class="count-pill">{{ svCount }} 条</span>
        <el-button size="small" @click="svOpenSettings">
          <el-icon><Setting /></el-icon>
          敏感库设置
        </el-button>
        <el-button size="small" @click="svOpenRules">脱敏规则</el-button>
        <el-button size="small" @click="svOpenTester">规则测试器</el-button>
        <el-button size="small" @click="svReloadRules">重载规则</el-button>
      </div>
      <div v-else class="head-actions">
        <el-button size="small" :loading="scLoading" @click="scReload">
          <el-icon><Refresh /></el-icon>
          全刷
        </el-button>
        <span class="count-pill">{{ scCount }} 条</span>
        <el-button size="small" type="primary" @click="scOpenAdd">手动添加</el-button>
      </div>
    </header>

    <el-tabs v-model="mainTab" class="page-tabs">
      <el-tab-pane label="审计日志" name="audit">
    <section v-if="pending.length" class="approval-panel">
      <div class="approval-head">
        <h2>待审批 <span class="count-chip">{{ pending.length }}</span></h2>
        <div class="approval-actions">
          <el-button size="small" type="primary" plain :disabled="!selectedIds.length" @click="batchDecide(true)">
            选中放行 ({{ selectedIds.length }})
          </el-button>
          <el-button size="small" type="danger" plain :disabled="!selectedIds.length" @click="batchDecide(false)">
            选中拒绝
          </el-button>
          <el-button size="small" type="primary" @click="batchDecideAll(true)">全部放行</el-button>
          <el-button size="small" type="danger" plain @click="batchDecideAll(false)">全部拒绝</el-button>
        </div>
      </div>
      <el-table
        :data="pending"
        size="small"
        row-key="id"
        @selection-change="onSelChange"
      >
        <el-table-column type="selection" width="40" />
        <el-table-column prop="createdAt" label="触发时间" width="160" />
        <el-table-column prop="tool" label="工具" width="130" />
        <el-table-column label="说明" min-width="160" show-overflow-tooltip>
          <template #default="{ row }">{{ row.toolDesc || '—' }}</template>
        </el-table-column>
        <el-table-column prop="server" label="服务器" width="110" show-overflow-tooltip />
        <el-table-column prop="source" label="来源" width="120" show-overflow-tooltip />
        <el-table-column label="摘要" min-width="180" show-overflow-tooltip>
          <template #default="{ row }">{{ row.summary || row.preview }}</template>
        </el-table-column>
        <el-table-column label="剩余" width="80">
          <template #default="{ row }">
            <span :class="{ urgent: row.remainingSecs < 60 }">{{ fmtRemain(row.remainingSecs) }}</span>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="220" fixed="right">
          <template #default="{ row }">
            <el-button text size="small" type="primary" @click="singleDecide(row.id, true)">放行</el-button>
            <el-button
              v-if="row.outboundHosts?.length && !row.isDanger"
              text
              size="small"
              type="warning"
              @click="singleDecide(row.id, true, true)"
            >加白放行</el-button>
            <el-button text size="small" type="danger" @click="singleDecide(row.id, false)">拒绝</el-button>
          </template>
        </el-table-column>
      </el-table>
    </section>

    <section class="status-row">
      <div
        v-for="c in cards"
        :key="c.key"
        class="stat-card"
        :class="{ active: activeCard === c.key }"
        @click="onCardClick(c)"
      >
        <span class="k">{{ c.label }}</span>
        <span class="v" :class="c.tone">{{ stats[c.key] ?? 0 }}</span>
      </div>
    </section>

    <section class="filters">
      <el-select v-model="filter.tool" placeholder="全部工具" clearable filterable size="small" style="width: 140px" @change="reload">
        <el-option v-for="t in toolOptions" :key="t" :label="t" :value="t" />
      </el-select>
      <el-select v-model="filter.module" placeholder="工具类别" clearable size="small" style="width: 120px" @change="reload">
        <el-option v-for="m in moduleOptions" :key="m.value" :label="m.label" :value="m.value" />
      </el-select>
      <el-select v-model="filter.decision" placeholder="全部决策" clearable size="small" style="width: 120px" @change="onDecisionSelect">
        <el-option label="全部决策" value="" />
        <el-option label="auto 自动放行" value="auto" />
        <el-option label="approved 已批准" value="approved" />
        <el-option label="denied 已拒绝" value="denied" />
        <el-option label="blocked 已拦截" value="blocked" />
        <el-option label="cancelled 已取消" value="cancelled" />
      </el-select>
      <el-select v-model="filter.server" placeholder="服务器" clearable filterable size="small" style="width: 130px" @change="reload">
        <el-option v-for="s in serverOptions" :key="s" :label="s" :value="s" />
      </el-select>
      <el-select v-model="rangePreset" size="small" style="width: 110px" @change="onRangePreset">
        <el-option label="全部时间" value="all" />
        <el-option label="今天" value="today" />
        <el-option label="最近 7 天" value="7d" />
        <el-option label="最近 30 天" value="30d" />
      </el-select>
      <el-date-picker v-model="dateStart" type="date" size="small" placeholder="开始" value-format="YYYY-MM-DD" style="width: 124px" @change="onDateParts" />
      <span class="date-sep">—</span>
      <el-date-picker v-model="dateEnd" type="date" size="small" placeholder="结束" value-format="YYYY-MM-DD" style="width: 124px" @change="onDateParts" />
      <el-input v-model="filter.keyword" clearable size="small" style="width: 220px" placeholder="搜索 ID / tool / params / result…" @keyup.enter="reload" @clear="reload" />
      <el-button size="small" @click="reload">查询</el-button>
      <div class="filters-right">
        <el-checkbox v-model="onlyBlocked" @change="onOnlyBlocked">仅看 blocked/denied</el-checkbox>
      </div>
    </section>

    <p class="hint">过滤与导出不影响策略本身。决策原因见「原因」列；敏感明文在「敏感库」页签，审计行仅存 [REDACTED:…] 占位。</p>

    <div class="table-wrap">
      <el-table :data="pageRows" size="small" class="audit-table" empty-text="暂无审计记录" row-key="id">
        <el-table-column type="expand">
          <template #default="{ row }">
            <div class="expand">
              <div><b>参数</b><pre>{{ pretty(row.params) }}</pre></div>
              <div><b>结果</b><pre>{{ pretty(row.result) }}</pre></div>
              <div class="meta-grid">
                <div><span class="mk">原因</span>{{ row.reason || '—' }}</div>
                <div><span class="mk">审批者</span>{{ row.approver || '—' }}</div>
                <div><span class="mk">模块</span>{{ row.module || '—' }}</div>
                <div><span class="mk">ID</span>{{ row.id }}</div>
                <div v-if="row.sensitiveIds?.length" class="sens-jump">
                  <span class="mk">敏感库</span>
                  <el-button
                    v-for="sid in row.sensitiveIds"
                    :key="sid"
                    text
                    size="small"
                    type="primary"
                    @click="jumpSensitive(sid)"
                  >{{ sid }}</el-button>
                </div>
              </div>
            </div>
          </template>
        </el-table-column>
        <el-table-column prop="time" label="时间" width="170" />
        <el-table-column prop="source" label="来源" min-width="140" show-overflow-tooltip />
        <el-table-column label="服务器" width="120" show-overflow-tooltip>
          <template #default="{ row }">{{ row.server || '—' }}</template>
        </el-table-column>
        <el-table-column prop="tool" label="动作" min-width="140" show-overflow-tooltip />
        <el-table-column label="结果" min-width="120" show-overflow-tooltip>
          <template #default="{ row }"><span class="result-text">{{ resultPreview(row) }}</span></template>
        </el-table-column>
        <el-table-column label="决策" width="110" align="center">
          <template #default="{ row }">
            <span class="badge" :class="norm(row.decision)">{{ decisionLabel(row.decision) }}</span>
          </template>
        </el-table-column>
        <el-table-column prop="reason" label="原因" min-width="160" show-overflow-tooltip />
        <el-table-column label="操作" width="140" fixed="right">
          <template #default="{ row }">
            <el-button text size="small" @click="copyCmd(row)">复制</el-button>
            <el-button
              v-if="row.sensitiveIds?.length"
              text
              size="small"
              type="primary"
              @click="jumpSensitive(row.sensitiveIds[0])"
            >敏感库</el-button>
          </template>
        </el-table-column>
      </el-table>
    </div>

    <div class="pager">
      <span class="pager-info">{{ total }} 条 {{ pageFrom }}-{{ pageTo }} / 共 {{ total }}</span>
      <el-pagination v-model:current-page="page" :page-size="pageSize" :total="total" layout="prev, pager, next" background small />
    </div>
      </el-tab-pane>

      <el-tab-pane label="敏感库" name="sensitive" lazy>
        <SensitiveVaultPanel
          ref="svPanel"
          :highlight-id="highlightSensitiveId"
          @jump-audit="jumpAudit"
          @meta="onSvMeta"
          @promoted="onSensitivePromoted"
        />
      </el-tab-pane>

      <el-tab-pane label="服务凭据" name="credentials" lazy>
        <ServiceCredentialsPanel
          ref="scPanel"
          :highlight-id="highlightCredentialId"
          @jump-sensitive="jumpSensitive"
          @meta="onScMeta"
        />
      </el-tab-pane>
    </el-tabs>

    <el-dialog v-model="settingsOpen" title="AI 安全设置" width="560px" append-to-body>
      <div class="settings-body" v-loading="settingsLoading">
        <h4>全局 AI 总开关</h4>
        <p class="tip">三选一，立即生效于全部服务器（元工具除外）。</p>
        <el-radio-group v-model="sec.aiMode" class="ai-mode-radios" @change="onAiModeChange">
          <el-radio value="normal">按服务器档位</el-radio>
          <el-radio value="armed">限时放行（仍受黑名单 / sudo 约束）</el-radio>
          <el-radio value="emergency">紧急停止（拒绝所有非元工具调用）</el-radio>
        </el-radio-group>
        <div class="row" v-if="sec.aiMode === 'armed'">
          <span>到期时间（RFC3339）</span>
          <el-input v-model="sec.armedUntil" size="small" placeholder="2026-08-28T18:00:00+08:00" />
        </div>

        <h4>审计保留</h4>
        <div class="row">
          <span>审计保留（天，0=永久）</span>
          <el-input-number v-model="sec.auditRetentionDays" :min="0" :max="999" size="small" />
        </div>
        <div class="row">
          <span>审批超时（秒）</span>
          <el-input-number v-model="sec.approvalTimeoutSecs" :min="30" :max="3600" :step="30" size="small" />
        </div>
        <p class="tip">出站白名单 / 危险黑名单见右上角独立入口；敏感库 TTL 请到「敏感库」页签。单机 AI 策略在机器编辑里配置（未设=disabled）。</p>
      </div>
      <template #footer>
        <el-button size="small" @click="purgeNow">立即清理过期审计</el-button>
        <el-button size="small" @click="settingsOpen = false">取消</el-button>
        <el-button size="small" type="primary" @click="saveSettings">保存</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="outboundOpen" title="出站白名单" width="560px" append-to-body>
      <div class="settings-body" v-loading="outboundLoading">
        <p class="tip">默认启用。命令中的公网地址不在白名单 → 升级审批（不直接拒绝）。裸 IP 永不命中。</p>
        <el-checkbox v-model="sec.outboundAllowlistDisabled">关闭出站白名单检查</el-checkbox>
        <el-input
          v-model="sec.outboundHostsText"
          type="textarea"
          :rows="8"
          placeholder="每行一个 host，如 mirrors.aliyun.com"
          style="margin-top: var(--space-5, 12px)"
        />
      </div>
      <template #footer>
        <el-button size="small" @click="outboundOpen = false">取消</el-button>
        <el-button size="small" type="primary" :loading="outboundSaving" @click="saveOutbound">保存</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="dangerOpen" title="危险黑名单" width="720px" append-to-body>
      <div class="settings-body" v-loading="dangerLoading">
        <p class="tip">内置致命/危险规则任何档位（含 trusted）都拦截，不可修改；自定义规则排在表末，可增删改，命中后升级人工审批（不是永久 blocked）。</p>
        <el-table :data="dangerRows" size="small" max-height="420" empty-text="加载中…" class="builtin-danger-table">
          <el-table-column prop="label" label="规则" :min-width="120" show-overflow-tooltip />
          <el-table-column prop="kind" label="类型" width="72">
            <template #default="{ row }">{{ row.kind === 'path' ? '路径' : '命令' }}</template>
          </el-table-column>
          <el-table-column label="来源" width="72">
            <template #default="{ row }">{{ row.builtin ? '内置' : '自定义' }}</template>
          </el-table-column>
          <el-table-column prop="pattern" label="匹配" :min-width="160" show-overflow-tooltip>
            <template #default="{ row }"><code class="mono-cell">{{ row.pattern }}</code></template>
          </el-table-column>
          <el-table-column label="操作" width="100" fixed="right">
            <template #default="{ row }">
              <template v-if="!row.builtin">
                <el-button text size="small" @click="editCustomDanger(row)">改</el-button>
                <el-button text size="small" type="danger" @click="removeCustomDanger(row)">删</el-button>
              </template>
              <span v-else class="muted">—</span>
            </template>
          </el-table-column>
        </el-table>
        <el-button size="small" style="margin-top: 8px" @click="addCustomDanger">添加自定义规则</el-button>
      </div>
      <template #footer>
        <el-button size="small" @click="dangerOpen = false">取消</el-button>
        <el-button size="small" type="primary" :loading="dangerSaving" @click="saveDangerRules">保存</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script>
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Refresh, Setting } from '@element-plus/icons-vue'
import SensitiveVaultPanel from './SensitiveVaultPanel.vue'
import ServiceCredentialsPanel from './ServiceCredentialsPanel.vue'
import {
  GetMCPAuditStats,
  GetMCPAuditMeta,
  QueryMCPAudit,
  ExportMCPAudit,
  GetMCPSettings,
  SaveMCPSettings,
  PurgeMCPAudit,
  ListMCPCustomDangerPatterns,
  ListMCPBuiltinDangerPatterns,
  SaveMCPCustomDangerPatterns,
  ListMCPApprovals,
  DecideMCPApproval,
  DecideMCPApprovalBatch,
} from '../../wailsjs/go/app/App'
import { EventsOn } from '../../wailsjs/runtime/runtime'

const FALLBACK_TOOLS = [
  'list_servers', 'ssh_exec', 'sftp_read', 'sftp_write', 'system_info', 'deploy_run',
]

const MODULES = [
  { value: 'ssh', label: 'ssh_' },
  { value: 'sftp', label: 'sftp_' },
  { value: 'web', label: 'web_' },
  { value: 'deploy', label: 'deploy_' },
  { value: 'apps', label: 'install/vault' },
  { value: 'inspect', label: '巡检' },
  { value: 'skills', label: '技能' },
  { value: 'other', label: 'other' },
]

export default {
  name: 'AuditLogView',
  components: { Refresh, Setting, SensitiveVaultPanel, ServiceCredentialsPanel },
  setup() {
    const loading = ref(false)
    const settingsLoading = ref(false)
    const mainTab = ref('audit')
    const highlightSensitiveId = ref('')
    const highlightCredentialId = ref('')
    const svPanel = ref(null)
    const svCount = ref(0)
    const svLoading = ref(false)
    const scPanel = ref(null)
    const scCount = ref(0)
    const scLoading = ref(false)
    const stats = ref({})
    const rows = ref([])
    const meta = ref({ tools: [], modules: [], servers: [], sources: [] })
    const builtinDanger = ref([])
    const pending = ref([])
    const selectedIds = ref([])
    let pendingTimer = null
    const filter = reactive({ tool: '', module: '', server: '', decision: '', keyword: '', startTime: '', endTime: '' })
    const dateStart = ref('')
    const dateEnd = ref('')
    const rangePreset = ref('all')
    const onlyBlocked = ref(false)
    const activeCard = ref('total')
    const settingsOpen = ref(false)
    const outboundOpen = ref(false)
    const outboundLoading = ref(false)
    const outboundSaving = ref(false)
    const dangerOpen = ref(false)
    const dangerLoading = ref(false)
    const dangerSaving = ref(false)
    const page = ref(1)
    const pageSize = 50
    const sec = reactive({
      aiMode: 'normal',
      armedUntil: '',
      emergencyStop: false,
      outboundAllowlistDisabled: false,
      outboundHostsText: '',
      auditRetentionDays: 90,
      approvalTimeoutSecs: 300,
      redactionTTLDays: 30,
      enabled: false,
      autoStart: false,
      httpPort: 18765,
      bindLan: false,
      customDangerPatterns: [],
    })

    const cards = [
      { key: 'total', label: '总计', tone: '', decision: '' },
      { key: 'auto', label: '自动放行', tone: 'ok', decision: 'auto' },
      { key: 'approved', label: '已批准', tone: 'info', decision: 'approved' },
      { key: 'denied', label: '已拒绝', tone: 'warn', decision: 'denied' },
      { key: 'blocked', label: '已拦截', tone: 'bad', decision: 'blocked' },
      { key: 'cancelled', label: '已取消', tone: 'pink', decision: 'cancelled' },
    ]

    const dangerRows = computed(() => {
      const builtin = (builtinDanger.value || []).map((r) => ({
        key: `b:${r.kind}:${r.pattern}`,
        label: r.label || r.pattern,
        kind: r.kind || 'command',
        pattern: r.pattern,
        builtin: true,
      }))
      const custom = (sec.customDangerPatterns || []).map((p, i) => ({
        key: `c:${i}:${p}`,
        label: p,
        kind: 'command',
        pattern: p,
        builtin: false,
        index: i,
      }))
      return [...builtin, ...custom]
    })

    const toolOptions = computed(() => (meta.value.tools?.length ? meta.value.tools : FALLBACK_TOOLS))
    const serverOptions = computed(() => meta.value.servers || [])
    const moduleOptions = computed(() => MODULES)
    const total = computed(() => rows.value.length)
    const pageRows = computed(() => {
      const start = (page.value - 1) * pageSize
      return rows.value.slice(start, start + pageSize)
    })
    const pageFrom = computed(() => (total.value === 0 ? 0 : (page.value - 1) * pageSize + 1))
    const pageTo = computed(() => Math.min(page.value * pageSize, total.value))

    const buildFilter = () => ({ ...filter, limit: 5000 })

    const fmtLocal = (d) => {
      const p = (n) => String(n).padStart(2, '0')
      return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`
    }

    const loadPending = async () => {
      try {
        pending.value = (await ListMCPApprovals()) || []
      } catch {
        pending.value = []
      }
    }

    const fmtRemain = (s) => {
      const n = Number(s) || 0
      const m = Math.floor(n / 60)
      const sec = n % 60
      return `${m}:${String(sec).padStart(2, '0')}`
    }

    const onSelChange = (rows) => {
      selectedIds.value = (rows || []).map((r) => r.id)
    }

    const promptRejectReason = async () => {
      const { value } = await ElMessageBox.prompt(
        '可选：填写拒绝原因，将通过 MCP 返回给调用方',
        '拒绝审批',
        {
          confirmButtonText: '确认拒绝',
          cancelButtonText: '取消',
          inputPlaceholder: '例如：该命令可能影响生产服务',
          inputType: 'textarea',
        },
      )
      return String(value || '').trim()
    }

    const singleDecide = async (id, allow, addOutbound = false) => {
      try {
        if (addOutbound) {
          const row = pending.value.find((p) => p.id === id)
          if (row?.outboundHosts?.length) {
            await ElMessageBox.confirm(
              `批准的同时将永久加入出站白名单：\n${row.outboundHosts.join('\n')}\n\n可随时在审计 → 出站白名单中移除。`,
              '批准并加白名单',
              { type: 'warning', confirmButtonText: '确认加入', cancelButtonText: '取消' },
            )
          }
        }
        let rejectReason = ''
        if (!allow) {
          rejectReason = await promptRejectReason()
        }
        await DecideMCPApproval(id, allow, !!addOutbound, rejectReason)
        ElMessage.success(allow ? (addOutbound ? '已放行并加白名单' : '已放行') : '已拒绝')
        await loadPending()
        await reload()
      } catch (e) {
        if (e === 'cancel' || e === 'close') return
        ElMessage.error(String(e))
      }
    }

    const batchDecide = async (allow) => {
      if (!selectedIds.value.length) return
      try {
        let rejectReason = ''
        if (!allow) {
          rejectReason = await promptRejectReason()
        }
        await DecideMCPApprovalBatch(selectedIds.value, allow, rejectReason)
        ElMessage.success(allow ? '批量放行完成' : '批量拒绝完成')
        selectedIds.value = []
        await loadPending()
        await reload()
      } catch (e) {
        ElMessage.error(String(e))
      }
    }

    const batchDecideAll = async (allow) => {
      const ids = pending.value.map((p) => p.id)
      if (!ids.length) return
      try {
        let rejectReason = ''
        if (!allow) {
          rejectReason = await promptRejectReason()
        }
        await DecideMCPApprovalBatch(ids, allow, rejectReason)
        ElMessage.success(allow ? '已全部放行' : '已全部拒绝')
        await loadPending()
        await reload()
      } catch (e) {
        ElMessage.error(String(e))
      }
    }

    const reload = async () => {
      loading.value = true
      try {
        const [st, mt, list] = await Promise.all([
          GetMCPAuditStats().catch(() => ({})),
          GetMCPAuditMeta().catch(() => ({})),
          QueryMCPAudit(buildFilter()).catch(() => []),
        ])
        stats.value = st || {}
        meta.value = mt || {}
        rows.value = list || []
        page.value = 1
      } catch (e) {
        ElMessage.error(`加载审计失败: ${e}`)
      } finally {
        loading.value = false
      }
    }

    const loadSettings = async () => {
      settingsLoading.value = true
      try {
        const s = (await GetMCPSettings()) || {}
        sec.aiMode = s.aiMode || 'normal'
        sec.armedUntil = s.armedUntil || ''
        sec.emergencyStop = !!s.emergencyStop
        // 历史「紧急停止开关」与模式合并展示，避免双入口
        if (sec.emergencyStop && sec.aiMode !== 'emergency') {
          sec.aiMode = 'emergency'
        }
        sec.auditRetentionDays = s.auditRetentionDays ?? 90
        sec.approvalTimeoutSecs = s.approvalTimeoutSecs || 300
        sec.redactionTTLDays = s.redactionTTLDays || 30
        sec.enabled = !!s.enabled
        sec.autoStart = !!s.autoStart
        sec.httpPort = s.httpPort || 18765
        sec.bindLan = !!s.bindLan
        // 保留出站字段供 saveSettings 合并，避免覆盖
        sec.outboundAllowlistDisabled = !!s.outboundAllowlistDisabled
        sec.outboundHostsText = (s.outboundHosts || []).join('\n')
      } finally {
        settingsLoading.value = false
      }
    }

    const loadOutbound = async () => {
      outboundLoading.value = true
      try {
        const s = (await GetMCPSettings().catch(() => ({}))) || {}
        sec.outboundAllowlistDisabled = !!s.outboundAllowlistDisabled
        sec.outboundHostsText = (s.outboundHosts || []).join('\n')
        sec.enabled = !!s.enabled
        sec.autoStart = !!s.autoStart
        sec.httpPort = s.httpPort || 18765
        sec.bindLan = !!s.bindLan
        sec.aiMode = s.aiMode || 'normal'
        sec.armedUntil = s.armedUntil || ''
        sec.emergencyStop = !!s.emergencyStop
        sec.auditRetentionDays = s.auditRetentionDays ?? 90
        sec.approvalTimeoutSecs = s.approvalTimeoutSecs || 300
        sec.redactionTTLDays = s.redactionTTLDays || 30
      } finally {
        outboundLoading.value = false
      }
    }

    const loadDangerRules = async () => {
      dangerLoading.value = true
      try {
        builtinDanger.value = (await ListMCPBuiltinDangerPatterns().catch(() => [])) || []
        const danger = (await ListMCPCustomDangerPatterns().catch(() => [])) || []
        sec.customDangerPatterns = [...danger]
      } finally {
        dangerLoading.value = false
      }
    }

    watch(settingsOpen, (v) => { if (v) loadSettings() })
    watch(outboundOpen, (v) => { if (v) loadOutbound() })
    watch(dangerOpen, (v) => { if (v) loadDangerRules() })

    const openOutboundDialog = () => {
      outboundOpen.value = true
    }

    const openDangerDialog = () => {
      dangerOpen.value = true
    }

    const onAiModeChange = (mode) => {
      sec.emergencyStop = mode === 'emergency'
    }

    const saveSettings = async () => {
      try {
        const cur = (await GetMCPSettings().catch(() => ({}))) || {}
        const emergency = sec.aiMode === 'emergency'
        sec.emergencyStop = emergency
        await SaveMCPSettings({
          enabled: sec.enabled,
          autoStart: sec.autoStart,
          httpPort: sec.httpPort,
          bindLan: sec.bindLan,
          aiMode: sec.aiMode,
          armedUntil: sec.armedUntil,
          emergencyStop: emergency,
          auditRetentionDays: sec.auditRetentionDays,
          approvalTimeoutSecs: sec.approvalTimeoutSecs || 300,
          outboundAllowlistDisabled: cur.outboundAllowlistDisabled ?? sec.outboundAllowlistDisabled,
          outboundHosts: cur.outboundHosts || String(sec.outboundHostsText || '').split(/\n+/).map((x) => x.trim()).filter(Boolean),
          redactionTTLDays: cur.redactionTTLDays || sec.redactionTTLDays || 30,
          customDangerPatterns: cur.customDangerPatterns || [],
        })
        ElMessage.success('已保存安全设置')
        settingsOpen.value = false
      } catch (e) {
        ElMessage.error(`保存失败: ${e}`)
      }
    }

    const saveOutbound = async () => {
      outboundSaving.value = true
      try {
        const hosts = String(sec.outboundHostsText || '').split(/\n+/).map((x) => x.trim()).filter(Boolean)
        const cur = (await GetMCPSettings().catch(() => ({}))) || {}
        await SaveMCPSettings({
          enabled: cur.enabled ?? sec.enabled,
          autoStart: cur.autoStart ?? sec.autoStart,
          httpPort: cur.httpPort || sec.httpPort || 18765,
          bindLan: cur.bindLan ?? sec.bindLan,
          aiMode: cur.aiMode || sec.aiMode || 'normal',
          armedUntil: cur.armedUntil || sec.armedUntil || '',
          emergencyStop: cur.emergencyStop ?? sec.emergencyStop,
          auditRetentionDays: cur.auditRetentionDays ?? sec.auditRetentionDays ?? 90,
          approvalTimeoutSecs: cur.approvalTimeoutSecs || sec.approvalTimeoutSecs || 300,
          outboundAllowlistDisabled: sec.outboundAllowlistDisabled,
          outboundHosts: hosts,
          redactionTTLDays: cur.redactionTTLDays || sec.redactionTTLDays || 30,
          customDangerPatterns: cur.customDangerPatterns || [],
        })
        ElMessage.success('已保存出站白名单')
        outboundOpen.value = false
      } catch (e) {
        ElMessage.error(`保存失败: ${e}`)
      } finally {
        outboundSaving.value = false
      }
    }

    const saveDangerRules = async () => {
      dangerSaving.value = true
      try {
        await SaveMCPCustomDangerPatterns(sec.customDangerPatterns || [])
        ElMessage.success('已保存危险黑名单')
        dangerOpen.value = false
      } catch (e) {
        ElMessage.error(`保存失败: ${e}`)
      } finally {
        dangerSaving.value = false
      }
    }

    const addCustomDanger = async () => {
      try {
        const { value } = await ElMessageBox.prompt('输入危险命令正则（命中后升级人工审批，不是永久拦截）', '添加自定义规则', {
          confirmButtonText: '添加',
          cancelButtonText: '取消',
          inputPlaceholder: '^rm\\s+-rf\\s+/data/',
          inputValidator: (v) => {
            const s = String(v || '').trim()
            if (!s) return '正则不能为空'
            try { new RegExp(s) } catch { return '无效正则' }
            return true
          },
        })
        const pat = String(value || '').trim()
        if (!pat) return
        if (sec.customDangerPatterns.includes(pat)) {
          ElMessage.warning('该规则已存在')
          return
        }
        sec.customDangerPatterns = [...sec.customDangerPatterns, pat]
      } catch {
        /* cancel */
      }
    }

    const editCustomDanger = async (row) => {
      try {
        const { value } = await ElMessageBox.prompt('修改自定义危险正则', '编辑规则', {
          confirmButtonText: '保存',
          cancelButtonText: '取消',
          inputValue: row.pattern,
          inputValidator: (v) => {
            const s = String(v || '').trim()
            if (!s) return '正则不能为空'
            try { new RegExp(s) } catch { return '无效正则' }
            return true
          },
        })
        const pat = String(value || '').trim()
        const i = row.index
        if (i == null || i < 0) return
        const next = [...sec.customDangerPatterns]
        next[i] = pat
        sec.customDangerPatterns = next
      } catch {
        /* cancel */
      }
    }

    const removeCustomDanger = (row) => {
      const i = row.index
      if (i == null || i < 0) return
      sec.customDangerPatterns = sec.customDangerPatterns.filter((_, idx) => idx !== i)
    }

    const jumpSensitive = (id) => {
      highlightSensitiveId.value = id || ''
      mainTab.value = 'sensitive'
    }

    const jumpAudit = (auditId) => {
      mainTab.value = 'audit'
      if (!auditId) return
      filter.tool = ''
      filter.module = ''
      filter.server = ''
      filter.decision = ''
      filter.startTime = ''
      filter.endTime = ''
      dateStart.value = ''
      dateEnd.value = ''
      rangePreset.value = 'all'
      onlyBlocked.value = false
      activeCard.value = 'total'
      filter.keyword = auditId
      reload()
    }

    const onSensitivePromoted = (credId) => {
      highlightCredentialId.value = credId || ''
      mainTab.value = 'credentials'
      setTimeout(() => scReload(), 50)
    }

    const onSvMeta = (meta) => {
      svCount.value = meta?.count ?? 0
      svLoading.value = !!meta?.loading
    }

    const onScMeta = (meta) => {
      scCount.value = meta?.count ?? 0
      scLoading.value = !!meta?.loading
    }

    const svCall = (fn) => {
      const p = svPanel.value
      if (p && typeof p[fn] === 'function') p[fn]()
    }
    const svReload = () => svCall('reload')
    const svOpenSettings = () => svCall('openSettings')
    const svOpenRules = () => svCall('openRules')
    const svOpenTester = () => svCall('openTester')
    const svReloadRules = () => svCall('reloadRules')

    const scReload = () => {
      const p = scPanel.value
      if (p && typeof p.reload === 'function') p.reload()
    }
    const scOpenAdd = () => {
      const p = scPanel.value
      if (p && typeof p.openAdd === 'function') p.openAdd()
    }

    const purgeNow = async () => {
      try {
        const n = await PurgeMCPAudit()
        ElMessage.success(`已清理 ${n || 0} 条过期审计`)
        await loadSettings()
        await reload()
      } catch (e) {
        ElMessage.error(`清理失败: ${e}`)
      }
    }

    const onCardClick = (c) => {
      activeCard.value = c.key
      filter.decision = c.decision || ''
      onlyBlocked.value = false
      reload()
    }
    const onDecisionSelect = () => {
      activeCard.value = filter.decision || 'total'
      reload()
    }
    const onOnlyBlocked = (v) => {
      if (v) {
        filter.decision = 'blocked'
        activeCard.value = 'blocked'
      } else {
        filter.decision = ''
        activeCard.value = 'total'
      }
      reload()
    }
    const onRangePreset = (v) => {
      const now = new Date()
      if (v === 'all') {
        filter.startTime = ''
        filter.endTime = ''
        dateStart.value = ''
        dateEnd.value = ''
      } else if (v === 'today') {
        const day = fmtLocal(now).slice(0, 10)
        dateStart.value = day
        dateEnd.value = day
        filter.startTime = `${day} 00:00:00`
        filter.endTime = `${day} 23:59:59`
      } else {
        const days = v === '7d' ? 7 : 30
        const start = new Date(now.getTime() - days * 86400000)
        dateStart.value = fmtLocal(start).slice(0, 10)
        dateEnd.value = fmtLocal(now).slice(0, 10)
        filter.startTime = fmtLocal(start)
        filter.endTime = fmtLocal(now)
      }
      reload()
    }
    const onDateParts = () => {
      rangePreset.value = 'all'
      filter.startTime = dateStart.value ? `${dateStart.value} 00:00:00` : ''
      filter.endTime = dateEnd.value ? `${dateEnd.value} 23:59:59` : ''
      reload()
    }

    const onExport = async (fmt) => {
      try {
        const path = await ExportMCPAudit(fmt, buildFilter())
        if (path) ElMessage.success(`已导出 ${path}`)
      } catch (e) {
        if (e) ElMessage.error(`导出失败: ${e}`)
      }
    }
    const copyCmd = async (row) => {
      const text = row.params || row.result || ''
      try {
        await navigator.clipboard.writeText(text)
        ElMessage.success('已复制（请尽快粘贴）')
      } catch {
        ElMessage.warning('复制失败')
      }
    }

    const norm = (d) => ({
      success: 'auto', auto: 'auto', approved: 'approved', manual: 'approved',
      denied: 'denied', rejected: 'denied', error: 'denied', timeout: 'denied',
      blocked: 'blocked', cancelled: 'cancelled', pending: 'cancelled', approval: 'cancelled',
    }[d] || d)

    const decisionLabel = (d) => ({
      auto: 'auto', success: 'auto', approved: 'approved', manual: 'approved',
      denied: 'denied', blocked: 'blocked', cancelled: 'cancelled',
    }[norm(d)] || d || '—')

    const resultPreview = (row) => {
      const r = String(row.result || '').replace(/\s+/g, ' ').trim()
      if (!r) return '—'
      return r.length <= 40 ? r : `${r.slice(0, 40)}…`
    }
    const pretty = (s) => {
      try { return JSON.stringify(JSON.parse(s), null, 2) } catch { return s || '' }
    }

    let offQueued = null
    let offResolved = null
    onMounted(() => {
      reload()
      loadPending()
      pendingTimer = setInterval(loadPending, 1000)
      // 必须用 disposer，禁止 EventsOff(事件名) 误删 App / 审批弹窗的监听
      offQueued = EventsOn('approval:queued', loadPending)
      offResolved = EventsOn('approval:resolved', () => { loadPending(); reload() })
    })
    onBeforeUnmount(() => {
      if (pendingTimer) clearInterval(pendingTimer)
      offQueued?.()
      offResolved?.()
    })

    return {
      loading, settingsLoading, mainTab, highlightSensitiveId, highlightCredentialId,
      svPanel, svCount, svLoading, scPanel, scCount, scLoading,
      stats, filter, dateStart, dateEnd, rangePreset, onlyBlocked,
      activeCard, settingsOpen, outboundOpen, outboundLoading, outboundSaving, dangerOpen, dangerLoading, dangerSaving, page, pageSize, cards, sec, builtinDanger, dangerRows, pending, selectedIds,
      toolOptions, serverOptions, moduleOptions, total, pageRows, pageFrom, pageTo,
      reload, loadPending, fmtRemain, onSelChange, singleDecide, batchDecide, batchDecideAll,
      onCardClick, onDecisionSelect, onOnlyBlocked, onRangePreset, onDateParts,
      onExport, copyCmd, saveSettings, saveOutbound, saveDangerRules, openOutboundDialog, openDangerDialog, onAiModeChange, purgeNow,
      jumpSensitive, jumpAudit, onSensitivePromoted, onSvMeta, onScMeta,
      addCustomDanger, editCustomDanger, removeCustomDanger,
      svReload, svOpenSettings, svOpenRules, svOpenTester, svReloadRules, scReload, scOpenAdd,
      norm, decisionLabel, resultPreview, pretty,
    }
  },
}
</script>

<style scoped>
.audit-page {
  flex: 1 1 auto;
  align-self: stretch;
  width: 100%;
  min-width: 0;
  min-height: 0;
  box-sizing: border-box;
  display: flex;
  flex-direction: column;
  overflow: auto;
  padding: var(--app-space-page, 24px 32px 24px);
  background: var(--app-bg);
  color: var(--app-text);
}
.audit-head { display: flex; justify-content: space-between; gap: 16px; margin-bottom: 8px; flex-shrink: 0; }
.head-left { min-width: 0; flex: 1; }
h1 { margin: 0; font-size: 22px; line-height: 28px; letter-spacing: -0.019em; font-weight: 650; }
.sub { margin: 6px 0 0; font-size: 12px; line-height: 1.5; color: var(--app-text-muted); max-width: 760px; }
.head-actions { display: flex; align-items: center; gap: 8px; flex-shrink: 0; flex-wrap: wrap; }
.page-tabs {
  flex: 1 1 auto;
  min-height: 0;
  display: flex;
  flex-direction: column;
}
.page-tabs :deep(.el-tabs__header) {
  margin: 0 0 14px;
  flex-shrink: 0;
}
.page-tabs :deep(.el-tabs__nav-wrap::after) {
  height: 1px;
  background-color: var(--app-border);
}
.page-tabs :deep(.el-tabs__item) {
  font-size: 14px;
  font-weight: 600;
  height: 40px;
  line-height: 40px;
  padding: 0 18px;
  color: var(--app-text-muted);
}
.page-tabs :deep(.el-tabs__item.is-active) {
  color: var(--app-text);
}
.page-tabs :deep(.el-tabs__active-bar) {
  height: 3px;
  border-radius: 2px 2px 0 0;
  background-color: var(--app-accent-color, #22c55e);
}
.page-tabs :deep(.el-tabs__content),
.page-tabs :deep(.el-tab-pane) {
  flex: 1 1 auto;
  min-height: 0;
  display: flex;
  flex-direction: column;
}
.sens-jump { display: flex; flex-wrap: wrap; align-items: center; gap: 2px; }
.count-pill {
  display: inline-flex; align-items: center; height: 28px; padding: 0 10px; border-radius: 999px;
  border: 1px solid var(--app-border); background: var(--app-card-bg); font-size: 12px; color: var(--app-text-muted);
}
.approval-panel {
  margin-bottom: var(--space-6, 16px);
  padding: var(--space-6, 16px);
  border: 1px solid color-mix(in oklch, var(--warning) 35%, var(--border));
  border-radius: var(--radius-lg, 10px);
  background: color-mix(in oklch, var(--warning) 6%, var(--app-card-bg));
  flex-shrink: 0;
}
.approval-head { display: flex; justify-content: space-between; align-items: center; gap: 12px; margin-bottom: var(--space-5, 12px); flex-wrap: wrap; }
.approval-head h2 { margin: 0; font-size: var(--type-headline-size, 14px); font-weight: 600; display: flex; align-items: center; gap: 8px; }
.count-chip {
  display: inline-flex; align-items: center; justify-content: center; min-width: 22px; height: 22px;
  padding: 0 6px; border-radius: var(--radius-pill, 999px); font-size: var(--type-footnote-size, 11px); font-weight: 600;
  font-variant-numeric: tabular-nums;
  background: var(--warning-soft, color-mix(in oklch, var(--warning) 18%, transparent)); color: var(--warning);
}
.approval-actions { display: flex; flex-wrap: wrap; gap: 6px; }
.urgent { color: var(--danger); font-weight: 600; }
.status-row { display: grid; grid-template-columns: repeat(6, minmax(0, 1fr)); gap: var(--space-5, 12px); margin-bottom: var(--space-6, 16px); flex-shrink: 0; }
.stat-card {
  background: var(--app-card-bg); border: 1px solid var(--app-card-border, var(--app-border));
  border-radius: var(--radius-lg, 10px); padding: 12px 14px; cursor: pointer;
  transition: border-color var(--motion-fast, 140ms) var(--ease-standard, ease),
    background-color var(--motion-fast, 140ms) var(--ease-standard, ease),
    box-shadow var(--motion-fast, 140ms) var(--ease-standard, ease),
    transform var(--motion-fast, 140ms) var(--ease-standard, ease);
}
.stat-card.active, .stat-card:hover {
  border-color: color-mix(in oklch, var(--accent) 48%, var(--border));
  background: color-mix(in oklch, var(--accent) 4%, var(--app-card-bg));
}
.stat-card:active { transform: scale(0.985); }
.k { font-size: var(--type-callout-size, 12px); color: var(--app-text-muted); }
.v { font-size: var(--type-title1-size, 22px); line-height: 1.25; letter-spacing: -0.02em; font-weight: 600; display: block; margin-top: 4px; font-variant-numeric: tabular-nums; }
.v.ok { color: var(--success); } .v.warn { color: var(--warning); } .v.info { color: var(--info); } .v.pink { color: oklch(62% 0.17 350); } .v.bad { color: var(--danger); }
.filters { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; margin-bottom: 8px; flex-shrink: 0; }
.date-sep { color: var(--app-text-muted); font-size: var(--type-callout-size, 12px); }
.filters-right { margin-left: auto; }
.hint { margin: 0 0 10px; font-size: var(--type-footnote-size, 11px); color: var(--app-text-muted); flex-shrink: 0; }
.table-wrap {
  flex: 1 1 auto; min-height: 220px; overflow: auto; border: 1px solid var(--app-border);
  border-radius: var(--radius-lg, 10px); background: var(--app-card-bg);
}
.result-text { font-size: var(--type-callout-size, 12px); color: var(--app-text-muted); }
.badge {
  display: inline-flex; align-items: center; height: 20px; padding: 0 8px; border-radius: var(--radius-xs, 4px);
  font-size: var(--type-footnote-size, 11px); font-weight: 600;
}
.badge.auto { color: var(--success); background: var(--success-soft); }
.badge.approved { color: var(--info); background: var(--info-soft); }
.badge.denied { color: var(--warning); background: var(--warning-soft); }
.badge.blocked { color: var(--danger); background: var(--danger-soft); }
.badge.cancelled { color: oklch(58% 0.18 350); background: color-mix(in oklch, oklch(62% 0.17 350) 15%, transparent); }
.expand { display: grid; grid-template-columns: 1fr 1fr; gap: 12px; padding: 8px 12px 16px; }
.expand pre {
  margin: 6px 0 0; padding: var(--space-5, 12px); background: var(--app-inset-bg, var(--app-bg)); border-radius: 8px;
  font-size: 11px; max-height: 240px; overflow: auto; white-space: pre-wrap; word-break: break-all;
}
.meta-grid { grid-column: 1 / -1; display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 8px; font-size: 12px; color: var(--app-text-muted); }
.mk { margin-right: 6px; }
.pager { display: flex; justify-content: flex-end; align-items: center; gap: 12px; margin-top: 12px; flex-shrink: 0; }
.pager-info { font-size: 12px; color: var(--app-text-muted); }
.settings-body h4 { margin: 14px 0 8px; font-size: 13px; }
.settings-body .tip { font-size: 12px; color: var(--app-text-muted); margin: 0 0 8px; }
.settings-body .row { display: flex; align-items: center; gap: var(--space-5, 12px); margin: 8px 0; font-size: 12px; }
.ai-mode-radios {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 8px;
  margin: 4px 0 8px;
}
.ai-mode-radios :deep(.el-radio) {
  margin-right: 0;
  height: auto;
  white-space: normal;
}
.builtin-danger-table { margin-bottom: 4px; }
.mono-cell { font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace; font-size: 11px; }
.muted { color: var(--app-text-muted); font-size: 12px; }
@media (max-width: 1100px) {
  .status-row { grid-template-columns: repeat(3, minmax(0, 1fr)); }
  .expand { grid-template-columns: 1fr; }
  .meta-grid { grid-template-columns: 1fr 1fr; }
}
</style>
