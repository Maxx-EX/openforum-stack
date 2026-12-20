<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ChatDotRound, Pointer, Share, Star, View } from '@element-plus/icons-vue'
import UserAvatar from '@/components/UserAvatar.vue'
import CommentThread from '@/components/CommentThread.vue'
import EmptyState from '@/components/EmptyState.vue'
import { contentApi, userApi, type Post } from '@/api'
import { errorMessage } from '@/api/http'
import { compactNumber, formatDate } from '@/utils/time'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'

const route = useRoute()
const router = useRouter()
const auth = useAuthStore()
const ui = useUiStore()

const post = ref<Post | null>(null)
const loading = ref(true)
const notFound = ref(false)
const followBusy = ref(false)
const following = ref(false)

const authorName = computed(() => post.value?.author_name || `用户 #${post.value?.author_id}`)
const authorHref = computed(() => `/u/${post.value?.author_name || post.value?.author_id}`)
const tags = computed(() => post.value?.tag_list || [])

async function load() {
  loading.value = true
  notFound.value = false
  try {
    const res = await contentApi.post(route.params.id as string)
    post.value = res
    if (auth.isAuthed && res.author_id && res.author_id !== auth.user?.id) {
      try {
        const prof = await userApi.profile(res.author_id)
        following.value = Boolean((prof as any).is_following)
      } catch {
        /* non-critical */
      }
    }
  } catch (e) {
    notFound.value = true
    ui.toast(errorMessage(e), 'error')
  } finally {
    loading.value = false
  }
}

async function toggleLike() {
  if (!auth.isAuthed || !post.value) return router.push({ name: 'login', query: { next: route.fullPath } })
  try {
    const res = await contentApi.likePost(post.value.id)
    post.value.liked = res.liked
    post.value.like_count = res.like_count
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  }
}

async function toggleFollow() {
  if (!auth.isAuthed || !post.value) return router.push({ name: 'login' })
  followBusy.value = true
  try {
    if (following.value) {
      await userApi.unfollow(post.value.author_id)
      following.value = false
    } else {
      await userApi.follow(post.value.author_id)
      following.value = true
    }
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    followBusy.value = false
  }
}

async function share() {
  const url = location.href
  try {
    if (navigator.share) await navigator.share({ title: post.value?.title, url })
    else {
      await navigator.clipboard.writeText(url)
      ui.toast('链接已复制', 'success')
    }
  } catch {
    /* user cancelled */
  }
}

watch(() => route.params.id, load)
onMounted(load)
</script>

<template>
  <div class="page">
    <div v-if="loading" class="card card--pad faint">加载中…</div>
    <EmptyState v-else-if="notFound" title="帖子不存在或已删除">
      <router-link to="/" class="btn" style="margin-top: 10px">回到首页</router-link>
    </EmptyState>
    <template v-else-if="post">
      <article class="card article">
        <header class="article__head">
          <router-link :to="authorHref" class="row" style="gap: 10px">
            <UserAvatar :src="post.author_avatar" :name="authorName" :size="42" />
            <span class="col" style="gap: 0">
              <strong style="font-size: 14.5px">{{ authorName }}</strong>
              <span class="faint" style="font-size: 12px">
                {{ formatDate(post.published_at || post.created_at) }} · {{ compactNumber(post.view_count || 0) }} 次浏览
              </span>
            </span>
          </router-link>
          <button
            v-if="auth.isAuthed && post.author_id !== auth.user?.id"
            class="btn btn--sm"
            :class="{ 'btn--primary': !following }"
            :disabled="followBusy"
            @click="toggleFollow"
          >
            {{ following ? '已关注' : '关注' }}
          </button>
        </header>

        <h1 class="article__title">{{ post.title }}</h1>
        <div class="row wrap" style="gap: 6px">
          <span v-if="post.category_name" class="pill">{{ post.category_name }}</span>
          <router-link v-for="t in tags" :key="t" :to="{ name: 'search', query: { q: t } }" class="pill"># {{ t }}</router-link>
        </div>

        <div class="prose article__body" v-html="post.content_html" />

        <footer class="article__foot">
          <button class="btn" :class="{ 'btn--primary': post.liked }" @click="toggleLike">
            <el-icon><Pointer /></el-icon> {{ post.liked ? '已赞' : '点赞' }} {{ compactNumber(post.like_count || 0) }}
          </button>
          <span class="pill"><el-icon><ChatDotRound /></el-icon>{{ compactNumber(post.comment_count || 0) }}</span>
          <span class="pill"><el-icon><View /></el-icon>{{ compactNumber(post.view_count || 0) }}</span>
          <button class="btn btn--ghost" @click="share"><el-icon><Share /></el-icon>分享</button>
          <router-link v-if="post.can_edit" :to="{ name: 'compose', query: { edit: post.id } }" class="btn btn--ghost" style="margin-left: auto">
            编辑
          </router-link>
        </footer>
      </article>

      <CommentThread :post-id="post.id" :locked="post.allow_comment === false" />
    </template>
  </div>
</template>

<style scoped>
.article { padding: 22px 26px; }
.article__head { display: flex; align-items: center; justify-content: space-between; gap: 12px; }
.article__title { font-size: 27px; margin: 18px 0 10px; letter-spacing: -0.02em; }
.article__body { margin-top: 20px; font-size: 15.5px; line-height: 1.78; }
.article__foot { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; margin-top: 24px; padding-top: 16px; border-top: 1px solid var(--line); }
@media (max-width: 640px) {
  .article { padding: 18px 16px; }
  .article__title { font-size: 22px; }
}
</style>
