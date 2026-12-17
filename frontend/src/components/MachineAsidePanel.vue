<template>
  <el-dialog
    :model-value="open"
    :title="title"
    width="820px"
    top="6vh"
    class="settings-sub-dialog machine-edit-dialog"
    append-to-body
    @update:model-value="(v) => { if (!v) $emit('close') }"
  >
    <p v-if="subtitle" class="machine-dialog-subtitle">{{ subtitle }}</p>
    <el-form
      ref="formRef"
      class="machine-edit-form"
      :model="form"
      :rules="rules"
      label-position="top"
      require-asterisk-position="right"
    >
      <section class="machine-form-section is-span">
        <header class="machine-form-section-head">
          <el-icon><Monitor /></el-icon>
          <span>连接</span>
        </header>
        <div class="machine-form-grid">
          <el-form-item label="名称" prop="name">
            <el-input v-model="form.name" placeholder="机器名称" />
          </el-form-item>
          <el-form-item label="分组" prop="group">
            <el-select
              v-model="form.group"
              clearable
              filterable
              allow-create
              default-first-option
              placeholder="选择或输入分组"
              style="width: 100%"
            >
              <el-option
                v-for="g in groupOptions"
                :key="g"
                :label="g"
                :value="g === DEFAULT_MACHINE_GROUP ? '' : g"
              />
            </el-select>
            <el-button class="section-link-btn" text type="primary" size="small" @click="applyGroupDefaults">
              应用分组默认
            </el-button>
          </el-form-item>
          <div class="machine-form-host span-2">
            <el-form-item label="主机地址" prop="host">
              <el-input v-model="form.host" placeholder="IP 或主机名" />
            </el-form-item>
            <el-form-item label="端口" prop="port" class="machine-form-port">
              <el-input-number v-model="form.port" :min="1" :max="65535" controls-position="right" />
            </el-form-item>
          </div>
          <el-form-item label="用户名" prop="user">
            <el-input v-model="form.user" placeholder="SSH 用户名" />
          </el-form-item>
          <el-form-item label="密码" prop="password">
            <el-input v-model="form.password" type="password" show-password placeholder="可选" />
          </el-form-item>
          <el-form-item label="全局帐号" class="span-2">
            <el-select
              v-model="selectedAccountId"
              clearable
              placeholder="选择后自动填充用户名和密码"
              style="width: 100%"
              @change="applyGlobalAccount"
            >
              <el-option v-for="account in globalAccounts" :key="account.id" :label="account.name" :value="account.id" />
            </el-select>
          </el-form-item>
          <el-form-item label="密钥文件" prop="key_file">
            <div class="key-file-input">
              <el-input v-model="form.key_file" placeholder="私钥路径" readonly />
              <el-tooltip content="选择文件" placement="top">
                <el-button type="primary" @click="selectKeyFile">
                  <el-icon><Folder /></el-icon>
                </el-button>
              </el-tooltip>
            </div>
          </el-form-item>
          <el-form-item label="密钥口令">
            <el-input v-model="form.keyPassphrase" type="password" show-password placeholder="加密私钥口令（可选）" clearable />
          </el-form-item>
          <el-form-item label="标签">
            <el-select
              v-model="form.tags"
              multiple
              filterable
              allow-create
              default-first-option
              collapse-tags
              collapse-tags-tooltip
              placeholder="输入后回车添加标签"
              style="width: 100%"
            >
              <el-option v-for="t in knownTagOptions" :key="t" :label="t" :value="t" />
            </el-select>
          </el-form-item>
          <el-form-item label="主机图标">
            <el-select v-model="form.icon" filterable allow-create clearable placeholder="预设或自定义 emoji" style="width: 100%">
              <el-option
                v-for="opt in hostIconPresets"
                :key="opt.id || 'default'"
                :label="opt.emoji ? `${opt.emoji} ${opt.label}` : opt.label"
                :value="opt.id"
              />
            </el-select>
          </el-form-item>
          <el-form-item label="AI 策略">
            <el-select v-model="form.aiPolicy" placeholder="disabled（默认）" clearable style="width: 100%">
              <el-option label="disabled · 禁止任何 MCP" value="disabled" />
              <el-option label="readonly · 只读自动放行，改动拒绝" value="readonly" />
              <el-option label="approval · 读写均需审批" value="approval" />
              <el-option label="allowlist · 命中正则 auto，否则审批" value="allowlist" />
              <el-option label="trusted · 自动放行（仍拦致命命令/sudo）" value="trusted" />
            </el-select>
          </el-form-item>
          <el-form-item label="允许 AI sudo" class="machine-form-inline-switch">
            <div class="machine-form-switch-row">
              <span class="machine-form-switch-label">含 sudo 时强制审批</span>
              <el-switch v-model="form.aiAllowSudo" />
            </div>
          </el-form-item>
          <el-form-item v-if="form.aiPolicy === 'allowlist'" label="AI 白名单" class="span-2">
            <el-input
              v-model="form.aiAllowlistText"
              type="textarea"
              :rows="3"
              placeholder="每行一条命令前缀或正则，如 ^df\s 或 systemctl status"
            />
            <span class="form-hint">未命中白名单时升级为审批，不会直接拒绝</span>
          </el-form-item>
          <el-form-item label="备注" class="span-2">
            <el-input
              v-model="form.notes"
              type="textarea"
              :rows="2"
              maxlength="4000"
              show-word-limit
              placeholder="运维备注（支持检索）"
            />
          </el-form-item>
        </div>
      </section>

      <NginxCertSection
        v-if="open && editing && machine?.id && !nginxCertUnsupported"
        ref="nginxCertSectionRef"
        :machine-id="machine.id"
        :connection-changed="connectionChanged"
        :saved-connection-fingerprint="savedConnectionFingerprint"
        @capability="onNginxCertCapability"
      />

      <section class="machine-form-section">
        <header class="machine-form-section-head">
          <el-icon><Link /></el-icon>
          <span>跳板与代理</span>
        </header>
        <div class="machine-form-section-body">
          <el-form-item label="跳板机">
            <el-input v-model="form.proxyJump" placeholder="单跳：机器名或 host[:port]" clearable />
          </el-form-item>
          <el-form-item label="跳板链">
            <el-select
              v-model="form.jumpChain"
              multiple
              filterable
              allow-create
              default-first-option
              collapse-tags
              collapse-tags-tooltip
              placeholder="按顺序选择或输入跳板（优先于单跳）"
              style="width: 100%"
            >
              <el-option
                v-for="m in machines"
                :key="m.id || m.name"
                :label="m.name"
                :value="m.name"
              />
            </el-select>
            <div v-if="form.jumpChain?.length" class="jump-chain-order">
              <div
                v-for="(hop, idx) in form.jumpChain"
                :key="`${hop}-${idx}`"
                class="jump-chain-row"
              >
                <span class="jump-chain-idx">{{ idx + 1 }}</span>
                <span class="jump-chain-name">{{ hop }}</span>
                <el-button size="small" text :disabled="idx === 0" @click="moveJumpHop(idx, -1)">上移</el-button>
                <el-button size="small" text :disabled="idx === form.jumpChain.length - 1" @click="moveJumpHop(idx, 1)">下移</el-button>
              </div>
            </div>
            <p class="field-hint">多跳时按从左到右顺序连接，最后一跳再连目标主机</p>
          </el-form-item>
          <el-form-item label="代理模式">
            <el-select v-model="form.proxyOverride.mode" style="width: 100%">
              <el-option label="继承全局" value="inherit" />
              <el-option label="直连（不走代理）" value="none" />
              <el-option label="独立代理" value="manual" />
            </el-select>
          </el-form-item>
          <template v-if="form.proxyOverride.mode === 'manual'">
            <el-form-item label="代理类型">
              <el-select v-model="form.proxyOverride.type" style="width: 100%">
                <el-option label="HTTP" value="http" />
                <el-option label="SOCKS5" value="socks" />
              </el-select>
            </el-form-item>
            <el-form-item label="代理主机">
              <el-input v-model="form.proxyOverride.host" placeholder="主机" />
            </el-form-item>
            <el-form-item label="代理端口">
              <el-input-number v-model="form.proxyOverride.port" :min="1" :max="65535" style="width: 100%" />
            </el-form-item>
            <el-form-item label="代理用户">
              <el-input v-model="form.proxyOverride.user" clearable />
            </el-form-item>
            <el-form-item label="代理密码">
              <el-input v-model="form.proxyOverride.password" type="password" show-password clearable />
            </el-form-item>
          </template>
        </div>
      </section>

      <section class="machine-form-section">
        <header class="machine-form-section-head">
          <el-icon><FolderOpened /></el-icon>
          <span>SFTP 设置</span>
        </header>
        <div class="machine-form-section-body">
          <el-form-item label="文件协议">
            <el-select v-model="form.sftpFileProtocol" style="width: 100%">
              <el-option label="自动（SFTP 优先，失败回退 SCP）" value="auto" />
              <el-option label="仅 SFTP" value="sftp" />
              <el-option label="仅 SCP" value="scp" />
            </el-select>
            <p class="field-hint">远端无 SFTP 子系统时可用 SCP 回退完成浏览与传输</p>
          </el-form-item>
          <el-form-item label="文件名编码">
            <el-select v-model="form.sftpEncoding" style="width: 100%">
              <el-option label="自动" value="auto" />
              <el-option label="UTF-8" value="utf-8" />
              <el-option label="GB18030（中文 Windows 远端）" value="gb18030" />
            </el-select>
            <p class="field-hint">影响 SFTP 文件名编解码；远端中文乱码时优先试 GB18030</p>
          </el-form-item>
          <el-form-item label="Sudo 提权">
            <div class="machine-form-switch-row">
              <span class="machine-form-switch-label">以 sudo 打开 SFTP</span>
              <el-switch
                v-model="form.sftpSudo"
                :disabled="form.sftpFileProtocol === 'scp'"
              />
            </div>
            <p class="field-hint">需密码认证与远端 sudo 权限；与「仅 SCP」互斥</p>
          </el-form-item>
        </div>
      </section>

      <section class="machine-form-section is-span">
        <header class="machine-form-section-head">
          <el-icon><Setting /></el-icon>
          <span>高级选项</span>
        </header>
        <div class="machine-form-section-body">
          <el-form-item v-if="editing && !nginxCertUnsupported && nginxCapabilityState === 'absent'" label="Nginx 证书" class="span-2">
            <div class="nginx-cert-recheck-row">
              <span class="field-hint">该机器未检测到 Nginx，功能区块已隐藏。安装后可在保存配置的前提下重新检测。</span>
              <el-button
                size="small"
                :loading="nginxCertRechecking"
                :disabled="connectionChanged"
                @click="recheckNginxCerts"
              >
                重新检测 Nginx
              </el-button>
            </div>
          </el-form-item>
          <el-form-item label="旧设备算法">
            <div class="machine-form-switch-row">
              <span class="machine-form-switch-label">启用兼容算法</span>
              <el-switch v-model="form.legacyAlgorithms" />
            </div>
          </el-form-item>
          <el-form-item label="主机密钥">
            <div class="machine-form-switch-row">
              <span class="machine-form-switch-label">跳过 ECDSA 主机密钥</span>
              <el-switch v-model="form.skipEcdsaHostKey" />
            </div>
          </el-form-item>
          <el-form-item label="启动命令">
            <el-input v-model="form.startupCommand" placeholder="连接后自动执行（单行）" clearable />
          </el-form-item>
          <el-form-item label="Agent 转发">
            <div class="machine-form-switch-row">
              <span class="machine-form-switch-label">启用 SSH Agent 转发</span>
              <el-switch v-model="form.agentForwarding" />
            </div>
          </el-form-item>
          <el-form-item label="本地回显">
            <div class="machine-form-switch-row">
              <span class="machine-form-switch-label">高延迟时本机立即显示输入</span>
              <el-switch v-model="form.localEcho" />
            </div>
            <p class="field-hint">可打印字符由客户端立刻显示，并抑制远端重复回显。全屏 TUI / 密码提示时自动停用。这不是 X11 图形转发。</p>
          </el-form-item>
          <el-form-item label="终端配色">
            <el-select v-model="form.terminalPreset" clearable placeholder="跟随全局主题" style="width: 100%">
              <el-option label="跟随全局" value="" />
              <el-option v-for="preset in terminalPresetOptions" :key="preset.id" :label="preset.label" :value="preset.id" />
            </el-select>
          </el-form-item>
        </div>
      </section>

      <section class="machine-form-section is-span">
        <header class="machine-form-section-head">
          <el-icon><Share /></el-icon>
          <span>SSH 隧道</span>
          <el-button class="section-head-action" size="small" text type="primary" @click="addTunnel">
            <el-icon><Plus /></el-icon>
            添加
          </el-button>
        </header>
        <div class="machine-form-section-body">
          <p class="field-hint tunnel-top-hint">连接成功后自动建立；本地转发：本机端口 → 远端地址</p>
          <div
            v-for="(tun, idx) in form.tunnels"
            :key="idx"
            class="tunnel-row"
          >
            <el-switch v-model="tun.enabled" size="small" />
            <el-select v-model="tun.type" size="small" style="width: 88px">
              <el-option label="本地" value="local" />
              <el-option label="远程" value="remote" />
              <el-option label="SOCKS" value="dynamic" />
            </el-select>
            <el-input v-model="tun.name" size="small" placeholder="名称" style="width: 72px" />
            <el-input-number v-model="tun.localPort" size="small" :min="1" :max="65535" controls-position="right" style="width: 96px" />
            <template v-if="tun.type !== 'dynamic'">
              <el-input v-model="tun.remoteHost" size="small" placeholder="远端主机" style="width: 96px" />
              <el-input-number v-model="tun.remotePort" size="small" :min="1" :max="65535" controls-position="right" style="width: 96px" />
            </template>
            <el-button size="small" text type="danger" @click="form.tunnels.splice(idx, 1)">
              <el-icon><Delete /></el-icon>
            </el-button>
          </div>
          <p v-if="!form.tunnels?.length" class="tunnel-empty">暂无隧道，点击右上角添加</p>
        </div>
      </section>
    </el-form>

    <template #footer>
      <div class="machine-aside-footer">
        <div class="machine-aside-footer-left">
          <el-button
            v-if="!editing && showImportSsh"
            class="machine-aside-footer-btn"
            :loading="importing"
            title="从 ~/.ssh/config 导入"
            @click="importLocalSSHConfig"
          >
            导入本地 SSH
          </el-button>
        </div>
        <div class="machine-aside-footer-right">
          <el-button class="machine-aside-footer-btn" @click="$emit('close')">取消</el-button>
          <el-button class="machine-aside-footer-btn" :loading="testing" @click="testDraft">测试连接</el-button>
          <el-button
            v-if="editing && showSaveAndConnect"
            class="machine-aside-footer-btn"
            type="primary"
            plain
            :loading="connecting"
            @click="saveAndConnect"
          >
            保存并连接
          </el-button>
          <el-button class="machine-aside-footer-btn" type="primary" :loading="saving" @click="save">
            {{ editing ? '保存' : '添加' }}
          </el-button>
        </div>
      </div>
    </template>
  </el-dialog>
</template>

<script>
import { ref, reactive, watch, computed } from 'vue'
import { ElMessage } from 'element-plus'
import { Delete, Folder, FolderOpened, Link, Monitor, Plus, Setting, Share } from '@element-plus/icons-vue'
import {
  GetMachineGroups,
  GetMachineGroupDefaults,
  GetGlobalAccounts,
  GetMachineSensitiveData,
  CreateMachine,
  UpdateMachine,
  SetMachineSensitiveData,
  TestMachineDraftConnection,
  SelectKeyFile,
  ImportOpenSSHConfigDefault,
} from '../../wailsjs/go/app/App'
import {
  DEFAULT_MACHINE_GROUP,
  normalizeMachineTags,
  collectMachineTags,
} from '../utils/machineGroups'
import { HOST_ICON_PRESETS } from '../utils/hostIcons'
import { TERMINAL_PRESETS } from '../utils/themePresets'
import NginxCertSection from './NginxCertSection.vue'

export default {
  name: 'MachineAsidePanel',
  components: { Delete, Folder, FolderOpened, Link, Monitor, NginxCertSection, Plus, Setting, Share },
  props: {
    open: { type: Boolean, default: false },
    machine: { type: Object, default: null },
    machines: { type: Array, default: () => [] },
    showBack: { type: Boolean, default: false },
    subtitle: { type: String, default: '' },
    showImportSsh: { type: Boolean, default: true },
    showSaveAndConnect: { type: Boolean, default: true },
  },
  emits: ['close', 'back', 'saved', 'connect'],
  setup(props, { emit }) {
    const formRef = ref(null)
    const saving = ref(false)
    const testing = ref(false)
    const connecting = ref(false)
    const importing = ref(false)
    const globalAccounts = ref([])
    const machineGroups = ref([])
    const groupDefaults = ref([])
    const selectedAccountId = ref('')
    const editing = computed(() => !!props.machine?.id)
    const nginxCertUnsupported = computed(() => /windows|win32/i.test(String(props.machine?.os || '')))
    const nginxCertSectionRef = ref(null)
    const nginxCapabilityState = ref('unknown')
    const nginxCertRechecking = ref(false)
    // 用于判断连接字段是否有未保存修改；包含密码/口令等表单输入，但不会传给后端或写入存储。
    const savedConnectionSnapshot = ref('')
    const savedConnectionFingerprintSource = ref('')

    const title = computed(() => (editing.value ? '编辑机器' : '添加机器'))

    const form = reactive({
      name: '',
      group: '',
      tags: [],
      notes: '',
      aiPolicy: 'disabled',
      aiAllowSudo: false,
      aiAllowlistText: '',
      icon: '',
      identityId: '',
      key_file: '',
      host: '',
      port: 22,
      user: '',
      password: '',
      keyPassphrase: '',
      proxyJump: '',
      jumpChain: [],
      proxyOverride: {
        mode: 'inherit',
        type: 'http',
        host: '',
        port: 7890,
        user: '',
        password: '',
      },
      legacyAlgorithms: false,
      skipEcdsaHostKey: false,
      sftpEncoding: 'auto',
      sftpFileProtocol: 'auto',
      sftpSudo: false,
      startupCommand: '',
      agentForwarding: false,
      localEcho: false,
      terminalPreset: '',
      tunnels: [],
    })

    const rules = {
      name: [{ required: true, message: '请输入机器名称', trigger: 'blur' }],
      host: [{ required: true, message: '请输入主机地址', trigger: 'blur' }],
      port: [{ required: true, message: '请输入端口', trigger: 'blur' }],
      user: [{ required: true, message: '请输入用户名', trigger: 'blur' }],
    }

    const connectionSnapshotFields = () => {
      const proxy = form.proxyOverride || {}
      const proxyMode = proxy.mode || 'inherit'
      return {
        host: String(form.host || '').trim(),
        port: Number(form.port) || 22,
        user: String(form.user || '').trim(),
        password: String(form.password || ''),
        key_file: String(form.key_file || '').trim(),
        keyPassphrase: String(form.keyPassphrase || ''),
        identityId: String(form.identityId || '').trim(),
        proxyJump: String(form.proxyJump || '').trim(),
        jumpChain: Array.isArray(form.jumpChain)
          ? form.jumpChain.map((hop) => String(hop).trim()).filter(Boolean)
          : [],
        proxyOverride: {
          mode: proxyMode,
          type: proxy.type || 'http',
          host: proxyMode === 'manual' ? String(proxy.host || '').trim() : '',
          port: proxyMode === 'manual' ? Number(proxy.port) || 0 : 0,
          user: proxyMode === 'manual' ? String(proxy.user || '').trim() : '',
          password: proxyMode === 'manual' ? String(proxy.password || '') : '',
        },
      }
    }

    // 与后端指纹字段一致（不含密码），但只是前端展示用的稳定签名，不用于后端比较。
    const connectionFingerprintSource = () => {
      const fields = connectionSnapshotFields()
      return JSON.stringify({
        host: fields.host.toLowerCase(),
        port: fields.port,
        user: fields.user,
        key_file: fields.key_file,
        identityId: fields.identityId,
        proxyJump: fields.proxyJump,
        jumpChain: fields.jumpChain,
        proxyOverride: fields.proxyOverride,
      })
    }

    const fnv1aFingerprint = (text) => {
      let hash = 0x811c9dc5
      for (let i = 0; i < text.length; i += 1) {
        hash ^= text.charCodeAt(i)
        hash = Math.imul(hash, 0x01000193) >>> 0
      }
      return `fnv1a:${hash.toString(16).padStart(8, '0')}`
    }

    const savedConnectionFingerprint = computed(() =>
      savedConnectionFingerprintSource.value ? fnv1aFingerprint(savedConnectionFingerprintSource.value) : '',
    )

    const connectionChanged = computed(() => {
      if (!editing.value || !savedConnectionSnapshot.value) return false
      return JSON.stringify(connectionSnapshotFields()) !== savedConnectionSnapshot.value
    })

    const groupOptions = computed(() => {
      const set = new Set([DEFAULT_MACHINE_GROUP])
      for (const g of machineGroups.value || []) if (g) set.add(g)
      for (const m of props.machines || []) if (m.group) set.add(m.group)
      return Array.from(set).sort((a, b) => {
        if (a === DEFAULT_MACHINE_GROUP) return -1
        if (b === DEFAULT_MACHINE_GROUP) return 1
        return a.localeCompare(b, 'zh-CN')
      })
    })

    const knownTagOptions = computed(() => collectMachineTags(props.machines))

    const normalizeGroup = (g) => {
      const s = String(g || '').trim()
      if (!s || s === DEFAULT_MACHINE_GROUP) return ''
      return s
    }

    const resetForm = () => {
      form.name = ''
      form.group = ''
      form.tags = []
      form.notes = ''
      form.aiPolicy = 'disabled'
      form.aiAllowSudo = false
      form.aiAllowlistText = ''
      form.icon = ''
      form.identityId = ''
      form.key_file = ''
      form.host = ''
      form.port = 22
      form.user = ''
      form.password = ''
      form.keyPassphrase = ''
      form.proxyJump = ''
      form.jumpChain = []
      form.proxyOverride = {
        mode: 'inherit',
        type: 'http',
        host: '',
        port: 7890,
        user: '',
        password: '',
      }
      form.legacyAlgorithms = false
      form.skipEcdsaHostKey = false
      form.sftpEncoding = 'auto'
      form.sftpFileProtocol = 'auto'
      form.sftpSudo = false
      form.startupCommand = ''
      form.agentForwarding = false
      form.localEcho = false
      form.terminalPreset = ''
      form.tunnels = []
      selectedAccountId.value = ''
      savedConnectionSnapshot.value = ''
      savedConnectionFingerprintSource.value = ''
      nginxCapabilityState.value = 'unknown'
      nginxCertRechecking.value = false
    }

    const loadMeta = async () => {
      try {
        machineGroups.value = (await GetMachineGroups()) || []
      } catch {
        machineGroups.value = []
      }
      try {
        groupDefaults.value = (await GetMachineGroupDefaults()) || []
      } catch {
        groupDefaults.value = []
      }
      try {
        globalAccounts.value = (await GetGlobalAccounts()) || []
      } catch {
        globalAccounts.value = []
      }
    }

    const fillForm = async (machine) => {
      resetForm()
      if (!machine) return
      form.name = machine.name || ''
      form.group = machine.group || ''
      form.tags = normalizeMachineTags(machine.tags)
      form.notes = machine.notes || ''
      form.aiPolicy = machine.aiPolicy || 'disabled'
      form.aiAllowSudo = !!machine.aiAllowSudo
      form.aiAllowlistText = Array.isArray(machine.aiAllowlist) ? machine.aiAllowlist.join('\n') : ''
      form.icon = machine.icon || ''
      form.identityId = machine.identityId || ''
      form.key_file = machine.key_file || ''
      form.proxyJump = machine.proxyJump || ''
      form.jumpChain = Array.isArray(machine.jumpChain) ? [...machine.jumpChain] : []
      const po = machine.proxyOverride || {}
      form.proxyOverride = {
        mode: po.mode || 'inherit',
        type: po.type || 'http',
        host: po.host || '',
        port: po.port || 7890,
        user: po.user || '',
        password: po.password || '',
      }
      form.legacyAlgorithms = !!machine.legacyAlgorithms
      form.skipEcdsaHostKey = !!machine.skipEcdsaHostKey
      form.sftpEncoding = machine.sftpEncoding || 'auto'
      form.sftpFileProtocol = machine.sftpFileProtocol || 'auto'
      form.sftpSudo = !!machine.sftpSudo
      form.startupCommand = machine.startupCommand || ''
      form.agentForwarding = !!machine.agentForwarding
      form.localEcho = !!machine.localEcho
      form.terminalPreset = machine.terminalPreset || ''
      form.tunnels = (machine.tunnels || []).map((t) => ({
        enabled: t.enabled !== false,
        name: t.name || '',
        type: t.type || 'local',
        localHost: t.localHost || '127.0.0.1',
        localPort: t.localPort || 0,
        remoteHost: t.remoteHost || '127.0.0.1',
        remotePort: t.remotePort || 0,
      }))
      selectedAccountId.value = form.identityId || ''
      if (machine.id) {
        try {
          const sensitive = await GetMachineSensitiveData(machine.id)
          if (sensitive) {
            form.host = sensitive.host || ''
            form.port = sensitive.port || 22
            form.user = sensitive.user || ''
            form.password = sensitive.password || ''
            form.keyPassphrase = sensitive.keyPassphrase || ''
          }
        } catch {
          ElMessage.warning('获取敏感数据失败，请重新输入')
        }
        savedConnectionSnapshot.value = JSON.stringify(connectionSnapshotFields())
        savedConnectionFingerprintSource.value = connectionFingerprintSource()
      }
    }

    const onNginxCertCapability = (state) => {
      nginxCapabilityState.value = ['unknown', 'present', 'absent'].includes(state) ? state : 'unknown'
    }

    const recheckNginxCerts = async () => {
      if (connectionChanged.value) {
        ElMessage.warning('连接配置已修改，请先保存后再重新检测')
        return
      }
      const section = nginxCertSectionRef.value
      if (!section?.recheckNginxCert) return
      nginxCertRechecking.value = true
      try {
        await section.recheckNginxCert()
      } catch (error) {
        ElMessage.error('重新检测失败: ' + (error?.message || error))
      } finally {
        nginxCertRechecking.value = false
      }
    }

    const applyGlobalAccount = (accountId) => {
      form.identityId = accountId || ''
      if (!accountId) return
      const account = globalAccounts.value.find((item) => item.id === accountId)
      if (!account) return
      form.user = account.user || ''
      form.password = account.password || ''
      if (account.keyFile) form.key_file = account.keyFile
    }

    const applyGroupDefaults = () => {
      const groupName = normalizeGroup(form.group)
      const defaults = groupDefaults.value.find((item) => normalizeGroup(item.name) === groupName)
      if (!defaults) {
        ElMessage.info('当前分组暂无默认配置')
        return
      }
      if (defaults.user) form.user = defaults.user
      if (defaults.keyFile) form.key_file = defaults.keyFile
      if (defaults.proxyJump) form.proxyJump = defaults.proxyJump
      if (defaults.jumpChain?.length) form.jumpChain = [...defaults.jumpChain]
      if (defaults.startupCommand) form.startupCommand = defaults.startupCommand
      if (defaults.agentForwarding) form.agentForwarding = true
      if (defaults.localEcho) form.localEcho = true
      if (defaults.sftpEncoding) form.sftpEncoding = defaults.sftpEncoding
      if (defaults.sftpFileProtocol) form.sftpFileProtocol = defaults.sftpFileProtocol
      if (defaults.tags?.length) form.tags = normalizeMachineTags(defaults.tags)
      ElMessage.success('已应用分组默认')
    }

    const moveJumpHop = (idx, delta) => {
      const target = idx + delta
      if (target < 0 || target >= form.jumpChain.length) return
      const next = [...form.jumpChain]
      const [item] = next.splice(idx, 1)
      next.splice(target, 0, item)
      form.jumpChain = next
    }

    const addTunnel = () => {
      form.tunnels.push({
        enabled: true,
        name: '',
        type: 'local',
        localHost: '127.0.0.1',
        localPort: 8080,
        remoteHost: '127.0.0.1',
        remotePort: 80,
      })
    }

    const buildPayload = () => {
      const proxyOverride = { ...form.proxyOverride }
      if (proxyOverride.mode !== 'manual') {
        proxyOverride.host = ''
        proxyOverride.port = 0
        proxyOverride.user = ''
        proxyOverride.password = ''
      }
      const machineData = {
        name: form.name,
        group: normalizeGroup(form.group),
        tags: normalizeMachineTags(form.tags),
        notes: String(form.notes || '').trim(),
        aiPolicy: form.aiPolicy || '',
        aiAllowSudo: !!form.aiAllowSudo,
        aiAllowlist: String(form.aiAllowlistText || '')
          .split(/\n+/)
          .map((s) => s.trim())
          .filter(Boolean),
        icon: String(form.icon || '').trim(),
        identityId: form.identityId || '',
        key_file: form.key_file,
        proxyJump: form.proxyJump?.trim() || '',
        jumpChain: (form.jumpChain || []).map((s) => String(s).trim()).filter(Boolean),
        proxyOverride: proxyOverride.mode === 'inherit' ? null : proxyOverride,
        legacyAlgorithms: !!form.legacyAlgorithms,
        skipEcdsaHostKey: !!form.skipEcdsaHostKey,
        sftpEncoding: form.sftpEncoding || 'auto',
        sftpFileProtocol: form.sftpFileProtocol || 'auto',
        sftpSudo: !!form.sftpSudo && form.sftpFileProtocol !== 'scp',
        startupCommand: form.startupCommand?.trim() || '',
        agentForwarding: !!form.agentForwarding,
        localEcho: !!form.localEcho,
        terminalPreset: form.terminalPreset || '',
        tunnels: (form.tunnels || []).filter((t) => t.localPort > 0),
      }
      const sensitiveData = {
        host: form.host,
        port: form.port,
        user: form.user,
        password: form.password,
        keyPassphrase: form.keyPassphrase || '',
      }
      return { machineData, sensitiveData }
    }

    const saveInternal = async ({ viaSaveAndConnect = false } = {}) => {
      if (!formRef.value) return false
      try {
        await formRef.value.validate()
      } catch {
        return false
      }
      saving.value = true
      try {
        const { machineData, sensitiveData } = buildPayload()
        let payload = {
          action: editing.value ? 'update' : 'create',
          machineId: props.machine?.id || '',
          oldName: props.machine?.name || '',
          newName: machineData.name,
          host: sensitiveData.host,
          user: sensitiveData.user,
          viaSaveAndConnect,
        }
        if (editing.value) {
          machineData.id = props.machine.id
          await UpdateMachine(props.machine.id, machineData)
          await SetMachineSensitiveData(props.machine.id, sensitiveData)
          ElMessage.success('机器配置已更新')
        } else {
          await CreateMachine(machineData, sensitiveData)
          ElMessage.success('机器配置已添加')
        }
        emit('saved', payload)
        emit('close')
        return true
      } catch (error) {
        ElMessage.error('保存失败: ' + (error?.message || error))
        return false
      } finally {
        saving.value = false
      }
    }

    const save = () => saveInternal({ viaSaveAndConnect: false })

    const testDraft = async () => {
      if (!formRef.value) return
      try {
        await formRef.value.validate()
      } catch {
        // 表单校验失败时字段下方已有红字提示，勿再弹系统错误
        return
      }
      testing.value = true
      try {
        const { machineData, sensitiveData } = buildPayload()
        await TestMachineDraftConnection(machineData, sensitiveData)
        ElMessage.success('连接测试成功')
      } catch (error) {
        ElMessage.error('连接测试失败: ' + (error?.message || error))
      } finally {
        testing.value = false
      }
    }

    const saveAndConnect = async () => {
      const name = String(form.name || '').trim()
      if (!name) {
        ElMessage.warning('请先填写机器名称')
        return
      }
      connecting.value = true
      try {
        const ok = await saveInternal({ viaSaveAndConnect: true })
        if (ok) emit('connect', name)
      } finally {
        connecting.value = false
      }
    }

    const selectKeyFile = async () => {
      try {
        const filePath = await SelectKeyFile()
        if (filePath) form.key_file = filePath
      } catch (error) {
        ElMessage.error('选择密钥文件失败: ' + (error?.message || error))
      }
    }

    const importLocalSSHConfig = async () => {
      importing.value = true
      try {
        const result = await ImportOpenSSHConfigDefault('', normalizeGroup(form.group))
        if (!result) return
        const errors = result?.errors?.length ? `\n失败: ${result.errors.join('\n')}` : ''
        ElMessage.success(`导入完成：新增 ${result?.added || 0}，更新 ${result?.updated || 0}，跳过 ${result?.skipped || 0}${errors}`)
        emit('saved', { action: 'import' })
        emit('close')
      } catch (error) {
        ElMessage.error('导入失败: ' + (error?.message || error))
      } finally {
        importing.value = false
      }
    }

    watch(() => props.open, async (open) => {
      if (!open) return
      await loadMeta()
      await fillForm(props.machine)
    }, { immediate: true })

    watch(() => props.machine, async (machine) => {
      if (!props.open) return
      await fillForm(machine)
    })

    return {
      DEFAULT_MACHINE_GROUP,
      formRef,
      form,
      rules,
      title,
      editing,
      saving,
      testing,
      connecting,
      importing,
      globalAccounts,
      groupOptions,
      knownTagOptions,
      selectedAccountId,
      applyGlobalAccount,
      applyGroupDefaults,
      moveJumpHop,
      addTunnel,
      selectKeyFile,
      importLocalSSHConfig,
      hostIconPresets: HOST_ICON_PRESETS,
      terminalPresetOptions: TERMINAL_PRESETS,
      save,
      testDraft,
      saveAndConnect,
      nginxCertSectionRef,
      nginxCertUnsupported,
      nginxCapabilityState,
      nginxCertRechecking,
      savedConnectionFingerprint,
      connectionChanged,
      onNginxCertCapability,
      recheckNginxCerts,
    }
  },
}
</script>

<style scoped>
.machine-dialog-subtitle {
  margin: 0 0 12px;
  font-size: 12px;
  color: var(--app-text-muted);
}

.machine-aside-footer {
  display: flex;
  flex-wrap: nowrap;
  justify-content: space-between;
  align-items: center;
  gap: var(--space-5, 12px);
  padding: 12px 16px 14px;
  border-top: 1px solid color-mix(in srgb, var(--app-border) 70%, transparent);
  background: color-mix(in srgb, var(--app-panel-bg) 92%, transparent);
  flex-shrink: 0;
}

.machine-aside-footer-left,
.machine-aside-footer-right {
  display: flex;
  flex-wrap: nowrap;
  align-items: center;
  gap: 8px;
}

.machine-aside-footer-left {
  flex: 1 1 auto;
  min-width: 0;
  justify-content: flex-start;
}

.machine-aside-footer-right {
  flex: 0 0 auto;
  justify-content: flex-end;
}

.machine-aside-footer-btn {
  margin: 0 !important;
  height: 32px;
  padding: 0 14px;
  border-radius: 8px;
  font-size: 13px;
  font-weight: 500;
}

.machine-aside-footer :deep(.el-button + .el-button) {
  margin-left: 0;
}

.nginx-cert-recheck-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
  width: 100%;
  padding: 9px 10px;
  border: 1px solid color-mix(in srgb, var(--app-border) 70%, transparent);
  border-radius: 9px;
  background: color-mix(in srgb, var(--app-inset-bg) 76%, transparent);
}

.nginx-cert-recheck-row .field-hint {
  margin: 0;
  flex: 1 1 260px;
}
</style>
