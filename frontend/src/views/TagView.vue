<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import PostCard from '@/components/PostCard.vue'
import EmptyState from '@/components/EmptyState.vue'
import { contentApi, tagApi, type Post } from '@/api'
import { errorMessage } from '@/api/http'
import { useUiStore } from '@/stores/ui'
import { useAuthStore } from '@/stores/auth'

/**
 * 标签页。同一个标签下的所有帖子集中在一页，按最新 / 最热 / 最多赞切换。
 * 之前标签只能跳搜索，搜的是全文，混进不相关的帖子；这里直接按 tags 字段过滤。
 */
const route = useRoute()
const ui = useUiStore()
const auth = useAuthStore()
const pref = ref<{ following: boolean; muted: boolean }>({ following: false, muted: false })
const prefBusy = ref(false)

const name = computed(() => String(route.params.name || '').replace(/^#/, ''))
const sort = ref<'new' | 'hot' | 'top'>('new')
const posts = ref<Post[]>([])
const total = ref(0)
const loading = ref(true)

async function load() {
  if (!name.value) return
  loading.value = true
  try {
    const res = await contentApi.posts({ tag: name.value, sort: sort.value, page: 1, page_size: 20 })
    posts.value = res.items
    total.value = Number((res.page as any)?.total ?? res.items.length)
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
    posts.value = []
  } finally {
    loading.value = false
  }
}

async function loadPref() {
  if (!auth.isAuthed || !name.value) {
    pref.value = { following: false, muted: false }
    return
  }
  try {
    const rows = await tagApi.preferences()
    const row = rows.find((r) => r.tag.toLowerCase() === name.value.toLowerCase())
    pref.value = { following: !!row?.following, muted: !!row?.muted }
  } catch {
    pref.value = { following: false, muted: false }
  }
}

async function toggle(kind: 'following' | 'muted') {
  if (!auth.isAuthed) return ui.toast('登录后才能设置标签', 'info')
  if (prefBusy.value) return
  prefBusy.value = true
  const next = { ...pref.value, [kind]: !pref.value[kind] }
  try {
    const rows = await tagApi.set(name.value, next.following, next.muted)
    const row = rows.find((r) => r.tag.toLowerCase() === name.value.toLowerCase())
    pref.value = { following: !!row?.following, muted: !!row?.muted }
    ui.toast(kind === 'following' ? (pref.value.following ? '已关注标签' : '已取消关注') : pref.value.muted ? '已屏蔽该标签（首页推荐不再出现）' : '已取消屏蔽', 'success')
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    prefBusy.value = false
  }
}

watch([name, sort], load, { immediate: true })
watch(name, loadPref, { immediate: true })
watch(() => auth.isAuthed, loadPref)
</script>

<template>
  <div class="page">
    <header class="tag-head card card--pad">
      <div>
        <p class="faint" style="margin: 0; font-size: 12px">标签</p>
        <h1 style="margin: 2px 0 0"># {{ name }}</h1>
        <p class="faint" style="margin: 4px 0 0; font-size: 13px">{{ total }} 篇帖子用了这个标签</p>
      </div>
      <div class="row" style="gap: 8px; flex-wrap: wrap">
        <button class="btn btn--sm" :class="{ 'btn--primary': pref.following }" :disabled="prefBusy" @click="toggle('following')">
          {{ pref.following ? '已关注' : '关注标签' }}
        </button>
        <button class="btn btn--sm" :class="{ 'btn--danger': pref.muted }" :disabled="prefBusy" @click="toggle('muted')">
          {{ pref.muted ? '已屏蔽' : '屏蔽标签' }}
        </button>
      </div>
      <div class="seg">
        <button :class="{ on: sort === 'new' }" @click="sort = 'new'">最新</button>
        <button :class="{ on: sort === 'hot' }" @click="sort = 'hot'">最热</button>
        <button :class="{ on: sort === 'top' }" @click="sort = 'top'">最多赞</button>
      </div>
    </header>

    <div v-if="loading" class="card card--pad faint" style="margin-top: 12px">加载中…</div>
    <div v-else-if="posts.length" class="col" style="gap: 12px; margin-top: 12px">
      <PostCard v-for="p in posts" :key="p.id" :post="p" />
    </div>
    <EmptyState v-else title="这个标签还没有帖子" hint="发帖时加上它，就会出现在这里">
      <router-link to="/compose" class="btn btn--primary">去发帖</router-link>
    </EmptyState>
  </div>
</template>

<style scoped>
.tag-head { display: flex; align-items: center; justify-content: space-between; gap: 12px; flex-wrap: wrap; }
.tag-head > div:first-child { flex: 1; min-width: 200px; }
.seg { display: inline-flex; padding: 3px; border-radius: 999px; background: var(--bg-soft); }
.seg button { border: 0; background: transparent; color: var(--text-soft); padding: 6px 14px; border-radius: 999px; font-size: 13px; cursor: pointer; }
.seg button.on { background: var(--bg-elev); color: var(--text); }
</style>
