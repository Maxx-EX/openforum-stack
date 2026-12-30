<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import EmptyState from '@/components/EmptyState.vue'
import SkeletonList from '@/components/SkeletonList.vue'
import UserAvatar from '@/components/UserAvatar.vue'
import { liveApi, type LiveSession } from '@/api'
import { errorMessage } from '@/api/http'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'
import { useI18n } from '@/i18n'

const auth = useAuthStore()
const ui = useUiStore()
const router = useRouter()
const { t } = useI18n()

const items = ref<LiveSession[]>([])
const loading = ref(true)
const filter = ref<'all' | 'live' | 'scheduled' | 'ended'>('all')
const showForm = ref(false)
const saving = ref(false)

const form = ref({
  title: '',
  summary: '',
  provider: 'custom',
  embed_url: '',
  starts_at: '',
  chat_enabled: true,
})

const providers = [
  { value: 'custom', label: '自建 / OBS 推流地址' },
  { value: 'bilibili', label: '哔哩哔哩' },
  { value: 'youtube', label: 'YouTube' },
  { value: 'twitch', label: 'Twitch' },
  { value: 'douyin', label: '抖音' },
  { value: 'kuaishou', label: '快手' },
]

const visible = computed(() => {
  if (filter.value === 'all') return items.value
  return items.value.filter((x) => x.status === filter.value)
})

const counts = computed(() => ({
  live: items.value.filter((x) => x.status === 'live').length,
  scheduled: items.value.filter((x) => x.status === 'scheduled').length,
  ended: items.value.filter((x) => x.status === 'ended').length,
}))

async function load() {
  loading.value = true
  try {
    const res = await liveApi.list({ page: 1, page_size: 40 })
    items.value = res.items
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    loading.value = false
  }
}

function statusPill(x: LiveSession) {
  if (x.status === 'live') return { cls: 'pill--ok', text: t('live.onAir') }
  if (x.status === 'scheduled') return { cls: 'pill--warn', text: t('live.upcoming') }
  return { cls: '', text: t('live.ended') }
}

function when(x: LiveSession) {
  const raw = x.starts_at || x.started_at || x.created_at
  if (!raw) return ''
  const d = new Date(raw)
  return d.toLocaleString(undefined, { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' })
}

function openCreate() {
  if (!auth.isAuthed) {
    router.push({ name: 'login', query: { next: '/live' } })
    return
  }
  showForm.value = !showForm.value
}

async function submit() {
  if (saving.value) return
  saving.value = true
  try {
    const payload: Record<string, unknown> = {
      title: form.value.title,
      summary: form.value.summary,
      provider: form.value.provider,
      embed_url: form.value.embed_url,
      chat_enabled: form.value.chat_enabled,
    }
    if (form.value.starts_at) payload.starts_at = new Date(form.value.starts_at).toISOString()
    const room = await liveApi.create(payload)
    ui.toast('直播间已创建', 'success')
    router.push(`/live/${room.id}`)
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    saving.value = false
  }
}

onMounted(load)
</script>

<template>
  <div class="page">
    <div class="row row--between wrap" style="margin-bottom: 16px">
      <div>
        <h1 style="margin: 0 0 4px; font-size: 22px">{{ t('live.title') }}</h1>
        <p class="faint" style="margin: 0; font-size: 13px; max-width: 620px">{{ t('live.subtitle') }}</p>
      </div>
      <button class="btn btn--primary" @click="openCreate">＋ {{ t('live.goLive') }}</button>
    </div>

    <div v-if="showForm" class="card card--pad" style="margin-bottom: 16px">
      <div class="grid grid--2">
        <div class="field">
          <label>标题</label>
          <input v-model="form.title" class="input" maxlength="120" placeholder="例如：周五晚八点，一起改 OpenForum" />
        </div>
        <div class="field">
          <label>平台</label>
          <select v-model="form.provider" class="input">
            <option v-for="p in providers" :key="p.value" :value="p.value">{{ p.label }}</option>
          </select>
        </div>
      </div>
      <div class="field">
        <label>播放器 / 直播间地址（可嵌入的 https 地址，OBS 推流后填 CDN 播放页）</label>
        <input v-model="form.embed_url" class="input" placeholder="https://player.example.com/embed/xxxx" />
      </div>
      <div class="field">
        <label>简介</label>
        <textarea v-model="form.summary" class="textarea" style="min-height: 76px" maxlength="500" placeholder="这场直播聊什么？" />
      </div>
      <div class="grid grid--2">
        <div class="field">
          <label>开播时间（可留空，直接开播也可）</label>
          <input v-model="form.starts_at" class="input" type="datetime-local" />
        </div>
        <div class="field">
          <label>房间聊天</label>
          <label class="row" style="gap: 8px; font-size: 14px">
            <input v-model="form.chat_enabled" type="checkbox" /> 允许观众在房间里聊天
          </label>
        </div>
      </div>
      <div class="row" style="justify-content: flex-end">
        <button class="btn btn--ghost" @click="showForm = false">取消</button>
        <button class="btn btn--primary" :disabled="saving || form.title.trim().length < 2" @click="submit">
          {{ saving ? '创建中…' : '创建直播间' }}
        </button>
      </div>
    </div>

    <div class="row wrap" style="margin-bottom: 14px; gap: 8px">
      <button class="btn btn--sm" :class="{ 'btn--primary': filter === 'all' }" @click="filter = 'all'">全部</button>
      <button class="btn btn--sm" :class="{ 'btn--primary': filter === 'live' }" @click="filter = 'live'">
        {{ t('live.onAir') }} {{ counts.live ? `· ${counts.live}` : '' }}
      </button>
      <button class="btn btn--sm" :class="{ 'btn--primary': filter === 'scheduled' }" @click="filter = 'scheduled'">
        {{ t('live.upcoming') }} {{ counts.scheduled ? `· ${counts.scheduled}` : '' }}
      </button>
      <button class="btn btn--sm" :class="{ 'btn--primary': filter === 'ended' }" @click="filter = 'ended'">
        {{ t('live.ended') }}
      </button>
    </div>

    <SkeletonList v-if="loading" :count="3" />
    <template v-else>
      <EmptyState v-if="!visible.length" :title="t('live.empty')" :hint="t('live.emptyHint')" />
      <div v-else class="grid grid--2">
        <router-link v-for="x in visible" :key="x.id" :to="`/live/${x.id}`" class="card live-card">
          <div class="live-card__cover" :style="x.cover_url ? { backgroundImage: `url(${x.cover_url})` } : undefined">
            <span v-if="!x.cover_url" class="live-card__glyph">◉</span>
            <span class="pill" :class="statusPill(x).cls" style="position: absolute; left: 12px; top: 12px">{{ statusPill(x).text }}</span>
          </div>
          <div style="padding: 14px 16px 16px">
            <h3 style="margin: 0 0 6px; font-size: 16px">{{ x.title }}</h3>
            <p class="faint clamp2" style="margin: 0 0 10px; font-size: 13px; min-height: 34px">{{ x.summary || '—' }}</p>
            <div class="row row--between">
              <div class="row" style="gap: 8px; min-width: 0">
                <UserAvatar :src="x.host_avatar" :name="x.host_name" :size="22" />
                <span class="clamp1" style="font-size: 13px">{{ x.host_name }}</span>
              </div>
              <span class="faint" style="font-size: 12px">
                {{ x.status === 'ended' ? when(x) : `${x.viewer_count} ${t('live.viewers')}` }}
              </span>
            </div>
          </div>
        </router-link>
      </div>
    </template>
  </div>
</template>

<style scoped>
.live-card { display: block; overflow: hidden; color: inherit; text-decoration: none; transition: transform 0.14s ease, border-color 0.2s ease; }
.live-card:hover { transform: translateY(-2px); border-color: var(--line-strong); }
.live-card__cover { position: relative; aspect-ratio: 16 / 9; background: linear-gradient(135deg, rgba(110,231,183,0.14), rgba(96,165,250,0.12)); background-size: cover; background-position: center; display: grid; place-items: center; }
.live-card__glyph { font-size: 34px; color: var(--accent); opacity: 0.7; }
.clamp1 { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.clamp2 { display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
</style>
