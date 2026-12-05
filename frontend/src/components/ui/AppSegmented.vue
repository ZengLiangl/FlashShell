<template>
  <div ref="rootRef" class="seg" :class="{ 'has-thumb': thumb.visible, 'is-ready': ready }" role="tablist" :aria-label="ariaLabel">
    <span
      class="seg-thumb"
      :style="{
        width: `${thumb.width}px`,
        transform: `translate3d(${thumb.x}px, 0, 0)`,
        opacity: thumb.visible ? 1 : 0,
      }"
      aria-hidden="true"
    />
    <button
      v-for="opt in options"
      :key="opt.value"
      type="button"
      role="tab"
      :data-seg-val="opt.value"
      :class="{ active: modelValue === opt.value }"
      :aria-selected="modelValue === opt.value"
      @click="$emit('update:modelValue', opt.value)"
    >
      <component :is="opt.icon" v-if="opt.icon" class="seg-icon" />
      <span>{{ opt.label }}</span>
      <span
        v-if="opt.dot && (opt.dotActive ?? modelValue === opt.value)"
        class="seg-dot dot on"
        aria-hidden="true"
      />
    </button>
  </div>
</template>

<script>
import { ref, reactive, watch, nextTick, onMounted, onUnmounted } from 'vue'

export default {
  name: 'AppSegmented',
  props: {
    modelValue: { type: String, default: '' },
    options: { type: Array, default: () => [] },
    ariaLabel: { type: String, default: '模式切换' },
  },
  emits: ['update:modelValue'],
  setup(props) {
    const rootRef = ref(null)
    const ready = ref(false)
    const thumb = reactive({ x: 2, width: 0, visible: false })
    let ro = null

    const syncThumb = () => {
      const root = rootRef.value
      if (!root || !props.modelValue) {
        thumb.visible = false
        return
      }
      const btn = root.querySelector(`button[data-seg-val="${CSS.escape(props.modelValue)}"]`)
      if (!btn || btn.offsetWidth <= 0) {
        thumb.visible = false
        return
      }
      thumb.x = btn.offsetLeft
      thumb.width = btn.offsetWidth
      thumb.visible = true
    }

    watch(
      () => [props.modelValue, props.options.map((o) => `${o.value}:${o.label}:${o.dotActive}`).join('|')],
      () => {
        nextTick(syncThumb)
      },
    )

    onMounted(() => {
      syncThumb()
      requestAnimationFrame(() => {
        syncThumb()
        ready.value = true
      })
      if (typeof ResizeObserver !== 'undefined' && rootRef.value) {
        ro = new ResizeObserver(() => syncThumb())
        ro.observe(rootRef.value)
      }
    })

    onUnmounted(() => {
      ro?.disconnect()
      ro = null
    })

    return { rootRef, thumb, ready }
  },
}
</script>

<style scoped>
.seg:not(.is-ready) .seg-thumb {
  transition: none !important;
}
.seg-icon {
  width: 13px;
  height: 13px;
  flex-shrink: 0;
}
.seg-dot {
  width: 6px;
  height: 6px;
}
</style>
