<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import EmptyState from '@/components/EmptyState.vue'
import PostCard from '@/components/PostCard.vue'
import UserAvatar from '@/components/UserAvatar.vue'
import { collectionApi, contentApi, type Collection, type Post } from '@/api'
import { errorMessage } from '@/api/http'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'

const route = useRoute()
const router = useRouter()
const auth = useAuthStore()
const ui = useUiStore()

const col = ref<Collection | null>(null)
const loading = ref(true)
const mine = ref<Post[]>([])
const picker = ref(false)
const busy = ref(false)

const items = computed(() => col.value?.items || [])
const inCollection = computed(() => new Set(items.value.map((p) => p.id)))

async function load() {
  loading.value = true
  try {
    col.value = await collectionApi.detail(String(route.params.slug))
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    loading.value = false
  }
}

async function openPicker() {
  picker.value = !picker.value
  if (!picker.value || mine.value.length || !auth.user) return
  try {
    const res = await contentApi.posts({ author_id: auth.user.id, page_size: 50, sort: 'new' })
    mine.value = res.items.filter((p) => p.status === 'published')
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  }
}

async function add(post: Post) {
  if (!col.value || busy.value) return
  busy.value = true
  try {
    col.value = await collectionApi.addItem(col.value.id, post.id)
    ui.toast('已加入合集末尾', 'success')
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    busy.value = false
  }
}

async function remove(post: Post) {
  if (!col.value || busy.value) return
  busy.value = true
  try {
    await collectionApi.removeItem(col.value.id, post.id)
    await load()
    ui.toast('已移出合集', 'success')
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    busy.value = false
  }
}

async function move(index: number, delta: number) {
  if (!col.value) return
  const ids = items.value.map((p) => p.id)
  const target = index + delta
  if (target < 0 || target >= ids.length) return
  const [moved] = ids.splice(index, 1)
  ids.splice(target, 0, moved)
  try {
    await collectionApi.reorder(col.value.id, ids)
    await load()
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  }
}

async function toggleSubscribe() {
  if (!col.value) return
  if (!auth.isAuthed) {
    router.push({ path: '/login', query: { redirect: route.fullPath } })
    return
  }
  busy.value = true
  try {
    col.value = col.value.subscribed
      ? await collectionApi.unsubscribe(col.value.slug)
      : await collectionApi.subscribe(col.value.slug)
    ui.toast(col.value.subscribed ? '已关注，新文章会通知你' : '已取消关注', 'success')
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    busy.value = false
  }
}

async function removeCollection() {
  if (!col.value) return
  if (!window.confirm(`删除合集「${col.value.title}」？帖子本身不会被删除。`)) return
  try {
    await collectionApi.remove(col.value.id)
    ui.toast('合集已删除', 'success')
    router.push('/collections')
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  }
}

onMounted(load)
</script>

<template>
  <div class="page">
    <router-link to="/collections" class="btn btn--ghost btn--sm" style="margin-bottom: 12px">← 合集</router-link>

    <template v-if="col">
      <header class="card" style="margin-bottom: 16px; overflow: hidden">
        <img v-if="col.cover_url" :src="col.cover_url" :alt="col.title" class="col-cover" />
        <div class="card--pad row row--between wrap">
          <div style="min-width: 0">
            <h1 style="margin: 0 0 6px; font-size: 22px">{{ col.title }}</h1>
            <p v-if="col.summary" class="muted" style="margin: 0 0 10px; font-size: 14px">{{ col.summary }}</p>
            <div class="row wrap" style="gap: 8px">
              <UserAvatar :src="col.owner_avatar" :name="col.owner_name" :size="22" />
              <span class="faint" style="font-size: 12px">
                {{ col.owner_name }} · {{ col.post_count }} 篇 · {{ col.subscriber_count || 0 }} 人关注 · 更新于
                {{ new Date(col.updated_at).toLocaleDateString() }}
              </span>
            </div>
          </div>
          <div class="row" style="gap: 8px">
            <button
              v-if="!col.is_owner"
              class="btn btn--sm"
              :class="{ 'btn--primary': !col.subscribed }"
              :disabled="busy"
              @click="toggleSubscribe"
            >
              {{ col.subscribed ? '已关注' : '关注合集' }}
            </button>
            <template v-if="col.can_edit">
            <button class="btn btn--sm btn--primary" @click="openPicker">{{ picker ? '收起选文' : '＋ 添加我的帖子' }}</button>
            <button class="btn btn--sm btn--danger" @click="removeCollection">删除合集</button>
            </template>
            <a class="btn btn--sm" :href="`/api/v1/collections/${col.slug}/feed.xml`" target="_blank" rel="noopener">RSS</a>
          </div>
        </div>

        <div v-if="picker && col.can_edit" class="picker">
          <p v-if="!mine.length" class="faint" style="font-size: 13px; margin: 10px 0 0">你还没有已发布的帖子。</p>
          <button
            v-for="p in mine"
            :key="p.id"
            class="picker__row"
            :disabled="busy || inCollection.has(p.id)"
            @click="add(p)"
          >
            <span class="clamp1">{{ p.title }}</span>
            <span class="faint" style="font-size: 12px">{{ inCollection.has(p.id) ? '已在合集' : '加入' }}</span>
          </button>
        </div>
      </header>

      <EmptyState v-if="!items.length" title="合集还是空的" hint="作者可以点上面的「添加我的帖子」，按顺序把文章收进来。" />

      <div v-else class="stack">
        <div v-for="(p, i) in items" :key="p.id" class="item">
          <div class="item__index">{{ i + 1 }}</div>
          <div class="item__body">
            <PostCard :post="p" clickable />
            <div v-if="col.can_edit" class="item__tools">
              <button class="btn btn--ghost btn--sm" :disabled="i === 0" @click="move(i, -1)">↑ 上移</button>
              <button class="btn btn--ghost btn--sm" :disabled="i === items.length - 1" @click="move(i, 1)">↓ 下移</button>
              <button class="btn btn--ghost btn--sm btn--danger" @click="remove(p)">移出</button>
            </div>
          </div>
        </div>
      </div>
    </template>
    <p v-else-if="loading" class="faint">加载中…</p>
  </div>
</template>

<style scoped>
.col-cover { display: block; width: 100%; aspect-ratio: 21 / 7; object-fit: cover; }
.stack { display: flex; flex-direction: column; gap: 12px; }
.item { display: flex; gap: 12px; align-items: flex-start; }
.item__index { flex: 0 0 30px; height: 30px; border-radius: 999px; display: grid; place-items: center; background: var(--bg-soft); border: 1px solid var(--line); font-size: 13px; color: var(--text-soft); margin-top: 14px; }
.item__body { flex: 1 1 auto; min-width: 0; }
.item__tools { display: flex; gap: 6px; margin-top: 6px; flex-wrap: wrap; }
.picker { margin-top: 14px; border-top: 1px solid var(--line); padding-top: 10px; max-height: 300px; overflow-y: auto; }
.picker__row { display: flex; justify-content: space-between; gap: 12px; width: 100%; padding: 9px 10px; border: 0; border-radius: var(--radius-sm); background: transparent; color: var(--text); font: inherit; text-align: left; cursor: pointer; }
.picker__row:hover { background: var(--bg-soft); }
.picker__row[disabled] { opacity: 0.5; cursor: default; }
.clamp1 { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
</style>
