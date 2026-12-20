<script setup lang="ts">
import { onMounted, ref } from 'vue'
import EmptyState from '@/components/EmptyState.vue'
import UserAvatar from '@/components/UserAvatar.vue'
import { channelApi, type Channel } from '@/api'
import { errorMessage } from '@/api/http'
import { useUiStore } from '@/stores/ui'
import { useAuthStore } from '@/stores/auth'

const ui = useUiStore()
const auth = useAuthStore()

const items = ref<Array<{ channel: Channel; subscribed: boolean }>>([])
const loading = ref(true)
const q = ref('')

async function load() {
  loading.value = true
  try {
    const res = await channelApi.list({ page: 1, page_size: 36, q: q.value.trim() || undefined })
    items.value = res.items
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    loading.value = false
  }
}

async function toggle(item: { channel: Channel; subscribed: boolean }) {
  if (!auth.isAuthed) return ui.toast('登录后可以订阅频道', 'info')
  try {
    if (item.subscribed) {
      await channelApi.unsubscribe(item.channel.id)
      item.subscribed = false
      item.channel.subscriber_count = Math.max(0, (item.channel.subscriber_count || 1) - 1)
    } else {
      await channelApi.subscribe(item.channel.id)
      item.subscribed = true
      item.channel.subscriber_count = (item.channel.subscriber_count || 0) + 1
    }
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  }
}

onMounted(load)
</script>

<template>
  <div class="page">
    <div class="row row--between" style="margin-bottom: 14px; flex-wrap: wrap; gap: 10px">
      <div>
        <h1 style="margin-bottom: 2px">频道</h1>
        <p class="faint" style="margin: 0; font-size: 13px">订阅创作者，只看你想看的内容</p>
      </div>
      <form class="row" @submit.prevent="load">
        <input v-model="q" class="input" placeholder="搜索频道" style="width: 200px" />
        <button class="btn">搜索</button>
      </form>
    </div>

    <div v-if="loading" class="card card--pad faint">加载中…</div>
    <EmptyState v-else-if="!items.length" title="还没有频道" hint="管理员可以在后台创建频道" />
    <div v-else class="grid grid--3">
      <article v-for="item in items" :key="item.channel.id" class="card card--pad ch">
        <router-link :to="`/c/${item.channel.slug}`" class="ch__head">
          <UserAvatar :src="item.channel.avatar_url" :name="item.channel.name" :size="44" square />
          <div class="grow" style="min-width: 0">
            <strong class="ch__name">{{ item.channel.name }}</strong>
            <span class="faint" style="font-size: 12px">{{ item.channel.subscriber_count || 0 }} 订阅</span>
          </div>
        </router-link>
        <p class="ch__desc">{{ item.channel.description || '这个频道还没有简介。' }}</p>
        <div class="row row--between">
          <span v-if="item.channel.visibility === 'paid'" class="pill pill--accent">付费</span>
          <span v-else class="pill">公开</span>
          <button class="btn btn--sm" :class="{ 'btn--primary': !item.subscribed }" @click="toggle(item)">
            {{ item.subscribed ? '已订阅' : '订阅' }}
          </button>
        </div>
      </article>
    </div>
  </div>
</template>

<style scoped>
.ch { display: flex; flex-direction: column; gap: 10px; }
.ch__head { display: flex; align-items: center; gap: 10px; }
.ch__name { display: block; font-size: 15px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.ch__desc { font-size: 13px; color: var(--text-soft); margin: 0; display: -webkit-box; -webkit-line-clamp: 2; line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
</style>
