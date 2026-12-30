<script setup lang="ts">
import { computed, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ChatDotRound, Star, View, Pointer } from '@element-plus/icons-vue'
import UserAvatar from './UserAvatar.vue'
import { contentApi, type Post } from '@/api'
import { errorMessage } from '@/api/http'
import { compactNumber, fromNow } from '@/utils/time'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'

const props = defineProps<{ post: Post; clickable?: boolean; highlight?: string }>()

// Search result cards show the matched run so the eye can tell why a post was
// returned. Built as segments rather than v-html on purpose: titles are user
// content and must never be interpolated as markup.
const titleParts = computed(() => {
  const term = (props.highlight || '').trim()
  const src = props.post.title || ''
  if (!term) return [{ t: src, hit: false }]
  const out: { t: string; hit: boolean }[] = []
  const hay = src.toLowerCase()
  const needle = term.toLowerCase()
  let i = 0
  while (i < src.length) {
    const at = hay.indexOf(needle, i)
    if (at < 0) { out.push({ t: src.slice(i), hit: false }); break }
    if (at > i) out.push({ t: src.slice(i, at), hit: false })
    out.push({ t: src.slice(at, at + needle.length), hit: true })
    i = at + needle.length
  }
  return out
})
const emit = defineEmits<{ (e: 'changed', post: Post): void }>()

const router = useRouter()
const auth = useAuthStore()
const ui = useUiStore()
const busy = ref(false)

const authorName = computed(() => props.post.author_name || `用户 #${props.post.author_id}`)
const tags = computed(() => props.post.tag_list || [])
const time = computed(() => fromNow(props.post.published_at || props.post.created_at))
const href = computed(() => `/p/${props.post.public_id || props.post.id}`)

async function toggleLike() {
  if (!auth.isAuthed) return router.push({ name: 'login', query: { next: router.currentRoute.value.fullPath } })
  if (busy.value) return
  busy.value = true
  try {
    const res = await contentApi.likePost(props.post.id)
    emit('changed', { ...props.post, liked: res.liked, like_count: res.like_count })
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    busy.value = false
  }
}

async function toggleFavorite() {
  if (!auth.isAuthed) return router.push({ name: 'login' })
  try {
    const res = await contentApi.favoritePost(props.post.id)
    emit('changed', { ...props.post, favorited: res.favorited })
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  }
}
</script>

<template>
  <article class="post card">
    <header class="post__head">
      <router-link :to="`/u/${post.author_name || post.author_id}`" class="post__author">
        <UserAvatar :src="post.author_avatar" :name="authorName" :size="38" />
        <span class="col" style="gap: 0">
          <span class="post__name">{{ authorName }}</span>
          <span class="faint" style="font-size: 12px">{{ time }}</span>
        </span>
      </router-link>
      <div class="row" style="gap: 6px">
        <span v-if="post.pinned" class="pill pill--accent">置顶</span>
        <span v-if="post.featured" class="pill">精选</span>
        <span v-if="post.category_name" class="pill">{{ post.category_name }}</span>
      </div>
    </header>

    <router-link :to="href" class="post__body">
      <h2 class="post__title">
        <template v-for="(p, i) in titleParts" :key="i">
          <mark v-if="p.hit" class="post__hit">{{ p.t }}</mark>
          <template v-else>{{ p.t }}</template>
        </template>
      </h2>
      <p v-if="post.summary || post.excerpt" class="post__summary">{{ post.summary || post.excerpt }}</p>
      <img v-if="post.cover_url" :src="post.cover_url" :alt="post.title" class="post__cover" loading="lazy" />
    </router-link>

    <div v-if="tags.length" class="post__tags">
      <router-link v-for="t in tags.slice(0, 4)" :key="t" :to="`/tag/${encodeURIComponent(t)}`" class="pill"># {{ t }}</router-link>
    </div>

    <footer class="post__foot">
      <button class="act" :class="{ 'is-on': post.liked }" :disabled="busy" @click.stop="toggleLike">
        <el-icon><Pointer /></el-icon>{{ compactNumber(post.like_count || 0) }}
      </button>
      <router-link :to="`${href}#comments`" class="act" @click.stop>
        <el-icon><ChatDotRound /></el-icon>{{ compactNumber(post.comment_count || 0) }}
      </router-link>
      <span class="act act--static"><el-icon><View /></el-icon>{{ compactNumber(post.view_count || 0) }}</span>
      <button class="act act--end" :class="{ 'is-on': post.favorited }" @click.stop="toggleFavorite">
        <el-icon><Star /></el-icon>
      </button>
    </footer>
  </article>
</template>

<style scoped>
.post { padding: 16px 18px; transition: border-color 0.18s ease, transform 0.18s ease; }
.post:hover { border-color: var(--line-strong); }
.post__head { display: flex; align-items: center; justify-content: space-between; gap: 10px; }
.post__author { display: flex; align-items: center; gap: 10px; min-width: 0; }
.post__name { font-size: 14px; font-weight: 620; }
.post__body { display: block; margin-top: 12px; }
.post__title { font-size: 18.5px; margin-bottom: 6px; }
.post__hit { background: color-mix(in srgb, var(--accent) 26%, transparent); color: inherit; border-radius: 3px; padding: 0 1px; }
.post__summary {
  color: var(--text-soft); font-size: 14.5px; margin: 0;
  display: -webkit-box; -webkit-line-clamp: 3; line-clamp: 3; -webkit-box-orient: vertical; overflow: hidden;
}
.post__cover { margin-top: 12px; border-radius: 12px; max-height: 320px; width: 100%; object-fit: cover; }
.post__tags { display: flex; gap: 6px; flex-wrap: wrap; margin-top: 12px; }
.post__foot { display: flex; align-items: center; gap: 4px; margin-top: 12px; padding-top: 10px; border-top: 1px solid var(--line); }
.act {
  display: inline-flex; align-items: center; gap: 6px; padding: 7px 10px; border: 0; border-radius: 9px;
  background: transparent; color: var(--text-soft); font-size: 13px; cursor: pointer; font-variant-numeric: tabular-nums;
}
.act:hover { background: var(--bg-soft); color: var(--text); }
.act.is-on { color: var(--accent); }
.act--static { cursor: default; }
.act--end { margin-left: auto; }
</style>
