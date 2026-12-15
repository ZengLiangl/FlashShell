<template>
  <div class="docker-img-table">
    <div class="docker-img-head" role="row">
      <span class="i1">仓库</span>
      <span class="i2">标签</span>
      <span class="i3">镜像 ID</span>
      <span class="i4">大小</span>
      <span class="i5">创建时间</span>
      <span class="i6">使用中</span>
    </div>
    <div v-for="img in images" :key="img.id + ':' + img.repository + ':' + img.tag" class="docker-img-row" role="row">
      <div class="i1 img-mono" :title="img.repository">{{ displayRepo(img.repository) }}</div>
      <div class="i2 img-mono">{{ img.tag }}</div>
      <div class="i3 img-mono" :title="img.id">{{ shortImageId(img.id, 12) }}</div>
      <div class="i4 img-num">{{ img.size || '—' }}</div>
      <div class="i5 img-dim">{{ img.createdText || '—' }}</div>
      <div class="i6">
        <span v-if="img.inUse" class="img-inuse">{{ (img.containers || []).length }}</span>
        <span v-else class="img-unused">未使用</span>
      </div>
    </div>
  </div>
</template>

<script>
import { shortImageId } from '../../utils/dockerFormat'

export default {
  name: 'DockerImageTable',
  props: {
    images: { type: Array, default: () => [] },
  },
  setup() {
    return { shortImageId }
  },
  methods: {
    displayRepo(repo) {
      return repo && repo !== '<none>' ? repo : '—'
    },
  },
}
</script>

<style scoped>
.docker-img-table { min-width: 860px; font-size: 13px; }
.docker-img-head,
.docker-img-row {
  display: grid;
  grid-template-columns: minmax(160px, 2fr) minmax(90px, 0.8fr) minmax(110px, 1fr) minmax(80px, 0.8fr) minmax(150px, 1.4fr) minmax(80px, 0.7fr);
  align-items: center;
  column-gap: 12px;
}
.docker-img-head {
  padding: 0 12px;
  color: var(--fd-text-dim, #8a8f98);
  font-size: 12px;
  height: 34px;
  border-bottom: 1px solid var(--fd-border, rgba(255,255,255,0.08));
}
.docker-img-row {
  padding: 9px 12px;
  border-bottom: 1px solid var(--fd-border, rgba(255,255,255,0.06));
}
.docker-img-row:hover { background: var(--fd-hover, rgba(255,255,255,0.03)); }
.docker-img-head > span,
.docker-img-row > div { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.img-mono {
  color: var(--fd-text, #e5e7eb);
  font-family: var(--fd-mono, ui-monospace, Menlo, monospace);
  font-size: 12px;
}
.img-num { color: var(--fd-text, #e5e7eb); font-variant-numeric: tabular-nums; }
.img-dim { color: var(--fd-text-dim, #9ca3af); font-size: 12px; }
.img-inuse { color: var(--fd-accent, #60a5fa); font-variant-numeric: tabular-nums; }
.img-unused { color: var(--fd-text-dim, #6b7280); font-size: 12px; }
</style>
