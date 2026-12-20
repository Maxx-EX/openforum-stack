<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import PostCard from '@/components/PostCard.vue'
import UserAvatar from '@/components/UserAvatar.vue'
import EmptyState from '@/components/EmptyState.vue'
import SkeletonList from '@/components/SkeletonList.vue'
import { channelApi, type Channel, type Post, type PublicUser } from '@/api'
import { api } from '@/api/http'
import { errorMessage } from '@/api/http'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'

const route = useRoute()
const auth = useAuthStore()
const ui = useUiStore()

const channel = ref<Channel | null>(null)
const owner = ref<PublicUser | null>(null)
const subscribed = ref(false)
const posts = ref<Post[]>([])
const loading = ref(true)
const postsLoading = ref(true)
const locked = ref(false)
const busy = ref(false)

async function load() {
  loading.value = true
  postsLoading.value = true
  try {
    const res = await channelApi.detail(String(route.params.slug))
    channel.value = res.channel
    owner.value = res.owner || null
    subscribed.value = res.subscribed
    const p = await api.get<{ items: Post[] }>(`/channels/${res.channel.id}/posts`, { page: 1, page_size: 20 })
    posts.value = p.items
    locked.value = false
  } catch (e: any) {
    if (e?.code === 40301) locked.value = true
    else ui.toast(errorMessage(e), 'error')
  } finally {
    loading.value = false
    postsLoading.value = false
  }
}

async function toggle() {
  if (!channel.value) return
  if (!auth.isAuthed) return ui.toast('登录后可以订阅', 'info')
  busy.value = true
  try {
    if (subscribed.value) {
      await channelApi.unsubscribe(channel.value.id)
      subscribed.value = false
    } else {
      await channelApi.subscribe(channel.value.id)
      subscribed.value = true
      await load()
    }
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    busy.value = false
  }
}

onMounted(load)
watch(() => route.params.slug, load)
</script>

<template>
  <div class="page">
    <div v-if="loading" class="card card--pad faint">加载中…</div>
    <template v-else-if="channel">
      <header class="card cover">
        <div class="cover__bg" :style="channel.cover_url ? { backgroundImage: `url(${channel.cover_url})` } : {}" />
        <div class="cover__body">
          <UserAvatar :src="channel.avatar_url" :name="channel.name" :size="64" square />
          <div class="grow">
            <h1 style="margin: 0 0 2px; font-size: 22px">{{ channel.name }}</h1>
            <p class="faint" style="margin: 0; font-size: 12.5px">
              {{ channel.subscriber_count || 0 }} 订阅 · 由 {{ owner?.nickname || owner?.username || '管理员' }} 管理
            </p>
          </div>
          <button class="btn" :class="{ 'btn--primary': !subscribed }" :disabled="busy" @click="toggle">
            {{ subscribed ? '已订阅' : channel.visibility === 'paid' ? '订阅（付费）' : '订阅' }}
          </button>
        </div>
        <p v-if="channel.description" class="cover__desc">{{ channel.description }}</p>
      </header>

      <div v-if="channel.announcement" class="card card--pad announce">
        <strong style="font-size: 13px">公告</strong>
        <p style="margin: 4px 0 0; font-size: 14px; white-space: pre-wrap">{{ channel.announcement }}</p>
      </div>

      <h3 class="sec">频道帖子</h3>
      <SkeletonList v-if="postsLoading" :count="2" />
      <EmptyState v-else-if="locked" title="这是一个付费频道" hint="订阅后即可查看全部内容" />
      <EmptyState v-else-if="!posts.length" title="频道还没有帖子" />
      <div v-else class="col" style="gap: 12px">
        <PostCard v-for="p in posts" :key="p.id" :post="p" />
      </div>
    </template>
    <EmptyState v-else title="频道不存在或无权访问" />
  </div>
</template>

<style scoped>
.cover { overflow: hidden; }
.cover__bg {
  height: 120px;
  background:
    radial-gradient(500px 160px at 25% 0%, rgba(110, 231, 183, 0.26), transparent 70%),
    radial-gradient(420px 150px at 75% 10%, rgba(125, 211, 252, 0.2), transparent 70%),
    var(--bg-soft);
  background-size: cover; background-position: center;
}
.cover__body { display: flex; align-items: center; gap: 14px; padding: 0 20px; margin-top: -28px; position: relative; flex-wrap: wrap; }
.cover__desc { margin: 14px 20px 18px; color: var(--text-soft); font-size: 14px; }
.announce { margin-top: 12px; border-left: 3px solid var(--accent); }
.sec { font-size: 13px; text-transform: uppercase; letter-spacing: 0.06em; color: var(--text-faint); margin: 20px 0 10px; }
</style>
