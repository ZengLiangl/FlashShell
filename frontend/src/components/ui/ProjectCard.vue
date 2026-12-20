<template>
  <button
    type="button"
    class="project-card pc-v2"
    :class="`pc-tone-${Number(index || 0) % 3}`"
    @click="$emit('click', $event)"
  >
    <div class="pc-top">
      <span class="pc-icon">
        <slot name="icon">
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
            <rect x="4" y="3" width="16" height="18" rx="2" />
            <path d="M8 8h8M8 12h8M8 16h5" />
          </svg>
        </slot>
      </span>
      <span class="pc-index">FLOW {{ String(Number(index || 0) + 1).padStart(2, '0') }}</span>
    </div>
    <div class="pc-content">
      <div class="pc-name">{{ name }}</div>
      <div v-if="description" class="pc-desc">{{ description }}</div>
    </div>
    <div class="pc-foot">
      <span v-if="meta" class="pc-meta">{{ meta }}</span>
      <span class="pc-run">
        打开流水线
        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" aria-hidden="true">
          <path d="M5 12h14M13 6l6 6-6 6" stroke-linecap="round" stroke-linejoin="round" />
        </svg>
      </span>
    </div>
  </button>
</template>

<script>
export default {
  name: 'ProjectCard',
  props: {
    name: { type: String, required: true },
    description: { type: String, default: '' },
    meta: { type: String, default: '' },
    index: { type: Number, default: 0 },
  },
  emits: ['click'],
}
</script>

<style scoped>
.pc-v2 {
  --pc-accent: #18b9d6;
  --pc-wash: rgba(24, 185, 214, 0.1);
  position: relative;
  display: flex;
  flex-direction: column;
  gap: 0;
  width: 100%;
  min-width: 0;
  min-height: 166px;
  padding: 18px 20px 16px 22px;
  overflow: hidden;
  text-align: left;
  color: var(--cc-text, var(--fg));
  background: var(--cc-surface, var(--surface));
  border: 1px solid var(--cc-line, var(--border));
  border-radius: 18px;
  box-shadow: 0 1px 2px rgba(15, 23, 42, 0.035);
  transition:
    transform var(--motion-fast, 150ms) var(--ease-out, ease),
    border-color var(--motion-fast, 150ms) var(--ease-out, ease),
    box-shadow var(--motion-base, 200ms) var(--ease-out, ease);
}

.pc-v2.pc-tone-1 {
  --pc-accent: #5a7df7;
  --pc-wash: rgba(90, 125, 247, 0.1);
}

.pc-v2.pc-tone-2 {
  --pc-accent: #9b6bff;
  --pc-wash: rgba(155, 107, 255, 0.1);
}

.pc-v2::before {
  content: "";
  position: absolute;
  left: 0;
  top: 20px;
  bottom: 20px;
  width: 3px;
  border-radius: 0 3px 3px 0;
  background: var(--pc-accent);
}

.pc-v2:active {
  transform: translateY(0) scale(0.987);
}

.pc-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 15px;
}

.pc-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 36px;
  height: 36px;
  color: var(--pc-accent);
  background: var(--pc-wash);
  border: 1px solid color-mix(in srgb, var(--pc-accent) 20%, transparent);
  border-radius: 11px;
}

.pc-icon :deep(svg),
.pc-icon :deep(.el-icon) {
  width: 17px;
  height: 17px;
  font-size: 17px;
}

.pc-index {
  font-family: var(--font-mono, ui-monospace, monospace);
  font-size: 10px;
  font-weight: 600;
  letter-spacing: 0.11em;
  color: var(--cc-muted, var(--muted));
}

.pc-content {
  flex: 1;
  min-width: 0;
}

.pc-name {
  margin-bottom: 6px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 15.5px;
  font-weight: 650;
  line-height: 1.35;
  letter-spacing: -0.018em;
  color: var(--cc-text, var(--fg));
}

.pc-desc {
  display: -webkit-box;
  overflow: hidden;
  -webkit-box-orient: vertical;
  -webkit-line-clamp: 2;
  font-size: 12.5px;
  line-height: 1.65;
  color: var(--cc-muted, var(--muted));
}

.pc-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin-top: 14px;
  padding-top: 12px;
  border-top: 1px solid color-mix(in srgb, var(--cc-line, var(--border)) 82%, transparent);
}

.pc-meta {
  font-family: var(--font-mono, ui-monospace, monospace);
  font-size: 11px;
  color: var(--cc-muted, var(--muted));
}

.pc-run {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  flex-shrink: 0;
  margin-left: 0;
  opacity: 1;
  transform: none;
  font-size: 12px;
  font-weight: 600;
  color: var(--cc-text, var(--fg));
  transition: color var(--motion-fast, 150ms) var(--ease-out, ease);
}

.pc-run svg {
  width: 13px;
  height: 13px;
  transition: transform var(--motion-fast, 150ms) var(--ease-out, ease);
}

@media (hover: hover) and (pointer: fine) {
  .pc-v2:hover {
    transform: translateY(-2px);
    border-color: color-mix(in srgb, var(--pc-accent) 42%, var(--cc-line, var(--border)));
    box-shadow: 0 16px 32px -22px color-mix(in srgb, var(--pc-accent) 55%, transparent);
  }

  .pc-v2:hover .pc-run {
    color: var(--pc-accent);
  }

  .pc-v2:hover .pc-run svg {
    transform: translateX(2px);
  }
}

@media (prefers-reduced-motion: reduce) {
  .pc-v2,
  .pc-run svg {
    transition-duration: 0.01ms;
  }

  .pc-v2:hover,
  .pc-v2:active {
    transform: none;
  }
}
</style>
