<template>
  <div class="brand app-brand">
    <span class="brand-mark" :class="{ 'has-img': !!appIconPreview }" aria-hidden="true">
      <img v-if="appIconPreview" :src="appIconPreview" class="brand-mark-img" alt="" />
      <svg v-else viewBox="0 0 24 24" fill="currentColor">
        <path d="M13.2 2 3 14h6.5l-1 8L20 10h-6.5l-.3-8z" />
      </svg>
    </span>
    FlashShell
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
  width: 22px;
  height: 22px;
  border-radius: 5px;
  object-fit: contain;
  display: block;
}
</style>
