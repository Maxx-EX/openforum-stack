<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import PostCard from '@/components/PostCard.vue'
import UserAvatar from '@/components/UserAvatar.vue'
import EmptyState from '@/components/EmptyState.vue'
import { contentApi, type Post } from '@/api'
import { errorMessage } from '@/api/http'
import { useUiStore } from '@/stores/ui'

/**
 * 站内搜索页。后端一次返回帖子/用户/频道/视频/标签五组结果，
 * 这里负责把“搜到了什么、有多少、还能怎么改”讲清楚：
 * 计数器、输入联想、最近搜索、关键词高亮，缺一个都会让搜索显得很空。
 */
const route = useRoute()
const router = useRouter()
const ui = useUiStore()

type Kind = 'all' | 'posts' | 'users' | 'channels' | 'videos'
const kinds: { key: Kind; label: string }[] = [
  { key: 'all', label: '全部' },
  { key: 'posts', label: '帖子' },
  { key: 'users', label: '用户' },
  { key: 'channels', label: '频道' },
  { key: 'videos', label: '视频' },
]

const q = ref(String(route.query.q || ''))
const kind = ref<Kind>((String(route.query.kind || 'all') as Kind) || 'all')
const loading = ref(false)
const posts = ref<Post[]>([])
const users = ref<any[]>([])
const channels = ref<any[]>([])
const videos = ref<any[]>([])
const tags = ref<any[]>([])
const total = ref(0)
const elapsed = ref(0)
const searched = ref('')
const suggestions = ref<string[]>([])
const RECENT_KEY = 'of.search.recent'
const recent = ref<string[]>(readRecent())
const boxOpen = ref(false)

function readRecent(): string[] {
  try {
    const raw = JSON.parse(localStorage.getItem(RECENT_KEY) || '[]')
    return Array.isArray(raw) ? raw.filter((x) => typeof x === 'string').slice(0, 8) : []
  } catch {
    return []
  }
}

function remember(term: string) {
  const next = [term, ...recent.value.filter((x) => x.toLowerCase() !== term.toLowerCase())].slice(0, 8)
  recent.value = next
  localStorage.setItem(RECENT_KEY, JSON.stringify(next))
}

function forget() {
  recent.value = []
  localStorage.removeItem(RECENT_KEY)
}

/** Split text into matched / unmatched runs so the hit is visible without v-html. */
function highlight(text: string) {
  const term = searched.value.trim()
  const src = String(text || '')
  if (!term || !src) return [{ t: src, hit: false }]
  const parts: { t: string; hit: boolean }[] = []
  const lower = src.toLowerCase()
  const needle = term.toLowerCase()
  let i = 0
  while (i < src.length) {
    const at = lower.indexOf(needle, i)
    if (at < 0) {
      parts.push({ t: src.slice(i), hit: false })
      break
    }
    if (at > i) parts.push({ t: src.slice(i, at), hit: false })
    parts.push({ t: src.slice(at, at + needle.length), hit: true })
    i = at + needle.length
  }
  return parts
}

async function run() {
  const term = q.value.trim()
  if (!term) {
    posts.value = []
    users.value = []
    channels.value = []
    videos.value = []
    tags.value = []
    total.value = 0
    searched.value = ''
    return
  }
  loading.value = true
  boxOpen.value = false
  const t0 = performance.now()
  try {
    const res: any = await contentApi.search(term, kind.value)
    posts.value = res.posts || []
    users.value = res.users || []
    channels.value = res.channels || []
    videos.value = res.videos || []
    tags.value = res.tags || []
    total.value =
      res.total ?? posts.value.length + users.value.length + channels.value.length + videos.value.length
    searched.value = term
    elapsed.value = Math.max(1, Math.round(performance.now() - t0))
    if (total.value > 0) remember(term)
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    loading.value = false
  }
}

function submit() {
  const term = q.value.trim()
  if (!term) return
  router.replace({ name: 'search', query: { q: term, kind: kind.value } })
  run()
}

function pick(term: string) {
  q.value = term
  submit()
}

function selectKind(k: Kind) {
  kind.value = k
  if (q.value.trim()) {
    router.replace({ name: 'search', query: { q: q.value.trim(), kind: k } })
  }
  run()
}

let suggestTimer: number | null = null
function onInput() {
  boxOpen.value = true
  if (suggestTimer) window.clearTimeout(suggestTimer)
  const term = q.value.trim()
  if (term.length < 2) {
    suggestions.value = []
    return
  }
  suggestTimer = window.setTimeout(async () => {
    try {
      const rows = await contentApi.suggest(term)
      suggestions.value = (rows || []).slice(0, 6)
    } catch {
      suggestions.value = []
    }
  }, 220)
}

onMounted(() => {
  if (q.value.trim()) run()
})
watch(
  () => route.query.q,
  (v) => {
    q.value = String(v || '')
    run()
  },
)
watch(
  () => route.query.kind,
  (v) => {
    if (v && v !== kind.value) kind.value = v as Kind
  },
)

const counts = computed(() => ({
  posts: posts.value.length,
  users: users.value.length,
  channels: channels.value.length,
  videos: videos.value.length,
}))
const nothing = computed(() => !loading.value && searched.value !== '' && total.value === 0)
</script>

<template>
  <div class="page">
    <form class="searchbar card" @submit.prevent="submit">
      <input
        v-model="q"
        class="searchbar__input"
        placeholder="搜索帖子、用户、频道、视频…"
        autofocus
        aria-label="站内搜索"
        @input="onInput"
        @focus="boxOpen = true"
        @keydown.esc="boxOpen = false"
      />
      <button v-if="q" type="button" class="searchbar__clear" title="清空" @click="q = ''; suggestions = []; boxOpen = false">✕</button>
      <button class="btn btn--primary">搜索</button>
    </form>

    <div v-if="boxOpen && suggestions.length" class="suggest card">
      <button v-for="s in suggestions" :key="s" type="button" class="suggest__item" @click="pick(s)">
        <span class="suggest__icon">↗</span>{{ s }}
      </button>
    </div>

    <div class="seg" style="margin: 14px 0">
      <button
        v-for="k in kinds"
        :key="k.key"
        :class="{ on: kind === k.key }"
        @click="selectKind(k.key)"
      >
        {{ k.label }}
        <span v-if="k.key === 'posts' && counts.posts" class="seg__n">{{ counts.posts }}</span>
        <span v-else-if="k.key === 'users' && counts.users" class="seg__n">{{ counts.users }}</span>
        <span v-else-if="k.key === 'channels' && counts.channels" class="seg__n">{{ counts.channels }}</span>
        <span v-else-if="k.key === 'videos' && counts.videos" class="seg__n">{{ counts.videos }}</span>
      </button>
    </div>

    <p v-if="searched && !loading" class="meta faint">
      “{{ searched }}” 共 {{ total }} 条结果 · {{ elapsed }} ms
      <span v-if="recent.length" class="meta__sep">·</span>
      <button v-if="recent.length" class="meta__clear" type="button" @click="forget">清空搜索历史</button>
    </p>

    <div v-if="loading" class="card card--pad faint">搜索中…</div>
    <template v-else>
      <div v-if="nothing" class="card card--pad">
        <EmptyState title="没有找到匹配的内容" hint="换个更短的关键词，或试试只搜作者名 / 频道名" />
        <div v-if="tags.length" class="tags">
          <span class="faint">相关标签：</span>
          <button v-for="t in tags.slice(0, 8)" :key="t.id" class="tag" type="button" @click="pick(t.name)">
            #{{ t.name }}
          </button>
        </div>
        <div v-if="recent.length" class="recent">
          <span class="faint">最近搜索：</span>
          <button v-for="r in recent" :key="r" class="tag" type="button" @click="pick(r)">{{ r }}</button>
        </div>
      </div>

      <template v-if="users.length">
        <h3 class="sec">用户 · {{ users.length }}</h3>
        <div class="card card--pad">
          <ul class="users">
            <li v-for="u in users" :key="u.id" class="user">
              <router-link :to="`/u/${u.username}`" class="row grow">
                <UserAvatar :src="u.avatar_url" :name="u.nickname || u.username" :size="36" />
                <span>
                  <strong style="font-size: 14px">
                    <template v-for="(p, i) in highlight(u.nickname || u.username)" :key="i">
                      <mark v-if="p.hit" class="hit">{{ p.t }}</mark><template v-else>{{ p.t }}</template>
                    </template>
                  </strong>
                  <span class="faint" style="display: block; font-size: 12px">{{ u.signature || '@' + u.username }}</span>
                </span>
              </router-link>
            </li>
          </ul>
        </div>
      </template>

      <template v-if="channels.length">
        <h3 class="sec">频道 · {{ channels.length }}</h3>
        <div class="grid grid--2">
          <router-link v-for="c in channels" :key="c.id" :to="`/c/${c.slug}`" class="card card--pad chan">
            <UserAvatar :src="c.avatar_url" :name="c.name" :size="36" square />
            <div>
              <strong style="font-size: 14px">
                <template v-for="(p, i) in highlight(c.name)" :key="i">
                  <mark v-if="p.hit" class="hit">{{ p.t }}</mark><template v-else>{{ p.t }}</template>
                </template>
              </strong>
              <p class="faint" style="font-size: 12px; margin: 2px 0 0">{{ c.subscriber_count || 0 }} 订阅</p>
            </div>
          </router-link>
        </div>
      </template>

      <template v-if="videos.length">
        <h3 class="sec">视频 · {{ videos.length }}</h3>
        <div class="grid grid--2">
          <router-link v-for="v in videos" :key="v.id" :to="`/videos/${v.id}`" class="card card--pad chan">
            <span class="video-dot">▶</span>
            <div>
              <strong style="font-size: 14px">
                <template v-for="(p, i) in highlight(v.title)" :key="i">
                  <mark v-if="p.hit" class="hit">{{ p.t }}</mark><template v-else>{{ p.t }}</template>
                </template>
              </strong>
              <p class="faint" style="font-size: 12px; margin: 2px 0 0">{{ v.duration_seconds || 0 }}s · {{ v.play_count || 0 }} 播放</p>
            </div>
          </router-link>
        </div>
      </template>

      <template v-if="posts.length">
        <h3 class="sec">帖子 · {{ posts.length }}</h3>
        <div class="col" style="gap: 12px">
          <PostCard v-for="p in posts" :key="p.id" :post="p" :highlight="searched" />
        </div>
      </template>

      <EmptyState v-if="!searched && !q" title="输入关键词开始搜索" hint="支持帖子标题与正文、用户、频道、视频" />
    </template>
  </div>
</template>

<style scoped>
.searchbar { display: flex; gap: 10px; padding: 10px; align-items: center; position: relative; }
.searchbar__input { flex: 1; border: 0; background: transparent; color: var(--text); font-size: 16px; outline: none; padding: 8px 10px; }
.searchbar__clear { border: 0; background: transparent; color: var(--text-faint); cursor: pointer; font-size: 13px; padding: 4px 6px; }
.searchbar__clear:hover { color: var(--text); }

.suggest { margin-top: 8px; padding: 6px; display: flex; flex-direction: column; }
.suggest__item {
  display: flex; align-items: center; gap: 8px; padding: 8px 10px; border: 0; border-radius: 8px;
  background: transparent; color: var(--text); font-size: 13.5px; text-align: left; cursor: pointer;
}
.suggest__item:hover { background: var(--bg-elev); }
.suggest__icon { color: var(--accent); font-size: 11px; }

.seg { display: inline-flex; padding: 3px; border-radius: 999px; background: var(--bg-soft); flex-wrap: wrap; }
.seg button { border: 0; background: transparent; color: var(--text-soft); padding: 6px 14px; border-radius: 999px; font-size: 13px; cursor: pointer; display: inline-flex; align-items: center; gap: 6px; }
.seg button.on { background: var(--bg-elev); color: var(--text); }
.seg__n { font-size: 11px; padding: 0 5px; border-radius: 6px; background: color-mix(in srgb, var(--accent) 18%, transparent); color: var(--accent); }
.meta { font-size: 12px; margin: 0 0 12px; }
.meta__sep { margin: 0 4px; }
.meta__clear { border: 0; background: transparent; color: var(--text-faint); font-size: 12px; cursor: pointer; text-decoration: underline; }
.hit { background: color-mix(in srgb, var(--accent) 26%, transparent); color: inherit; border-radius: 3px; padding: 0 1px; }
.sec { font-size: 13px; text-transform: uppercase; letter-spacing: 0.06em; color: var(--text-faint); margin: 20px 0 10px; }
.users { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 12px; }
.user { display: flex; align-items: center; gap: 10px; }
.chan { display: flex; align-items: center; gap: 12px; }
.video-dot { width: 36px; height: 36px; display: grid; place-items: center; border-radius: 10px; background: var(--bg-elev); color: var(--accent); font-size: 12px; }
.tags, .recent { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; margin-top: 12px; font-size: 12px; }
.tag { border: 1px solid var(--line); background: transparent; color: var(--text-soft); border-radius: 999px; padding: 3px 10px; font-size: 12px; cursor: pointer; }
.tag:hover { border-color: var(--accent); color: var(--accent); }
</style>
