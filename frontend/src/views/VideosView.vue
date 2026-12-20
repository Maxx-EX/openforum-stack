<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import VideoPlayer from '@/components/VideoPlayer.vue'
import EmptyState from '@/components/EmptyState.vue'
import { videoApi, type Video } from '@/api'
import { errorMessage } from '@/api/http'
import { compactNumber, fromNow } from '@/utils/time'
import { useUiStore } from '@/stores/ui'

const route = useRoute()
const ui = useUiStore()

const videos = ref<Video[]>([])
const loading = ref(true)
const sort = ref<'new' | 'hot'>('new')
const selected = ref<Video | null>(null)
const playUrl = ref('')

const activeId = computed(() => Number(route.params.id || 0))

async function load() {
  loading.value = true
  try {
    const res = await videoApi.list({ sort: sort.value, page: 1, page_size: 24 })
    videos.value = res.items
    if (activeId.value) await open(videos.value.find((v) => v.id === activeId.value) || null, false)
    else if (videos.value.length) await open(videos.value[0], false)
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    loading.value = false
  }
}

async function open(v: Video | null, scroll = true) {
  if (!v) return
  selected.value = v
  try {
    const detail = await videoApi.detail(v.id)
    playUrl.value = detail.play_url || v.play_url || ''
  } catch (e) {
    playUrl.value = v.play_url || ''
  }
  if (scroll && window.innerWidth < 960) window.scrollTo({ top: 0, behavior: 'smooth' })
}

onMounted(load)
</script>

<template>
  <div class="page videos">
    <div class="row row--between" style="margin-bottom: 14px">
      <div>
        <h1 style="margin-bottom: 2px">视频</h1>
        <p class="faint" style="margin: 0; font-size: 13px">分片上传 · FFmpeg 转码 · HLS 播放</p>
      </div>
      <div class="seg">
        <button :class="{ on: sort === 'new' }" @click="sort = 'new'; load()">最新</button>
        <button :class="{ on: sort === 'hot' }" @click="sort = 'hot'; load()">热门</button>
      </div>
    </div>

    <div v-if="loading" class="card card--pad faint">加载中…</div>
    <EmptyState v-else-if="!videos.length" title="还没有已发布的视频" hint="带 video.upload 权限的账号可以上传" />
    <div v-else class="videos__grid">
      <div class="videos__stage">
        <VideoPlayer v-if="playUrl" :src="playUrl" :poster="selected?.cover_url" controls />
        <div v-else class="card card--pad faint">该视频尚未完成转码。</div>
        <div v-if="selected" class="card card--pad" style="margin-top: 12px">
          <h2 style="font-size: 18px; margin-bottom: 6px">{{ selected.title }}</h2>
          <p class="faint" style="font-size: 12.5px; margin: 0 0 8px">
            {{ selected.author_name }} · {{ fromNow(selected.created_at) }} · {{ compactNumber(selected.play_count || 0) }} 播放
          </p>
          <p v-if="selected.description" class="muted" style="font-size: 14px; white-space: pre-wrap; margin: 0">{{ selected.description }}</p>
        </div>
      </div>

      <aside class="videos__list card">
        <div
          v-for="v in videos"
          :key="v.id"
          class="vitem"
          :class="{ on: selected?.id === v.id }"
          @click="open(v)"
        >
          <div class="vitem__thumb">
            <img v-if="v.cover_url" :src="v.cover_url" :alt="v.title" loading="lazy" />
            <span v-if="v.duration" class="vitem__dur">{{ Math.floor(v.duration / 60) }}:{{ String(Math.floor(v.duration % 60)).padStart(2, '0') }}</span>
          </div>
          <div class="grow" style="min-width: 0">
            <strong class="vitem__title">{{ v.title }}</strong>
            <span class="faint" style="font-size: 11.5px">{{ v.author_name }}</span>
          </div>
        </div>
      </aside>
    </div>
  </div>
</template>

<style scoped>
.videos__grid { display: grid; grid-template-columns: minmax(0, 1fr) 320px; gap: 14px; align-items: start; }
.videos__stage { min-width: 0; }
.videos__list { max-height: 72vh; overflow-y: auto; padding: 8px; }
.vitem { display: flex; gap: 10px; padding: 8px; border-radius: 12px; cursor: pointer; align-items: center; }
.vitem:hover { background: var(--bg-soft); }
.vitem.on { background: rgba(110, 231, 183, 0.1); }
.vitem__thumb { position: relative; width: 92px; aspect-ratio: 16 / 10; flex: none; border-radius: 8px; overflow: hidden; background: var(--bg-soft); }
.vitem__thumb img { width: 100%; height: 100%; object-fit: cover; }
.vitem__dur { position: absolute; right: 4px; bottom: 4px; font-size: 10px; padding: 1px 4px; border-radius: 4px; background: rgba(0, 0, 0, 0.7); color: #fff; }
.vitem__title { display: block; font-size: 13px; line-height: 1.35; display: -webkit-box; -webkit-line-clamp: 2; line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
.seg { display: inline-flex; padding: 3px; border-radius: 999px; background: var(--bg-soft); }
.seg button { border: 0; background: transparent; color: var(--text-soft); padding: 5px 12px; border-radius: 999px; font-size: 12.5px; cursor: pointer; }
.seg button.on { background: var(--bg-elev); color: var(--text); }
@media (max-width: 960px) {
  .videos__grid { grid-template-columns: 1fr; }
  .videos__list { max-height: none; }
}
</style>
