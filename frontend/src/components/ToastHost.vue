<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'

interface Toast { id: number; message: string; type: 'success' | 'error' | 'info' }
const items = ref<Toast[]>([])
let seq = 0

function onToast(e: Event) {
  const { message, type } = (e as CustomEvent<{ message: string; type: Toast['type'] }>).detail
  const id = ++seq
  items.value.push({ id, message, type })
  window.setTimeout(() => (items.value = items.value.filter((t) => t.id !== id)), 3200)
}

onMounted(() => window.addEventListener('of:toast', onToast))
onUnmounted(() => window.removeEventListener('of:toast', onToast))
</script>

<template>
  <div class="toasts" aria-live="polite">
    <div v-for="t in items" :key="t.id" class="toast" :class="`toast--${t.type}`">{{ t.message }}</div>
  </div>
</template>

<style scoped>
.toasts {
  position: fixed; left: 50%; bottom: 84px; transform: translateX(-50%);
  display: flex; flex-direction: column; gap: 8px; z-index: 200; pointer-events: none;
}
.toast {
  padding: 10px 16px; border-radius: 999px; font-size: 13.5px; font-weight: 550;
  background: var(--bg-elev); border: 1px solid var(--line-strong); box-shadow: var(--shadow);
  animation: rise 0.18s ease;
}
.toast--success { border-color: rgba(110, 231, 183, 0.5); color: var(--accent); }
.toast--error { border-color: rgba(251, 113, 133, 0.5); color: var(--danger); }
@keyframes rise { from { opacity: 0; transform: translateY(6px); } }
</style>
