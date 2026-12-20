<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import Hls from 'hls.js'

const props = withDefaults(
  defineProps<{ src: string; poster?: string; autoplay?: boolean; controls?: boolean; muted?: boolean; loop?: boolean }>(),
  { poster: '', autoplay: false, controls: true, muted: false, loop: false },
)
const emit = defineEmits<{ (e: 'progress', ratio: number): void }>()

const videoEl = ref<HTMLVideoElement | null>(null)
const failed = ref(false)
let hls: Hls | null = null

function attach() {
  const el = videoEl.value
  if (!el || !props.src) return
  const src = props.src
  // Safari and iOS play HLS natively; everything else goes through hls.js.
  if (el.canPlayType('application/vnd.apple.mpegurl')) {
    el.src = src
    return
  }
  if (!Hls.isSupported()) {
    failed.value = true
    return
  }
  hls?.destroy()
  hls = new Hls({
    maxBufferLength: 24,
    enableWorker: true,
    lowLatencyMode: false,
  })
  hls.loadSource(src)
  hls.attachMedia(el)
  hls.on(Hls.Events.ERROR, (_evt, data) => {
    if (data.fatal) failed.value = true
  })
}

function onTime() {
  const el = videoEl.value
  if (!el || !el.duration) return
  emit('progress', el.currentTime / el.duration)
}

onMounted(attach)
watch(() => props.src, attach)
onBeforeUnmount(() => hls?.destroy())
</script>

<template>
  <div class="player">
    <video
      ref="videoEl"
      class="player__video"
      :poster="poster"
      :controls="controls"
      :autoplay="autoplay"
      :muted="muted"
      :loop="loop"
      playsinline
      preload="metadata"
      @timeupdate="onTime"
    />
    <div v-if="failed" class="player__fallback">
      <p>该视频暂时无法播放</p>
      <a :href="src" target="_blank" rel="noopener" class="btn btn--sm">直接打开播放列表</a>
    </div>
  </div>
</template>

<style scoped>
.player { position: relative; border-radius: 14px; overflow: hidden; background: #000; }
.player__video { width: 100%; display: block; max-height: 76vh; aspect-ratio: 16 / 9; object-fit: contain; }
.player__fallback {
  position: absolute; inset: 0; display: grid; place-items: center; gap: 8px;
  background: rgba(0, 0, 0, 0.7); color: #fff; text-align: center; font-size: 14px;
}
</style>
