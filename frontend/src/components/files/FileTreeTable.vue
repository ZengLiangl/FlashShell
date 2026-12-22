<template>
  <div
    ref="rootRef"
    class="ftt"
    :class="{ 'is-drop-root': dropRootActive }"
    tabindex="0"
    @keydown="onKeyDown"
    @dragover="onRootDragOver"
    @dragleave="onRootDragLeave"
    @drop="onRootDrop"
    @contextmenu.prevent="onBlankContextMenu"
    @click.self="clearSelection"
  >
    <div class="ftt-head">
      <button
        v-for="col in columns"
        :key="col.key"
        type="button"
        class="ftt-th"
        :class="[`col-${col.key}`, { sorted: sortKey === col.key }]"
        @click="toggleSort(col.key)"
      >
        <span>{{ col.label }}</span>
        <el-icon v-if="sortKey === col.key" class="ftt-sort">
          <CaretTop v-if="sortAsc" />
          <CaretBottom v-else />
        </el-icon>
      </button>
    </div>

    <div class="ftt-body" @click.self="clearSelection">
      <div v-if="loading && !rows.length" class="ftt-empty">加载中…</div>
      <div v-else-if="!rows.length" class="ftt-empty">{{ filter ? '没有匹配的项目' : emptyText }}</div>
      <div
        v-for="(row, idx) in rows"
        :key="row.entry.path"
        class="ftt-row"
        :class="{
          selected: selected.has(row.entry.path),
          'drop-target': dropTargetPath === row.entry.path,
          odd: idx % 2 === 1,
        }"
        draggable="true"
        @click="onRowClick($event, row, idx)"
        @dblclick="onRowDblClick(row)"
        @contextmenu.prevent.stop="onRowContextMenu($event, row, idx)"
        @dragstart="onDragStart($event, row)"
        @dragend="onDragEnd"
        @dragover.stop="onRowDragOver($event, row)"
        @dragleave="onRowDragLeave(row)"
        @drop.stop="onRowDrop($event, row)"
      >
        <div class="ftt-td col-name" :style="{ paddingLeft: `${8 + row.depth * 18}px` }">
          <button
            v-if="row.entry.isDir"
            type="button"
            class="ftt-caret"
            :class="{ open: isExpanded(row.entry.path) }"
            tabindex="-1"
            @click.stop="toggleExpand(row.entry)"
            @dblclick.stop
          >
            <el-icon v-if="expanding.has(row.entry.path)" class="is-loading"><Loading /></el-icon>
            <el-icon v-else><CaretRight /></el-icon>
          </button>
          <span v-else class="ftt-caret-gap" />
          <el-icon class="ftt-icon" :class="{ dir: row.entry.isDir }">
            <FolderOpened v-if="row.entry.isDir && isExpanded(row.entry.path)" />
            <Folder v-else-if="row.entry.isDir" />
            <Link v-else-if="row.entry.linkTarget" />
            <Document v-else />
          </el-icon>
          <input
            v-if="renamingPath === row.entry.path"
            ref="renameInputRef"
            v-model="renameValue"
            class="ftt-rename"
            @click.stop
            @dblclick.stop
            @keydown.stop="onRenameKey"
            @blur="commitRename"
          />
          <span v-else class="ftt-name" :title="row.entry.name">{{ row.entry.name }}</span>
        </div>
        <div class="ftt-td col-size">{{ row.entry.isDir ? '—' : formatFileSize(row.entry.size) }}</div>
        <div class="ftt-td col-mtime">{{ formatFileTime(row.entry.modTime) }}</div>
        <div class="ftt-td col-kind">{{ fileKindLabel(row.entry) }}</div>
      </div>
    </div>
  </div>
</template>

<script>
import { computed, nextTick, reactive, ref, watch } from 'vue'
import {
  CaretBottom, CaretRight, CaretTop, Document, Folder, FolderOpened, Link, Loading,
} from '@element-plus/icons-vue'
import { FILE_DRAG_MIME, fileKindLabel, formatFileSize, formatFileTime } from '../../utils/fileManager'

const COLUMNS = [
  { key: 'name', label: '名称' },
  { key: 'size', label: '大小' },
  { key: 'mtime', label: '修改日期' },
  { key: 'kind', label: '种类' },
]

export default {
  name: 'FileTreeTable',
  components: { CaretBottom, CaretRight, CaretTop, Document, Folder, FolderOpened, Link, Loading },
  props: {
    entries: { type: Array, default: () => [] },
    /** (dirPath) => Promise<entry[]>：内联展开子目录 */
    loadChildren: { type: Function, required: true },
    filter: { type: String, default: '' },
    loading: { type: Boolean, default: false },
    emptyText: { type: String, default: '空文件夹' },
    /** local | remote：写入拖拽载荷，供另一侧面板识别 */
    paneKind: { type: String, required: true },
    sessionId: { type: String, default: '' },
  },
  emits: ['open', 'selection-change', 'context-menu', 'drop-items', 'delete', 'rename'],
  setup(props, { emit, expose }) {
    const rootRef = ref(null)
    const sortKey = ref('name')
    const sortAsc = ref(true)
    const expandedChildren = reactive(new Map())
    const expanding = reactive(new Set())
    const selected = reactive(new Set())
    const anchorIndex = ref(-1)
    const dropTargetPath = ref('')
    const dropRootActive = ref(false)
    const renamingPath = ref('')
    const renameValue = ref('')
    const renameInputRef = ref(null)

    const cmp = (a, b) => {
      if (a.isDir !== b.isDir) return a.isDir ? -1 : 1
      let r = 0
      switch (sortKey.value) {
        case 'size':
          r = (a.size || 0) - (b.size || 0)
          break
        case 'mtime':
          r = (a.modTime || 0) - (b.modTime || 0)
          break
        case 'kind':
          r = fileKindLabel(a).localeCompare(fileKindLabel(b), 'zh-CN')
          break
        default:
          r = 0
      }
      if (r === 0) r = String(a.name).localeCompare(String(b.name), undefined, { numeric: true, sensitivity: 'base' })
      return sortAsc.value ? r : -r
    }

    const matches = (entry) => {
      const q = props.filter.trim().toLowerCase()
      return !q || String(entry.name || '').toLowerCase().includes(q)
    }

    const rows = computed(() => {
      const out = []
      const walk = (list, depth) => {
        for (const entry of [...(list || [])].sort(cmp)) {
          const open = entry.isDir && expandedChildren.has(entry.path)
          if (!matches(entry) && !open) continue
          out.push({ entry, depth })
          if (open) walk(expandedChildren.get(entry.path), depth + 1)
        }
      }
      walk(props.entries, 0)
      return out
    })

    const selectedEntries = () => rows.value.filter((r) => selected.has(r.entry.path)).map((r) => r.entry)
    const emitSelection = () => emit('selection-change', selectedEntries())

    watch(
      () => props.entries,
      () => {
        const visible = new Set(rows.value.map((r) => r.entry.path))
        for (const p of [...selected]) if (!visible.has(p)) selected.delete(p)
        emitSelection()
      },
    )

    const isExpanded = (p) => expandedChildren.has(p)

    const expand = async (entry) => {
      if (!entry?.isDir || expanding.has(entry.path)) return
      expanding.add(entry.path)
      try {
        expandedChildren.set(entry.path, (await props.loadChildren(entry.path)) || [])
      } catch {
        expandedChildren.delete(entry.path)
      } finally {
        expanding.delete(entry.path)
      }
    }

    const collapse = (p) => {
      const base = p.replace(/[\\/]+$/, '')
      for (const key of [...expandedChildren.keys()]) {
        if (key === p || key.startsWith(base + '/') || key.startsWith(base + '\\')) {
          expandedChildren.delete(key)
        }
      }
    }

    const toggleExpand = (entry) => {
      if (isExpanded(entry.path)) collapse(entry.path)
      else void expand(entry)
    }

    /** 重新加载已展开子目录（保持展开状态） */
    const reloadExpanded = async () => {
      const keys = [...expandedChildren.keys()]
      await Promise.all(keys.map(async (k) => {
        try {
          expandedChildren.set(k, (await props.loadChildren(k)) || [])
        } catch {
          expandedChildren.delete(k)
        }
      }))
    }

    const resetExpanded = () => {
      expandedChildren.clear()
      selected.clear()
      anchorIndex.value = -1
      emitSelection()
    }

    const toggleSort = (key) => {
      if (sortKey.value === key) sortAsc.value = !sortAsc.value
      else {
        sortKey.value = key
        sortAsc.value = true
      }
    }

    const clearSelection = () => {
      if (!selected.size) return
      selected.clear()
      emitSelection()
    }

    const onRowClick = (e, row, idx) => {
      rootRef.value?.focus({ preventScroll: true })
      const p = row.entry.path
      if (e.shiftKey && anchorIndex.value >= 0) {
        const [a, b] = [Math.min(anchorIndex.value, idx), Math.max(anchorIndex.value, idx)]
        if (!(e.metaKey || e.ctrlKey)) selected.clear()
        for (let i = a; i <= b; i++) selected.add(rows.value[i].entry.path)
      } else if (e.metaKey || e.ctrlKey) {
        if (selected.has(p)) selected.delete(p)
        else selected.add(p)
        anchorIndex.value = idx
      } else {
        selected.clear()
        selected.add(p)
        anchorIndex.value = idx
      }
      emitSelection()
    }

    const onRowDblClick = (row) => emit('open', row.entry)

    const onRowContextMenu = (e, row, idx) => {
      if (!selected.has(row.entry.path)) {
        selected.clear()
        selected.add(row.entry.path)
        anchorIndex.value = idx
        emitSelection()
      }
      emit('context-menu', { event: e, entry: row.entry, selection: selectedEntries() })
    }

    const onBlankContextMenu = (e) => {
      clearSelection()
      emit('context-menu', { event: e, entry: null, selection: [] })
    }

    const moveCursor = (delta, extend) => {
      const list = rows.value
      if (!list.length) return
      let idx = anchorIndex.value
      idx = idx < 0 ? (delta > 0 ? 0 : list.length - 1) : Math.max(0, Math.min(list.length - 1, idx + delta))
      if (!extend) selected.clear()
      selected.add(list[idx].entry.path)
      anchorIndex.value = idx
      emitSelection()
      nextTick(() => {
        rootRef.value?.querySelectorAll('.ftt-row')?.[idx]?.scrollIntoView({ block: 'nearest' })
      })
    }

    const onKeyDown = (e) => {
      if (renamingPath.value) return
      const sel = selectedEntries()
      if (e.key === 'ArrowDown') {
        e.preventDefault()
        moveCursor(1, e.shiftKey)
      } else if (e.key === 'ArrowUp') {
        e.preventDefault()
        moveCursor(-1, e.shiftKey)
      } else if (e.key === 'ArrowRight' && sel.length === 1 && sel[0].isDir) {
        e.preventDefault()
        void expand(sel[0])
      } else if (e.key === 'ArrowLeft' && sel.length === 1 && isExpanded(sel[0].path)) {
        e.preventDefault()
        collapse(sel[0].path)
      } else if (e.key === 'Enter' && sel.length === 1) {
        e.preventDefault()
        if (e.metaKey || e.ctrlKey) emit('open', sel[0])
        else startRename(sel[0])
      } else if ((e.key === 'Delete' || (e.key === 'Backspace' && (e.metaKey || e.ctrlKey))) && sel.length) {
        e.preventDefault()
        emit('delete', sel)
      } else if (e.key === 'F2' && sel.length === 1) {
        e.preventDefault()
        startRename(sel[0])
      } else if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'a') {
        e.preventDefault()
        selected.clear()
        for (const r of rows.value) selected.add(r.entry.path)
        emitSelection()
      }
    }

    const startRename = (entry) => {
      if (!entry) return
      renamingPath.value = entry.path
      renameValue.value = entry.name
      nextTick(() => {
        const el = Array.isArray(renameInputRef.value) ? renameInputRef.value[0] : renameInputRef.value
        if (!el) return
        el.focus()
        const dot = entry.isDir ? -1 : entry.name.lastIndexOf('.')
        el.setSelectionRange(0, dot > 0 ? dot : entry.name.length)
      })
    }

    const commitRename = () => {
      const p = renamingPath.value
      if (!p) return
      renamingPath.value = ''
      const entry = rows.value.find((r) => r.entry.path === p)?.entry
      const name = renameValue.value.trim()
      if (entry && name && name !== entry.name && !/[\\/]/.test(name)) {
        emit('rename', { entry, name })
      }
      rootRef.value?.focus({ preventScroll: true })
    }

    const onRenameKey = (e) => {
      if (e.key === 'Enter') {
        e.preventDefault()
        commitRename()
      } else if (e.key === 'Escape') {
        e.preventDefault()
        renamingPath.value = ''
        rootRef.value?.focus({ preventScroll: true })
      }
    }

    // ---------- 拖拽 ----------
    const onDragStart = (e, row) => {
      if (!selected.has(row.entry.path)) {
        selected.clear()
        selected.add(row.entry.path)
        emitSelection()
      }
      const entries = selectedEntries()
      const payload = {
        pane: props.paneKind,
        sessionId: props.sessionId,
        paths: entries.map((x) => x.path),
        entries: entries.map((x) => ({ path: x.path, name: x.name, isDir: x.isDir })),
      }
      e.dataTransfer.effectAllowed = 'copyMove'
      e.dataTransfer.setData(FILE_DRAG_MIME, JSON.stringify(payload))
      e.dataTransfer.setData('text/plain', payload.paths.join('\n'))
    }

    const onDragEnd = () => {
      dropTargetPath.value = ''
      dropRootActive.value = false
    }

    const hasPayload = (e) => Array.from(e.dataTransfer?.types || []).includes(FILE_DRAG_MIME)

    const readPayload = (e) => {
      try {
        return JSON.parse(e.dataTransfer.getData(FILE_DRAG_MIME) || 'null')
      } catch {
        return null
      }
    }

    const onRowDragOver = (e, row) => {
      if (!hasPayload(e)) return
      e.preventDefault()
      dropRootActive.value = false
      if (row.entry.isDir) {
        dropTargetPath.value = row.entry.path
        e.dataTransfer.dropEffect = 'copy'
      } else {
        dropTargetPath.value = ''
        dropRootActive.value = true
      }
    }

    const onRowDragLeave = (row) => {
      if (dropTargetPath.value === row.entry.path) dropTargetPath.value = ''
    }

    const emitDrop = (e, targetDir) => {
      const payload = readPayload(e)
      dropTargetPath.value = ''
      dropRootActive.value = false
      if (!payload?.paths?.length) return
      if (targetDir && payload.paths.includes(targetDir)) return
      emit('drop-items', { payload, targetDir: targetDir || '', copy: e.altKey })
    }

    const onRowDrop = (e, row) => {
      if (!hasPayload(e)) return
      e.preventDefault()
      emitDrop(e, row.entry.isDir ? row.entry.path : '')
    }

    const onRootDragOver = (e) => {
      if (!hasPayload(e)) return
      e.preventDefault()
      dropRootActive.value = true
      e.dataTransfer.dropEffect = 'copy'
    }

    const onRootDragLeave = (e) => {
      const related = e.relatedTarget
      if (related && rootRef.value?.contains(related)) return
      dropRootActive.value = false
      dropTargetPath.value = ''
    }

    const onRootDrop = (e) => {
      if (!hasPayload(e)) return
      e.preventDefault()
      emitDrop(e, '')
    }

    /** 坐标命中的目录行（系统文件拖入时定位目标目录） */
    const dirAtPoint = (x, y) => {
      const el = document.elementFromPoint(x, y)
      const rowEl = el?.closest?.('.ftt-row')
      if (!rowEl || !rootRef.value?.contains(rowEl)) return ''
      const idx = Array.from(rootRef.value.querySelectorAll('.ftt-row')).indexOf(rowEl)
      const row = rows.value[idx]
      return row?.entry?.isDir ? row.entry.path : ''
    }

    const containsPoint = (x, y) => {
      const el = document.elementFromPoint(x, y)
      return !!(el && rootRef.value?.contains(el))
    }

    const focus = () => rootRef.value?.focus({ preventScroll: true })

    expose({ reloadExpanded, resetExpanded, clearSelection, startRename, dirAtPoint, containsPoint, focus, getSelection: selectedEntries })

    return {
      rootRef,
      columns: COLUMNS,
      sortKey,
      sortAsc,
      rows,
      selected,
      expanding,
      dropTargetPath,
      dropRootActive,
      renamingPath,
      renameValue,
      renameInputRef,
      isExpanded,
      toggleExpand,
      toggleSort,
      clearSelection,
      onRowClick,
      onRowDblClick,
      onRowContextMenu,
      onBlankContextMenu,
      onKeyDown,
      onRenameKey,
      commitRename,
      onDragStart,
      onDragEnd,
      onRowDragOver,
      onRowDragLeave,
      onRowDrop,
      onRootDragOver,
      onRootDragLeave,
      onRootDrop,
      formatFileSize,
      formatFileTime,
      fileKindLabel,
    }
  },
}
</script>

<style scoped>
.ftt {
  display: flex;
  flex-direction: column;
  flex: 1;
  min-height: 0;
  outline: none;
  font-size: 12.5px;
  color: var(--app-text);
  user-select: none;
  --ftt-cols: minmax(160px, 1fr) 84px 136px 108px;
}

.ftt.is-drop-root {
  box-shadow: inset 0 0 0 2px color-mix(in oklch, var(--app-accent-color) 55%, transparent);
  border-radius: var(--app-radius-md, 8px);
}

.ftt-head {
  display: grid;
  grid-template-columns: var(--ftt-cols);
  flex-shrink: 0;
  border-bottom: 1px solid color-mix(in oklch, var(--app-border) 80%, transparent);
}

.ftt-th {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  padding: 5px 8px;
  border: none;
  background: transparent;
  color: var(--app-text-muted);
  font-size: 11.5px;
  font-weight: 600;
  text-align: left;
  cursor: pointer;
  white-space: nowrap;
}

.ftt-th + .ftt-th {
  border-left: 1px solid color-mix(in oklch, var(--app-border) 60%, transparent);
}

.ftt-th.sorted {
  color: var(--app-text);
}

.ftt-th.col-size {
  justify-content: flex-end;
}

.ftt-sort {
  font-size: 11px;
}

.ftt-body {
  flex: 1;
  min-height: 0;
  overflow: auto;
  padding-bottom: 24px;
}

.ftt-empty {
  padding: 28px 12px;
  text-align: center;
  color: var(--app-text-muted);
  font-size: 12px;
}

.ftt-row {
  display: grid;
  grid-template-columns: var(--ftt-cols);
  align-items: center;
  height: 26px;
  margin: 0 4px;
  border-radius: var(--app-radius-sm, 6px);
  cursor: default;
  transition: background-color 0.12s ease;
}

.ftt-row.odd {
  background: color-mix(in oklch, var(--app-text) 2.5%, transparent);
}

.ftt-row:hover {
  background: var(--app-accent-bg);
}

.ftt-row.selected {
  background: color-mix(in oklch, var(--app-accent-color) 22%, transparent);
}

.ftt:focus .ftt-row.selected {
  background: var(--app-accent-color);
  color: #fff;
}

.ftt:focus .ftt-row.selected .ftt-td,
.ftt:focus .ftt-row.selected .ftt-icon {
  color: #fff;
}

.ftt-row.drop-target {
  box-shadow: inset 0 0 0 2px var(--app-accent-color);
  background: color-mix(in oklch, var(--app-accent-color) 14%, transparent);
}

.ftt-td {
  min-width: 0;
  padding: 0 8px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--app-text-secondary);
  font-variant-numeric: tabular-nums;
}

.ftt-td.col-name {
  display: flex;
  align-items: center;
  gap: 4px;
  color: var(--app-text);
}

.ftt-td.col-size {
  text-align: right;
}

.ftt-caret,
.ftt-caret-gap {
  flex: 0 0 16px;
  width: 16px;
  height: 16px;
}

.ftt-caret {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  padding: 0;
  border: none;
  background: transparent;
  color: var(--app-text-muted);
  cursor: pointer;
  transition: transform 0.12s ease;
}

.ftt-caret.open {
  transform: rotate(90deg);
}

.ftt-icon {
  flex-shrink: 0;
  font-size: 15px;
  color: var(--app-text-muted);
}

.ftt-icon.dir {
  color: var(--app-accent-color);
}

.ftt-name {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
}

.ftt-rename {
  flex: 1;
  min-width: 0;
  height: 20px;
  padding: 0 4px;
  border: 1px solid var(--app-accent-color);
  border-radius: 4px;
  background: var(--app-panel-bg);
  color: var(--app-text);
  font: inherit;
  outline: none;
}
</style>
