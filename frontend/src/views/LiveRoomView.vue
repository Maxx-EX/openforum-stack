<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import UserAvatar from '@/components/UserAvatar.vue'
import { liveApi, type LiveMessage, type LiveSession } from '@/api'
import { errorMessage } from '@/api/http'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'
import { useI18n } from '@/i18n'

const route = useRoute()
const auth = useAuthStore()
const ui = useUiStore()
const { t } = useI18n()

const room = ref<LiveSession | null>(null)
const messages = ref<LiveMessage[]>([])
const draft = ref('')
const sending = ref(false)
const chatEl = ref<HTMLElement | null>(null)
let timer: number | null = null

const id = computed(() => Number(route.params.id))
const isLive = computed(() => room.value?.status === 'live')
const canChat = computed(() => !!room.value && room.value.chat_enabled && isLive.value)

async function load() {
  try {
    room.value = await liveApi.detail(id.value)
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  }
}

async function loadMessages() {
  if (!room.value) return
  try {
    const res = await liveApi.messages(room.value.id)
    messages.value = res.items
    scrollBottom()
  } catch {
    /* a quiet chat poll should never shout */
  }
}

function scrollBottom() {
  nextTick(() => {
    if (chatEl.value) chatEl.value.scrollTop = chatEl.value.scrollHeight
  })
}

async function join() {
  if (!room.value) return
  try {
    await liveApi.join(room.value.id)
  } catch {
    /* viewer counters are decorative */
  }
}

async function toggleRemind() {
  if (!auth.isAuthed) return
  if (!room.value) return
  try {
    const res = room.value.reminded ? await liveApi.unremind(room.value.id) : await liveApi.remind(room.value.id)
    room.value.reminded = res.reminded
    room.value.reminder_count = res.reminder_count
    ui.toast(res.reminded ? '已预约，开播会通知你' : '已取消预约', 'success')
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  }
}

async function startLive() {
  if (!room.value) return
  try {
    room.value = await liveApi.start(room.value.id)
    ui.toast('已开播，预约的观众会收到通知', 'success')
    beginPolling()
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  }
}

async function endLive() {
  if (!room.value) return
  try {
    room.value = await liveApi.end(room.value.id)
    stopPolling()
    ui.toast('直播已结束', 'success')
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  }
}

async function send() {
  const text = draft.value.trim()
  if (!text || !room.value || sending.value) return
  sending.value = true
  try {
    const msg = await liveApi.send(room.value.id, text)
    messages.value = [...messages.value, msg]
    draft.value = ''
    scrollBottom()
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    sending.value = false
  }
}

function beginPolling() {
  stopPolling()
  timer = window.setInterval(() => {
    if (document.hidden) return
    loadMessages()
  }, 5000)
}

function stopPolling() {
  if (timer) window.clearInterval(timer)
  timer = null
}

watch(
  () => room.value?.status,
  (s) => {
    if (s === 'live') {
      loadMessages()
      beginPolling()
    } else {
      stopPolling()
    }
  },
)

onMounted(async () => {
  await load()
  if (room.value) {
    join()
    if (room.value.status === 'live') {
      await loadMessages()
      beginPolling()
    }
  }
})

onBeforeUnmount(stopPolling)
</script>

<template>
  <div v-if="room" class="page">
    <div class="row row--between wrap" style="margin-bottom: 12px">
      <router-link to="/live" class="btn btn--ghost btn--sm">← {{ t('live.title') }}</router-link>
      <div class="row wrap" style="gap: 8px">
        <a v-if="room.embed_url" :href="room.embed_url" target="_blank" rel="noopener noreferrer" class="btn btn--sm">
          在源站打开
        </a>
        <button v-if="room.is_host && room.status === 'scheduled'" class="btn btn--primary btn--sm" @click="startLive">
          {{ t('live.goLive') }}
        </button>
        <button v-if="room.can_manage && room.status === 'live'" class="btn btn--danger btn--sm" @click="endLive">
          {{ t('live.endLive') }}
        </button>
        <button
          v-if="auth.isAuthed && !room.is_host && room.status !== 'ended'"
          class="btn btn--sm"
          :class="{ 'btn--primary': !room.reminded }"
          @click="toggleRemind"
        >
          {{ room.reminded ? `✓ ${t('live.reminded')}` : t('live.remind') }} · {{ room.reminder_count }}
        </button>
      </div>
    </div>

    <div class="live-layout">
      <section>
        <div class="card" style="overflow: hidden">
          <div class="stage">
            <iframe
              v-if="isLive && room.embeddable"
              :src="room.embed_url"
              class="stage__frame"
              allow="autoplay; fullscreen; picture-in-picture"
              allowfullscreen
              referrerpolicy="no-referrer"
            ></iframe>
            <div v-else class="stage__placeholder">
              <div style="font-size: 40px; opacity: 0.5">◉</div>
              <p class="faint" style="margin: 8px 0 0; font-size: 13px">
                {{ isLive ? '这场直播没有可嵌入的播放器，点上面的「在源站打开」观看。' : room.status === 'ended' ? '直播已结束' : '还没开播，先预约，开播时通知你。' }}
              </p>
            </div>
            <span v-if="isLive" class="pill pill--ok" style="position: absolute; left: 14px; top: 14px">
              ● {{ t('live.onAir') }} · {{ room.viewer_count }} {{ t('live.viewers') }}
            </span>
          </div>
          <div style="padding: 16px 18px 18px">
            <h1 style="margin: 0 0 6px; font-size: 20px">{{ room.title }}</h1>
            <p v-if="room.summary" class="muted" style="margin: 0 0 12px; font-size: 14px">{{ room.summary }}</p>
            <div class="row" style="gap: 10px">
              <UserAvatar :src="room.host_avatar" :name="room.host_name" :size="28" />
              <div>
                <div style="font-size: 14px">{{ room.host_name }}</div>
                <div class="faint" style="font-size: 12px">
                  {{ room.reminder_count }} {{ t('live.reminders') }}
                  <span v-if="room.starts_at"> · {{ new Date(room.starts_at).toLocaleString() }}</span>
                </div>
              </div>
            </div>
          </div>
        </div>
      </section>

      <aside class="card chat">
        <div class="chat__head">{{ t('live.chat') }}</div>
        <div ref="chatEl" class="chat__list">
          <p v-if="!messages.length" class="faint" style="font-size: 13px; text-align: center; margin: 24px 0">
            {{ canChat ? '还没有人说话，来第一条。' : t('live.chatClosed') }}
          </p>
          <div v-for="m in messages" :key="m.id" class="chat__line">
            <UserAvatar :src="m.avatar_url" :name="m.username" :size="20" />
            <div style="min-width: 0">
              <div class="faint" style="font-size: 11px">{{ m.username }}</div>
              <div style="font-size: 13px; word-break: break-word">{{ m.content }}</div>
            </div>
          </div>
        </div>
        <div class="chat__compose">
          <input
            v-model="draft"
            class="input"
            maxlength="300"
            :disabled="!canChat"
            :placeholder="canChat ? '说点什么…' : t('live.chatClosed')"
            @keyup.enter="send"
          />
          <button class="btn btn--primary btn--sm" :disabled="!canChat || !draft.trim() || sending" @click="send">发送</button>
        </div>
      </aside>
    </div>
  </div>
</template>

<style scoped>
.live-layout { display: grid; grid-template-columns: minmax(0, 1fr) 340px; gap: 16px; align-items: start; }
.stage { position: relative; aspect-ratio: 16 / 9; background: #05070a; }
.stage__frame { width: 100%; height: 100%; border: 0; display: block; }
.stage__placeholder { height: 100%; display: flex; flex-direction: column; align-items: center; justify-content: center; color: var(--text-faint); }
.chat { display: flex; flex-direction: column; height: 520px; }
.chat__head { padding: 12px 16px; border-bottom: 1px solid var(--line); font-size: 14px; font-weight: 600; }
.chat__list { flex: 1 1 auto; overflow-y: auto; padding: 12px 16px; display: flex; flex-direction: column; gap: 10px; }
.chat__line { display: flex; gap: 8px; align-items: flex-start; }
.chat__compose { display: flex; gap: 8px; padding: 10px; border-top: 1px solid var(--line); }
.chat__compose .input { height: 36px; padding: 0 12px; }
@media (max-width: 900px) {
  .live-layout { grid-template-columns: 1fr; }
  .chat { height: 420px; }
}
</style>
