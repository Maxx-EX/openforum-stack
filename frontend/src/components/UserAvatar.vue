<script setup lang="ts">
import { computed, ref } from 'vue'

const props = withDefaults(defineProps<{ src?: string; name?: string; size?: number; square?: boolean }>(), {
  src: '',
  name: '',
  size: 40,
  square: false,
})

const broken = ref(false)
const initial = computed(() => (props.name || '?').trim().slice(0, 1).toUpperCase())
const hue = computed(() => {
  let h = 0
  for (const ch of props.name || 'of') h = (h * 31 + ch.charCodeAt(0)) % 360
  return h
})
</script>

<template>
  <span
    class="avatar"
    :class="{ 'avatar--square': square }"
    :style="{
      width: `${size}px`,
      height: `${size}px`,
      fontSize: `${Math.round(size * 0.42)}px`,
      background: `linear-gradient(140deg, hsl(${hue} 70% 46%), hsl(${(hue + 40) % 360} 70% 38%))`,
    }"
  >
    <img v-if="src && !broken" :src="src" :alt="name" @error="broken = true" />
    <span v-else>{{ initial }}</span>
  </span>
</template>

<style scoped>
.avatar {
  display: inline-grid; place-items: center; flex: none;
  border-radius: 50%; overflow: hidden; color: #fff; font-weight: 700;
  border: 1px solid rgba(255, 255, 255, 0.12);
}
.avatar--square { border-radius: 12px; }
.avatar img { width: 100%; height: 100%; object-fit: cover; }
</style>
