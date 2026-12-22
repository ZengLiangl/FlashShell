<template>
  <aside class="fid">
    <header class="fid-head">
      <span class="fid-title">详细信息</span>
      <el-tooltip content="关闭" placement="bottom">
        <el-button size="small" text @click="$emit('close')">
          <el-icon><Close /></el-icon>
        </el-button>
      </el-tooltip>
    </header>
    <div v-if="!entries.length" class="fid-empty">选择文件或文件夹以查看详细信息</div>
    <div v-else-if="entries.length > 1" class="fid-body">
      <div class="fid-hero">
        <el-icon class="fid-hero-icon"><Files /></el-icon>
        <div class="fid-hero-name">已选择 {{ entries.length }} 项</div>
      </div>
      <dl class="fid-list">
        <dt>文件夹</dt>
        <dd>{{ dirCount }}</dd>
        <dt>文件</dt>
        <dd>{{ entries.length - dirCount }}</dd>
        <dt>文件大小合计</dt>
        <dd>{{ formatFileSize(totalSize) }}</dd>
      </dl>
    </div>
    <div v-else class="fid-body">
      <div class="fid-hero">
        <el-icon class="fid-hero-icon" :class="{ dir: entry.isDir }">
          <Folder v-if="entry.isDir" />
          <Document v-else />
        </el-icon>
        <div class="fid-hero-name" :title="entry.name">{{ entry.name }}</div>
        <div class="fid-hero-kind">{{ fileKindLabel(entry) }}</div>
      </div>
      <dl class="fid-list">
        <dt>位置</dt>
        <dd class="fid-path" :title="entry.path">{{ entry.path }}</dd>
        <template v-if="!entry.isDir">
          <dt>大小</dt>
          <dd>{{ formatFileSize(entry.size) }}（{{ (entry.size || 0).toLocaleString() }} 字节）</dd>
        </template>
        <dt>修改日期</dt>
        <dd>{{ entry.modTime ? new Date(entry.modTime * 1000).toLocaleString() : '—' }}</dd>
        <template v-if="entry.linkTarget">
          <dt>链接目标</dt>
          <dd class="fid-path">{{ entry.linkTarget }}</dd>
        </template>
        <template v-if="entry.owner || entry.group">
          <dt>所有者</dt>
          <dd>{{ [entry.owner, entry.group].filter(Boolean).join(' / ') }}</dd>
        </template>
        <template v-if="entry.mode">
          <dt>权限</dt>
          <dd><code>{{ entry.mode }}</code></dd>
        </template>
      </dl>

      <div v-if="paneKind === 'remote' && canChmod && perm.base != null" class="fid-perm">
        <div class="app-section-label">修改权限</div>
        <div v-for="role in ROLES" :key="role.key" class="fid-perm-row">
          <span class="fid-perm-role">{{ role.label }}</span>
          <el-checkbox
            v-for="bit in BITS"
            :key="bit.key"
            :model-value="hasBit(role.shift, bit.value)"
            size="small"
            @change="(v) => setBit(role.shift, bit.value, v)"
          >
            {{ bit.label }}
          </el-checkbox>
        </div>
        <div class="fid-perm-foot">
          <code>{{ octalText }}</code>
          <code>{{ octalToModeBits(perm.value) }}</code>
          <div class="fm-bar-spacer" />
          <el-tooltip content="应用权限" placement="top">
            <el-button
              type="primary"
              circle
              size="small"
              :disabled="perm.value === perm.base"
              :loading="saving"
              @click="applyChmod"
            >
              <el-icon v-if="!saving"><Check /></el-icon>
            </el-button>
          </el-tooltip>
        </div>
      </div>
      <p v-else-if="paneKind === 'remote' && !canChmod" class="fid-hint">当前协议（FTP）不支持修改权限。</p>
    </div>
  </aside>
</template>

<script>
import { computed, reactive, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { Check, Close, Document, Files, Folder } from '@element-plus/icons-vue'
import * as App from '../../../wailsjs/go/app/App'
import {
  fileKindLabel, formatFileSize, modeStringToOctal, octalToModeBits,
} from '../../utils/fileManager'

const ROLES = [
  { key: 'owner', label: '所有者', shift: 6 },
  { key: 'group', label: '用户组', shift: 3 },
  { key: 'other', label: '其他', shift: 0 },
]
const BITS = [
  { key: 'r', label: '读', value: 4 },
  { key: 'w', label: '写', value: 2 },
  { key: 'x', label: '执行', value: 1 },
]

export default {
  name: 'FileInspectorDrawer',
  components: { Check, Close, Document, Files, Folder },
  props: {
    entries: { type: Array, default: () => [] },
    /** local | remote */
    paneKind: { type: String, default: 'local' },
    sessionId: { type: String, default: '' },
    canChmod: { type: Boolean, default: false },
  },
  emits: ['close', 'changed'],
  setup(props, { emit }) {
    const saving = ref(false)
    const perm = reactive({ base: null, value: 0 })
    const entry = computed(() => props.entries[0] || {})
    const dirCount = computed(() => props.entries.filter((e) => e.isDir).length)
    const totalSize = computed(() => props.entries.reduce((n, e) => n + (e.isDir ? 0 : e.size || 0), 0))
    const octalText = computed(() => perm.value.toString(8).padStart(3, '0'))

    watch(
      () => props.entries[0]?.path + '|' + props.entries[0]?.mode,
      () => {
        const v = props.entries.length === 1 ? modeStringToOctal(props.entries[0].mode) : null
        perm.base = v
        perm.value = v ?? 0
      },
      { immediate: true },
    )

    const hasBit = (shift, bit) => (perm.value & (bit << shift)) !== 0
    const setBit = (shift, bit, on) => {
      if (on) perm.value |= bit << shift
      else perm.value &= ~(bit << shift)
    }

    const applyChmod = async () => {
      if (!props.sessionId || !entry.value.path) return
      saving.value = true
      try {
        await App.ChmodFileRemotePath(props.sessionId, entry.value.path, perm.value)
        perm.base = perm.value
        ElMessage.success('权限已修改')
        emit('changed')
      } catch (e) {
        ElMessage.error(`修改权限失败: ${e?.message || e}`)
      } finally {
        saving.value = false
      }
    }

    return {
      ROLES,
      BITS,
      saving,
      perm,
      entry,
      dirCount,
      totalSize,
      octalText,
      hasBit,
      setBit,
      applyChmod,
      fileKindLabel,
      formatFileSize,
      octalToModeBits,
    }
  },
}
</script>

<style scoped>
.fid {
  display: flex;
  flex-direction: column;
  width: 260px;
  flex-shrink: 0;
  min-height: 0;
  border: 1px solid var(--app-card-border, var(--app-border));
  border-radius: var(--app-radius-lg, 10px);
  background: var(--app-card-bg, var(--app-panel-bg));
  overflow: hidden;
}

.fid-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  min-height: 38px;
  padding: 4px 8px 4px 12px;
  border-bottom: 1px solid color-mix(in oklch, var(--app-border) 80%, transparent);
  background: var(--app-panel-bg);
}

.fid-title {
  font-size: 13px;
  font-weight: 600;
  color: var(--app-text);
}

.fid-empty {
  padding: 32px 16px;
  font-size: 12px;
  color: var(--app-text-muted);
  text-align: center;
}

.fid-body {
  flex: 1;
  min-height: 0;
  overflow: auto;
  padding: 12px;
}

.fid-hero {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 4px;
  padding: 8px 0 14px;
}

.fid-hero-icon {
  font-size: 44px;
  color: var(--app-text-muted);
}

.fid-hero-icon.dir {
  color: var(--app-accent-color);
}

.fid-hero-name {
  max-width: 100%;
  overflow: hidden;
  font-size: 13px;
  font-weight: 600;
  color: var(--app-text);
  text-overflow: ellipsis;
  white-space: nowrap;
}

.fid-hero-kind {
  font-size: 12px;
  color: var(--app-text-muted);
}

.fid-list {
  display: grid;
  grid-template-columns: auto 1fr;
  gap: 6px 10px;
  margin: 0;
  font-size: 12px;
}

.fid-list dt {
  color: var(--app-text-muted);
  white-space: nowrap;
}

.fid-list dd {
  min-width: 0;
  margin: 0;
  color: var(--app-text);
  word-break: break-all;
}

.fid-path {
  font-family: var(--app-mono-font, ui-monospace, SFMono-Regular, Menlo, monospace);
  font-size: 11.5px;
}

.fid-perm {
  margin-top: 16px;
  padding: 10px 12px;
  border: 1px solid var(--app-border);
  border-radius: var(--app-radius-md, 8px);
  background: var(--app-panel-bg);
}

.fid-perm-row {
  display: flex;
  align-items: center;
  gap: 4px;
  margin-top: 6px;
}

.fid-perm-row .el-checkbox {
  margin-right: 6px;
}

.fid-perm-role {
  width: 44px;
  flex-shrink: 0;
  font-size: 12px;
  color: var(--app-text-secondary);
}

.fid-perm-foot {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: 10px;
  font-size: 12px;
  color: var(--app-text-secondary);
}

.fm-bar-spacer {
  flex: 1;
}

.fid-hint {
  margin: 14px 0 0;
  font-size: 12px;
  color: var(--app-text-muted);
}
</style>
