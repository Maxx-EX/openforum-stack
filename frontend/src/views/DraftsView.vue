<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import SkeletonList from '@/components/SkeletonList.vue'
import EmptyState from '@/components/EmptyState.vue'
import { contentApi, type Post } from '@/api'
import { errorMessage } from '@/api/http'
import { useUiStore } from '@/stores/ui'
import { fromNow } from '@/utils/time'

const ui = useUiStore()
const router = useRouter()
const drafts = ref<Post[]>([])
const loading = ref(true)
const busy = ref(0)

async function load() {
  loading.value = true
  try {
    const res = await contentApi.drafts({ page: 1, page_size: 50 })
    drafts.value = res.items
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    loading.value = false
  }
}

function edit(p: Post) {
  router.push({ path: '/compose', query: { edit: p.id } })
}

async function publish(p: Post) {
  busy.value = p.id
  try {
    await contentApi.updatePost(p.id, { status: 'published' })
    drafts.value = drafts.value.filter((d) => d.id !== p.id)
    ui.toast('已发布', 'success')
    router.push(`/p/${p.public_id || p.id}`)
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    busy.value = 0
  }
}

async function remove(p: Post) {
  if (!confirm(`删除草稿「${p.title || '无标题'}」？`)) return
  busy.value = p.id
  try {
    await contentApi.deletePost(p.id, 'draft discarded')
    drafts.value = drafts.value.filter((d) => d.id !== p.id)
    ui.toast('草稿已删除', 'success')
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    busy.value = 0
  }
}

onMounted(load)
</script>

<template>
  <div class="page">
    <div class="row row--between" style="margin-bottom: 14px">
      <div>
        <h1 style="margin: 0 0 4px; font-size: 22px">草稿箱</h1>
        <p class="faint" style="margin: 0; font-size: 13px">存成草稿的帖子只有你自己能看到，随时接着写。</p>
      </div>
      <router-link to="/compose" class="btn btn--sm btn--primary">写新帖</router-link>
    </div>

    <SkeletonList v-if="loading" :count="3" />
    <template v-else>
      <EmptyState v-if="!drafts.length" title="没有草稿" hint="在发布页点「存草稿」，就会留在这里。" />
      <div v-else class="drafts">
        <article v-for="d in drafts" :key="d.id" class="card card--pad draft">
          <div class="draft__main" @click="edit(d)">
            <strong class="draft__title">{{ d.title || '（无标题草稿）' }}</strong>
            <p class="faint draft__sum">{{ (d.summary || '').slice(0, 120) || '还没有摘要' }}</p>
            <span class="faint draft__time">创建于 · {{ fromNow(d.created_at) }}</span>
          </div>
          <div class="row draft__acts">
            <button class="btn btn--sm" :disabled="busy === d.id" @click="edit(d)">继续编辑</button>
            <button class="btn btn--sm btn--primary" :disabled="busy === d.id" @click="publish(d)">发布</button>
            <button class="btn btn--sm btn--danger" :disabled="busy === d.id" @click="remove(d)">删除</button>
          </div>
        </article>
      </div>
    </template>
  </div>
</template>

<style scoped>
.drafts { display: flex; flex-direction: column; gap: 10px; }
.draft { display: flex; gap: 12px; align-items: center; flex-wrap: wrap; }
.draft__main { flex: 1; min-width: 220px; cursor: pointer; }
.draft__title { display: block; font-size: 15px; }
.draft__sum { margin: 4px 0 2px; font-size: 12.5px; }
.draft__time { font-size: 11.5px; }
.draft__acts { gap: 8px; }
</style>
