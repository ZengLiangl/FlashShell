<template>
  <div class="brand app-brand">
    <span class="brand-mark" :class="{ 'has-img': !!appIconPreview }" aria-hidden="true">
      <img v-if="appIconPreview" :src="appIconPreview" class="brand-mark-img" alt="" />
      <svg v-else viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round">
        <path d="M6.5 8.5 11.5 12l-5 3.5" />
        <path d="M13.5 16h4.5" />
      </svg>
    </span>
    <span class="brand-wordmark">FlashShell</span>
  </div>
</template>

<script>
import { useAppIcon } from '../../composables/useAppIcon'

export default {
  name: 'AppBrand',
  setup() {
    const { appIconPreview } = useAppIcon()
    return { appIconPreview }
  },
}
</script>

<style scoped>
.app-brand {
  flex-shrink: 0;
  -webkit-app-region: drag;
}

.brand-mark.has-img {
  background: transparent;
  box-shadow: none;
  padding: 0;
  overflow: visible;
}

.brand-mark-img {
  width: 26px;
  height: 26px;
  border-radius: 8px;
  object-fit: contain;
  display: block;
}
</style>
