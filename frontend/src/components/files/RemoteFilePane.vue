<template>
  <section ref="paneRef" class="fm-pane" :class="{ focused }" @mousedown="$emit('focus')">
    <header class="fm-pane-bar">
      <div class="fm-nav icon-actions icon-actions--sm">
        <el-tooltip content="后退" placement="bottom">
          <el-button size="small" text :disabled="!canBack" @click="goBack">
            <el-icon><ArrowLeft /></el-icon>
          </el-button>
        </el-tooltip>
        <el-tooltip content="前进" placement="bottom">
          <el-button size="small" text :disabled="!canForward" @click="goForward">
            <el-icon><ArrowRight /></el-icon>
          </el-button>
        </el-tooltip>
      </div>
      <el-dropdown trigger="click" placement="bottom-start" @command="navigate">
        <button type="button" class="fm-location">
          <el-icon class="fm-location-icon"><Connection /></el-icon>
          <span class="fm-location-name">{{ currentName }}</span>
          <el-icon class="fm-location-caret"><ArrowDown /></el-icon>
        </button>
        <template #dropdown>
          <el-dropdown-menu>
            <el-dropdown-item v-for="c in crumbsReversed" :key="'c' + c.path" :command="c.path">
              {{ c.label }}
            </el-dropdown-item>
            <el-dropdown-item v-if="homeDir" :command="homeDir" divided>主目录</el-dropdown-item>
          </el-dropdown-menu>
        </template>
      </el-dropdown>
      <span class="fm-session-label" :title="sessionTitle">{{ sessionTitle }}</span>
      <div class="fm-bar-spacer" />
      <div class="icon-actions icon-actions--sm">
        <el-tooltip :content="showHidden ? '隐藏隐藏文件' : '显示隐藏文件'" placement="bottom">
          <el-button size="small" text :type="showHidden ? 'primary' : ''" @click="toggleHidden">
            <el-icon><View v-if="showHidden" /><Hide v-else /></el-icon>
          </el-button>
        </el-tooltip>
        <el-tooltip content="新建文件夹" placement="bottom">
          <el-button size="small" text @click="createFolder">
            <el-icon><FolderAdd /></el-icon>
          </el-button>
        </el-tooltip>
        <el-tooltip content="刷新" placement="bottom">
          <el-button size="small" text :loading="loading" @click="reload">
            <el-icon v-if="!loading"><RefreshRight /></el-icon>
          </el-button>
        </el-tooltip>
        <el-tooltip content="断开连接" placement="bottom">
          <el-button size="small" text @click="$emit('eject')">
            <el-icon><SwitchButton /></el-icon>
          </el-button>
        </el-tooltip>
      </div>
    </header>

    <FileTreeTable
      ref="tableRef"
      pane-kind="remote"
      :session-id="session.sessionId"
      :entries="entries"
      :load-children="listDir"
      :filter="filter"
      :loading="loading"
      @open="onOpen"
      @selection-change="onSelection"
      @context-menu="onContextMenu"
      @drop-items="onDropItems"
      @delete="deleteEntries"
      @rename="onRename"
    />

    <footer class="fm-pathbar">
      <button
        v-for="(c, i) in crumbs"
        :key="c.path"
        type="button"
        class="fm-crumb"
        :class="{ last: i === crumbs.length - 1 }"
        @click="navigate(c.path)"
      >
        <span>{{ c.label }}</span>
        <el-icon v-if="i < crumbs.length - 1" class="fm-crumb-sep"><ArrowRight /></el-icon>
      </button>
      <span class="fm-pathbar-count">{{ entries.length }} 项</span>
    </footer>

    <FileContextMenu
      :visible="menu.visible"
      :x="menu.x"
      :y="menu.y"
      :items="menuItems"
      @select="onMenuSelect"
      @close="menu.visible = false"
    />
  </section>
</template>

<script>
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import {
  ArrowDown, ArrowLeft, ArrowRight, Connection, FolderAdd, Hide, RefreshRight, SwitchButton, View,
} from '@element-plus/icons-vue'
import * as App from '../../../wailsjs/go/app/App'
import { EventsOn } from '../../../wailsjs/runtime/runtime'
import FileTreeTable from './FileTreeTable.vue'
import FileContextMenu from './FileContextMenu.vue'
import {
  modeStringToOctal, remoteBasename, remoteCrumbs, remoteJoin, remoteNormalize, remoteParent,
} from '../../utils/fileManager'
import { subscribeFileDrop } from '../../utils/fileDropBus'

export default {
  name: 'RemoteFilePane',
  components: {
    FileTreeTable, FileContextMenu, ArrowDown, ArrowLeft, ArrowRight, Connection, FolderAdd, Hide, RefreshRight, SwitchButton, View,
  },
  props: {
    /** FileSessionStatus */
    session: { type: Object, required: true },
    dir: { type: String, default: '' },
    filter: { type: String, default: '' },
    focused: { type: Boolean, default: false },
    active: { type: Boolean, default: true },
  },
  emits: [
    'update:dir', 'focus', 'selection-change', 'eject',
    'upload', 'download', 'open-file', 'edit', 'open-with', 'open-default', 'chmod',
  ],
  setup(props, { emit, expose }) {
    const paneRef = ref(null)
    const tableRef = ref(null)
    const entries = ref([])
    const loading = ref(false)
    const showHidden = ref(false)
    const history = reactive({ stack: [], index: -1 })
    const selection = ref([])
    const menu = reactive({ visible: false, x: 0, y: 0, entry: null })
    const current = ref('')

    const sid = () => props.session?.sessionId || ''
    const homeDir = computed(() => props.session?.homeDir || '')
    const sessionTitle = computed(() => {
      const s = props.session || {}
      const proto = String(s.protocol || '').toUpperCase()
      const who = s.user ? `${s.user}@${s.host}` : s.host
      return [proto, who].filter(Boolean).join(' · ')
    })
    const crumbs = computed(() => remoteCrumbs(current.value || '/'))
    const crumbsReversed = computed(() => [...crumbs.value].reverse())
    const currentName = computed(() => {
      const base = remoteBasename(current.value || '/')
      return base === '/' ? (props.session?.label || '/') : base
    })
    const canBack = computed(() => history.index > 0)
    const canForward = computed(() => history.index < history.stack.length - 1)

    const listDir = async (dir) => (await App.ListFileRemoteDir(sid(), dir, showHidden.value)) || []

    const load = async (dir) => {
      loading.value = true
      try {
        entries.value = await listDir(dir)
        current.value = remoteNormalize(dir)
        tableRef.value?.resetExpanded()
        if (props.dir !== current.value) emit('update:dir', current.value)
        return true
      } catch (e) {
        ElMessage.error(`打开远端目录失败: ${e?.message || e}`)
        return false
      } finally {
        loading.value = false
      }
    }

    const navigate = async (dir, push = true) => {
      const target = remoteNormalize(dir)
      if (!(await load(target))) return
      if (push && history.stack[history.index] !== target) {
        history.stack.splice(history.index + 1)
        history.stack.push(target)
        history.index = history.stack.length - 1
      }
    }

    const goBack = () => {
      if (!canBack.value) return
      history.index--
      void navigate(history.stack[history.index], false)
    }

    const goForward = () => {
      if (!canForward.value) return
      history.index++
      void navigate(history.stack[history.index], false)
    }

    const reload = async () => {
      if (!current.value) return
      loading.value = true
      try {
        entries.value = await listDir(current.value)
        await tableRef.value?.reloadExpanded()
      } catch (e) {
        ElMessage.error(`刷新失败: ${e?.message || e}`)
      } finally {
        loading.value = false
      }
    }

    const toggleHidden = () => {
      showHidden.value = !showHidden.value
      void reload()
    }

    watch(
      () => props.dir,
      (v) => {
        if (!v) return
        const target = remoteNormalize(v)
        if (target !== current.value) void navigate(target)
      },
    )

    const onSelection = (list) => {
      selection.value = list
      emit('selection-change', list)
    }

    const onOpen = (entry) => {
      if (entry.isDir) return navigate(entry.path)
      emit('open-file', entry)
      return undefined
    }

    const createFolder = async () => {
      if (!current.value) return
      try {
        const { value } = await ElMessageBox.prompt('文件夹名称', '新建文件夹', {
          inputValue: '未命名文件夹',
          inputPattern: /^[^/]+$/,
          inputErrorMessage: '名称不能包含 /',
          confirmButtonText: '创建',
          cancelButtonText: '取消',
        })
        await App.MkdirFileRemotePath(sid(), remoteJoin(current.value, value.trim()))
        await reload()
      } catch (e) {
        if (e === 'cancel' || e === 'close') return
        ElMessage.error(`新建文件夹失败: ${e?.message || e}`)
      }
    }

    const onRename = async ({ entry, name }) => {
      try {
        await App.RenameFileRemotePath(sid(), entry.path, remoteJoin(remoteParent(entry.path), name))
        await reload()
      } catch (e) {
        ElMessage.error(`重命名失败: ${e?.message || e}`)
      }
    }

    const deleteEntries = async (list) => {
      if (!list?.length) return
      const label = list.length === 1 ? `「${list[0].name}」` : `选中的 ${list.length} 项`
      try {
        await ElMessageBox.confirm(`确定删除远端${label}？目录将递归删除，此操作不可恢复。`, '删除', {
          type: 'warning',
          confirmButtonText: '删除',
          cancelButtonText: '取消',
          confirmButtonClass: 'el-button--danger',
        })
      } catch {
        return
      }
      for (const entry of list) {
        try {
          await App.DeleteFileRemotePath(sid(), entry.path)
        } catch (e) {
          ElMessage.error(`删除 ${entry.name} 失败: ${e?.message || e}`)
        }
      }
      await reload()
    }

    const copyPaths = async (list) => {
      try {
        await navigator.clipboard.writeText(list.map((e) => e.path).join('\n'))
        ElMessage.success('已复制路径')
      } catch {
        ElMessage.error('复制失败')
      }
    }

    const chmodEntry = async (entry) => {
      if (!props.session?.canChmod) {
        ElMessage.warning('当前协议不支持修改权限')
        return
      }
      const cur = modeStringToOctal(entry.mode)
      try {
        const { value } = await ElMessageBox.prompt(`「${entry.name}」的权限（八进制，如 755）`, '修改权限', {
          inputValue: cur == null ? '' : cur.toString(8).padStart(3, '0'),
          inputPattern: /^[0-7]{3,4}$/,
          inputErrorMessage: '请输入 3~4 位八进制数',
          confirmButtonText: '应用',
          cancelButtonText: '取消',
        })
        await App.ChmodFileRemotePath(sid(), entry.path, parseInt(value, 8))
        ElMessage.success('权限已修改')
        await reload()
      } catch (e) {
        if (e === 'cancel' || e === 'close') return
        ElMessage.error(`修改权限失败: ${e?.message || e}`)
      }
    }

    const onDropItems = async ({ payload, targetDir, copy }) => {
      const dir = targetDir || current.value
      if (payload.pane === 'local') {
        emit('upload', { paths: payload.paths, targetDir: dir })
        return
      }
      if (payload.sessionId && payload.sessionId !== sid()) {
        ElMessage.warning('暂不支持跨会话拖拽，请先下载到本地')
        return
      }
      let changed = 0
      for (const p of payload.paths) {
        const dst = remoteJoin(dir, remoteBasename(p))
        try {
          if (copy) await App.CopyFileRemotePath(sid(), p, dst)
          else {
            if (remoteParent(p) === remoteNormalize(dir)) continue
            await App.MoveFileRemotePath(sid(), p, dst)
          }
          changed++
        } catch (e) {
          ElMessage.error(`${copy ? '复制' : '移动'}失败: ${e?.message || e}`)
        }
      }
      if (changed) await reload()
    }

    const menuItems = computed(() => {
      const e = menu.entry
      const multi = selection.value.length > 1
      if (!e) {
        return [
          { key: 'mkdir', label: '新建文件夹' },
          { key: 'refresh', label: '刷新' },
          { key: 'hidden', label: showHidden.value ? '隐藏隐藏文件' : '显示隐藏文件' },
          { key: 'd1', divider: true },
          { key: 'copy-cwd', label: '复制当前路径' },
        ]
      }
      const items = [{ key: 'open', label: '打开', disabled: multi }]
      if (!e.isDir) {
        items.push(
          { key: 'edit', label: '用内置编辑器编辑', disabled: multi },
          { key: 'open-with', label: '打开方式…', disabled: multi },
          { key: 'open-default', label: '用系统默认应用打开', disabled: multi },
        )
      }
      items.push(
        { key: 'd0', divider: true },
        { key: 'download', label: multi ? `下载 ${selection.value.length} 项到左栏` : '下载到左栏' },
        { key: 'd1', divider: true },
        { key: 'rename', label: '重命名', disabled: multi },
      )
      if (props.session?.canChmod) items.push({ key: 'chmod', label: '修改权限…', disabled: multi })
      items.push(
        { key: 'copy-path', label: '复制路径' },
        { key: 'mkdir', label: '新建文件夹' },
        { key: 'd2', divider: true },
        { key: 'delete', label: '删除', danger: true },
      )
      return items
    })

    const onContextMenu = ({ event, entry }) => {
      menu.entry = entry
      menu.x = event.clientX
      menu.y = event.clientY
      menu.visible = true
    }

    const onMenuSelect = async (key) => {
      const e = menu.entry
      const list = selection.value.length ? selection.value : (e ? [e] : [])
      switch (key) {
        case 'open': return onOpen(e)
        case 'edit': return emit('edit', e)
        case 'open-with': return emit('open-with', e)
        case 'open-default': return emit('open-default', e)
        case 'download': return emit('download', { paths: list.map((x) => x.path) })
        case 'rename': return tableRef.value?.startRename(e)
        case 'chmod': return chmodEntry(e)
        case 'copy-path': return copyPaths(list)
        case 'copy-cwd': return copyPaths([{ path: current.value }])
        case 'mkdir': return createFolder()
        case 'delete': return deleteEntries(list)
        case 'refresh': return reload()
        case 'hidden': return toggleHidden()
        default:
      }
    }

    let offDrop = null
    let offExternalEdit = null
    onMounted(async () => {
      const start = props.dir || props.session?.initialDir || props.session?.homeDir || '/'
      await navigate(start)
      offDrop = subscribeFileDrop((x, y, paths) => {
        if (!props.active || !tableRef.value?.containsPoint(x, y) || !paths.length) return
        const dir = tableRef.value.dirAtPoint(x, y) || current.value
        emit('upload', { paths, targetDir: dir })
      })
      offExternalEdit = EventsOn('shell:external-edit', (payload) => {
        if (!payload || payload.machineName !== sid()) return
        if (payload.status === 'uploaded') void reload()
        else if (payload.status === 'error' && payload.message) ElMessage.error(payload.message)
      })
    })

    onBeforeUnmount(() => {
      offDrop?.()
      offExternalEdit?.()
    })

    expose({
      reload,
      navigate,
      currentDir: () => current.value,
      focusTable: () => tableRef.value?.focus(),
      chmodEntry,
    })

    return {
      paneRef,
      tableRef,
      entries,
      loading,
      showHidden,
      homeDir,
      sessionTitle,
      crumbs,
      crumbsReversed,
      currentName,
      canBack,
      canForward,
      menu,
      menuItems,
      listDir,
      navigate,
      goBack,
      goForward,
      reload,
      toggleHidden,
      onSelection,
      onOpen,
      createFolder,
      onRename,
      deleteEntries,
      onDropItems,
      onContextMenu,
      onMenuSelect,
    }
  },
}
</script>

<style src="./filePane.css"></style>
