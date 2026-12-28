<script setup lang="ts">
import { onMounted, ref } from 'vue'
import PostCard from '@/components/PostCard.vue'
import SkeletonList from '@/components/SkeletonList.vue'
import EmptyState from '@/components/EmptyState.vue'
import UserAvatar from '@/components/UserAvatar.vue'
import { contentApi, userApi, systemApi, tagApi, type Category, type Post, type PublicUser } from '@/api'
import { errorMessage } from '@/api/http'
import { useAuthStore } from '@/stores/auth'
import { useI18n } from '@/i18n'
import { useUiStore } from '@/stores/ui'

const auth = useAuthStore()
const { t } = useI18n()
const ui = useUiStore()

const posts = ref<Post[]>([])
const categories = ref<Category[]>([])
const activeCategory = ref(0)
const sort = ref<'new' | 'hot' | 'top'>('hot')
const loading = ref(true)
const loadingMore = ref(false)
const page = ref(1)
const hasMore = ref(false)
const tags = ref<Array<{ id: number; name: string; post_count: number }>>([])
const followedTags = ref<Array<{ tag: string; following: boolean; muted: boolean }>>([])
const people = ref<PublicUser[]>([])
const siteName = ref('OpenForum')
const siteTagline = ref('开放、自托管的社区平台')

async function load(reset = true) {
  if (reset) {
    loading.value = true
    page.value = 1
  } else {
    loadingMore.value = true
  }
  try {
    const res = await contentApi.posts({
      page: page.value,
      page_size: 12,
      sort: sort.value,
      category_id: activeCategory.value || undefined,
    })
    posts.value = reset ? res.items : [...posts.value, ...res.items]
    hasMore.value = res.page.has_more
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    loading.value = false
    loadingMore.value = false
  }
}

async function loadMore() {
  page.value += 1
  await load(false)
}

function pickCategory(id: number) {
  activeCategory.value = id
  load()
}

function pickSort(s: 'new' | 'hot' | 'top') {
  sort.value = s
  load()
}

function onChanged(updated: Post) {
  posts.value = posts.value.map((p) => (p.id === updated.id ? updated : p))
}

onMounted(async () => {
  await load()
  Promise.allSettled([
    contentApi.categories().then((r) => (categories.value = r)),
    contentApi.trendingTags().then((r) => (tags.value = r)).catch(() => undefined),
    auth.isAuthed ? tagApi.preferences().then((r) => (followedTags.value = r.filter((x) => x.following))).catch(() => undefined) : Promise.resolve(),
    userApi.suggested().then((r) => (people.value = r)).catch(() => undefined),
    systemApi.settings().then((s) => {
      siteName.value = s['site.name'] || siteName.value
      siteTagline.value = s['site.tagline'] || siteTagline.value
    }),
  ])
})
</script>

<template>
  <div class="page home">
    <section class="hero card">
      <div class="hero__copy">
        <span class="pill pill--accent">开源 · 自托管 · 可插拔</span>
        <h1 class="hero__title">{{ siteName }}</h1>
        <p class="hero__slogan">{{ siteTagline }}</p>
        <p class="muted hero__sub">Open · Collaborate · Share — {{ t('home.heroSub') }}</p>
        <div class="row wrap">
          <router-link v-if="!auth.isAuthed" to="/register" class="btn btn--primary">{{ t('home.createAccount') }}</router-link>
          <router-link v-else to="/compose" class="btn btn--primary">写第一篇帖子</router-link>
          <router-link to="/channels" class="btn">{{ t('home.browseChannels') }}</router-link>
        </div>
      </div>
      <div class="hero__art" aria-hidden="true">
        <img class="hero__mark" src="/icons/logo-mark.png" alt="" />
        <div class="orb orb--a" />
        <div class="orb orb--b" />
      </div>
    </section>

    <div class="home__grid">
      <div class="home__main">
        <div class="toolbar card">
          <div class="cats">
            <button :class="{ on: activeCategory === 0 }" @click="pickCategory(0)">{{ t('common.all') }}</button>
            <button
              v-for="c in categories"
              :key="c.id"
              :class="{ on: activeCategory === c.id }"
              @click="pickCategory(c.id)"
            >
              {{ c.name }}
            </button>
          </div>
          <div class="seg">
            <button :class="{ on: sort === 'hot' }" @click="pickSort('hot')">{{ t('home.hot') }}</button>
            <button :class="{ on: sort === 'new' }" @click="pickSort('new')">{{ t('home.latest') }}</button>
            <button :class="{ on: sort === 'top' }" @click="pickSort('top')">{{ t('home.best') }}</button>
          </div>
        </div>

        <SkeletonList v-if="loading" :count="3" />
        <template v-else>
          <EmptyState v-if="!posts.length" :title="t('home.emptyFeed')" :hint="t('home.community')">
            <router-link to="/compose" class="btn btn--primary" style="margin-top: 10px">去发帖</router-link>
          </EmptyState>
          <div v-else class="feed">
            <PostCard v-for="p in posts" :key="p.id" :post="p" @changed="onChanged" />
          </div>
          <div v-if="hasMore" class="more">
            <button class="btn" :disabled="loadingMore" @click="loadMore">
              {{ loadingMore ? t('common.loading') : t('common.more') }}
            </button>
          </div>
        </template>
      </div>

      <aside class="home__aside">
        <section class="card card--pad">
          <h3>{{ t('home.trendingTags') }}</h3>
          <div v-if="tags.length" class="tags">
            <router-link v-for="t in tags.slice(0, 12)" :key="t.id" :to="`/tag/${encodeURIComponent(t.name)}`" class="tag">
              <span># {{ t.name }}</span>
              <span class="faint">{{ t.post_count }}</span>
            </router-link>
          </div>
          <p v-else class="faint" style="font-size: 13px; margin: 0">{{ t('home.noTags') }}</p>
        </section>

        <section v-if="followedTags.length" class="card card--pad">
          <h3>{{ t('home.followedTags') }}</h3>
          <div class="tags">
            <router-link v-for="t in followedTags.slice(0, 12)" :key="t.tag" :to="`/tag/${encodeURIComponent(t.tag)}`" class="tag">
              <span># {{ t.tag }}</span>
            </router-link>
          </div>
        </section>

        <section v-if="people.length" class="card card--pad">
          <h3>{{ t('home.suggested') }}</h3>
          <ul class="people">
            <li v-for="u in people.slice(0, 5)" :key="u.id" class="row">
              <router-link :to="`/u/${u.username}`" class="row grow" style="min-width: 0">
                <UserAvatar :src="u.avatar_url" :name="u.nickname || u.username" :size="34" />
                <span class="col" style="gap: 0; min-width: 0">
                  <span class="people__name">{{ u.nickname || u.username }}</span>
                  <span class="faint people__sig">{{ u.signature || t('home.quiet') }}</span>
                </span>
              </router-link>
            </li>
          </ul>
        </section>

        <section class="card card--pad about">
          <h3>{{ t('home.about') }}</h3>
          <p class="faint" style="font-size: 13px; margin: 0">{{ t('home.aboutText') }}</p>
        </section>
      </aside>
    </div>
  </div>
</template>

<style scoped>
.home { padding-top: 18px; }
.hero {
  position: relative; overflow: hidden; display: flex; align-items: center; justify-content: space-between;
  gap: 24px; padding: 28px 30px; margin-bottom: 18px;
  background: linear-gradient(120deg, rgba(110, 231, 183, 0.09), transparent 42%), var(--bg-elev);
}
.hero__title { font-size: 30px; margin: 12px 0 6px; letter-spacing: -0.02em; }
.hero__slogan { margin: 2px 0 8px; font-size: 13.5px; letter-spacing: 0.14em; color: var(--accent); }
.hero__sub { max-width: 480px; font-size: 14.5px; }
.hero__art { position: relative; width: 200px; height: 130px; flex: none; display: grid; place-items: center; }
.hero__mark { width: 122px; height: 122px; object-fit: contain; filter: drop-shadow(0 0 26px rgba(125, 211, 252, 0.28)); }
.orb { position: absolute; border-radius: 50%; filter: blur(2px); }
.orb--a { width: 120px; height: 120px; right: 20px; top: 10px; background: radial-gradient(circle at 30% 30%, rgba(110, 231, 183, 0.55), transparent 68%); }
.orb--b { width: 110px; height: 110px; right: 80px; top: 40px; background: radial-gradient(circle at 60% 40%, rgba(125, 211, 252, 0.45), transparent 70%); }
.home__grid { display: grid; grid-template-columns: minmax(0, 1fr) 292px; gap: 18px; align-items: start; }
.toolbar { display: flex; align-items: center; justify-content: space-between; gap: 10px; padding: 8px 10px; margin-bottom: 14px; position: sticky; top: calc(var(--header-h) + 10px); z-index: 10; background: var(--glass); backdrop-filter: blur(14px); }
.cats { display: flex; gap: 4px; overflow-x: auto; scrollbar-width: none; }
.cats::-webkit-scrollbar { display: none; }
.cats button { border: 0; background: transparent; color: var(--text-soft); padding: 7px 12px; border-radius: 9px; font-size: 13.5px; white-space: nowrap; cursor: pointer; }
.cats button:hover { background: var(--bg-soft); color: var(--text); }
.cats button.on { background: rgba(110, 231, 183, 0.12); color: var(--accent); }
.seg { display: inline-flex; padding: 3px; border-radius: 999px; background: var(--bg-soft); flex: none; }
.seg button { border: 0; background: transparent; color: var(--text-soft); padding: 5px 11px; border-radius: 999px; font-size: 12.5px; cursor: pointer; }
.seg button.on { background: var(--bg-elev); color: var(--text); }
.feed { display: flex; flex-direction: column; gap: 12px; }
.more { display: flex; justify-content: center; margin-top: 16px; }
.home__aside { display: flex; flex-direction: column; gap: 14px; position: sticky; top: calc(var(--header-h) + 18px); }
.home__aside h3 { font-size: 14px; text-transform: uppercase; letter-spacing: 0.06em; color: var(--text-faint); margin-bottom: 10px; }
.tags { display: flex; flex-direction: column; gap: 2px; }
.tag { display: flex; justify-content: space-between; padding: 7px 8px; border-radius: 8px; font-size: 13.5px; }
.tag:hover { background: var(--bg-soft); }
.people { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 12px; }
.people__name { font-size: 13.5px; font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.people__sig { font-size: 12px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.about p { line-height: 1.6; }
@media (max-width: 1080px) {
  .home__grid { grid-template-columns: minmax(0, 1fr); }
  .home__aside { position: static; flex-direction: row; flex-wrap: wrap; }
  .home__aside > section { flex: 1 1 240px; }
}
@media (max-width: 620px) {
  .hero { padding: 22px 18px; }
  .hero__art { display: none; }
  .toolbar { flex-direction: column; align-items: stretch; }
}
</style>
