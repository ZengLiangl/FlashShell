<template>
  <header
    class="home-header cc-topbar"
    @dblclick="onChromeTitleDblActivate"
    @mousedown="onChromeTitlePointerDown"
  >
    <div class="home-header-inner cc-topbar-inner">
      <div class="cc-topbar-title" aria-hidden="true">
        <span class="cc-topbar-kicker">OPERATIONS</span>
        <span class="cc-topbar-name">运维指挥台</span>
      </div>

      <AppSearch
        ref="searchInputRef"
        v-model="machineKeyword"
        class="home-search-wrap"
        placeholder="搜索主机、项目，或输入 SSH 地址…"
        @enter="onSearchEnter"
      />

      <div class="home-header-actions cc-topbar-actions">
        <button
          type="button"
          class="cc-top-action cc-top-action--primary"
          :title="liveSessionCount > 0 ? '返回终端' : '打开终端'"
          @click="$emit('open-shell')"
        >
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
            <path d="M4 17l6-6-6-6M12 19h8" />
          </svg>
          <span>{{ liveSessionCount > 0 ? '返回终端' : '打开终端' }}</span>
        </button>
        <button
          type="button"
          class="cc-top-action cc-top-action--square"
          title="新建主机"
          aria-label="新建主机"
          @click="$emit('add-machine')"
        >
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true">
            <path d="M12 5v14M5 12h14" />
          </svg>
        </button>
        <button
          type="button"
          class="cc-top-action cc-top-action--square"
          title="配置文件"
          aria-label="配置文件"
          @click.stop="toggleConfigMenu"
        >
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
            <path d="M6 3h9l4 4v14H6z" /><path d="M14 3v5h5" />
          </svg>
        </button>
      </div>

      <Transition name="fd-menu">
        <div v-if="configMenuOpen" class="dropdown home-config-dropdown" @click.stop>
          <div class="dd-label">业务配置文件</div>
          <template v-if="configFiles.length">
            <button
              v-for="file in configFiles"
              :key="file"
              type="button"
              class="dd-item"
              :class="{ active: file === currentConfig }"
              @click="onConfigCommand(`switch:${file}`)"
            >
              <svg
                v-if="file === currentConfig"
                viewBox="0 0 24 24"
                fill="none"
                stroke="currentColor"
                stroke-width="2.4"
                aria-hidden="true"
              >
                <path d="M5 13l4 4L19 7" />
              </svg>
              {{ basename(file) }}
            </button>
          </template>
          <button v-else type="button" class="dd-item" disabled>无法加载配置文件</button>
          <div class="dd-sep" />
          <button type="button" class="dd-item" @click="onConfigCommand('edit-pipeline')">编辑任务流水线</button>
          <button type="button" class="dd-item" @click="onConfigCommand('reload')">刷新</button>
          <button type="button" class="dd-item" @click="onConfigCommand('refresh')">刷新配置列表</button>
          <div class="dd-sep" />
          <button type="button" class="dd-item" @click="onConfigCommand('open-global')">打开全局配置</button>
          <button type="button" class="dd-item" @click="onConfigCommand('open-current')">打开当前配置</button>
        </div>
      </Transition>
    </div>
  </header>

  <div class="home-scroll cc-scroll">
    <div class="home-scroll-inner command-home">
      <section v-show="!hasSearch" class="cc-hero" aria-labelledby="cc-hero-title">
        <span class="cc-hero-orbit cc-hero-orbit--one" aria-hidden="true" />
        <span class="cc-hero-orbit cc-hero-orbit--two" aria-hidden="true" />

        <div class="cc-hero-copy">
          <div class="cc-eyebrow">
            <span class="cc-live-dot" aria-hidden="true" />
            <span>OPERATIONS WORKSPACE</span>
            <span class="cc-eyebrow-sep" aria-hidden="true" />
            <span>{{ currentDate }}</span>
          </div>
          <h1 id="cc-hero-title">
            把复杂运维，<br />
            <span class="cc-hero-gradient">收进一个窗口。</span>
          </h1>
          <p class="cc-hero-lead">
            连接主机、编排流水线、排查故障。SSH / SFTP、Docker、Nginx 证书与 MCP 审批在同一条工作流里完成。
          </p>
          <div class="cc-hero-cta">
            <button type="button" class="cc-btn cc-btn--primary" @click="$emit('open-shell')">
              <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                <path d="M4 17l6-6-6-6M12 19h8" />
              </svg>
              打开终端
              <svg class="cc-btn-arrow" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                <path d="M5 12h14M13 6l6 6-6 6" />
              </svg>
            </button>
            <button type="button" class="cc-btn cc-btn--ghost" @click="$emit('add-machine')">
              <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true">
                <path d="M12 5v14M5 12h14" />
              </svg>
              接入新主机
            </button>
          </div>
          <ul class="cc-hero-capabilities" aria-label="核心能力">
            <li>SSH / SFTP / PTY</li>
            <li>YAML PIPELINES</li>
            <li>DOCKER</li>
            <li>MCP ACCESS</li>
          </ul>
        </div>

        <aside class="cc-hero-board" aria-label="工作台实时概况">
          <div class="cc-board-top">
            <div class="cc-board-dots" aria-hidden="true"><i /><i /><i /></div>
            <span class="cc-board-label">WORKSPACE / LIVE</span>
            <span class="cc-board-state" :class="{ 'is-idle': !liveHostCount }">
              <span class="cc-board-state-dot" aria-hidden="true" />
              {{ liveHostCount ? '运行中' : '待命' }}
            </span>
          </div>

          <div class="cc-board-metric">
            <strong>{{ liveHostCount }}</strong>
            <span>/ {{ (machines || []).length }} 台主机在线</span>
          </div>
          <div class="cc-board-progress" role="presentation">
            <span :style="{ width: `${onlinePercent}%` }" />
          </div>

          <div class="cc-board-list">
            <template v-if="liveSessionRows.length">
              <div v-for="row in liveSessionRows" :key="row.key" class="cc-board-row">
                <span class="cc-board-session-icon" aria-hidden="true">
                  <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
                    <path d="M5 8l4 4-4 4M12 16h7" />
                  </svg>
                </span>
                <span class="cc-board-row-copy">
                  <strong>{{ row.name }}</strong>
                  <span>{{ row.addr }}</span>
                </span>
                <span class="cc-board-live"><i aria-hidden="true" />LIVE</span>
              </div>
            </template>
            <div v-else class="cc-board-idle">
              <span class="cc-board-idle-icon" aria-hidden="true">
                <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
                  <path d="M5 8l4 4-4 4M12 16h7" />
                </svg>
              </span>
              <span class="cc-board-row-copy">
                <strong>终端待命中</strong>
                <span>连接后的会话会实时出现在这里。</span>
              </span>
              <button type="button" class="cc-board-idle-action" @click="$emit('open-shell')">打开终端</button>
            </div>
          </div>

          <div class="cc-board-stats">
            <div>
              <span>自动化项目</span>
              <strong>{{ projects.length }}</strong>
            </div>
            <div>
              <span>子项目</span>
              <strong>{{ totalSubprojects }}</strong>
            </div>
            <div>
              <span>已存主机</span>
              <strong>{{ (machines || []).length }}</strong>
            </div>
          </div>
        </aside>
      </section>

      <div v-if="quickConnectHint" class="quick-connect-bar cc-quick-bar">
        <span class="quick-connect-text">{{ quickConnectHint.text }}</span>
        <button type="button" class="cc-inline-action" @click="onQuickConnect">
          {{ quickConnectHint.action }}
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
            <path d="M5 12h14M13 6l6 6-6 6" />
          </svg>
        </button>
      </div>

      <section
        v-if="hasProjects && filteredProjects.length"
        class="cc-section cc-projects-section"
        aria-labelledby="cc-projects-title"
      >
        <div class="cc-section-head">
          <div class="cc-section-heading">
            <span class="cc-section-index">01</span>
            <div>
              <span class="cc-section-kicker">AUTOMATION</span>
              <h2 id="cc-projects-title">自动化流水线</h2>
            </div>
            <span class="cc-count">{{ filteredProjects.length }}</span>
          </div>
          <button v-if="!hasSearch" type="button" class="cc-text-btn" @click="$emit('open-config-editor')">
            编辑流水线
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
              <path d="M5 12h14M13 6l6 6-6 6" />
            </svg>
          </button>
        </div>

        <div class="proj-grid cc-projects">
          <ProjectCard
            v-for="(project, index) in filteredProjects"
            :key="project.name"
            :name="project.name"
            :description="project.description || '暂无描述'"
            :meta="`${(project.subprojects || []).length} 个子项目`"
            :index="index"
            @click="$emit('select-project', project)"
          >
            <template #icon>
              <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                <rect x="4" y="3" width="16" height="18" rx="2" /><path d="M8 8h8M8 12h8M8 16h5" />
              </svg>
            </template>
          </ProjectCard>
        </div>
      </section>

      <section
        v-if="(machines || []).length"
        class="cc-section cc-hosts-section"
        aria-label="主机与连接"
      >
        <template v-if="!hasSearch && quickMachines.length">
          <div class="cc-section-head">
            <div class="cc-section-heading">
              <span class="cc-section-index">02</span>
              <div>
                <span class="cc-section-kicker">HOST ACCESS</span>
                <h2>常用主机</h2>
              </div>
              <span class="cc-count">{{ quickMachines.length }}</span>
            </div>
            <span class="cc-section-note">点击卡片直接连接</span>
          </div>

          <div class="cc-quick-hosts">
            <MachineConnectList
              :machines="quickMachines"
              :sessions="sessions"
              :workspace-sessions="workspaceSessions"
              :connecting-name="connectingName"
              :filter-keyword="machineKeyword"
              layout="grid"
              variant="cards"
              flat
              show-context-menu
              show-edit
              empty-text="无匹配主机"
              @connect="onConnectMachine"
              @focus-session="(id) => $emit('focus-session', id)"
              @edit-machine="(m) => $emit('edit-machine', m)"
              @copy-machine="(m) => $emit('copy-machine', m)"
              @delete-machine="(m) => $emit('delete-machine', m)"
              @toggle-pin="onTogglePin"
            />
          </div>
        </template>

        <template v-if="!hasSearch || filteredMachines.length">
          <div class="cc-section-head" :class="{ 'cc-section-head--spaced': !hasSearch && quickMachines.length }">
            <div class="cc-section-heading">
              <span class="cc-section-index">{{ !hasSearch && quickMachines.length ? '03' : '02' }}</span>
              <div>
                <span class="cc-section-kicker">{{ hasSearch ? 'SEARCH' : 'CONNECTIONS' }}</span>
                <h2>{{ hasSearch ? '主机搜索结果' : '全部主机' }}</h2>
              </div>
              <span class="cc-count">{{ filteredMachines.length }}</span>
            </div>
            <button v-if="!hasSearch" type="button" class="cc-text-btn" @click="$emit('add-machine')">
              新建主机
              <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true">
                <path d="M12 5v14M5 12h14" />
              </svg>
            </button>
          </div>

          <div v-if="availableTags.length" class="cc-filter-row" role="group" aria-label="按标签筛选主机">
            <button
              type="button"
              class="cc-filter-chip"
              :class="{ active: !selectedTags.length }"
              :aria-pressed="!selectedTags.length"
              @click="selectedTags = []"
            >
              全部
            </button>
            <button
              v-for="tag in availableTags"
              :key="tag"
              type="button"
              class="cc-filter-chip"
              :class="{ active: selectedTags.includes(tag) }"
              :aria-pressed="selectedTags.includes(tag)"
              @click="toggleTagFilter(tag)"
            >
              {{ tag }}
            </button>
          </div>

          <div class="cc-all-hosts">
            <MachineConnectList
              :machines="filteredMachines"
              :sessions="sessions"
              :workspace-sessions="workspaceSessions"
              :connecting-name="connectingName"
              :filter-keyword="machineKeyword"
              layout="grid"
              variant="default"
              show-context-menu
              show-edit
              empty-text="无匹配主机"
              @connect="onConnectMachine"
              @focus-session="(id) => $emit('focus-session', id)"
              @edit-machine="(m) => $emit('edit-machine', m)"
              @copy-machine="(m) => $emit('copy-machine', m)"
              @delete-machine="(m) => $emit('delete-machine', m)"
              @toggle-pin="onTogglePin"
            />
          </div>
        </template>
      </section>

      <div v-if="showHomeEmpty && !quickConnectHint" class="cc-empty cc-search-empty">
        <span class="cc-empty-icon" aria-hidden="true">
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
            <circle cx="11" cy="11" r="7" /><path d="M20 20l-4-4" />
          </svg>
        </span>
        <h3>没有找到“{{ machineKeyword.trim() }}”</h3>
        <p>试试主机名、IP、标签或项目名，也可以直接输入 SSH 地址快速连接。</p>
        <button type="button" class="cc-btn cc-btn--light" @click="machineKeyword = ''">清空搜索</button>
      </div>

      <div
        v-else-if="!hasSearch && !hasProjects && !(machines || []).length"
        class="cc-onboarding"
      >
        <div>
          <span class="cc-section-kicker">QUICK START</span>
          <h3>从第一台主机开始</h3>
          <p>保存主机后即可打开 SSH / SFTP 终端。业务流水线可以稍后在可视化编辑器里编排。</p>
        </div>
        <button type="button" class="cc-btn cc-btn--light" @click="$emit('add-machine')">新建主机</button>
      </div>
    </div>
  </div>
</template>

<script>
import { ref, computed, nextTick, onMounted, onUnmounted } from 'vue'
import * as App from '../../wailsjs/go/app/App'
import {
  machineMatchesKeyword,
  isMachineConnecting,
  collectMachineTags,
  machineMatchesTags,
  formatMachineAddr,
} from '../utils/machineGroups'
import { parseQuickConnectTarget, findMachineForQuickConnect } from '../utils/quickConnect'
import { onChromeTitleDblActivate, onChromeTitlePointerDown } from '../utils/windowChrome'
import { useConfigFileMenu } from '../composables/useConfigFileMenu'
import MachineConnectList from './shell/MachineConnectList.vue'
import { AppSearch, ProjectCard } from './ui'

export default {
  name: 'HomePage',
  components: { MachineConnectList, AppSearch, ProjectCard },
  props: {
    projects: { type: Array, required: true },
    machines: { type: Array, default: () => [] },
    connectedCount: { type: Number, default: 0 },
    hasTask: { type: Boolean, default: false },
    taskRunning: { type: Boolean, default: false },
    connectingName: { type: String, default: '' },
    sessions: { type: Array, default: () => [] },
    workspaceSessions: { type: Array, default: () => [] },
  },
  emits: [
    'refresh',
    'select-project',
    'resume-task',
    'open-shell',
    'connect-machine',
    'focus-session',
    'add-machine',
    'edit-machine',
    'copy-machine',
    'delete-machine',
    'open-config-editor',
  ],
  setup(props, { emit }) {
    const machineKeyword = ref('')
    const selectedTags = ref([])
    const historyRecords = ref([])
    const searchInputRef = ref(null)

    const {
      configFiles,
      currentConfig,
      configMenuOpen,
      basename,
      toggleConfigMenu,
      closeConfigMenu,
      onConfigCommand: runConfigCommand,
    } = useConfigFileMenu({
      onEditPipeline: () => emit('open-config-editor'),
      onReload: () => emit('refresh'),
    })

    const onConfigCommand = (cmd) => runConfigCommand(cmd)

    const currentDate = new Intl.DateTimeFormat('zh-CN', {
      month: 'long',
      day: 'numeric',
      weekday: 'short',
    }).format(new Date())

    const focusSearchInput = async () => {
      await nextTick()
      searchInputRef.value?.focus?.()
    }

    const hasSearch = computed(() => machineKeyword.value.trim().length > 0)
    const hasProjects = computed(() => (props.projects || []).length > 0)
    const availableTags = computed(() => collectMachineTags(props.machines || []))
    const totalSubprojects = computed(() =>
      (props.projects || []).reduce((total, project) => total + (project.subprojects?.length || 0), 0),
    )

    const filteredProjects = computed(() => {
      const kw = machineKeyword.value.trim().toLowerCase()
      const list = props.projects || []
      if (!kw) return list
      return list.filter((p) => {
        const name = String(p?.name || '').toLowerCase()
        const desc = String(p?.description || '').toLowerCase()
        return name.includes(kw) || desc.includes(kw)
      })
    })

    const filteredMachines = computed(() => {
      const kw = machineKeyword.value
      const list = props.machines || []
      return list.filter(
        (m) => machineMatchesKeyword(m, kw) && machineMatchesTags(m, selectedTags.value),
      )
    })

    const pinnedMachines = computed(() =>
      filteredMachines.value.filter((m) => !!m.pinned),
    )

    const recentMachines = computed(() => {
      const byName = new Map((props.machines || []).map((m) => [m.name, m]))
      const out = []
      const seen = new Set()
      for (const rec of historyRecords.value || []) {
        const name = rec?.machineName || rec?.configName || rec?.name
        if (!name || seen.has(name)) continue
        const m = byName.get(name)
        if (!m) continue
        if (!machineMatchesKeyword(m, machineKeyword.value) || !machineMatchesTags(m, selectedTags.value)) {
          continue
        }
        seen.add(name)
        out.push(m)
        if (out.length >= 8) break
      }
      return out
    })

    /** 常用主机：置顶优先，其次最近连接，去重后最多展示六张卡片。 */
    const quickMachines = computed(() => {
      const seen = new Set()
      const out = []
      for (const machine of [...pinnedMachines.value, ...recentMachines.value]) {
        const key = machine?.name
        if (!key || seen.has(key)) continue
        seen.add(key)
        out.push(machine)
        if (out.length >= 6) break
      }
      return out
    })

    const liveSessionPool = computed(() =>
      (props.workspaceSessions || []).length ? props.workspaceSessions : (props.sessions || []),
    )

    const connectedSessionList = computed(() =>
      liveSessionPool.value.filter((s) => s?.connected && s?.machineName && !String(s.machineName).startsWith('__pending__')),
    )

    const liveHostCount = computed(() => {
      const names = new Set(
        connectedSessionList.value
          .map((s) => s.configName || s.machineName || s.tabLabel)
          .filter(Boolean),
      )
      return names.size
    })

    const onlinePercent = computed(() => {
      const total = (props.machines || []).length
      if (!total || !liveHostCount.value) return 0
      return Math.max(8, Math.min(100, Math.round((liveHostCount.value / total) * 100)))
    })

    const machineByName = computed(
      () => new Map((props.machines || []).map((machine) => [machine.name, machine])),
    )

    const liveSessionRows = computed(() =>
      connectedSessionList.value.slice(0, 2).map((session, index) => {
        const configName = session.configName || session.machineName
        const machine = machineByName.value.get(configName) || machineByName.value.get(session.machineName)
        let addr = ''
        if (machine) {
          addr = formatMachineAddr(machine)
        } else if (session.host) {
          addr = `${session.user ? `${session.user}@` : ''}${session.host}`
        } else {
          addr = session.kind === 'local' ? '本机会话' : '远程会话'
        }
        return {
          key: session.machineName || configName || String(index),
          name: session.tabLabel || configName || '未命名会话',
          addr,
        }
      }),
    )

    const liveSessions = computed(() =>
      (props.workspaceSessions || []).filter(
        (s) => s?.machineName && !String(s.machineName).startsWith('__pending__'),
      ),
    )

    const liveSessionCount = computed(() => {
      const live = liveSessions.value.filter((s) => s.connected || s.connecting).length
      return live || liveSessions.value.length
    })

    const showHomeEmpty = computed(() => {
      const kw = machineKeyword.value.trim()
      if (!kw && !selectedTags.value.length) return false
      const hasProjHit = hasProjects.value && filteredProjects.value.length > 0
      const hasMachHit = filteredMachines.value.length > 0
      return !hasProjHit && !hasMachHit
    })

    const quickTarget = computed(() => parseQuickConnectTarget(machineKeyword.value))
    const quickMatched = computed(() =>
      findMachineForQuickConnect(props.machines || [], quickTarget.value),
    )
    const quickConnectHint = computed(() => {
      const t = quickTarget.value
      if (!t) return null
      if (quickMatched.value) {
        return {
          text: `快速连接 ${quickMatched.value.name}（${t.user ? `${t.user}@` : ''}${t.host}${t.port ? `:${t.port}` : ''}）`,
          action: '立即连接',
          mode: 'connect',
        }
      }
      // 输入的是某个 IP / 域名片段且下方已有匹配主机时，优先展示搜索结果，
      // 不把片段误报成“未找到主机，去添加”。
      if (filteredMachines.value.length > 0) return null
      return {
        text: `未找到匹配主机：${t.user ? `${t.user}@` : ''}${t.host}${t.port ? `:${t.port}` : ''}`,
        action: '添加这台主机',
        mode: 'add',
      }
    })

    const toggleTagFilter = (tag) => {
      const t = String(tag || '').trim()
      if (!t) return
      if (selectedTags.value.includes(t)) {
        selectedTags.value = selectedTags.value.filter((x) => x !== t)
      } else {
        selectedTags.value = [...selectedTags.value, t]
      }
    }

    const loadHistory = async () => {
      try {
        historyRecords.value = (await App.GetShellHistory()) || []
      } catch {
        historyRecords.value = []
      }
    }

    const onConnectMachine = (name) => {
      if (isMachineConnecting(name, liveSessionPool.value)) return
      emit('connect-machine', name)
    }

    const onQuickConnect = () => {
      if (quickConnectHint.value?.mode === 'connect' && quickMatched.value) {
        onConnectMachine(quickMatched.value.name)
        return
      }
      emit('add-machine')
    }

    const onSearchEnter = () => {
      if (quickConnectHint.value) onQuickConnect()
    }

    const onTogglePin = async (machine) => {
      if (!machine) return
      const key = machine.id || machine.name
      try {
        await App.SetMachinePinned(key, !machine.pinned)
        emit('refresh')
      } catch (error) {
        console.error('置顶失败:', error)
      }
    }

    onMounted(() => {
      loadHistory()
      document.addEventListener('click', closeConfigMenu)
    })

    onUnmounted(() => {
      document.removeEventListener('click', closeConfigMenu)
    })

    return {
      currentDate,
      machineKeyword,
      selectedTags,
      hasSearch,
      hasProjects,
      availableTags,
      filteredProjects,
      filteredMachines,
      pinnedMachines,
      recentMachines,
      quickMachines,
      liveHostCount,
      onlinePercent,
      liveSessionRows,
      totalSubprojects,
      liveSessionCount,
      quickConnectHint,
      showHomeEmpty,
      searchInputRef,
      onChromeTitleDblActivate,
      onChromeTitlePointerDown,
      toggleTagFilter,
      onConnectMachine,
      onQuickConnect,
      onSearchEnter,
      onTogglePin,
      focusSearchInput,
      configFiles,
      currentConfig,
      configMenuOpen,
      basename,
      toggleConfigMenu,
      onConfigCommand,
    }
  },
}
</script>
