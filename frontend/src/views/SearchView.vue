<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import PostCard from '@/components/PostCard.vue'
import UserAvatar from '@/components/UserAvatar.vue'
import EmptyState from '@/components/EmptyState.vue'
import { contentApi, type Post } from '@/api'
import { errorMessage } from '@/api/http'
import { useUiStore } from '@/stores/ui'

const route = useRoute()
const router = useRouter()
const ui = useUiStore()

const q = ref(String(route.query.q || ''))
const kind = ref<'all' | 'posts' | 'users' | 'channels'>('all')
const loading = ref(false)
const posts = ref<Post[]>([])
const users = ref<any[]>([])
const channels = ref<any[]>([])
const total = ref(0)

async function run() {
  if (!q.value.trim()) {
    posts.value = []
    users.value = []
    channels.value = []
    return
  }
  loading.value = true
  try {
    const res: any = await contentApi.search(q.value.trim(), kind.value)
    posts.value = res.posts || []
    users.value = res.users || []
    channels.value = res.channels || []
    total.value = res.total || posts.value.length + users.value.length + channels.value.length
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    loading.value = false
  }
}

function submit() {
  router.replace({ name: 'search', query: { q: q.value.trim() } })
  run()
}

onMounted(run)
watch(() => route.query.q, (v) => {
  q.value = String(v || '')
  run()
})
</script>

<template>
  <div class="page">
    <form class="searchbar card" @submit.prevent="submit">
      <input v-model="q" class="searchbar__input" placeholder="搜索帖子、用户、频道…" autofocus />
      <button class="btn btn--primary">搜索</button>
    </form>

    <div class="seg" style="margin: 14px 0">
      <button v-for="k in (['all','posts','users','channels'] as const)" :key="k" :class="{ on: kind === k }" @click="kind = k; run()">
        {{ { all: '全部', posts: '帖子', users: '用户', channels: '频道' }[k] }}
      </button>
    </div>

    <div v-if="loading" class="card card--pad faint">搜索中…</div>
    <template v-else>
      <p v-if="q && !total" class="faint">没有找到与 “{{ q }}” 相关的内容。</p>

      <template v-if="users.length">
        <h3 class="sec">用户</h3>
        <div class="card card--pad">
          <ul class="users">
            <li v-for="u in users" :key="u.id" class="user">
              <router-link :to="`/u/${u.username}`" class="row grow">
                <UserAvatar :src="u.avatar_url" :name="u.nickname || u.username" :size="36" />
                <span>
                  <strong style="font-size: 14px">{{ u.nickname || u.username }}</strong>
                  <span class="faint" style="display: block; font-size: 12px">{{ u.signature || '@' + u.username }}</span>
                </span>
              </router-link>
            </li>
          </ul>
        </div>
      </template>

      <template v-if="channels.length">
        <h3 class="sec">频道</h3>
        <div class="grid grid--2">
          <router-link v-for="c in channels" :key="c.id" :to="`/c/${c.slug}`" class="card card--pad chan">
            <UserAvatar :src="c.avatar_url" :name="c.name" :size="36" square />
            <div>
              <strong style="font-size: 14px">{{ c.name }}</strong>
              <p class="faint" style="font-size: 12px; margin: 2px 0 0">{{ c.subscriber_count || 0 }} 订阅</p>
            </div>
          </router-link>
        </div>
      </template>

      <template v-if="posts.length">
        <h3 class="sec">帖子</h3>
        <div class="col" style="gap: 12px">
          <PostCard v-for="p in posts" :key="p.id" :post="p" />
        </div>
      </template>

      <EmptyState v-if="!q" title="输入关键词开始搜索" hint="支持帖子标题、正文、用户与频道" />
    </template>
  </div>
</template>

<style scoped>
.searchbar { display: flex; gap: 10px; padding: 10px; align-items: center; }
.searchbar__input { flex: 1; border: 0; background: transparent; color: var(--text); font-size: 16px; outline: none; padding: 8px 10px; }
.seg { display: inline-flex; padding: 3px; border-radius: 999px; background: var(--bg-soft); }
.seg button { border: 0; background: transparent; color: var(--text-soft); padding: 6px 14px; border-radius: 999px; font-size: 13px; cursor: pointer; }
.seg button.on { background: var(--bg-elev); color: var(--text); }
.sec { font-size: 13px; text-transform: uppercase; letter-spacing: 0.06em; color: var(--text-faint); margin: 20px 0 10px; }
.users { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 12px; }
.user { display: flex; align-items: center; gap: 10px; }
.chan { display: flex; align-items: center; gap: 12px; }
</style>
