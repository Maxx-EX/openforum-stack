<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ChatDotRound, Location, Link as LinkIcon, Share, MoreFilled, CopyDocument, Lock } from '@element-plus/icons-vue'
import UserAvatar from '@/components/UserAvatar.vue'
import PostCard from '@/components/PostCard.vue'
import EmptyState from '@/components/EmptyState.vue'
import SkeletonList from '@/components/SkeletonList.vue'
import { chatApi, contentApi, reportApi, userApi, type Post, type PublicUser } from '@/api'
import { errorMessage } from '@/api/http'
import { formatDate } from '@/utils/time'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'

interface Profile extends PublicUser {
  background_url?: string
  region?: string
  gender?: string
  birthday?: string
  tags?: string[]
  links?: string[]
  is_self?: boolean
  is_following?: boolean
  is_followed_by?: boolean
  follow_pending?: boolean
  blocked?: boolean
  private?: boolean
  badges?: string[]
  like_count?: number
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
const siteOrigin = window.location.origin
const busy = ref(false)
const menuOpen = ref(false)

// follower / following drawer
const listOpen = ref(false)
const listKind = ref<'followers' | 'following'>('followers')
const listRows = ref<PublicUser[]>([])
const listLoading = ref(false)
const listTotal = ref(0)

// report dialog
const reportOpen = ref(false)
const reportReason = ref('spam')
const reportDetail = ref('')
const reportBusy = ref(false)
const reportReasons = [
  { key: 'spam', label: '广告或垃圾内容' },
  { key: 'harassment', label: '骚扰、辱骂' },
  { key: 'illegal', label: '违法违规' },
  { key: 'infringe', label: '侵权或冒充' },
  { key: 'other', label: '其他' },
]

const ident = computed(() => String(route.params.id || ''))
const lead = computed(() => profile.value?.nickname || profile.value?.username || '用户')
/** Stable public code, same derivation as the watermark (OF- + first 8 hex). */
const siteCode = computed(() => {
  const pid = (profile.value?.public_id || '').replace(/-/g, '').toUpperCase()
  return pid ? `OF-${pid.slice(0, 8)}` : ''
})
const verifiedLabel = computed(() => {
  switch (profile.value?.verified_type) {
    case 'official_account': return '官方账号'
    case 'personal': return '个人认证'
    case 'org':
    case 'organization': return '机构认证'
    case 'enterprise': return '企业认证'
    case 'media': return '媒体认证'
    default: return profile.value?.verified_type ? '已认证' : ''
  }
})
const genderLabel = computed(() => {
  const g = (profile.value?.gender || '').toLowerCase()
  if (g === 'male' || g === 'm' || g === '1') return '男'
  if (g === 'female' || g === 'f' || g === '2') return '女'
  return ''
})

async function load() {
  loading.value = true
  postsLoading.value = true
  tab.value = 'posts'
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
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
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

async function openList(kind: 'followers' | 'following') {
  if (!profile.value) return
  listKind.value = kind
  listOpen.value = true
  listLoading.value = true
  listRows.value = []
  try {
    const page = await (kind === 'followers' ? userApi.followers : userApi.following)(profile.value.id)
    listRows.value = (page.items || []) as PublicUser[]
    listTotal.value = page.page?.total || listRows.value.length
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    listLoading.value = false
  }
}

function goUser(u: PublicUser) {
  listOpen.value = false
  router.push(`/u/${u.username}`)
}

async function copy(text: string, label: string) {
  try {
    await navigator.clipboard.writeText(text)
    ui.toast(`${label}已复制`, 'success')
  } catch {
    ui.toast('复制失败，请手动选择', 'error')
  }
  menuOpen.value = false
}

function share() {
  copy(`${window.location.origin}/u/${profile.value?.username}`, '主页链接')
}

async function toggleBlock() {
  if (!profile.value || !auth.isAuthed) return router.push({ name: 'login' })
  busy.value = true
  try {
    if (profile.value.blocked) {
      await userApi.unblock(profile.value.id)
      profile.value.blocked = false
      profile.value.is_following = false
      ui.toast('已解除屏蔽', 'success')
    } else {
      await userApi.block(profile.value.id)
      profile.value.blocked = true
      profile.value.is_following = false
      ui.toast('已屏蔽，对方无法关注或私信你', 'success')
    }
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    busy.value = false
    menuOpen.value = false
  }
}

async function submitReport() {
  if (!profile.value) return
  reportBusy.value = true
  try {
    await reportApi.create('user', profile.value.id, reportReason.value, reportDetail.value)
    ui.toast('举报已提交，管理团队会尽快处理', 'success')
    reportOpen.value = false
    reportDetail.value = ''
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    reportBusy.value = false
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
        <div class="cover__bg" :style="profile.background_url ? { backgroundImage: `url(${profile.background_url})` } : {}">
          <img class="cover__mark" src="/icons/logo-mark.png" alt="" />
        </div>
        <div class="cover__body">
          <UserAvatar :src="profile.avatar_url" :name="lead" :size="86" class="cover__avatar" />
          <div class="cover__meta">
            <h1 class="cover__name">
              {{ lead }}
              <span v-if="verifiedLabel" class="pill pill--accent">{{ verifiedLabel }}</span>
              <span v-if="profile.badge_text" class="pill">{{ profile.badge_text }}</span>
            </h1>
            <p class="faint" style="margin: 0 0 6px">
              @{{ profile.username }} · 加入于 {{ formatDate(profile.created_at, 'YYYY-MM') }}
              <span v-if="profile.level"> · Lv.{{ profile.level }}</span>
            </p>
            <p v-if="profile.signature" class="cover__sig">{{ profile.signature }}</p>
            <div class="stats">
              <button class="stat" type="button" @click="tab = 'posts'">
                <b>{{ profile.post_count || 0 }}</b><span>帖子</span>
              </button>
              <button class="stat" type="button" @click="openList('followers')">
                <b>{{ profile.follower_count || 0 }}</b><span>关注者</span>
              </button>
              <button class="stat" type="button" @click="openList('following')">
                <b>{{ profile.following_count || 0 }}</b><span>关注中</span>
              </button>
              <span class="stat stat--plain"><b>{{ profile.like_count || 0 }}</b><span>获赞</span></span>
              <span v-if="profile.visit_count" class="stat stat--plain"><b>{{ profile.visit_count }}</b><span>主页访问</span></span>
            </div>
          </div>
          <div class="cover__actions">
            <template v-if="profile.is_self">
              <router-link to="/compose" class="btn btn--primary">发帖</router-link>
              <router-link to="/settings" class="btn">编辑资料</router-link>
              <router-link to="/verify" class="btn btn--ghost">认证中心</router-link>
              <button class="icon-btn" title="分享主页" @click="share"><el-icon><Share /></el-icon></button>
            </template>
            <template v-else>
              <button class="btn" :class="{ 'btn--primary': !profile.is_following && !profile.follow_pending }" :disabled="busy" @click="toggleFollow">
                {{ profile.blocked ? '已屏蔽' : profile.follow_pending ? '已申请' : profile.is_following ? '已关注' : profile.is_followed_by ? '回关' : '关注' }}
              </button>
              <button class="btn btn--ghost" @click="startChat"><el-icon><ChatDotRound /></el-icon>私信</button>
              <button class="icon-btn" title="分享主页" @click="share"><el-icon><Share /></el-icon></button>
              <div class="menu-wrap">
                <button class="icon-btn" title="更多" @click="menuOpen = !menuOpen"><el-icon><MoreFilled /></el-icon></button>
                <div v-if="menuOpen" class="menu card">
                  <button class="menu__item" type="button" @click="copy(`${siteOrigin}/u/${profile.username}`, '主页链接')">
                    <el-icon><CopyDocument /></el-icon>复制主页链接
                  </button>
                  <button v-if="siteCode" class="menu__item" type="button" @click="copy(siteCode, '站点码')">
                    <el-icon><CopyDocument /></el-icon>复制站点码 {{ siteCode }}
                  </button>
                  <button class="menu__item" type="button" @click="toggleBlock">
                    <el-icon><Lock /></el-icon>{{ profile.blocked ? '解除屏蔽' : '屏蔽此人' }}
                  </button>
                  <button class="menu__item menu__item--danger" type="button" @click="menuOpen = false; reportOpen = true">举报</button>
                </div>
              </div>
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
        <EmptyState v-else-if="!posts.length" title="还没有公开帖子">
          <router-link v-if="profile.is_self" to="/compose" class="btn btn--primary" style="margin-top: 10px">写一篇</router-link>
        </EmptyState>
        <div v-else class="col" style="gap: 12px">
          <PostCard v-for="p in posts" :key="p.id" :post="p" @changed="onChanged" />
        </div>
      </template>

      <div v-else-if="tab === 'liked'" class="card card--pad faint">赞过的内容仅本人可见。</div>

      <section v-else class="card card--pad about">
        <h3>关于</h3>
        <p class="muted" style="white-space: pre-wrap">{{ profile.bio || '这位用户还没有填写简介。' }}</p>

        <dl class="facts">
          <div v-if="siteCode">
            <dt>站点码</dt>
            <dd>
              <code>{{ siteCode }}</code>
              <button class="linkbtn" type="button" @click="copy(siteCode, '站点码')">复制</button>
            </dd>
          </div>
          <div v-if="verifiedLabel"><dt>认证</dt><dd>{{ verifiedLabel }}</dd></div>
          <div v-if="profile.region"><dt>地区</dt><dd>{{ profile.region }}</dd></div>
          <div v-if="genderLabel"><dt>性别</dt><dd>{{ genderLabel }}</dd></div>
          <div><dt>加入</dt><dd>{{ formatDate(profile.created_at, 'YYYY-MM-DD') }}</dd></div>
          <div v-if="profile.visit_count"><dt>主页访问</dt><dd>{{ profile.visit_count }}</dd></div>
        </dl>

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

    <!-- followers / following -->
    <div v-if="listOpen" class="modal" @click.self="listOpen = false">
      <div class="modal__panel card">
        <header class="modal__head">
          <strong>{{ listKind === 'followers' ? '关注者' : '关注中' }} · {{ listTotal }}</strong>
          <button class="icon-btn" @click="listOpen = false">✕</button>
        </header>
        <div v-if="listLoading" class="faint" style="padding: 12px">加载中…</div>
        <div v-else-if="!listRows.length" class="faint" style="padding: 12px">还没有人。</div>
        <ul v-else class="people">
          <li v-for="u in listRows" :key="u.id">
            <button class="people__row" type="button" @click="goUser(u)">
              <UserAvatar :src="u.avatar_url" :name="u.nickname || u.username" :size="34" />
              <span class="people__meta">
                <strong>{{ u.nickname || u.username }}</strong>
                <small class="faint">{{ u.signature || '@' + u.username }}</small>
              </span>
            </button>
          </li>
        </ul>
      </div>
    </div>

    <!-- report -->
    <div v-if="reportOpen" class="modal" @click.self="reportOpen = false">
      <div class="modal__panel card">
        <header class="modal__head">
          <strong>举报 @{{ profile?.username }}</strong>
          <button class="icon-btn" @click="reportOpen = false">✕</button>
        </header>
        <div class="col" style="gap: 8px; padding: 4px 0 12px">
          <label v-for="r in reportReasons" :key="r.key" class="reason">
            <input v-model="reportReason" type="radio" :value="r.key" /> {{ r.label }}
          </label>
          <textarea v-model="reportDetail" class="input" rows="3" placeholder="补充说明（选填，最多 2000 字）" />
        </div>
        <div class="row" style="justify-content: flex-end; gap: 8px">
          <button class="btn" @click="reportOpen = false">取消</button>
          <button class="btn btn--primary" :disabled="reportBusy" @click="submitReport">{{ reportBusy ? '提交中…' : '提交举报' }}</button>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.cover { overflow: hidden; }
.cover__bg {
  height: 148px; position: relative;
  background:
    radial-gradient(600px 200px at 20% 0%, rgba(110, 231, 183, 0.24), transparent 70%),
    radial-gradient(520px 190px at 82% 26%, rgba(125, 211, 252, 0.2), transparent 70%),
    radial-gradient(300px 160px at 55% 120%, rgba(125, 211, 252, 0.12), transparent 70%),
    var(--bg-soft);
  background-size: cover; background-position: center;
}
.cover__mark { position: absolute; right: 26px; top: 20px; width: 54px; height: 54px; opacity: 0.28; }
.cover__body { display: flex; align-items: flex-end; gap: 16px; padding: 0 22px 20px; margin-top: -34px; position: relative; flex-wrap: wrap; }
.cover__avatar { border: 3px solid var(--bg-elev); box-shadow: var(--shadow); }
.cover__meta { flex: 1 1 260px; min-width: 0; padding-bottom: 2px; }
.cover__name { font-size: 22px; display: flex; align-items: center; gap: 8px; flex-wrap: wrap; margin: 6px 0 4px; }
.cover__sig { color: var(--text-soft); font-size: 14px; margin: 0 0 8px; }
.cover__actions { display: flex; gap: 8px; padding-bottom: 4px; align-items: center; }

.stats { display: flex; flex-wrap: wrap; gap: 18px; align-items: baseline; }
.stat { display: inline-flex; align-items: baseline; gap: 5px; border: 0; background: transparent; color: var(--text-soft); font-size: 13px; cursor: pointer; padding: 2px 0; }
.stat--plain { cursor: default; }
.stat b { color: var(--text); font-size: 14px; }
.stat:hover b { color: var(--accent); }

.menu-wrap { position: relative; }
.menu { position: absolute; right: 0; top: calc(100% + 6px); z-index: 20; min-width: 210px; padding: 6px; display: flex; flex-direction: column; }
.menu__item { display: flex; align-items: center; gap: 8px; border: 0; background: transparent; color: var(--text); text-align: left; padding: 8px 10px; border-radius: 8px; font-size: 13px; cursor: pointer; }
.menu__item:hover { background: var(--bg-elev); }
.menu__item--danger { color: var(--danger); }

.tabs { display: flex; gap: 4px; margin: 18px 0 14px; border-bottom: 1px solid var(--line); }
.tabs button { border: 0; background: transparent; color: var(--text-soft); padding: 10px 14px; font-size: 14px; cursor: pointer; border-bottom: 2px solid transparent; margin-bottom: -1px; }
.tabs button.on { color: var(--text); border-bottom-color: var(--accent); }

.about h3 { margin: 0 0 10px; }
.facts { display: grid; grid-template-columns: repeat(auto-fit, minmax(180px, 1fr)); gap: 10px 18px; margin: 16px 0 0; }
.facts div { display: flex; gap: 8px; font-size: 13px; }
.facts dt { color: var(--text-faint); min-width: 62px; }
.facts dd { margin: 0; color: var(--text-soft); display: flex; align-items: center; gap: 8px; }
.facts code { font-size: 12px; padding: 2px 6px; border-radius: 6px; background: var(--bg-soft); }
.linkbtn { border: 0; background: transparent; color: var(--accent); font-size: 12px; cursor: pointer; }
.links { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 8px; font-size: 13.5px; }
.links li { display: flex; align-items: center; gap: 8px; }
.links a { color: var(--accent-2); word-break: break-all; }

.modal { position: fixed; inset: 0; z-index: 60; background: rgba(4, 6, 10, 0.6); backdrop-filter: blur(6px); display: grid; place-items: center; padding: 20px; }
.modal__panel { width: min(420px, 100%); max-height: 76vh; overflow: auto; padding: 14px 16px; }
.modal__head { display: flex; align-items: center; justify-content: space-between; margin-bottom: 8px; }
.people { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; }
.people__row { display: flex; align-items: center; gap: 10px; width: 100%; border: 0; background: transparent; color: var(--text); padding: 8px 6px; border-radius: 10px; cursor: pointer; text-align: left; }
.people__row:hover { background: var(--bg-elev); }
.people__meta { display: flex; flex-direction: column; min-width: 0; }
.people__meta small { font-size: 12px; }
.reason { display: flex; align-items: center; gap: 8px; font-size: 13.5px; }
</style>
