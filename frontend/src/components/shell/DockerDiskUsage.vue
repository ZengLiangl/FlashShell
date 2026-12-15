<template>
  <div class="docker-disk">
    <div class="docker-disk-head" role="row">
      <span class="d1">类型</span>
      <span class="d2">数量</span>
      <span class="d3">活跃</span>
      <span class="d4">占用</span>
      <span class="d5">可回收</span>
    </div>
    <div v-for="row in rows" :key="row.type" class="docker-disk-row" role="row">
      <div class="d1">{{ row.typeLabel || row.type }}</div>
      <div class="d2 disk-num">{{ row.totalCount }}</div>
      <div class="d3 disk-num">{{ row.activeCount }}</div>
      <div class="d4 disk-num">{{ row.size || '—' }}</div>
      <div class="d5 disk-num">{{ row.reclaimable || '—' }}</div>
    </div>
  </div>
</template>

<script>
export default {
  name: 'DockerDiskUsage',
  props: {
    rows: { type: Array, default: () => [] },
  },
}
</script>

<style scoped>
.docker-disk { min-width: 560px; font-size: 13px; }
.docker-disk-head,
.docker-disk-row {
  display: grid;
  grid-template-columns: minmax(120px, 1.2fr) minmax(70px, 0.7fr) minmax(70px, 0.7fr) minmax(90px, 0.9fr) minmax(90px, 0.9fr);
  align-items: center;
  column-gap: 12px;
}
.docker-disk-head {
  padding: 0 12px;
  color: var(--fd-text-dim, #8a8f98);
  font-size: 12px;
  height: 34px;
  border-bottom: 1px solid var(--fd-border, rgba(255,255,255,0.08));
}
.docker-disk-row {
  padding: 10px 12px;
  border-bottom: 1px solid var(--fd-border, rgba(255,255,255,0.06));
}
.docker-disk-row:hover { background: var(--fd-hover, rgba(255,255,255,0.03)); }
.docker-disk-row > div { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.docker-disk-row .d1 { color: var(--fd-text, #e5e7eb); }
.disk-num { color: var(--fd-text-dim, #9ca3af); font-variant-numeric: tabular-nums; }
</style>
