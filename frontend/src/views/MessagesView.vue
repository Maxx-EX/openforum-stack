<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { chatApi, type Conversation, type Message } from '@/api'
import { errorMessage } from '@/api/http'
import UserAvatar from '@/components/UserAvatar.vue'
import EmptyState from '@/components/EmptyState.vue'
import { fromNow } from '@/utils/time'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'
import { socket } from '@/utils/socket'

const route = useRoute()
const router = useRouter()
const auth = useAuthStore()
const ui = useUiStore()

const convs = ref<Conversation[]>([])
const activeId = ref(0)
const messages = ref<Message[]>([])
const loading = ref(true)
const loadingMsgs = ref(false)
const draft = ref('')
const typing = ref('')
const scroller = ref<HTMLElement | null>(null)
const hasMore = ref(false)

type MsgTab = 'all' | 'official' | 'direct' | 'group'
const tab = ref<MsgTab>('all')

const isOfficial = (c: Conversation) => c.type === 'direct' && c.peer?.verified_type === 'official'
const isGroup = (c: Conversation) => c.type === 'group'

/** 官方号单独置顶分组：官方通知、公告、系统消息都从私信进来，不混在普通聊天里。 */
const officialConvs = computed(() => convs.value.filter(isOfficial))
const normalConvs = computed(() => convs.value.filter((c) => !isOfficial(c)))
const shownConvs = computed(() => {
  if (tab.value === 'official') return officialConvs.value
  if (tab.value === 'direct') return normalConvs.value.filter((c) => !isGroup(c))
  if (tab.value === 'group') return normalConvs.value.filter(isGroup)
  return convs.value
})
const tabCount = (t: MsgTab) => {
  if (t === 'official') return officialConvs.value.length
  if (t === 'direct') return normalConvs.value.filter((c) => !isGroup(c)).length
  if (t === 'group') return normalConvs.value.filter(isGroup).length
  return convs.value.length
}
const emptyHint = computed(() => {
  if (tab.value === 'official') return '官方账号还没给你发过消息。官方公告、审核结果都会从这里的私信发给你。'
  if (tab.value === 'group') return '还没有群聊，去群聊页建一个。'
  if (tab.value === 'direct') return '还没有私信，去别人主页点“私信”。'
  return '去别人的主页点“私信”开始聊天'
})

const active = computed(() => convs.value.find((c) => c.id === activeId.value) || null)
const peerName = (c: Conversation) => c.peer?.nickname || c.peer?.username || c.title || `会话 #${c.id}`

function uuid() {
  return crypto.randomUUID()
}

async function openConversation(id: number) {
  activeId.value = id
  loadingMsgs.value = true
  messages.value = []
  try {
    const res = await chatApi.messages(id, 0, 40)
    messages.value = res.items
    hasMore.value = res.has_more
    await scrollBottom()
    const last = messages.value[messages.value.length - 1]
    if (last) chatApi.read(id, last.id).catch(() => undefined)
    const conv = convs.value.find((c) => c.id === id)
    if (conv) conv.unread = 0
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    loadingMsgs.value = false
  }
}

async function loadMore() {
  const first = messages.value[0]
  if (!first) return
  const res = await chatApi.messages(activeId.value, first.id, 30)
  messages.value = [...res.items, ...messages.value]
  hasMore.value = res.has_more
}

async function scrollBottom() {
  await nextTick()
  if (scroller.value) scroller.value.scrollTop = scroller.value.scrollHeight
}

function send() {
  const body = draft.value.trim()
  if (!body || !activeId.value) return
  const clientId = uuid()
  const optimistic: Message = {
    id: -Date.now(),
    conversation_id: activeId.value,
    sender_id: auth.user?.id || 0,
    type: 'text',
    body,
    created_at: new Date().toISOString(),
    mine: true,
    client_msg_id: clientId,
  }
  messages.value.push(optimistic)
  draft.value = ''
  scrollBottom()
  if (socket.connected) {
    socket.send('message.send', { conversation_id: activeId.value, body, client_msg_id: clientId, type: 'text' })
  } else {
    chatApi
      .send(activeId.value, body, clientId)
      .then((m) => merge(m, clientId))
      .catch((e) => ui.toast(errorMessage(e), 'error'))
  }
}

function merge(msg: Message, clientId?: string) {
  const key = clientId || msg.client_msg_id
  const idx = messages.value.findIndex((m) => m.id === msg.id || (key && m.client_msg_id === key))
  if (idx >= 0) messages.value[idx] = msg
  else if (msg.conversation_id === activeId.value) {
    messages.value.push(msg)
    scrollBottom()
  }
  const conv = convs.value.find((c) => c.id === msg.conversation_id)
  if (conv) conv.last_message = msg
}

function onKey(e: KeyboardEvent) {
  if (e.key === 'Enter' && !e.shiftKey) {
    e.preventDefault()
    send()
  }
}

let offs: Array<() => void> = []

onMounted(async () => {
  try {
    convs.value = await chatApi.conversations()
    const wanted = Number(route.query.c || 0)
    if (wanted) openConversation(wanted)
    else if (convs.value.length) openConversation(convs.value[0].id)
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    loading.value = false
  }
  if (!socket.connected) socket.connect()
  offs = [
    socket.on('message', (payload: any) => {
      const msg: Message | undefined = payload?.message || payload
      if (msg && msg.conversation_id) merge(msg)
    }),
    socket.on('message.ack', (payload: any) => {
      if (payload?.message) merge(payload.message, payload.client_msg_id)
    }),
    socket.on('message.failed', (payload: any) => {
      ui.toast(payload?.error || '消息发送失败', 'error')
      messages.value = messages.value.filter((m) => m.client_msg_id !== payload?.client_msg_id)
    }),
    socket.on('typing', (payload: any) => {
      if (payload?.conversation_id !== activeId.value) return
      typing.value = '对方正在输入…'
      window.setTimeout(() => (typing.value = ''), 3000)
    }),
  ]
})

onUnmounted(() => offs.forEach((off) => off()))

watch(
  () => route.query.c,
  (v) => {
    const id = Number(v || 0)
    if (id && id !== activeId.value) openConversation(id)
  },
)
</script>

<template>
  <div class="page messages">
    <div v-if="loading" class="card card--pad faint">加载中…</div>
    <div v-else class="msg">
      <aside class="msg__list card">
        <header class="msg__list-head">
          <h3 style="margin: 0">消息</h3>
          <router-link to="/notifications" class="pill">通知</router-link>
        </header>
        <div class="tabs">
          <button
            v-for="t in (['all', 'official', 'direct', 'group'] as MsgTab[])"
            :key="t"
            class="tab"
            :class="{ on: tab === t }"
            @click="tab = t"
          >
            {{ { all: '全部', official: '官方', direct: '私信', group: '群聊' }[t] }}
            <span class="tab__n">{{ tabCount(t) }}</span>
          </button>
        </div>
        <EmptyState v-if="!shownConvs.length" title="这里还没有会话" :hint="emptyHint" />
        <ul v-else class="convs">
          <li
            v-for="c in shownConvs"
            :key="c.id"
            class="conv"
            :class="{ on: c.id === activeId }"
            @click="router.replace({ query: { c: c.id } })"
          >
            <UserAvatar :src="c.peer?.avatar_url || c.avatar_url" :name="peerName(c)" :size="40" />
            <div class="grow" style="min-width: 0">
              <div class="row row--between" style="gap: 6px">
                <strong class="conv__name">
                  {{ peerName(c) }}
                  <span v-if="isOfficial(c)" class="conv__official">官方</span>
                  <span v-else-if="isGroup(c)" class="conv__tag">群</span>
                </strong>
                <span class="faint" style="font-size: 11.5px">{{ c.last_message ? fromNow(c.last_message.created_at) : '' }}</span>
              </div>
              <p class="conv__preview">{{ c.last_message?.body || '开始对话吧' }}</p>
            </div>
            <span v-if="c.unread" class="conv__unread">{{ c.unread }}</span>
          </li>
        </ul>
      </aside>

      <section class="msg__pane card">
        <template v-if="active">
          <header class="msg__pane-head">
            <div class="row">
              <UserAvatar :src="active.peer?.avatar_url || active.avatar_url" :name="peerName(active)" :size="32" />
              <div>
                <strong>{{ peerName(active) }}</strong>
                <div class="faint" style="font-size: 11.5px">{{ active.type === 'direct' ? '私信' : `${active.member_count || 0} 人群聊` }}</div>
              </div>
            </div>
            <router-link v-if="active.peer" :to="`/u/${active.peer.username}`" class="btn btn--sm btn--ghost">查看主页</router-link>
          </header>

          <div ref="scroller" class="msg__scroll">
            <div v-if="hasMore" class="center">
              <button class="btn btn--sm" @click="loadMore">加载更早消息</button>
            </div>
            <EmptyState v-if="!messages.length && !loadingMsgs" title="还没有消息" hint="说点什么吧" />
            <div v-for="m in messages" :key="m.id" class="bubble-row" :class="{ mine: m.mine }">
              <UserAvatar v-if="!m.mine" :src="m.sender_avatar" :name="m.sender_name" :size="28" />
              <div class="bubble" :class="{ mine: m.mine }">
                <span v-if="!m.mine && active.type !== 'direct'" class="bubble__who">{{ m.sender_name }}</span>
                <p>{{ m.body }}</p>
                <time>{{ fromNow(m.created_at) }}</time>
              </div>
            </div>
          </div>

          <div class="msg__composer">
            <span v-if="typing" class="faint" style="font-size: 12px">{{ typing }}</span>
            <textarea
              v-model="draft"
              class="input"
              rows="1"
              placeholder="输入消息，Enter 发送，Shift+Enter 换行"
              @keydown="onKey"
            />
            <button class="btn btn--primary" :disabled="!draft.trim()" @click="send">发送</button>
          </div>
        </template>
        <EmptyState v-else title="选择一个会话" hint="左侧列表里挑一个开始聊天" />
      </section>
    </div>
  </div>
</template>

<style scoped>
.msg { display: grid; grid-template-columns: 300px minmax(0, 1fr); gap: 14px; height: calc(100vh - var(--header-h) - 84px); }
.msg__list { display: flex; flex-direction: column; overflow: hidden; }
.msg__list-head { display: flex; align-items: center; justify-content: space-between; padding: 14px 14px 10px; }
.convs { list-style: none; margin: 0; padding: 0 8px 8px; overflow-y: auto; }
.conv { display: flex; align-items: center; gap: 10px; padding: 10px; border-radius: 12px; cursor: pointer; }
.conv:hover { background: var(--bg-soft); }
.conv.on { background: rgba(110, 231, 183, 0.1); }
.conv__name { font-size: 13.5px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.conv__preview { margin: 0; font-size: 12.5px; color: var(--text-faint); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.tabs { display: flex; gap: 4px; padding: 0 12px 8px; }
.tab { border: 0; background: transparent; color: var(--text-soft); font-size: 12.5px; padding: 5px 9px; border-radius: 999px; cursor: pointer; display: inline-flex; align-items: center; gap: 4px; }
.tab.on { background: var(--bg-soft); color: var(--text); }
.tab__n { font-size: 10.5px; color: var(--text-faint); }
.conv__official { font-size: 10px; padding: 1px 5px; border-radius: 4px; color: #6ee7b7; border: 1px solid rgba(110, 231, 183, 0.4); margin-left: 4px; vertical-align: 1px; }
.conv__tag { font-size: 10px; color: var(--text-faint); border: 1px solid var(--line); border-radius: 4px; padding: 1px 4px; margin-left: 4px; }
.conv__unread { min-width: 18px; height: 18px; padding: 0 5px; border-radius: 999px; background: var(--danger); color: #fff; font-size: 11px; display: grid; place-items: center; }
.msg__pane { display: flex; flex-direction: column; overflow: hidden; }
.msg__pane-head { display: flex; align-items: center; justify-content: space-between; padding: 12px 16px; border-bottom: 1px solid var(--line); }
.msg__scroll { flex: 1; overflow-y: auto; padding: 16px; display: flex; flex-direction: column; gap: 10px; }
.center { display: flex; justify-content: center; }
.bubble-row { display: flex; align-items: flex-end; gap: 8px; max-width: 78%; }
.bubble-row.mine { align-self: flex-end; flex-direction: row-reverse; }
.bubble { background: var(--bg-soft); border: 1px solid var(--line); padding: 9px 13px; border-radius: 14px 14px 14px 4px; font-size: 14px; }
.bubble.mine { background: rgba(110, 231, 183, 0.14); border-color: rgba(110, 231, 183, 0.28); border-radius: 14px 14px 4px 14px; }
.bubble p { margin: 0; white-space: pre-wrap; word-break: break-word; }
.bubble time { display: block; margin-top: 4px; font-size: 10.5px; color: var(--text-faint); text-align: right; }
.bubble__who { display: block; font-size: 11px; color: var(--accent); margin-bottom: 2px; }
.msg__composer { display: flex; align-items: flex-end; gap: 8px; padding: 12px; border-top: 1px solid var(--line); }
.msg__composer .input { resize: none; max-height: 120px; }
@media (max-width: 860px) {
  .msg { grid-template-columns: 1fr; height: auto; }
  .msg__list { max-height: 260px; }
  .msg__pane { height: calc(100vh - var(--header-h) - 360px); min-height: 420px; }
}
</style>
