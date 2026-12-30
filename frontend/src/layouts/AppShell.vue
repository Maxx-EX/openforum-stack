<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  Bell, ChatDotRound, Compass, HomeFilled, Moon, Plus, Search, Setting, Sunny,
  Trophy, User, VideoCamera, Postcard, DataLine, ShoppingBag, Stamp, Document, Star, VideoPlay, Notebook,
} from '@element-plus/icons-vue'
import UserAvatar from '@/components/UserAvatar.vue'
import { useAuthStore } from '@/stores/auth'
import { useNotificationStore } from '@/stores/notifications'
import { useUiStore } from '@/stores/ui'
import { socket } from '@/utils/socket'
import { preferencesApi, systemApi } from '@/api'
import { useI18n } from '@/i18n'

const route = useRoute()
const router = useRouter()
const auth = useAuthStore()
const ui = useUiStore()
const notifications = useNotificationStore()
const modules = useModuleFlags()
const { t, toggleLocale, locale } = useI18n()

function switchLang() {
  toggleLocale()
  // Signed-in readers expect the choice to follow them to the next device.
  if (auth.isAuthed) preferencesApi.setLocale(locale.value).catch(() => {})
}

const nav = computed(() =>
  [
    { to: '/', label: 'nav.home', icon: HomeFilled },
    { to: '/channels', label: 'nav.channels', icon: Postcard, module: 'channels' },
    { to: '/messages', label: 'nav.messages', icon: ChatDotRound, auth: true, module: 'groups' },
    { to: '/groups', label: 'nav.groups', icon: User, auth: true, module: 'groups' },
    { to: '/me', label: 'nav.me', icon: User, auth: true },
    { to: '/videos', label: 'nav.videos', icon: VideoCamera, module: 'video' },
    { to: '/live', label: 'nav.live', icon: VideoPlay, module: 'live' },
    { to: '/collections', label: 'nav.collections', icon: Notebook },
    { to: '/notifications', label: 'nav.notifications', icon: Bell, auth: true, badge: notifications.unread },
    { to: '/bookmarks', label: 'nav.bookmarks', icon: Star, auth: true },
    { to: '/drafts', label: 'nav.drafts', icon: Document, auth: true },
    { to: '/market', label: 'nav.market', icon: ShoppingBag, module: 'marketplace' },
    { to: '/verify', label: 'nav.verify', icon: Stamp, module: 'certification' },
    { to: '/points', label: 'nav.points', icon: Trophy, auth: true, module: 'points' },
    { to: '/moderation', label: 'nav.moderation', icon: DataLine, auth: true, staff: true },
  ].filter(
    (item) =>
      (!item.auth || auth.isAuthed) &&
      (!item.module || modules.value[item.module] !== false) &&
      (!('staff' in item && item.staff) || auth.isStaff),
  ),
)

const mobileNav = computed(() =>
  [
    { to: '/', label: 'nav.home', icon: HomeFilled },
    { to: '/channels', label: 'nav.channels', icon: Compass },
    { to: '/compose', label: 'nav.compose', icon: Plus, auth: true },
    { to: '/messages', label: 'nav.messages', icon: ChatDotRound, auth: true, badge: notifications.unread },
    { to: auth.isAuthed ? '/me' : '/login', label: 'nav.me', icon: User },
  ],
)

function useModuleFlags() {
  const mods = ref<Record<string, boolean>>({})
  onMounted(async () => {
    try {
      mods.value = (await systemApi.modules()).modules
    } catch {
      mods.value = {}
    }
  })
  return mods
}

let offMessage: (() => void) | null = null
let countTimer: number | null = null

onMounted(() => {
  if (auth.isAuthed) {
    notifications.refreshCount()
    countTimer = window.setInterval(() => notifications.refreshCount(), 60_000)
    offMessage = socket.on('notification', () => notifications.refreshCount())
  }
  if (auth.isAuthed) socket.connect()
})

onUnmounted(() => {
  if (countTimer) window.clearInterval(countTimer)
  offMessage?.()
})

watch(() => route.fullPath, () => { ui.navOpen = false })

watch(
  () => auth.isAuthed,
  (v) => (v ? socket.connect() : socket.close()),
)

function onSearch(e: Event) {
  const q = (e.target as HTMLInputElement).value.trim()
  if (q) router.push({ name: 'search', query: { q } })
}
</script>

<template>
  <div class="shell">
    <header class="topbar glass">
      <div class="container topbar__inner">
        <router-link to="/" class="brand">
          <img class="brand__mark" src="/icons/logo-mark.png" alt="" width="30" height="30" />
          <span class="brand__text">OpenForum</span>
        </router-link>

        <form class="search" @submit.prevent="onSearch">
          <el-icon><Search /></el-icon>
          <input class="search__input" :placeholder="t('search.placeholder')" enterkeyhint="search" />
        </form>

        <div class="actions">
          <button class="icon-btn" :title="ui.theme === 'dark' ? t('theme.toLight') : t('theme.toDark')" @click="ui.toggleTheme()">
            <el-icon><Moon v-if="ui.theme === 'dark'" /><Sunny v-else /></el-icon>
          </button>
          <button class="icon-btn lang-btn" :title="t('lang.label')" @click="switchLang()">
            {{ locale === 'zh' ? 'EN' : '中' }}
          </button>
          <router-link v-if="auth.isStaff" to="/admin" class="icon-btn" :title="t('nav.admin')">
            <el-icon><DataLine /></el-icon>
          </router-link>
          <router-link v-if="auth.isAuthed" to="/settings" class="icon-btn" :title="t('nav.settings')">
            <el-icon><Setting /></el-icon>
          </router-link>
          <template v-if="auth.isAuthed">
            <router-link to="/compose" class="btn btn--primary btn--sm">
              <el-icon><Plus /></el-icon><span class="hide-sm">发布</span>
            </router-link>
            <router-link :to="auth.isAuthed ? '/me' : '/login'">
              <UserAvatar :src="auth.user?.avatar_url" :name="auth.user?.nickname || auth.user?.username" :size="32" />
            </router-link>
          </template>
          <template v-else>
            <router-link to="/login" class="btn btn--ghost btn--sm">{{ t('nav.login') }}</router-link>
            <router-link to="/register" class="btn btn--primary btn--sm">{{ t('nav.register') }}</router-link>
          </template>
        </div>
      </div>
    </header>

    <div class="container body">
      <aside class="sidebar">
        <nav class="nav card">
          <router-link
            v-for="item in nav"
            :key="item.to"
            :to="item.to"
            class="nav__item"
            :class="{ 'is-active': route.path === item.to }"
          >
            <el-icon><component :is="item.icon" /></el-icon>
            <span>{{ t(item.label) }}</span>
            <span v-if="item.badge" class="nav__badge">{{ item.badge > 99 ? '99+' : item.badge }}</span>
          </router-link>
        </nav>
        <div v-if="auth.isAuthed" class="side-card card card--pad">
          <div class="row">
            <UserAvatar :src="auth.user?.avatar_url" :name="auth.user?.nickname" :size="40" />
            <div class="grow">
              <div class="side-card__name">{{ auth.user?.nickname || auth.user?.username }}</div>
              <div class="faint" style="font-size: 12px">Lv.{{ auth.user?.level ?? 1 }} · {{ auth.user?.points ?? 0 }} 积分</div>
            </div>
          </div>
          <div class="row" style="gap: 8px; margin-top: 12px">
            <router-link to="/me" class="btn btn--sm grow">我的</router-link>
            <router-link :to="`/u/${auth.user?.username}`" class="btn btn--sm grow">个人主页</router-link>
          </div>
        </div>
        <p class="faint sidebar__foot">OpenForum · 自托管开源社区</p>
      </aside>

      <main class="main">
        <slot />
      </main>
    </div>

    <nav class="tabbar glass">
      <router-link
        v-for="item in mobileNav"
        :key="item.label"
        :to="item.to"
        class="tabbar__item"
        :class="{ 'is-active': route.path === item.to, 'is-fab': item.label === 'nav.compose' }"
      >
        <el-icon><component :is="item.icon" /></el-icon>
        <span v-if="item.label !== 'nav.compose'">{{ t(item.label) }}</span>
        <i v-if="item.badge" class="tabbar__dot" />
      </router-link>
    </nav>
  </div>
</template>

<style scoped>
.shell { min-height: 100%; }
.topbar {
  position: sticky;
  top: 0;
  z-index: 40;
  height: var(--header-h);
  border-width: 0 0 1px;
  background: var(--glass);
}
.topbar__inner {
  height: 100%;
  display: flex;
  align-items: center;
  gap: 14px;
}
.brand { display: flex; align-items: center; gap: 9px; font-weight: 750; letter-spacing: -0.01em; }
.brand__mark {
  width: 30px; height: 30px; border-radius: 9px;
  display: block; object-fit: contain;
  background: radial-gradient(circle at 32% 28%, rgba(125, 211, 252, 0.16), rgba(11, 15, 20, 0.9));
  box-shadow: inset 0 0 0 1px rgba(125, 211, 252, 0.18);
}
.brand__text { font-size: 16px; }
.search {
  flex: 1 1 auto; max-width: 460px; display: flex; align-items: center; gap: 8px;
  height: 38px; padding: 0 14px; border-radius: 999px;
  background: var(--bg-soft); border: 1px solid var(--line); color: var(--text-faint);
}
.search__input { flex: 1; background: transparent; border: 0; outline: none; color: var(--text); font: inherit; font-size: 14px; }
.actions { display: flex; align-items: center; gap: 8px; margin-left: auto; }
.lang-btn { font-size: 12px; font-weight: 600; letter-spacing: 0.02em; }
.icon-btn {
  width: 38px; height: 38px; display: grid; place-items: center;
  border-radius: 999px; border: 1px solid transparent; background: transparent;
  color: var(--text-soft); cursor: pointer; font-size: 18px;
}
.icon-btn:hover { background: var(--bg-soft); color: var(--text); }
.btn--sm { height: 34px; padding: 0 13px; font-size: 13px; }
.body { display: grid; grid-template-columns: var(--sidebar-w) minmax(0, 1fr); gap: 22px; padding: 22px 16px 40px; }
.sidebar { position: sticky; top: calc(var(--header-h) + 22px); align-self: start; display: flex; flex-direction: column; gap: 14px; }
.nav { padding: 8px; display: flex; flex-direction: column; gap: 2px; }
.nav__item {
  display: flex; align-items: center; gap: 11px; padding: 10px 12px;
  border-radius: 10px; color: var(--text-soft); font-size: 14.5px; font-weight: 520;
}
.nav__item:hover { background: var(--bg-soft); color: var(--text); }
.nav__item.is-active { background: rgba(110, 231, 183, 0.1); color: var(--accent); }
.nav__badge {
  margin-left: auto; min-width: 20px; height: 20px; padding: 0 6px; border-radius: 999px;
  background: var(--danger); color: #fff; font-size: 11px; font-weight: 700;
  display: grid; place-items: center;
}
.side-card__name { font-weight: 650; font-size: 14px; }
.sidebar__foot { font-size: 11.5px; padding: 0 4px; }
.main { min-width: 0; }
.tabbar { display: none; }

@media (max-width: 960px) {
  .body { grid-template-columns: minmax(0, 1fr); padding-bottom: 84px; }
  .sidebar { display: none; }
  .brand__text { display: none; }
  .hide-sm { display: none; }
  .tabbar {
    display: grid; grid-template-columns: repeat(5, 1fr);
    position: fixed; left: 0; right: 0; bottom: 0; z-index: 50;
    padding: 6px 6px calc(6px + env(safe-area-inset-bottom));
    border-width: 1px 0 0;
  }
  .tabbar__item {
    position: relative; display: flex; flex-direction: column; align-items: center; gap: 3px;
    padding: 6px 0; font-size: 10.5px; color: var(--text-faint); border-radius: 12px;
  }
  .tabbar__item .el-icon { font-size: 21px; }
  .tabbar__item.is-active { color: var(--accent); }
  .tabbar__item.is-fab {
    margin: -14px 6px 0; color: var(--accent-ink);
    background: linear-gradient(140deg, var(--accent), var(--accent-2));
    box-shadow: 0 10px 24px -12px var(--accent);
  }
  .tabbar__dot { position: absolute; top: 4px; right: calc(50% - 16px); width: 8px; height: 8px; border-radius: 50%; background: var(--danger); }
}
@media (max-width: 560px) {
  .search { display: none; }
}
</style>
