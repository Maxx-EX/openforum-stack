<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { pushApi } from '@/api'
import { subscribeWebPush } from '@/pwa'
import { errorMessage, tokenStore } from '@/api/http'
import { useUiStore } from '@/stores/ui'
import { useI18n } from '@/i18n'

const ui = useUiStore()
const deferred = ref<any>(null)
const visible = ref(false)
const dismissed = ref(localStorage.getItem('of.pwa.dismissed') === '1')
const canPromptPush = computed(
  () => Boolean(tokenStore.access()) && typeof Notification !== 'undefined' && Notification.permission === 'default',
)

function onBeforeInstall(e: Event) {
  e.preventDefault()
  deferred.value = e
  if (!dismissed.value) visible.value = true
}

async function install() {
  if (!deferred.value) return
  deferred.value.prompt()
  await deferred.value.userChoice
  deferred.value = null
  visible.value = false
}

function dismiss() {
  visible.value = false
  dismissed.value = true
  localStorage.setItem('of.pwa.dismissed', '1')
}

async function enablePush() {
  try {
    const cfg = await pushApi.key()
    if (!cfg.enabled || !cfg.public_key) return ui.toast('服务器未配置 Web Push', 'info')
    const sub = await subscribeWebPush(cfg.public_key)
    if (!sub) return ui.toast('未获得通知权限', 'info')
    await pushApi.subscribe(sub.toJSON())
    ui.toast('已开启浏览器通知', 'success')
  } catch (err) {
    ui.toast(errorMessage(err), 'error')
  }
}

onMounted(() => window.addEventListener('beforeinstallprompt', onBeforeInstall))
onUnmounted(() => window.removeEventListener('beforeinstallprompt', onBeforeInstall))
const { t } = useI18n()
</script>

<template>
  <div v-if="visible" class="pwa glass">
    <span>{{ t('pwa.install') }}</span>
    <div class="row">
      <button class="btn btn--sm btn--ghost" @click="dismiss">{{ t('pwa.later') }}</button>
      <button class="btn btn--sm btn--primary" @click="install">{{ t('pwa.add') }}</button>
    </div>
  </div>
  <button v-if="canPromptPush" class="push" @click="enablePush">
    开启通知
  </button>
</template>

<style scoped>
.pwa {
  position: fixed; left: 16px; right: 16px; bottom: 16px; z-index: 120;
  display: flex; align-items: center; justify-content: space-between; gap: 12px;
  padding: 12px 14px; border-radius: 14px; font-size: 13px; box-shadow: var(--shadow);
}
.push {
  position: fixed; right: 16px; bottom: 84px; z-index: 90;
  border: 1px solid var(--line-strong); background: var(--bg-elev); color: var(--text-soft);
  border-radius: 999px; padding: 7px 14px; font-size: 12px; cursor: pointer;
}
@media (min-width: 961px) { .push { bottom: 20px; } }
</style>
