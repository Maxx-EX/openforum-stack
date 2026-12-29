<script setup lang="ts">
import { onMounted, ref } from 'vue'
import PostCard from '@/components/PostCard.vue'
import SkeletonList from '@/components/SkeletonList.vue'
import EmptyState from '@/components/EmptyState.vue'
import { contentApi, type Post } from '@/api'
import { errorMessage } from '@/api/http'
import { useUiStore } from '@/stores/ui'

const ui = useUiStore()
const posts = ref<Post[]>([])
const loading = ref(true)
const loadingMore = ref(false)
const page = ref(1)
const hasMore = ref(false)

async function load(reset = true) {
  if (reset) {
    loading.value = true
    page.value = 1
  } else {
    loadingMore.value = true
  }
  try {
    const res = await contentApi.favorites({ page: page.value, page_size: 12 })
    posts.value = reset ? res.items : [...posts.value, ...res.items]
    hasMore.value = res.page.has_more
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    loading.value = false
    loadingMore.value = false
  }
}

function onChanged(updated: Post) {
  // Un-bookmarking from this page should remove the card right away.
  if (updated.favorited === false) {
    posts.value = posts.value.filter((p) => p.id !== updated.id)
    return
  }
  posts.value = posts.value.map((p) => (p.id === updated.id ? updated : p))
}

onMounted(() => load())
</script>

<template>
  <div class="page">
    <div class="row row--between" style="margin-bottom: 14px">
      <div>
        <h1 style="margin: 0 0 4px; font-size: 22px">收藏夹</h1>
        <p class="faint" style="margin: 0; font-size: 13px">你点过收藏的帖子，按收藏时间倒序。</p>
      </div>
      <router-link to="/" class="btn btn--sm">去首页逛逛</router-link>
    </div>

    <SkeletonList v-if="loading" :count="4" />
    <template v-else>
      <EmptyState v-if="!posts.length" title="还没有收藏" hint="在帖子里点右上角的星标，就会出现在这里。" />
      <div v-else class="stack">
        <PostCard v-for="p in posts" :key="p.id" :post="p" clickable @changed="onChanged" />
        <button v-if="hasMore" class="btn btn--ghost btn--sm" :disabled="loadingMore" @click="page += 1; load(false)">
          {{ loadingMore ? '加载中…' : '加载更多' }}
        </button>
      </div>
    </template>
  </div>
</template>

<style scoped>
.stack { display: flex; flex-direction: column; gap: 10px; }
</style>
