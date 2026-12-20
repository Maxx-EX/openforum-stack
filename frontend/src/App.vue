<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import AppShell from '@/layouts/AppShell.vue'
import ToastHost from '@/components/ToastHost.vue'
import PwaPrompt from '@/components/PwaPrompt.vue'
import { useAuthStore } from '@/stores/auth'
import { socket } from '@/utils/socket'

const route = useRoute()
const auth = useAuthStore()
const bare = computed(() => Boolean(route.meta.bare))
const booting = ref(true)

function onLogout() {
  auth.reset()
  socket.close()
}

onMounted(async () => {
  await auth.bootstrap()
  booting.value = false
  if (auth.isAuthed) socket.connect()
  window.addEventListener('of:logout', onLogout)
})
onUnmounted(() => window.removeEventListener('of:logout', onLogout))
</script>

<template>
  <div v-if="booting" class="boot">
    <div class="boot__mark">OF</div>
  </div>
  <template v-else>
    <router-view v-if="bare" v-slot="{ Component }">
      <component :is="Component" />
    </router-view>
    <AppShell v-else>
      <router-view v-slot="{ Component }">
        <transition name="fade" mode="out-in">
          <component :is="Component" />
        </transition>
      </router-view>
    </AppShell>
  </template>
  <PwaPrompt />
  <ToastHost />
</template>

<style scoped>
.boot {
  position: fixed;
  inset: 0;
  display: grid;
  place-items: center;
  background: var(--bg);
}
.boot__mark {
  width: 52px;
  height: 52px;
  border-radius: 16px;
  display: grid;
  place-items: center;
  font-weight: 800;
  letter-spacing: 0.04em;
  color: var(--accent-ink);
  background: linear-gradient(140deg, var(--accent), var(--accent-2));
  animation: pulse 1.4s ease-in-out infinite;
}
@keyframes pulse {
  50% { transform: scale(0.94); opacity: 0.75; }
}
.fade-enter-active, .fade-leave-active { transition: opacity 0.16s ease; }
.fade-enter-from, .fade-leave-to { opacity: 0; }
</style>
