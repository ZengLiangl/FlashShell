<template>
  <el-dialog
    :model-value="modelValue"
    :title="isEdit ? '编辑文件服务器' : '添加文件服务器'"
    width="520px"
    append-to-body
    destroy-on-close
    :close-on-click-modal="false"
    class="file-server-dialog"
    @update:model-value="$emit('update:modelValue', $event)"
    @open="onOpen"
  >
    <el-form label-width="92px" size="small" @submit.prevent>
      <el-form-item label="名称">
        <el-input v-model="form.name" placeholder="留空则使用主机地址" />
      </el-form-item>
      <el-form-item label="协议">
        <el-radio-group v-model="form.protocol" @change="onProtocolChange">
          <el-radio-button value="sftp">SFTP</el-radio-button>
          <el-radio-button value="ftp">FTP / FTPS</el-radio-button>
        </el-radio-group>
      </el-form-item>
      <el-form-item label="地址">
        <div class="fsd-host-row">
          <el-input v-model="form.host" placeholder="example.com 或 IP" />
          <el-input-number
            v-model="form.port"
            :min="1"
            :max="65535"
            controls-position="right"
            class="fsd-port"
          />
        </div>
      </el-form-item>
      <template v-if="form.protocol === 'ftp'">
        <el-form-item label="加密">
          <el-select v-model="form.ftpTlsMode" @change="onTlsChange">
            <el-option label="不加密（FTP）" value="none" />
            <el-option label="显式 TLS（FTPES）" value="explicit" />
            <el-option label="隐式 TLS（FTPS，990）" value="implicit" />
          </el-select>
        </el-form-item>
        <el-form-item v-if="form.ftpTlsMode !== 'none'" label=" ">
          <el-checkbox v-model="form.ftpSkipTlsVerify">跳过证书校验（自签名证书）</el-checkbox>
        </el-form-item>
        <el-form-item label=" ">
          <el-checkbox v-model="form.ftpDisableEpsv">禁用 EPSV（老旧服务器 / NAT 环境）</el-checkbox>
        </el-form-item>
      </template>
      <el-form-item label="用户名">
        <el-input v-model="form.user" :placeholder="form.protocol === 'ftp' ? '留空为匿名登录' : 'root'" />
      </el-form-item>
      <el-form-item label="密码">
        <el-input
          v-model="form.password"
          type="password"
          show-password
          :placeholder="passwordPlaceholder"
          :disabled="form.clearPassword"
        />
        <el-checkbox v-if="isEdit && hasPassword" v-model="form.clearPassword" class="fsd-inline-check">
          清除已保存密码
        </el-checkbox>
      </el-form-item>
      <template v-if="form.protocol === 'sftp'">
        <el-form-item label="私钥">
          <div class="fsd-host-row">
            <el-input v-model="form.keyFile" placeholder="可选，私钥文件路径" clearable />
            <el-tooltip content="选择私钥文件" placement="top">
              <el-button circle size="small" @click="pickKey">
                <el-icon><FolderOpened /></el-icon>
              </el-button>
            </el-tooltip>
          </div>
        </el-form-item>
        <el-form-item v-if="form.keyFile" label="私钥口令">
          <el-input v-model="form.keyPassphrase" type="password" show-password placeholder="留空表示保留原口令或无口令" />
        </el-form-item>
      </template>
      <el-form-item label="远端路径">
        <el-input v-model="form.remotePath" placeholder="连接后进入的目录，留空为登录目录" />
      </el-form-item>
      <el-form-item label="本地路径">
        <div class="fsd-host-row">
          <el-input v-model="form.localPath" placeholder="连接后左栏切换的目录（可选）" clearable />
          <el-tooltip content="选择本地目录" placement="top">
            <el-button circle size="small" @click="pickLocal">
              <el-icon><FolderOpened /></el-icon>
            </el-button>
          </el-tooltip>
        </div>
      </el-form-item>
      <el-form-item label="文件名编码">
        <el-select v-model="form.encoding">
          <el-option label="自动" value="auto" />
          <el-option label="UTF-8" value="utf-8" />
          <el-option label="GB18030 / GBK" value="gb18030" />
        </el-select>
      </el-form-item>
      <el-form-item label="备注">
        <el-input v-model="form.notes" type="textarea" :rows="2" />
      </el-form-item>
    </el-form>
    <template #footer>
      <div class="dialog-footer icon-actions">
        <el-tooltip content="取消" placement="top">
          <el-button circle @click="$emit('update:modelValue', false)">
            <el-icon><Close /></el-icon>
          </el-button>
        </el-tooltip>
        <el-tooltip content="保存" placement="top">
          <el-button type="primary" circle :loading="saving" @click="save">
            <el-icon v-if="!saving"><Check /></el-icon>
          </el-button>
        </el-tooltip>
      </div>
    </template>
  </el-dialog>
</template>

<script>
import { computed, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { Check, Close, FolderOpened } from '@element-plus/icons-vue'
import * as App from '../../../wailsjs/go/app/App'

const defaultPort = (protocol, tls) => {
  if (protocol === 'ftp') return tls === 'implicit' ? 990 : 21
  return 22
}

const emptyForm = () => ({
  id: '',
  name: '',
  protocol: 'sftp',
  host: '',
  port: 22,
  user: '',
  password: '',
  clearPassword: false,
  keyFile: '',
  keyPassphrase: '',
  remotePath: '',
  localPath: '',
  encoding: 'auto',
  ftpTlsMode: 'none',
  ftpSkipTlsVerify: false,
  ftpDisableEpsv: false,
  proxyOverride: null,
  notes: '',
})

export default {
  name: 'FileServerEditDialog',
  components: { Check, Close, FolderOpened },
  props: {
    modelValue: { type: Boolean, default: false },
    /** 编辑时传服务器 ID；新增时为空 */
    serverId: { type: String, default: '' },
    /** 新增时的预填值（快速连接「添加到服务器」） */
    preset: { type: Object, default: null },
  },
  emits: ['update:modelValue', 'saved'],
  setup(props, { emit }) {
    const form = reactive(emptyForm())
    const saving = ref(false)
    const hasPassword = ref(false)
    const isEdit = computed(() => !!props.serverId)
    const passwordPlaceholder = computed(() => {
      if (isEdit.value && hasPassword.value) return '留空表示保留原密码'
      return form.protocol === 'ftp' ? '匿名登录可留空' : '可选，使用私钥时可留空'
    })

    const onOpen = async () => {
      Object.assign(form, emptyForm())
      hasPassword.value = false
      if (!props.serverId) {
        if (props.preset) Object.assign(form, props.preset)
        return
      }
      try {
        const s = await App.GetFileServerDetail(props.serverId)
        Object.assign(form, emptyForm(), {
          ...s,
          protocol: s.protocol || 'sftp',
          encoding: s.encoding || 'auto',
          ftpTlsMode: s.ftpTlsMode || 'none',
          proxyOverride: s.proxyOverride || null,
          password: '',
          keyPassphrase: '',
          clearPassword: false,
        })
        hasPassword.value = !!s.hasPassword
      } catch (e) {
        ElMessage.error(`读取服务器失败: ${e?.message || e}`)
      }
    }

    const onProtocolChange = (p) => {
      if ([22, 21, 990].includes(form.port)) form.port = defaultPort(p, form.ftpTlsMode)
    }

    const onTlsChange = (t) => {
      if ([21, 990].includes(form.port)) form.port = defaultPort('ftp', t)
    }

    const pickKey = async () => {
      try {
        const p = await App.SelectKeyFile()
        if (p) form.keyFile = p
      } catch (e) {
        ElMessage.error(`选择私钥失败: ${e?.message || e}`)
      }
    }

    const pickLocal = async () => {
      try {
        const p = await App.PickShellUploadFolder()
        if (p) form.localPath = p
      } catch (e) {
        ElMessage.error(`选择目录失败: ${e?.message || e}`)
      }
    }

    const save = async () => {
      if (!form.host.trim()) {
        ElMessage.warning('请填写服务器地址')
        return
      }
      if (form.protocol === 'sftp' && !form.user.trim()) {
        ElMessage.warning('SFTP 需要填写用户名')
        return
      }
      saving.value = true
      try {
        const payload = { ...form, host: form.host.trim(), user: form.user.trim(), port: Number(form.port) || 0 }
        const saved = await App.SaveFileServer(payload)
        ElMessage.success('已保存')
        emit('saved', saved)
        emit('update:modelValue', false)
      } catch (e) {
        ElMessage.error(`保存失败: ${e?.message || e}`)
      } finally {
        saving.value = false
      }
    }

    return {
      form,
      saving,
      hasPassword,
      isEdit,
      passwordPlaceholder,
      onOpen,
      onProtocolChange,
      onTlsChange,
      pickKey,
      pickLocal,
      save,
    }
  },
}
</script>

<style scoped>
.fsd-host-row {
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
}

.fsd-host-row .el-input {
  flex: 1;
  min-width: 0;
}

.fsd-port {
  width: 110px;
  flex-shrink: 0;
}

.fsd-inline-check {
  margin-top: 4px;
}

.el-select {
  width: 100%;
}
</style>
