<template>
  <section class="fm-pane rcp" :class="{ focused }" @mousedown="$emit('focus')">
    <header class="fm-pane-bar rcp-bar">
      <div class="rcp-seg">
        <button type="button" class="rcp-seg-btn" :class="{ active: tab === 'servers' }" @click="tab = 'servers'">
          服务器
        </button>
        <button type="button" class="rcp-seg-btn" :class="{ active: tab === 'quick' }" @click="tab = 'quick'">
          快速连接
        </button>
      </div>
      <div class="fm-bar-spacer" />
      <div v-if="tab === 'servers'" class="icon-actions icon-actions--sm">
        <el-tooltip content="添加服务器" placement="bottom">
          <el-button size="small" text @click="openEdit('')">
            <el-icon><Plus /></el-icon>
          </el-button>
        </el-tooltip>
        <el-tooltip content="刷新" placement="bottom">
          <el-button size="small" text :loading="loading" @click="loadServers">
            <el-icon v-if="!loading"><RefreshRight /></el-icon>
          </el-button>
        </el-tooltip>
      </div>
    </header>

    <div v-if="tab === 'servers'" class="rcp-body">
      <div class="rcp-search">
        <el-input v-model="keyword" size="small" placeholder="搜索服务器" clearable :prefix-icon="Search" />
      </div>
      <div class="rcp-scroll">
        <div class="app-section-label rcp-group-label">文件服务器</div>
        <div v-if="!filteredServers.length" class="rcp-empty">
          {{ servers.length ? '没有匹配的服务器' : '还没有保存的文件服务器' }}
          <el-button v-if="!servers.length" size="small" text type="primary" @click="openEdit('')">添加</el-button>
        </div>
        <div
          v-for="s in filteredServers"
          :key="s.id"
          class="rcp-item"
          :class="{ busy: connectingKey === 'srv:' + s.id }"
          @dblclick="connectServer(s)"
          @contextmenu.prevent="openItemMenu($event, s)"
        >
          <span class="rcp-proto" :class="s.protocol">{{ protoLabel(s) }}</span>
          <div class="rcp-main">
            <div class="rcp-name">{{ s.name || s.host }}</div>
            <div class="rcp-addr">{{ addrLabel(s) }}</div>
          </div>
          <div class="rcp-actions icon-actions icon-actions--sm">
            <el-tooltip content="连接" placement="top">
              <el-button size="small" text :loading="connectingKey === 'srv:' + s.id" @click="connectServer(s)">
                <el-icon v-if="connectingKey !== 'srv:' + s.id"><Connection /></el-icon>
              </el-button>
            </el-tooltip>
            <el-tooltip content="编辑" placement="top">
              <el-button size="small" text @click="openEdit(s.id)">
                <el-icon><Edit /></el-icon>
              </el-button>
            </el-tooltip>
            <el-tooltip content="删除" placement="top">
              <el-button size="small" text @click="removeServer(s)">
                <el-icon><Delete /></el-icon>
              </el-button>
            </el-tooltip>
          </div>
        </div>

        <template v-if="filteredMachines.length">
          <div class="app-section-label rcp-group-label">SSH 主机（仅 SFTP）</div>
          <div
            v-for="m in filteredMachines"
            :key="m.id || m.name"
            class="rcp-item"
            :class="{ busy: connectingKey === 'm:' + m.name }"
            @dblclick="connectMachine(m)"
          >
            <span class="rcp-proto sftp">SSH</span>
            <div class="rcp-main">
              <div class="rcp-name">{{ m.name }}</div>
              <div class="rcp-addr">{{ machineAddr(m) }}</div>
            </div>
            <div class="rcp-actions icon-actions icon-actions--sm">
              <el-tooltip content="用 SFTP 连接" placement="top">
                <el-button size="small" text :loading="connectingKey === 'm:' + m.name" @click="connectMachine(m)">
                  <el-icon v-if="connectingKey !== 'm:' + m.name"><Connection /></el-icon>
                </el-button>
              </el-tooltip>
            </div>
          </div>
        </template>
      </div>
    </div>

    <div v-else class="rcp-body">
      <div class="rcp-scroll rcp-quick">
        <el-form label-width="80px" size="small" @submit.prevent="connectQuick">
          <el-form-item label="协议">
            <el-radio-group v-model="quick.protocol" @change="onQuickProtocol">
              <el-radio-button value="sftp">SFTP</el-radio-button>
              <el-radio-button value="ftp">FTP</el-radio-button>
            </el-radio-group>
          </el-form-item>
          <el-form-item label="地址">
            <div class="rcp-row">
              <el-input v-model="quick.host" placeholder="example.com 或 IP" @keyup.enter="connectQuick" />
              <el-input-number v-model="quick.port" :min="1" :max="65535" controls-position="right" class="rcp-port" />
            </div>
          </el-form-item>
          <el-form-item v-if="quick.protocol === 'ftp'" label="加密">
            <el-select v-model="quick.ftpTlsMode" @change="onQuickTls">
              <el-option label="不加密（FTP）" value="none" />
              <el-option label="显式 TLS（FTPES）" value="explicit" />
              <el-option label="隐式 TLS（FTPS，990）" value="implicit" />
            </el-select>
          </el-form-item>
          <el-form-item v-if="quick.protocol === 'ftp' && quick.ftpTlsMode !== 'none'" label=" ">
            <el-checkbox v-model="quick.ftpSkipTlsVerify">跳过证书校验</el-checkbox>
          </el-form-item>
          <el-form-item label="用户名">
            <el-input v-model="quick.user" :placeholder="quick.protocol === 'ftp' ? '留空为匿名登录' : 'root'" />
          </el-form-item>
          <el-form-item label="密码">
            <el-input v-model="quick.password" type="password" show-password @keyup.enter="connectQuick" />
          </el-form-item>
          <template v-if="quick.protocol === 'sftp'">
            <el-form-item label="私钥">
              <div class="rcp-row">
                <el-input v-model="quick.keyFile" placeholder="可选" clearable />
                <el-tooltip content="选择私钥文件" placement="top">
                  <el-button circle size="small" @click="pickKey">
                    <el-icon><FolderOpened /></el-icon>
                  </el-button>
                </el-tooltip>
              </div>
            </el-form-item>
            <el-form-item v-if="quick.keyFile" label="私钥口令">
              <el-input v-model="quick.keyPassphrase" type="password" show-password />
            </el-form-item>
          </template>
          <el-form-item label="远端路径">
            <el-input v-model="quick.remotePath" placeholder="留空为登录目录" />
          </el-form-item>
          <el-form-item label="编码">
            <el-select v-model="quick.encoding">
              <el-option label="自动" value="auto" />
              <el-option label="UTF-8" value="utf-8" />
              <el-option label="GB18030 / GBK" value="gb18030" />
            </el-select>
          </el-form-item>
          <el-form-item label=" ">
            <el-checkbox v-model="quick.save">添加到服务器</el-checkbox>
          </el-form-item>
          <el-form-item v-if="quick.save" label="名称">
            <el-input v-model="quick.name" placeholder="留空则使用主机地址" />
          </el-form-item>
        </el-form>
      </div>
      <div class="rcp-quick-actions icon-actions">
        <el-tooltip content="连接" placement="top">
          <el-button type="primary" circle :loading="connectingKey === 'quick'" @click="connectQuick">
            <el-icon v-if="connectingKey !== 'quick'"><Right /></el-icon>
          </el-button>
        </el-tooltip>
      </div>
    </div>

    <FileServerEditDialog v-model="edit.visible" :server-id="edit.id" @saved="loadServers" />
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
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import {
  Connection, Delete, Edit, FolderOpened, Plus, RefreshRight, Right, Search,
} from '@element-plus/icons-vue'
import * as App from '../../../wailsjs/go/app/App'
import { EventsOn } from '../../../wailsjs/runtime/runtime'
import FileServerEditDialog from './FileServerEditDialog.vue'
import FileContextMenu from './FileContextMenu.vue'

const defaultPort = (protocol, tls) => {
  if (protocol === 'ftp') return tls === 'implicit' ? 990 : 21
  return 22
}

export default {
  name: 'RemoteConnectPane',
  components: {
    FileServerEditDialog, FileContextMenu, Connection, Delete, Edit, FolderOpened, Plus, RefreshRight, Right,
  },
  props: {
    machines: { type: Array, default: () => [] },
    focused: { type: Boolean, default: false },
    /** 正在连接的条目 key：srv:<id> | m:<name> | quick */
    connectingKey: { type: String, default: '' },
  },
  emits: ['focus', 'connect'],
  setup(props, { emit }) {
    const tab = ref('servers')
    const servers = ref([])
    const loading = ref(false)
    const keyword = ref('')
    const edit = reactive({ visible: false, id: '' })
    const menu = reactive({ visible: false, x: 0, y: 0, server: null })
    const quick = reactive({
      protocol: 'sftp',
      host: '',
      port: 22,
      user: '',
      password: '',
      keyFile: '',
      keyPassphrase: '',
      remotePath: '',
      encoding: 'auto',
      ftpTlsMode: 'none',
      ftpSkipTlsVerify: false,
      save: false,
      name: '',
    })

    const match = (...fields) => {
      const q = keyword.value.trim().toLowerCase()
      return !q || fields.some((f) => String(f || '').toLowerCase().includes(q))
    }

    const filteredServers = computed(() => servers.value.filter((s) => match(s.name, s.host, s.user, s.notes)))
    const filteredMachines = computed(() =>
      (props.machines || []).filter((m) => match(m.name, m.host || m.list_host, m.group)),
    )

    const protoLabel = (s) => {
      if (s.protocol !== 'ftp') return 'SFTP'
      return s.ftpTlsMode && s.ftpTlsMode !== 'none' ? 'FTPS' : 'FTP'
    }
    const addrLabel = (s) => {
      const host = `${s.host || ''}${s.port ? ':' + s.port : ''}`
      return s.user ? `${s.user}@${host}` : host
    }
    const machineAddr = (m) => {
      const host = m.host || m.list_host || ''
      const user = m.user || m.list_user || ''
      const port = m.port || m.list_port
      const h = port && port !== 22 ? `${host}:${port}` : host
      return user ? `${user}@${h}` : h
    }

    const loadServers = async () => {
      loading.value = true
      try {
        servers.value = (await App.GetFileServers()) || []
      } catch (e) {
        ElMessage.error(`读取文件服务器失败: ${e?.message || e}`)
      } finally {
        loading.value = false
      }
    }

    const openEdit = (id) => {
      edit.id = id || ''
      edit.visible = true
    }

    const removeServer = async (s) => {
      try {
        await ElMessageBox.confirm(`确定删除服务器「${s.name || s.host}」？`, '删除', {
          type: 'warning',
          confirmButtonText: '删除',
          cancelButtonText: '取消',
          confirmButtonClass: 'el-button--danger',
        })
      } catch {
        return
      }
      try {
        await App.DeleteFileServer(s.id)
        await loadServers()
      } catch (e) {
        ElMessage.error(`删除失败: ${e?.message || e}`)
      }
    }

    const connectServer = (s) => {
      if (props.connectingKey) return
      emit('connect', { key: `srv:${s.id}`, spec: { serverId: s.id }, server: s })
    }

    const connectMachine = (m) => {
      if (props.connectingKey) return
      emit('connect', { key: `m:${m.name}`, spec: { machineName: m.name } })
    }

    const onQuickProtocol = (p) => {
      if ([22, 21, 990].includes(quick.port)) quick.port = defaultPort(p, quick.ftpTlsMode)
    }

    const onQuickTls = (t) => {
      if ([21, 990].includes(quick.port)) quick.port = defaultPort('ftp', t)
    }

    const pickKey = async () => {
      try {
        const p = await App.SelectKeyFile()
        if (p) quick.keyFile = p
      } catch (e) {
        ElMessage.error(`选择私钥失败: ${e?.message || e}`)
      }
    }

    const connectQuick = async () => {
      if (props.connectingKey) return
      const host = quick.host.trim()
      if (!host) {
        ElMessage.warning('请填写服务器地址')
        return
      }
      if (quick.protocol === 'sftp' && !quick.user.trim()) {
        ElMessage.warning('SFTP 需要填写用户名')
        return
      }
      const spec = {
        protocol: quick.protocol,
        host,
        port: Number(quick.port) || 0,
        user: quick.user.trim(),
        password: quick.password,
        keyFile: quick.protocol === 'sftp' ? quick.keyFile.trim() : '',
        keyPassphrase: quick.protocol === 'sftp' ? quick.keyPassphrase : '',
        remotePath: quick.remotePath.trim(),
        encoding: quick.encoding,
        ftpTlsMode: quick.protocol === 'ftp' ? quick.ftpTlsMode : '',
        ftpSkipTlsVerify: quick.protocol === 'ftp' && quick.ftpSkipTlsVerify,
      }
      if (quick.save) {
        try {
          const saved = await App.SaveFileServer({
            id: '',
            name: quick.name.trim(),
            protocol: spec.protocol,
            host: spec.host,
            port: spec.port,
            user: spec.user,
            password: spec.password,
            keyFile: spec.keyFile,
            keyPassphrase: spec.keyPassphrase,
            remotePath: spec.remotePath,
            encoding: spec.encoding,
            ftpTlsMode: spec.ftpTlsMode,
            ftpSkipTlsVerify: spec.ftpSkipTlsVerify,
          })
          quick.save = false
          await loadServers()
          emit('connect', { key: 'quick', spec: { serverId: saved.id }, server: saved })
          return
        } catch (e) {
          ElMessage.error(`保存服务器失败: ${e?.message || e}`)
          return
        }
      }
      emit('connect', { key: 'quick', spec })
    }

    const menuItems = computed(() => [
      { key: 'connect', label: '连接' },
      { key: 'edit', label: '编辑' },
      { key: 'd1', divider: true },
      { key: 'delete', label: '删除', danger: true },
    ])

    const openItemMenu = (e, s) => {
      menu.server = s
      menu.x = e.clientX
      menu.y = e.clientY
      menu.visible = true
    }

    const onMenuSelect = (key) => {
      const s = menu.server
      if (!s) return
      if (key === 'connect') connectServer(s)
      else if (key === 'edit') openEdit(s.id)
      else if (key === 'delete') void removeServer(s)
    }

    let offChanged = null
    onMounted(() => {
      void loadServers()
      offChanged = EventsOn('file-servers:changed', () => { void loadServers() })
    })
    onBeforeUnmount(() => offChanged?.())

    return {
      tab,
      servers,
      loading,
      keyword,
      edit,
      menu,
      menuItems,
      quick,
      filteredServers,
      filteredMachines,
      protoLabel,
      addrLabel,
      machineAddr,
      loadServers,
      openEdit,
      removeServer,
      connectServer,
      connectMachine,
      onQuickProtocol,
      onQuickTls,
      pickKey,
      connectQuick,
      openItemMenu,
      onMenuSelect,
      Search,
    }
  },
}
</script>

<style src="./filePane.css"></style>

<style scoped>
.rcp-seg {
  display: inline-flex;
  padding: 2px;
  border-radius: var(--app-radius-md, 8px);
  background: color-mix(in oklch, var(--app-text) 6%, transparent);
}

.rcp-seg-btn {
  height: 24px;
  padding: 0 12px;
  border: none;
  border-radius: var(--app-radius-sm, 6px);
  background: transparent;
  color: var(--app-text-secondary);
  font: inherit;
  font-size: 12.5px;
  cursor: pointer;
  transition: background-color 0.12s ease, color 0.12s ease;
}

.rcp-seg-btn.active {
  background: var(--app-card-bg, var(--app-panel-bg));
  color: var(--app-text);
  font-weight: 600;
  box-shadow: 0 1px 2px color-mix(in oklch, var(--app-text) 12%, transparent);
}

.rcp-body {
  display: flex;
  flex-direction: column;
  flex: 1;
  min-height: 0;
}

.rcp-search {
  padding: 8px 10px 4px;
}

.rcp-scroll {
  flex: 1;
  min-height: 0;
  overflow: auto;
  padding: 4px 6px 16px;
}

.rcp-group-label {
  padding: 10px 8px 4px;
}

.rcp-empty {
  padding: 10px 8px;
  font-size: 12px;
  color: var(--app-text-muted);
}

.rcp-item {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 6px 8px;
  border-radius: var(--app-radius-md, 8px);
  cursor: default;
  transition: background-color 0.12s ease;
}

.rcp-item:hover,
.rcp-item.busy {
  background: var(--app-accent-bg);
}

.rcp-proto {
  flex-shrink: 0;
  min-width: 40px;
  padding: 2px 6px;
  border-radius: var(--app-radius-sm, 6px);
  background: color-mix(in oklch, var(--app-accent-color) 14%, transparent);
  color: var(--app-accent-color);
  font-size: 10px;
  font-weight: 700;
  text-align: center;
}

.rcp-proto.ftp {
  background: color-mix(in oklch, var(--app-text) 8%, transparent);
  color: var(--app-text-secondary);
}

.rcp-main {
  flex: 1;
  min-width: 0;
}

.rcp-name {
  overflow: hidden;
  font-size: 13px;
  font-weight: 600;
  color: var(--app-text);
  text-overflow: ellipsis;
  white-space: nowrap;
}

.rcp-addr {
  overflow: hidden;
  font-size: 12px;
  color: var(--app-text-muted);
  text-overflow: ellipsis;
  white-space: nowrap;
}

.rcp-actions {
  flex-shrink: 0;
  opacity: 0;
  transition: opacity 0.12s ease;
}

.rcp-item:hover .rcp-actions,
.rcp-item.busy .rcp-actions {
  opacity: 1;
}

.rcp-actions .el-button + .el-button {
  margin-left: 0;
}

.rcp-quick {
  max-width: 460px;
  width: 100%;
  margin: 0 auto;
  padding-top: 14px;
}

.rcp-row {
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
}

.rcp-row .el-input {
  flex: 1;
  min-width: 0;
}

.rcp-port {
  width: 104px;
  flex-shrink: 0;
}

.rcp-quick .el-select {
  width: 100%;
}

.rcp-quick-actions {
  display: flex;
  justify-content: flex-end;
  flex-shrink: 0;
  padding: 8px 12px;
  border-top: 1px solid color-mix(in oklch, var(--app-border) 80%, transparent);
}
</style>
