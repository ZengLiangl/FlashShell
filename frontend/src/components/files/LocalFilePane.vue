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
          <el-icon class="fm-location-icon"><Monitor /></el-icon>
          <span class="fm-location-name">{{ currentName }}</span>
          <el-icon class="fm-location-caret"><ArrowDown /></el-icon>
        </button>
        <template #dropdown>
          <el-dropdown-menu>
            <el-dropdown-item
              v-for="(c, i) in crumbsReversed"
              :key="'c' + c.path"
              :command="c.path"
              :divided="i === 0 && false"
            >
              {{ c.label }}
            </el-dropdown-item>
            <el-dropdown-item
              v-for="(q, i) in quickPaths"
              :key="'q' + q.key"
              :command="q.path"
              :divided="i === 0"
            >
              {{ q.label }}
            </el-dropdown-item>
          </el-dropdown-menu>
        </template>
      </el-dropdown>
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
      </div>
    </header>

    <FileTreeTable
      ref="tableRef"
      pane-kind="local"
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
  ArrowDown, ArrowLeft, ArrowRight, FolderAdd, Hide, Monitor, RefreshRight, View,
} from '@element-plus/icons-vue'
import * as App from '../../../wailsjs/go/app/App'
import FileTreeTable from './FileTreeTable.vue'
import FileContextMenu from './FileContextMenu.vue'
import { localBasename, localCrumbs, localJoin, normalizeLocalPath } from '../../utils/fileManager'
import { subscribeFileDrop } from '../../utils/fileDropBus'

export default {
  name: 'LocalFilePane',
  components: {
    FileTreeTable, FileContextMenu, ArrowDown, ArrowLeft, ArrowRight, FolderAdd, Hide, Monitor, RefreshRight, View,
  },
  props: {
    dir: { type: String, default: '' },
    filter: { type: String, default: '' },
    focused: { type: Boolean, default: false },
    /** 远端已连接：右键菜单提供「上传」 */
    remoteConnected: { type: Boolean, default: false },
    active: { type: Boolean, default: true },
  },
  emits: ['update:dir', 'focus', 'selection-change', 'download', 'upload', 'edit'],
  setup(props, { emit, expose }) {
    const paneRef = ref(null)
    const tableRef = ref(null)
    const entries = ref([])
    const loading = ref(false)
    const showHidden = ref(false)
    const quickPaths = ref([])
    const history = reactive({ stack: [], index: -1 })
    const selection = ref([])
    const menu = reactive({ visible: false, x: 0, y: 0, entry: null })
    const current = ref('')

    const crumbs = computed(() => localCrumbs(current.value))
    const crumbsReversed = computed(() => [...crumbs.value].reverse())
    const currentName = computed(() => localBasename(current.value) || current.value || '本机')
    const canBack = computed(() => history.index > 0)
    const canForward = computed(() => history.index < history.stack.length - 1)

    const listDir = async (dir) => (await App.ListLocalFiles(dir, showHidden.value)) || []

    const load = async (dir) => {
      loading.value = true
      try {
        const list = await listDir(dir)
        entries.value = list
        current.value = normalizeLocalPath(dir)
        tableRef.value?.resetExpanded()
        if (props.dir !== current.value) emit('update:dir', current.value)
        return true
      } catch (e) {
        ElMessage.error(`打开目录失败: ${e?.message || e}`)
        return false
      } finally {
        loading.value = false
      }
    }

    const navigate = async (dir, push = true) => {
      const target = normalizeLocalPath(dir)
      if (!target) return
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
        const target = normalizeLocalPath(v)
        if (target && target !== current.value) void navigate(target)
      },
    )

    const onSelection = (list) => {
      selection.value = list
      emit('selection-change', list)
    }

    const onOpen = async (entry) => {
      if (entry.isDir) {
        await navigate(entry.path)
        return
      }
      try {
        await App.OpenLocalPath(entry.path)
      } catch (e) {
        ElMessage.error(`打开失败: ${e?.message || e}`)
      }
    }

    const createFolder = async () => {
      if (!current.value) return
      try {
        const { value } = await ElMessageBox.prompt('文件夹名称', '新建文件夹', {
          inputValue: '未命名文件夹',
          inputPattern: /^[^\\/]+$/,
          inputErrorMessage: '名称不能包含路径分隔符',
          confirmButtonText: '创建',
          cancelButtonText: '取消',
        })
        await App.MkdirLocalPath(localJoin(current.value, value.trim()))
        await reload()
      } catch (e) {
        if (e === 'cancel' || e === 'close') return
        ElMessage.error(`新建文件夹失败: ${e?.message || e}`)
      }
    }

    const onRename = async ({ entry, name }) => {
      const dir = entry.path.slice(0, entry.path.length - entry.name.length)
      try {
        await App.RenameLocalPath(entry.path, dir + name)
        await reload()
      } catch (e) {
        ElMessage.error(`重命名失败: ${e?.message || e}`)
      }
    }

    const deleteEntries = async (list) => {
      if (!list?.length) return
      const label = list.length === 1 ? `「${list[0].name}」` : `选中的 ${list.length} 项`
      try {
        await ElMessageBox.confirm(`确定永久删除${label}？此操作不可恢复。`, '删除', {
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
          await App.DeleteLocalPath(entry.path)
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

    const onDropItems = async ({ payload, targetDir, copy }) => {
      const dir = targetDir || current.value
      if (payload.pane === 'remote') {
        emit('download', { paths: payload.paths, targetDir: dir })
        return
      }
      let moved = 0
      for (const p of payload.paths) {
        try {
          if (copy) await App.CopyLocalPath(p, dir)
          else await App.MoveLocalPath(p, dir)
          moved++
        } catch (e) {
          ElMessage.error(`${copy ? '复制' : '移动'}失败: ${e?.message || e}`)
        }
      }
      if (moved) await reload()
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
          { key: 'reveal-cwd', label: '在访达 / 资源管理器中显示' },
        ]
      }
      const items = [
        { key: 'open', label: e.isDir ? '打开' : '用默认应用打开', disabled: multi },
      ]
      if (!e.isDir) items.push({ key: 'edit', label: '用内置编辑器编辑', disabled: multi })
      items.push({ key: 'reveal', label: '在访达 / 资源管理器中显示', disabled: multi })
      if (props.remoteConnected) {
        items.push({ key: 'd0', divider: true }, { key: 'upload', label: multi ? `上传 ${selection.value.length} 项到远端` : '上传到远端' })
      }
      items.push(
        { key: 'd1', divider: true },
        { key: 'rename', label: '重命名', disabled: multi },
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
        case 'reveal':
          return App.RevealLocalPath(e.path).catch((err) => ElMessage.error(String(err)))
        case 'reveal-cwd':
          return App.OpenLocalPath(current.value).catch((err) => ElMessage.error(String(err)))
        case 'upload': return emit('upload', list.map((x) => x.path))
        case 'rename': return tableRef.value?.startRename(e)
        case 'copy-path': return copyPaths(list)
        case 'mkdir': return createFolder()
        case 'delete': return deleteEntries(list)
        case 'refresh': return reload()
        case 'hidden': return toggleHidden()
        default:
      }
    }

    let offDrop = null
    onMounted(async () => {
      try {
        quickPaths.value = (await App.GetLocalQuickPaths()) || []
      } catch {
        quickPaths.value = []
      }
      let start = normalizeLocalPath(props.dir)
      if (!start) {
        try {
          start = await App.GetLocalHomeDir()
        } catch {
          start = '/'
        }
      }
      await navigate(start)
      offDrop = subscribeFileDrop(async (x, y, paths) => {
        if (!props.active || !tableRef.value?.containsPoint(x, y) || !paths.length) return
        const dir = tableRef.value.dirAtPoint(x, y) || current.value
        let copied = 0
        for (const p of paths) {
          try {
            await App.CopyLocalPath(p, dir)
            copied++
          } catch (e) {
            ElMessage.error(`复制失败: ${e?.message || e}`)
          }
        }
        if (copied) {
          ElMessage.success(`已复制 ${copied} 项`)
          await reload()
        }
      })
    })

    onBeforeUnmount(() => offDrop?.())

    expose({ reload, navigate, currentDir: () => current.value, focusTable: () => tableRef.value?.focus() })

    return {
      paneRef,
      tableRef,
      entries,
      loading,
      showHidden,
      quickPaths,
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
