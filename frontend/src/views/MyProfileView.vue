<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import PostCard from '@/components/PostCard.vue'
import EmptyState from '@/components/EmptyState.vue'
import UserAvatar from '@/components/UserAvatar.vue'
import { channelApi, contentApi, type Channel, type Post } from '@/api'
import { errorMessage } from '@/api/http'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'
import { compactNumber } from '@/utils/time'
import { useI18n } from '@/i18n'

/**
 * 「我的」页。个人主页是给别人看的，这一页是给自己用的：
 * 一眼看到数据、我的帖子、我的频道与常用入口，不用先点进主页再翻。
 */
const auth = useAuthStore()
const { t } = useI18n()
const ui = useUiStore()
const router = useRouter()

const posts = ref<Post[]>([])
const channels = ref<Channel[]>([])
const loading = ref(true)
const tab = ref<'posts' | 'channels'>('posts')

const me = computed(() => auth.user)
const siteCode = computed(() => {
  const pid = String(me.value?.public_id || '').replace(/-/g, '')
  return pid ? `OF-${pid.slice(0, 8).toUpperCase()}` : ''
})
const stats = computed(() => [
  { label: '粉丝', value: compactNumber(me.value?.follower_count || 0) },
  { label: '关注', value: compactNumber(me.value?.following_count || 0) },
  { label: '积分', value: compactNumber(me.value?.points || 0) },
  { label: '等级', value: `Lv.${me.value?.level ?? 1}` },
])

const entries = computed(() =>
  [
    { to: '/settings', label: '编辑资料与设置', icon: '⚙' },
    { to: '/compose', label: '写点东西', icon: '✎' },
    { to: '/bookmarks', label: '我的收藏', icon: '☆' },
    { to: '/drafts', label: '草稿箱', icon: '▤' },
    { to: '/points', label: '积分与任务', icon: '★' },
    { to: '/verify', label: '认证中心', icon: '✔' },
    { to: '/groups', label: '我的群聊', icon: '☰' },
    ...(auth.isStaff ? [{ to: '/admin', label: '管理后台', icon: '⚑' }] : []),
  ],
)

async function load() {
  if (!me.value) return
  loading.value = true
  try {
    const [p, c] = await Promise.allSettled([
      contentApi.posts({ author_id: me.value.id, page: 1, page_size: 10 }),
      channelApi.mine(),
    ])
    if (p.status === 'fulfilled') posts.value = p.value.items
    if (c.status === 'fulfilled') channels.value = c.value
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    loading.value = false
  }
}

onMounted(load)
</script>

<template>
  <div class="page">
    <section class="card me">
      <div class="me__head">
        <UserAvatar :src="me?.avatar_url" :name="me?.nickname || me?.username" :size="72" />
        <div class="grow">
          <h1 class="me__name">
            {{ me?.nickname || me?.username }}
            <span v-if="me?.verified_type" class="me__verified">已认证</span>
          </h1>
          <p class="faint me__sub">@{{ me?.username }}<span v-if="siteCode"> · {{ siteCode }}</span></p>
          <p class="faint me__sig">{{ me?.signature || '还没写签名，去设置里补一句吧。' }}</p>
        </div>
        <div class="me__actions">
          <button class="btn btn--sm" @click="router.push(`/u/${me?.username}`)">看我的主页</button>
        </div>
      </div>

      <div class="me__stats">
        <div v-for="s in stats" :key="s.label" class="me__stat">
          <strong>{{ s.value }}</strong>
          <span class="faint">{{ s.label }}</span>
        </div>
      </div>

      <div class="me__entries">
        <router-link v-for="e in entries" :key="e.to" :to="e.to" class="me__entry">
          <span class="me__icon">{{ e.icon }}</span>{{ e.label }}
        </router-link>
      </div>
    </section>

    <div class="seg" style="margin: 16px 0">
      <button :class="{ on: tab === 'posts' }" @click="tab = 'posts'">{{ t('me.posts') }}</button>
      <button :class="{ on: tab === 'channels' }" @click="tab = 'channels'">{{ t('me.channels') }}</button>
    </div>

    <div v-if="loading" class="card card--pad faint">{{ t('common.loading') }}</div>
    <template v-else>
      <template v-if="tab === 'posts'">
        <div v-if="posts.length" class="col" style="gap: 12px">
          <PostCard v-for="p in posts" :key="p.id" :post="p" />
        </div>
        <EmptyState v-else title="还没有发过帖子" hint="写下第一篇，慢慢会有人回的">
          <router-link to="/compose" class="btn btn--primary">去发帖</router-link>
        </EmptyState>
      </template>

      <template v-else>
        <div v-if="channels.length" class="grid grid--2">
          <router-link v-for="c in channels" :key="c.id" :to="`/c/${c.slug}`" class="card card--pad chan">
            <UserAvatar :src="c.avatar_url" :name="c.name" :size="40" square />
            <div class="grow">
              <strong style="font-size: 14px">{{ c.name }}</strong>
              <p class="faint" style="font-size: 12px; margin: 2px 0 0">{{ compactNumber(c.subscriber_count || 0) }} 订阅</p>
            </div>
          </router-link>
        </div>
        <EmptyState v-else title="还没有频道" hint="频道需要 10 万粉丝才能开通，先去频道页看看进度">
          <router-link to="/channels" class="btn">去频道页</router-link>
        </EmptyState>
      </template>
    </template>
  </div>
</template>

<style scoped>
.me { padding: 20px; }
.me__head { display: flex; gap: 16px; align-items: flex-start; flex-wrap: wrap; }
.me__name { font-size: 22px; margin: 0 0 2px; display: flex; align-items: center; gap: 8px; }
.me__verified { font-size: 11px; padding: 2px 7px; border-radius: 999px; color: var(--accent); border: 1px solid color-mix(in srgb, var(--accent) 40%, transparent); }
.me__sub { margin: 0; font-size: 12.5px; }
.me__sig { margin: 6px 0 0; font-size: 13px; }
.me__actions { margin-left: auto; }
.me__stats { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 10px; margin-top: 18px; }
.me__stat { display: flex; flex-direction: column; gap: 2px; padding: 10px 12px; border-radius: 12px; background: var(--bg-soft); }
.me__stat strong { font-size: 17px; }
.me__stat span { font-size: 11.5px; }
.me__entries { display: flex; flex-wrap: wrap; gap: 8px; margin-top: 14px; }
.me__entry { display: inline-flex; align-items: center; gap: 6px; padding: 7px 12px; border-radius: 999px; border: 1px solid var(--line); color: var(--text); text-decoration: none; font-size: 13px; }
.me__entry:hover { border-color: var(--accent); color: var(--accent); }
.me__icon { font-size: 12px; color: var(--accent); }
.chan { display: flex; align-items: center; gap: 12px; }
.seg { display: inline-flex; padding: 3px; border-radius: 999px; background: var(--bg-soft); }
.seg button { border: 0; background: transparent; color: var(--text-soft); padding: 6px 14px; border-radius: 999px; font-size: 13px; cursor: pointer; }
.seg button.on { background: var(--bg-elev); color: var(--text); }
@media (max-width: 520px) {
  .me__stats { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .me__actions { margin-left: 0; }
}
</style>
