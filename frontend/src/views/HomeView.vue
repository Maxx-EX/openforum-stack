<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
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
const notice = ref('')
const noticeURL = ref('')
const noticeHidden = ref(false)
const freshCount = ref(0)
const freshTopId = ref(0)
const sentinel = ref<HTMLElement | null>(null)

// Filters survive a reload: coming back from a post should land on the same
// shelf you left, not reset to "hot" every time.
const SORT_KEY = 'of:home:sort'
const CAT_KEY = 'of:home:cat'
let pollTimer: number | undefined
let observer: IntersectionObserver | undefined

// Cheap "anything new?" probe: one row of the newest posts, compared with the
// id we already show. Kept out of the WebSocket path so it still works when the
// socket is down.
async function checkFresh() {
  if (document.hidden || loading.value || freshCount.value) return
  try {
    const res = await contentApi.posts({ page: 1, page_size: 20, sort: 'new' })
    if (!res.items.length) return
    const shown = new Set(posts.value.map((p) => p.id))
    const unseen = res.items.filter((p) => !shown.has(p.id))
    // With a category filter active only that shelf counts as new.
    const relevant = activeCategory.value ? unseen.filter((p) => p.category_id === activeCategory.value) : unseen
    if (posts.value.length && relevant.length) {
      freshCount.value = relevant.length
      freshTopId.value = relevant[0].id
    }
  } catch {
    /* a failed probe must never disturb the feed */
  }
}

async function load(reset = true) {
  if (reset) {
    freshCount.value = 0
    freshTopId.value = 0
  }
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
    await nextTick()
    watchSentinel()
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
  try { localStorage.setItem(CAT_KEY, String(id)) } catch { /* private mode */ }
  load()
}

function pickSort(s: 'new' | 'hot' | 'top') {
  sort.value = s
  try { localStorage.setItem(SORT_KEY, s) } catch { /* private mode */ }
  load()
}

function dismissNotice() {
  noticeHidden.value = true
  try { sessionStorage.setItem('of:notice', notice.value) } catch { /* private mode */ }
}

function onChanged(updated: Post) {
  posts.value = posts.value.map((p) => (p.id === updated.id ? updated : p))
}

onMounted(async () => {
  try {
    const savedSort = localStorage.getItem(SORT_KEY)
    if (savedSort === 'new' || savedSort === 'hot' || savedSort === 'top') sort.value = savedSort
    const savedCat = Number(localStorage.getItem(CAT_KEY) || 0)
    if (Number.isFinite(savedCat) && savedCat > 0) activeCategory.value = savedCat
  } catch { /* private mode */ }

  await load()
  Promise.allSettled([
    contentApi.categories().then((r) => (categories.value = r)),
    contentApi.trendingTags().then((r) => (tags.value = r)).catch(() => undefined),
    auth.isAuthed ? tagApi.preferences().then((r) => (followedTags.value = r.filter((x) => x.following))).catch(() => undefined) : Promise.resolve(),
    userApi.suggested().then((r) => (people.value = r)).catch(() => undefined),
    systemApi.settings().then((s) => {
      siteName.value = s['site.name'] || siteName.value
      siteTagline.value = s['site.tagline'] || siteTagline.value
      notice.value = s['site.notice'] || ''
      noticeURL.value = s['site.notice_url'] || ''
      try { noticeHidden.value = sessionStorage.getItem('of:notice') === notice.value } catch { /* private mode */ }
    }),
  ])

  // Auto-load on scroll: the sentinel sits right under the last card, so the
  // next page is already in flight by the time you reach the button.
  if (typeof IntersectionObserver !== 'undefined') {
    observer = new IntersectionObserver((entries) => {
      if (entries.some((e) => e.isIntersecting) && hasMore.value && !loadingMore.value && !loading.value) {
        loadMore()
      }
    }, { rootMargin: '400px 0px' })
  }
  watchSentinel()

  pollTimer = window.setInterval(checkFresh, 45000)
  document.addEventListener('visibilitychange', onVisible)
})

function onVisible() {
  if (!document.hidden) checkFresh()
}

function watchSentinel() {
  if (!observer) return
  if (sentinel.value) observer.observe(sentinel.value)
}

onBeforeUnmount(() => {
  if (pollTimer) window.clearInterval(pollTimer)
  if (observer) observer.disconnect()
  document.removeEventListener('visibilitychange', onVisible)
})
</script>

<template>
  <div class="page home">
    <section class="feedhead card">
      <div class="feedhead__brand">
        <img class="feedhead__mark" src="/icons/logo-mark.png" alt="" />
        <div class="feedhead__copy">
          <div class="row" style="gap: 8px; align-items: baseline">
            <h1 class="feedhead__name">{{ siteName }}</h1>
            <span class="feedhead__slogan">{{ siteTagline }}</span>
          </div>
          <p class="feedhead__sub">{{ t('home.heroSub') }}</p>
        </div>
      </div>
      <div class="feedhead__acts">
        <router-link to="/channels" class="btn btn--ghost btn--sm">{{ t('home.browseChannels') }}</router-link>
        <router-link v-if="auth.isAuthed" to="/compose" class="btn btn--primary btn--sm">发帖</router-link>
        <template v-else>
          <router-link to="/login" class="btn btn--ghost btn--sm">{{ t('nav.login') }}</router-link>
          <router-link to="/register" class="btn btn--primary btn--sm">{{ t('home.createAccount') }}</router-link>
        </template>
      </div>
    </section>

    <div v-if="notice && !noticeHidden" class="notice card">
      <span class="notice__dot">•</span>
      <a v-if="noticeURL" :href="noticeURL" target="_blank" rel="noopener noreferrer" class="notice__text">{{ notice }}</a>
      <span v-else class="notice__text">{{ notice }}</span>
      <button class="notice__x" aria-label="关闭公告" @click="dismissNotice">×</button>
    </div>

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

        <button v-if="freshCount" class="fresh" @click="load()">
          <span class="fresh__dot" />有 {{ freshCount }} 条新帖子 · 点此刷新
        </button>

        <SkeletonList v-if="loading" :count="4" />
        <template v-else>
          <EmptyState v-if="!posts.length" :title="t('home.emptyFeed')" :hint="t('home.community')">
            <router-link to="/compose" class="btn btn--primary" style="margin-top: 10px">去发帖</router-link>
          </EmptyState>
          <div v-else class="feed">
            <PostCard v-for="p in posts" :key="p.id" :post="p" @changed="onChanged" />
            <div ref="sentinel" class="sentinel" aria-hidden="true" />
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
          <p v-else class="faint" style="font-size: 13px; margin: 0">标签会在发帖时自动生成，发第一篇就热闹起来了。</p>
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

    <router-link v-if="auth.isAuthed" to="/compose" class="fab" aria-label="发帖">＋</router-link>
  </div>
</template>

<style scoped>
.home { padding-top: 18px; }
.feedhead {
  display: flex; align-items: center; justify-content: space-between; gap: 16px;
  padding: 14px 18px; margin-bottom: 14px;
  background: linear-gradient(100deg, rgba(110, 231, 183, 0.08), transparent 46%), var(--bg-elev);
}
.feedhead__brand { display: flex; align-items: center; gap: 12px; min-width: 0; }
.feedhead__mark { width: 38px; height: 38px; object-fit: contain; flex: none; filter: drop-shadow(0 0 14px rgba(125, 211, 252, 0.22)); }
.feedhead__copy { min-width: 0; }
.feedhead__name { font-size: 21px; margin: 0; letter-spacing: -0.01em; }
.feedhead__slogan { font-size: 12px; letter-spacing: 0.1em; color: var(--accent); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.feedhead__sub { margin: 3px 0 0; font-size: 13px; color: var(--text-faint); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.feedhead__acts { display: flex; align-items: center; gap: 8px; flex: none; }
.fab {
  display: none; position: fixed; right: 18px; bottom: calc(var(--tabbar-h, 62px) + 18px);
  width: 52px; height: 52px; border-radius: 50%; place-items: center;
  background: var(--accent); color: #05231a; font-size: 26px; line-height: 1;
  box-shadow: 0 10px 30px rgba(110, 231, 183, 0.32); z-index: 30;
}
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
.fresh {
  display: flex; align-items: center; gap: 8px; width: 100%; margin-bottom: 10px;
  padding: 9px 14px; border-radius: 999px; cursor: pointer;
  border: 1px solid rgba(110, 231, 183, 0.28); background: rgba(110, 231, 183, 0.09);
  color: var(--accent); font-size: 13px;
}
.fresh:hover { background: rgba(110, 231, 183, 0.16); }
.fresh__dot { width: 7px; height: 7px; border-radius: 50%; background: var(--accent); box-shadow: 0 0 0 3px rgba(110, 231, 183, 0.16); }
.sentinel { height: 1px; }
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
  .feedhead { padding: 14px 14px; }
  .feedhead__sub { display: none; }
  .toolbar { flex-direction: column; align-items: stretch; }
  .fab { display: grid; }
}
.notice { display: flex; align-items: center; gap: 10px; padding: 9px 14px; margin-bottom: 12px; font-size: 13px; border-color: rgba(110, 231, 183, 0.28); }
.notice__dot { color: var(--accent); }
.notice__text { flex: 1 1 auto; min-width: 0; color: var(--text-soft); text-decoration: none; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
a.notice__text:hover { color: var(--text); text-decoration: underline; }
.notice__x { border: 0; background: transparent; color: var(--text-faint); font-size: 16px; cursor: pointer; line-height: 1; padding: 2px 4px; }
</style>
