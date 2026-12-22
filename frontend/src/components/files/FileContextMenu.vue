<template>
  <Teleport to="body">
    <ul
      v-if="visible"
      ref="menuRef"
      class="fm-ctx-menu"
      :style="{ left: pos.x + 'px', top: pos.y + 'px' }"
      @mousedown.stop
      @contextmenu.prevent
    >
      <template v-for="item in items" :key="item.key">
        <li v-if="item.divider" class="sep" />
        <li
          v-else
          :class="{ danger: item.danger, disabled: item.disabled }"
          @click="onPick(item)"
        >
          {{ item.label }}
        </li>
      </template>
    </ul>
  </Teleport>
</template>

<script>
import { nextTick, onBeforeUnmount, reactive, ref, watch } from 'vue'

export default {
  name: 'FileContextMenu',
  props: {
    visible: { type: Boolean, default: false },
    x: { type: Number, default: 0 },
    y: { type: Number, default: 0 },
    /** [{ key, label, danger?, disabled? } | { divider: true, key }] */
    items: { type: Array, default: () => [] },
  },
  emits: ['select', 'close'],
  setup(props, { emit }) {
    const menuRef = ref(null)
    const pos = reactive({ x: 0, y: 0 })

    const close = () => emit('close')
    const onDocDown = () => {
      if (props.visible) close()
    }
    const onKey = (e) => {
      if (e.key === 'Escape' && props.visible) close()
    }

    watch(
      () => props.visible,
      async (v) => {
        if (!v) {
          document.removeEventListener('mousedown', onDocDown)
          window.removeEventListener('keydown', onKey)
          return
        }
        pos.x = props.x
        pos.y = props.y
        document.addEventListener('mousedown', onDocDown)
        window.addEventListener('keydown', onKey)
        await nextTick()
        const rect = menuRef.value?.getBoundingClientRect()
        if (!rect) return
        const pad = 8
        if (pos.x + rect.width > window.innerWidth - pad) pos.x = Math.max(pad, window.innerWidth - rect.width - pad)
        if (pos.y + rect.height > window.innerHeight - pad) pos.y = Math.max(pad, window.innerHeight - rect.height - pad)
      },
    )

    onBeforeUnmount(() => {
      document.removeEventListener('mousedown', onDocDown)
      window.removeEventListener('keydown', onKey)
    })

    const onPick = (item) => {
      if (item.disabled) return
      close()
      emit('select', item.key)
    }

    return { menuRef, pos, onPick }
  },
}
</script>

<style scoped>
.fm-ctx-menu {
  position: fixed;
  z-index: 3000;
  min-width: 176px;
  margin: 0;
  padding: 5px;
  list-style: none;
  border-radius: var(--app-radius-md, 8px);
  border: 1px solid var(--material-hairline, var(--app-border));
  background: var(--material-popover-bg, var(--app-panel-bg));
  backdrop-filter: var(--material-popover-blur, blur(20px) saturate(170%));
  -webkit-backdrop-filter: var(--material-popover-blur, blur(20px) saturate(170%));
  box-shadow: 0 12px 32px -10px rgba(0, 0, 0, 0.4);
  font-size: 12.5px;
  color: var(--app-text);
}

.fm-ctx-menu li {
  padding: 5px 10px;
  border-radius: var(--app-radius-sm, 6px);
  cursor: pointer;
  white-space: nowrap;
}

.fm-ctx-menu li:hover {
  background: var(--app-accent-color);
  color: #fff;
}

.fm-ctx-menu li.danger {
  color: var(--el-color-danger);
}

.fm-ctx-menu li.danger:hover {
  background: var(--el-color-danger);
  color: #fff;
}

.fm-ctx-menu li.disabled {
  opacity: 0.45;
  pointer-events: none;
}

.fm-ctx-menu li.sep {
  height: 1px;
  margin: 4px 6px;
  padding: 0;
  background: color-mix(in oklch, var(--app-border) 80%, transparent);
  pointer-events: none;
}
</style>
