<template>
  <div class="fmt">
    <LocalFilePane
      ref="localRef"
      v-model:dir="localDir"
      :filter="focusedPane === 'local' ? filter : ''"
      :focused="focusedPane === 'local'"
      :remote-connected="!!session"
      :active="active"
      @focus="focusedPane = 'local'"
      @selection-change="(l) => onSelection('local', l)"
      @download="onDownloadRequest"
      @upload="(paths) => startUploads(paths, remoteRef?.currentDir())"
      @edit="(e) => openEditor('local', e)"
    />
    <RemoteFilePane
      v-if="session"
      ref="remoteRef"
      :key="session.sessionId"
      v-model:dir="remoteDir"
      :session="session"
      :filter="focusedPane === 'remote' ? filter : ''"
      :focused="focusedPane === 'remote'"
      :active="active"
      @focus="focusedPane = 'remote'"
      @selection-change="(l) => onSelection('remote', l)"
      @eject="disconnect"
      @upload="({ paths, targetDir }) => startUploads(paths, targetDir)"
      @download="({ paths }) => startDownloads(paths, localRef?.currentDir())"
      @open-file="openRemoteByPolicy"
      @edit="(e) => openEditor('remote', e)"
      @open-with="showOpenerDialog"
      @open-default="openRemoteSystemDefault"
    />
    <RemoteConnectPane
      v-else
      :machines="machines"
      :focused="focusedPane === 'remote'"
      :connecting-key="connectingKey"
      @focus="focusedPane = 'remote'"
      @connect="onConnectRequest"
    />
    <FileInspectorDrawer
      v-if="showInspector"
      :entries="inspectorEntries"
      :pane-kind="focusedPane"
      :session-id="session?.sessionId || ''"
      :can-chmod="!!session?.canChmod"
      @close="$emit('toggle-inspector', false)"
      @changed="remoteRef?.reload()"
    />

    <SftpConflictDialog
      :visible="conflict.visible"
      :item="conflict.item"
      :apply-to-all-count="conflict.count"
      :format-size="formatFileSize"
      :direction="conflict.direction"
      :allow-mirror="false"
      @resolve="onConflictResolve"
    />

    <SftpFileOpenerDialog
      v-model:visible="opener.visible"
      :file-name="opener.entry?.name || ''"
      @select="onOpenerSelect"
    />

    <el-dialog
      v-model="editor.visible"
      :title="editor.title"
      width="80vw"
      top="6vh"
      append-to-body
      destroy-on-close
      class="sftp-editor-dialog"
    >
      <SftpMonacoEditor v-if="editor.visible" v-model="editor.content" :path="editor.path" />
      <template #footer>
        <div class="dialog-footer icon-actions">
          <el-tooltip content="取消" placement="top">
            <el-button circle @click="editor.visible = false">
              <el-icon><Close /></el-icon>
            </el-button>
          </el-tooltip>
          <el-tooltip content="保存" placement="top">
            <el-button type="primary" circle :loading="editor.saving" @click="saveEditor">
              <el-icon v-if="!editor.saving"><Check /></el-icon>
            </el-button>
          </el-tooltip>
        </div>
      </template>
    </el-dialog>

    <el-dialog v-model="sync.visible" title="文件夹同步" width="480px" append-to-body>
      <el-form label-width="80px" size="small">
        <el-form-item label="本地目录">
          <el-input v-model="sync.localDir" />
        </el-form-item>
        <el-form-item label="远端目录">
          <el-input v-model="sync.remoteDir" />
        </el-form-item>
        <el-form-item label="方向">
          <el-radio-group v-model="sync.direction">
            <el-radio-button value="upload">本地 → 远端</el-radio-button>
            <el-radio-button value="download">远端 → 本地</el-radio-button>
            <el-radio-button value="both">双向</el-radio-button>
          </el-radio-group>
        </el-form-item>
        <p class="fmt-hint">递归同步子目录，按大小与修改时间跳过未变更文件；进度在传输中心查看。</p>
      </el-form>
      <template #footer>
        <div class="dialog-footer icon-actions">
          <el-tooltip content="取消" placement="top">
            <el-button circle @click="sync.visible = false">
              <el-icon><Close /></el-icon>
            </el-button>
          </el-tooltip>
          <el-tooltip content="开始同步" placement="top">
            <el-button type="primary" circle :loading="sync.starting" @click="startSync">
              <el-icon v-if="!sync.starting"><Check /></el-icon>
            </el-button>
          </el-tooltip>
        </div>
      </template>
    </el-dialog>

    <HostKeyTrustDialog
      v-if="hostKey.visible"
      v-model="hostKey.visible"
      :host-key-info="hostKey.info"
      @trusted="onHostKeyTrusted"
    />
  </div>
</template>

<script>
import { computed, defineAsyncComponent, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { Check, Close } from '@element-plus/icons-vue'
import * as App from '../../../wailsjs/go/app/App'
import { EventsOn } from '../../../wailsjs/runtime/runtime'
import LocalFilePane from './LocalFilePane.vue'
import RemoteFilePane from './RemoteFilePane.vue'
import RemoteConnectPane from './RemoteConnectPane.vue'
import FileInspectorDrawer from './FileInspectorDrawer.vue'
import SftpConflictDialog from '../shell/SftpConflictDialog.vue'
import SftpFileOpenerDialog from '../shell/SftpFileOpenerDialog.vue'
import HostKeyTrustDialog from '../shell/HostKeyTrustDialog.vue'
import { parseHostKeyError } from '../../utils/hostKey'
import { getFileExtension, getOpenerForFile } from '../../utils/sftpFileOpen'
import { formatFileSize, localBasename, remoteBasename } from '../../utils/fileManager'

const SftpMonacoEditor = defineAsyncComponent(() => import('../shell/SftpMonacoEditor.vue'))

export default {
  name: 'FileManagerTab',
  components: {
    LocalFilePane, RemoteFilePane, RemoteConnectPane, FileInspectorDrawer,
    SftpConflictDialog, SftpFileOpenerDialog, SftpMonacoEditor, HostKeyTrustDialog, Check, Close,
  },
  props: {
    active: { type: Boolean, default: false },
    machines: { type: Array, default: () => [] },
    filter: { type: String, default: '' },
    showInspector: { type: Boolean, default: false },
  },
  emits: ['session-change', 'toggle-inspector'],
  setup(props, { emit, expose }) {
    const localRef = ref(null)
    const remoteRef = ref(null)
    const localDir = ref('')
    const remoteDir = ref('')
    const session = ref(null)
    const focusedPane = ref('local')
    const connectingKey = ref('')
    const selections = reactive({ local: [], remote: [] })
    const conflict = reactive({ visible: false, item: null, count: 1, direction: 'upload' })
    const opener = reactive({ visible: false, entry: null })
    const editor = reactive({ visible: false, title: '', path: '', content: '', pane: 'local', saving: false })
    const sync = reactive({ visible: false, localDir: '', remoteDir: '', direction: 'upload', starting: false })
    const hostKey = reactive({ visible: false, info: null, retry: null })
    const openConfig = reactive({ sftpDefaultOpener: 'ask', sftpDefaultSystemApp: null, sftpAutoSync: true, sftpFileAssociations: {} })

    const sid = () => session.value?.sessionId || ''
    const inspectorEntries = computed(() => selections[focusedPane.value] || [])

    const onSelection = (pane, list) => {
      selections[pane] = list
    }

    // ---------- 连接 ----------
    const doConnect = async (key, spec, server) => {
      connectingKey.value = key
      try {
        const st = await App.ConnectFileSession(spec)
        session.value = st
        remoteDir.value = ''
        focusedPane.value = 'remote'
        const lp = st.localPath || server?.localPath
        if (lp) localDir.value = lp
        emit('session-change', st)
        return true
      } catch (e) {
        const info = parseHostKeyError(e)
        if (info) {
          hostKey.info = info
          hostKey.retry = () => doConnect(key, spec, server)
          hostKey.visible = true
          return false
        }
        ElMessage.error(`连接失败: ${e?.message || e}`)
        return false
      } finally {
        connectingKey.value = ''
      }
    }

    const onConnectRequest = ({ key, spec, server }) => {
      void doConnect(key, spec, server)
    }

    const onHostKeyTrusted = () => {
      const retry = hostKey.retry
      hostKey.retry = null
      hostKey.visible = false
      if (retry) void retry()
    }

    const disconnect = async () => {
      const id = sid()
      if (!id) return
      session.value = null
      selections.remote = []
      emit('session-change', null)
      try {
        await App.DisconnectFileSession(id)
      } catch {
        // 会话已失效时忽略
      }
    }

    // ---------- 冲突 ----------
    let conflictResolver = null
    const askConflict = (item, count, direction) => new Promise((resolve) => {
      conflict.item = item
      conflict.count = Math.max(1, count)
      conflict.direction = direction
      conflict.visible = true
      conflictResolver = resolve
    })

    const onConflictResolve = ({ action, applyToAll }) => {
      conflict.visible = false
      conflict.item = null
      const fn = conflictResolver
      conflictResolver = null
      fn?.({ action: action || 'skip', applyToAll: !!applyToAll })
    }

    const typeKeyOf = (c) => `${c.localIsDir ? 'dir' : 'file'}:${c.isDir ? 'dir' : 'file'}`

    /** 先批量检测冲突，再逐个询问（同类冲突可「对后续同样处理」） */
    const runTransfers = async ({ items, direction, check, start }) => {
      const checked = []
      for (const it of items) {
        let c = null
        try {
          c = await check(it)
        } catch {
          c = null
        }
        checked.push({ it, c, typeKey: c ? typeKeyOf(c) : '' })
      }
      const remembered = {}
      let started = 0
      for (let i = 0; i < checked.length; i++) {
        const { it, c, typeKey } = checked[i]
        let action = 'replace'
        if (c) {
          if (remembered[typeKey]) action = remembered[typeKey]
          else {
            const left = checked.slice(i).filter((x) => x.typeKey === typeKey).length
            const d = await askConflict({ ...c, fileName: c.fileName || it.name }, left, direction)
            action = d.action
            if (d.applyToAll) remembered[typeKey] = action
          }
        }
        if (action === 'skip') continue
        if (direction === 'download' && action === 'merge') action = 'replace'
        try {
          await start(it, action)
          started++
        } catch (e) {
          ElMessage.error(`${direction === 'upload' ? '上传' : '下载'} ${it.name} 失败: ${e?.message || e}`)
        }
      }
      if (started) ElMessage.success(`已开始${direction === 'upload' ? '上传' : '下载'} ${started} 项`)
    }

    const startUploads = async (paths, targetDir) => {
      const id = sid()
      const dir = targetDir || remoteRef.value?.currentDir()
      if (!id || !dir) {
        ElMessage.warning('请先连接远端服务器')
        return
      }
      const items = (paths || []).filter(Boolean).map((p) => ({ path: p, name: localBasename(p) }))
      if (!items.length) return
      await runTransfers({
        items,
        direction: 'upload',
        check: (it) => App.CheckFileUploadConflict(id, it.path, dir),
        start: (it, action) => App.StartFileUpload(id, it.path, dir, action),
      })
    }

    const startDownloads = async (paths, targetDir) => {
      const id = sid()
      const dir = targetDir || localRef.value?.currentDir()
      if (!id || !dir) return
      const items = (paths || []).filter(Boolean).map((p) => ({ path: p, name: remoteBasename(p) }))
      if (!items.length) return
      await runTransfers({
        items,
        direction: 'download',
        check: (it) => App.CheckFileDownloadConflict(id, it.path, dir),
        start: (it, action) => App.StartFileDownload(id, it.path, dir, action),
      })
    }

    const onDownloadRequest = ({ paths, targetDir }) => {
      void startDownloads(paths, targetDir)
    }

    // ---------- 打开 / 编辑 ----------
    const applyOpenConfig = (cfg) => {
      if (!cfg || typeof cfg !== 'object') return
      if (cfg.sftpDefaultOpener !== undefined) openConfig.sftpDefaultOpener = cfg.sftpDefaultOpener || 'ask'
      if (cfg.sftpDefaultSystemApp !== undefined) openConfig.sftpDefaultSystemApp = cfg.sftpDefaultSystemApp || null
      if (cfg.sftpAutoSync !== undefined) openConfig.sftpAutoSync = cfg.sftpAutoSync !== false
      if (cfg.sftpFileAssociations !== undefined) openConfig.sftpFileAssociations = cfg.sftpFileAssociations || {}
    }

    const openEditor = async (pane, entry) => {
      if (!entry?.path || entry.isDir) return
      try {
        editor.content = pane === 'remote'
          ? await App.ReadFileRemoteText(sid(), entry.path)
          : await App.ReadLocalTextFile(entry.path)
        editor.pane = pane
        editor.path = entry.path
        editor.title = `编辑 — ${entry.name}`
        editor.visible = true
      } catch (e) {
        ElMessage.error(`读取文件失败: ${e?.message || e}`)
      }
    }

    const saveEditor = async () => {
      editor.saving = true
      try {
        if (editor.pane === 'remote') await App.SaveFileRemoteText(sid(), editor.path, editor.content)
        else await App.SaveLocalTextFile(editor.path, editor.content)
        ElMessage.success('已保存')
        editor.visible = false
        if (editor.pane === 'remote') remoteRef.value?.reload()
        else localRef.value?.reload()
      } catch (e) {
        ElMessage.error(`保存失败: ${e?.message || e}`)
      } finally {
        editor.saving = false
      }
    }

    const openRemoteWithApp = async (entry, appPath) => {
      try {
        await App.OpenFileRemoteWithApp(sid(), entry.path, appPath, !!openConfig.sftpAutoSync)
      } catch (e) {
        ElMessage.error(`打开失败: ${e?.message || e}`)
      }
    }

    const openRemoteSystemDefault = async (entry) => {
      if (!entry?.path) return
      try {
        await App.OpenFileRemoteSystemDefault(sid(), entry.path, !!openConfig.sftpAutoSync)
      } catch (e) {
        ElMessage.error(`打开失败: ${e?.message || e}`)
      }
    }

    const showOpenerDialog = (entry) => {
      opener.entry = entry
      opener.visible = true
    }

    const openRemoteByPolicy = async (entry) => {
      if (!entry?.path || entry.isDir) return
      const o = getOpenerForFile(openConfig, entry.name)
      if (o?.openerType === 'builtin-editor') return openEditor('remote', entry)
      if (o?.openerType === 'system-app' && o.systemApp?.path) return openRemoteWithApp(entry, o.systemApp.path)
      showOpenerDialog(entry)
      return undefined
    }

    const onOpenerSelect = async (payload) => {
      const entry = opener.entry
      opener.entry = null
      if (!entry || !payload?.openerType) return
      if (payload.remember) {
        const ext = getFileExtension(entry.name)
        try {
          await App.UpsertSftpFileAssociation(ext, { openerType: payload.openerType, systemApp: payload.systemApp || undefined })
          openConfig.sftpFileAssociations = {
            ...(openConfig.sftpFileAssociations || {}),
            [ext]: { openerType: payload.openerType, systemApp: payload.systemApp || undefined },
          }
        } catch (e) {
          ElMessage.error(`保存文件关联失败: ${e?.message || e}`)
        }
      }
      if (payload.openerType === 'builtin-editor') await openEditor('remote', entry)
      else if (payload.openerType === 'system-app' && payload.systemApp?.path) await openRemoteWithApp(entry, payload.systemApp.path)
    }

    // ---------- 文件夹同步 ----------
    const openSync = () => {
      if (!sid()) {
        ElMessage.warning('请先连接远端服务器')
        return
      }
      sync.localDir = localRef.value?.currentDir() || ''
      sync.remoteDir = remoteRef.value?.currentDir() || ''
      sync.direction = 'upload'
      sync.visible = true
    }

    const startSync = async () => {
      if (!sync.localDir.trim() || !sync.remoteDir.trim()) {
        ElMessage.warning('请填写本地与远端目录')
        return
      }
      sync.starting = true
      try {
        await App.StartFileFolderSync(sid(), sync.localDir.trim(), sync.remoteDir.trim(), sync.direction)
        ElMessage.success('已开始同步')
        sync.visible = false
      } catch (e) {
        ElMessage.error(`同步失败: ${e?.message || e}`)
      } finally {
        sync.starting = false
      }
    }

    // ---------- 传输完成后刷新 ----------
    let reloadTimer = null
    const pendingReload = { local: false, remote: false }
    const scheduleReload = (pane) => {
      pendingReload[pane] = true
      clearTimeout(reloadTimer)
      reloadTimer = setTimeout(() => {
        if (pendingReload.local) localRef.value?.reload()
        if (pendingReload.remote) remoteRef.value?.reload()
        pendingReload.local = false
        pendingReload.remote = false
      }, 400)
    }

    let offTransfer = null
    let offSettings = null
    onMounted(async () => {
      try {
        applyOpenConfig(await App.GetGlobalConfig())
      } catch {
        // 使用默认打开策略
      }
      offSettings = EventsOn('system-settings:changed', applyOpenConfig)
      offTransfer = EventsOn('shell:transfer', (rec) => {
        if (!rec || rec.status !== 'done' || !sid() || rec.machineName !== sid()) return
        if (rec.direction === 'download') scheduleReload('local')
        else if (rec.direction === 'upload') scheduleReload('remote')
        else {
          scheduleReload('local')
          scheduleReload('remote')
        }
      })
    })

    onBeforeUnmount(() => {
      clearTimeout(reloadTimer)
      offTransfer?.()
      offSettings?.()
      void disconnect()
    })

    expose({
      connect: (spec, key = 'external') => doConnect(key, spec),
      disconnect,
      openSync,
      isConnected: () => !!session.value,
    })

    return {
      localRef,
      remoteRef,
      localDir,
      remoteDir,
      session,
      focusedPane,
      connectingKey,
      inspectorEntries,
      conflict,
      opener,
      editor,
      sync,
      hostKey,
      onSelection,
      onConnectRequest,
      onHostKeyTrusted,
      disconnect,
      onConflictResolve,
      startUploads,
      startDownloads,
      onDownloadRequest,
      openEditor,
      saveEditor,
      openRemoteSystemDefault,
      showOpenerDialog,
      openRemoteByPolicy,
      onOpenerSelect,
      startSync,
      formatFileSize,
    }
  },
}
</script>

<style scoped>
.fmt {
  display: flex;
  flex: 1;
  gap: 8px;
  min-height: 0;
  padding: 8px;
}

.fmt-hint {
  margin: 0;
  font-size: 12px;
  color: var(--app-text-muted);
}
</style>
