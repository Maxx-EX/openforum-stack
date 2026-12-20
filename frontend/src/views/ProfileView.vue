<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ChatDotRound, Location, Link as LinkIcon } from '@element-plus/icons-vue'
import UserAvatar from '@/components/UserAvatar.vue'
import PostCard from '@/components/PostCard.vue'
import EmptyState from '@/components/EmptyState.vue'
import SkeletonList from '@/components/SkeletonList.vue'
import { chatApi, contentApi, userApi, type Post, type PublicUser } from '@/api'
import { errorMessage } from '@/api/http'
import { formatDate } from '@/utils/time'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'

interface Profile extends PublicUser {
  background_url?: string
  region?: string
  tags?: string[]
  links?: string[]
  is_self?: boolean
  is_following?: boolean
  is_followed_by?: boolean
  follow_pending?: boolean
  private?: boolean
  badges?: string[]
  visit_count?: number
}

const route = useRoute()
const router = useRouter()
const auth = useAuthStore()
const ui = useUiStore()

const profile = ref<Profile | null>(null)
const posts = ref<Post[]>([])
const loading = ref(true)
const postsLoading = ref(true)
const tab = ref<'posts' | 'liked' | 'about'>('posts')
const busy = ref(false)

const ident = computed(() => String(route.params.id || ''))
const lead = computed(() => profile.value?.nickname || profile.value?.username || '用户')

async function load() {
  loading.value = true
  postsLoading.value = true
  try {
    profile.value = (await userApi.profile(ident.value)) as Profile
    await loadPosts()
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
    profile.value = null
  } finally {
    loading.value = false
    postsLoading.value = false
  }
}

async function loadPosts() {
  if (!profile.value) return
  postsLoading.value = true
  try {
    const res = await contentApi.posts({ author_id: profile.value.id, page: 1, page_size: 12 })
    posts.value = res.items
  } finally {
    postsLoading.value = false
  }
}

async function toggleFollow() {
  if (!auth.isAuthed) return router.push({ name: 'login', query: { next: route.fullPath } })
  if (!profile.value) return
  busy.value = true
  try {
    if (profile.value.is_following) {
      await userApi.unfollow(profile.value.id)
      profile.value.is_following = false
      profile.value.follower_count = Math.max(0, (profile.value.follower_count || 1) - 1)
    } else {
      const res = await userApi.follow(profile.value.id)
      profile.value.follow_pending = Boolean(res.pending)
      profile.value.is_following = !res.pending
      if (!res.pending) profile.value.follower_count = (profile.value.follower_count || 0) + 1
    }
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    busy.value = false
  }
}

async function startChat() {
  if (!auth.isAuthed) return router.push({ name: 'login', query: { next: route.fullPath } })
  if (!profile.value) return
  try {
    const conv = await chatApi.openDirect(profile.value.id)
    router.push({ name: 'messages', query: { c: conv.id } })
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  }
}

function onChanged(updated: Post) {
  posts.value = posts.value.map((p) => (p.id === updated.id ? updated : p))
}

onMounted(load)
watch(() => route.params.id, load)
</script>

<template>
  <div class="page profile">
    <div v-if="loading" class="card card--pad faint">加载中…</div>
    <EmptyState v-else-if="!profile" title="用户不存在">
      <router-link to="/" class="btn" style="margin-top: 10px">回到首页</router-link>
    </EmptyState>
    <template v-else>
      <section class="card cover">
        <div class="cover__bg" :style="profile.background_url ? { backgroundImage: `url(${profile.background_url})` } : {}" />
        <div class="cover__body">
          <UserAvatar :src="profile.avatar_url" :name="lead" :size="86" class="cover__avatar" />
          <div class="cover__meta">
            <h1 class="cover__name">
              {{ lead }}
              <span v-if="profile.verified_type" class="pill pill--accent">{{ profile.verified_type === 'org' ? '机构认证' : '个人认证' }}</span>
            </h1>
            <p class="faint" style="margin: 0 0 6px">@{{ profile.username }} · 加入于 {{ formatDate(profile.created_at, 'YYYY-MM') }}</p>
            <p v-if="profile.signature" class="cover__sig">{{ profile.signature }}</p>
            <div class="row wrap" style="gap: 12px; font-size: 13px; color: var(--text-soft)">
              <span v-if="profile.region" class="row" style="gap: 4px"><el-icon><Location /></el-icon>{{ profile.region }}</span>
              <span><b style="color: var(--text)">{{ profile.post_count || 0 }}</b> 帖子</span>
              <span><b style="color: var(--text)">{{ profile.follower_count || 0 }}</b> 关注者</span>
              <span><b style="color: var(--text)">{{ profile.following_count || 0 }}</b> 关注中</span>
            </div>
          </div>
          <div class="cover__actions">
            <template v-if="profile.is_self">
              <router-link to="/settings" class="btn">编辑资料</router-link>
              <router-link to="/compose" class="btn btn--primary">发帖</router-link>
            </template>
            <template v-else>
              <button class="btn" :class="{ 'btn--primary': !profile.is_following && !profile.follow_pending }" :disabled="busy" @click="toggleFollow">
                {{ profile.follow_pending ? '已申请' : profile.is_following ? '已关注' : profile.is_followed_by ? '回关' : '关注' }}
              </button>
              <button class="btn btn--ghost" @click="startChat"><el-icon><ChatDotRound /></el-icon>私信</button>
            </template>
          </div>
        </div>
      </section>

      <div v-if="profile.tags?.length" class="row wrap" style="margin: 12px 0">
        <span v-for="t in profile.tags" :key="t" class="pill">{{ t }}</span>
      </div>

      <nav class="tabs">
        <button :class="{ on: tab === 'posts' }" @click="tab = 'posts'">帖子</button>
        <button :class="{ on: tab === 'liked' }" @click="tab = 'liked'">赞过</button>
        <button :class="{ on: tab === 'about' }" @click="tab = 'about'">关于</button>
      </nav>

      <template v-if="tab === 'posts'">
        <SkeletonList v-if="postsLoading" :count="2" />
        <EmptyState v-else-if="!posts.length" title="还没有公开帖子" />
        <div v-else class="col" style="gap: 12px">
          <PostCard v-for="p in posts" :key="p.id" :post="p" @changed="onChanged" />
        </div>
      </template>

      <div v-else-if="tab === 'liked'" class="card card--pad faint">赞过的内容仅本人可见。</div>

      <section v-else class="card card--pad">
        <h3>关于</h3>
        <p class="muted" style="white-space: pre-wrap">{{ profile.bio || '这位用户还没有填写简介。' }}</p>
        <div v-if="profile.links?.length" class="divider" />
        <ul v-if="profile.links?.length" class="links">
          <li v-for="l in profile.links" :key="l">
            <el-icon><LinkIcon /></el-icon>
            <a :href="l" target="_blank" rel="noopener nofollow">{{ l }}</a>
          </li>
        </ul>
        <div v-if="profile.badges?.length" style="margin-top: 12px">
          <div class="row wrap" style="gap: 6px">
            <span v-for="b in profile.badges" :key="b" class="pill pill--accent">{{ b }}</span>
          </div>
        </div>
      </section>
    </template>
  </div>
</template>

<style scoped>
.cover { overflow: hidden; }
.cover__bg {
  height: 132px;
  background:
    radial-gradient(600px 200px at 20% 0%, rgba(110, 231, 183, 0.28), transparent 70%),
    radial-gradient(500px 180px at 80% 20%, rgba(125, 211, 252, 0.22), transparent 70%),
    var(--bg-soft);
  background-size: cover; background-position: center;
}
.cover__body { display: flex; align-items: flex-end; gap: 16px; padding: 0 22px 20px; margin-top: -34px; position: relative; flex-wrap: wrap; }
.cover__avatar { border: 3px solid var(--bg-elev); box-shadow: var(--shadow); }
.cover__meta { flex: 1 1 240px; min-width: 0; padding-bottom: 2px; }
.cover__name { font-size: 22px; display: flex; align-items: center; gap: 8px; flex-wrap: wrap; margin: 6px 0 4px; }
.cover__sig { color: var(--text-soft); font-size: 14px; margin: 0 0 8px; }
.cover__actions { display: flex; gap: 8px; padding-bottom: 4px; }
.tabs { display: flex; gap: 4px; margin: 18px 0 14px; border-bottom: 1px solid var(--line); }
.tabs button {
  border: 0; background: transparent; color: var(--text-soft);
  padding: 10px 14px; font-size: 14px; cursor: pointer; border-bottom: 2px solid transparent; margin-bottom: -1px;
}
.tabs button.on { color: var(--text); border-bottom-color: var(--accent); }
.links { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 8px; font-size: 13.5px; }
.links li { display: flex; align-items: center; gap: 8px; }
.links a { color: var(--accent-2); word-break: break-all; }
</style>
