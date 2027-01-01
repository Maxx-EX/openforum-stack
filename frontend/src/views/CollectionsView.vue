<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import EmptyState from '@/components/EmptyState.vue'
import SkeletonList from '@/components/SkeletonList.vue'
import UserAvatar from '@/components/UserAvatar.vue'
import { collectionApi, type Collection } from '@/api'
import { errorMessage } from '@/api/http'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'

const auth = useAuthStore()
const ui = useUiStore()
const router = useRouter()

const items = ref<Collection[]>([])
const loading = ref(true)
const showForm = ref(false)
const saving = ref(false)
const form = ref({ title: '', summary: '', cover_url: '', visibility: 'public' })
const scope = ref<'all' | 'mine'>('all')

async function load() {
  loading.value = true
  try {
    const res = scope.value === 'mine'
      ? await collectionApi.mySubscriptions({ page: 1, page_size: 30 })
      : await collectionApi.list({ page: 1, page_size: 30 })
    items.value = res.items
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    loading.value = false
  }
}

function openCreate() {
  if (!auth.isAuthed) {
    router.push({ name: 'login', query: { next: '/collections' } })
    return
  }
  showForm.value = !showForm.value
}

async function submit() {
  if (saving.value) return
  saving.value = true
  try {
    const col = await collectionApi.create({ ...form.value })
    ui.toast('合集已创建，去挑几篇文章吧', 'success')
    router.push(`/collections/${col.slug}`)
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    saving.value = false
  }
}

async function switchScope(next: 'all' | 'mine') {
  if (scope.value === next) return
  if (next === 'mine' && !auth.isAuthed) {
    router.push({ name: 'login', query: { next: '/collections' } })
    return
  }
  scope.value = next
  await load()
}

onMounted(load)
</script>

<template>
  <div class="page">
    <div class="row" style="gap: 8px; margin-bottom: 16px">
      <button class="btn btn--sm" :class="{ 'btn--primary': scope === 'all' }" @click="switchScope('all')">全部合集</button>
      <button class="btn btn--sm" :class="{ 'btn--primary': scope === 'mine' }" @click="switchScope('mine')">我关注的</button>
    </div>
    <div class="row row--between wrap" style="margin-bottom: 16px">
      <div>
        <h1 style="margin: 0 0 4px; font-size: 22px">合集</h1>
        <p class="faint" style="margin: 0; font-size: 13px; max-width: 620px">
          把一系列帖子按顺序收成一个专题：连载、教程、读书笔记都行。合集只有顺序，不改变帖子本身。
        </p>
      </div>
      <button class="btn btn--primary" @click="openCreate">＋ 新建合集</button>
    </div>

    <div v-if="showForm" class="card card--pad" style="margin-bottom: 16px">
      <div class="grid grid--2">
        <div class="field">
          <label>合集标题</label>
          <input v-model="form.title" class="input" maxlength="120" placeholder="例如：从零写一个社区" />
        </div>
        <div class="field">
          <label>可见性</label>
          <select v-model="form.visibility" class="input">
            <option value="public">公开</option>
            <option value="private">私密（仅自己可见）</option>
          </select>
        </div>
      </div>
      <div class="field">
        <label>封面图 URL（可留空）</label>
        <input v-model="form.cover_url" class="input" placeholder="https://… 建议 16:9" />
      </div>
      <div class="field">
        <label>简介（会显示在合集页顶部）</label>
        <textarea v-model="form.summary" class="textarea" style="min-height: 70px" maxlength="500" placeholder="这套合集讲什么、按什么顺序读" />
      </div>
      <div class="row" style="justify-content: flex-end">
        <button class="btn btn--ghost" @click="showForm = false">取消</button>
        <button class="btn btn--primary" :disabled="saving || form.title.trim().length < 2" @click="submit">
          {{ saving ? '创建中…' : '创建' }}
        </button>
      </div>
    </div>

    <SkeletonList v-if="loading" :count="3" />
    <template v-else>
      <EmptyState v-if="!items.length" title="还没有公开合集" hint="点右上角「新建合集」，把几篇帖子按顺序收进来。" />
      <div v-else class="grid grid--2">
        <router-link v-for="c in items" :key="c.id" :to="`/collections/${c.slug}`" class="card col-card">
          <div v-if="c.cover_url" class="col-card__cover">
            <img :src="c.cover_url" :alt="c.title" loading="lazy" />
          </div>
          <div style="padding: 16px 18px 18px">
            <div class="row row--between" style="margin-bottom: 8px">
              <h3 style="margin: 0; font-size: 16px">{{ c.title }}</h3>
              <span class="pill">{{ c.post_count }} 篇</span>
            </div>
            <p class="faint clamp2" style="margin: 0 0 12px; font-size: 13px; min-height: 34px">{{ c.summary || '—' }}</p>
            <p v-if="c.subscriber_count" class="faint" style="margin: 0 0 10px; font-size: 12px">{{ c.subscriber_count }} 人关注</p>
            <div class="row" style="gap: 8px">
              <UserAvatar :src="c.owner_avatar" :name="c.owner_name" :size="20" />
              <span style="font-size: 12px" class="faint">{{ c.owner_name }}</span>
            </div>
          </div>
        </router-link>
      </div>
    </template>
  </div>
</template>

<style scoped>
.col-card { display: block; color: inherit; text-decoration: none; transition: transform 0.14s ease, border-color 0.2s ease; }
.col-card:hover { transform: translateY(-2px); border-color: var(--line-strong); }
.col-card__cover { aspect-ratio: 16 / 9; overflow: hidden; border-radius: 14px 14px 0 0; background: var(--surface-2, rgba(255,255,255,0.04)); }
.col-card__cover img { width: 100%; height: 100%; object-fit: cover; display: block; }
.clamp2 { display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
</style>
