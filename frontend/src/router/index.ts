import { createRouter, createWebHistory, type RouteRecordRaw } from 'vue-router'
import { useAuthStore } from '@/stores/auth'

const routes: RouteRecordRaw[] = [
  { path: '/', name: 'home', component: () => import('@/views/HomeView.vue'), meta: { title: '首页' } },
  { path: '/login', name: 'login', component: () => import('@/views/LoginView.vue'), meta: { title: '登录', guestOnly: true, bare: true } },
  { path: '/register', name: 'register', component: () => import('@/views/RegisterView.vue'), meta: { title: '注册', guestOnly: true, bare: true } },
  { path: '/install', name: 'install', component: () => import('@/views/InstallView.vue'), meta: { title: '安装向导', bare: true } },
  { path: '/compose', name: 'compose', component: () => import('@/views/ComposeView.vue'), meta: { title: '发布', auth: true } },
  { path: '/p/:id', name: 'post', component: () => import('@/views/PostView.vue'), meta: { title: '帖子' } },
  { path: '/u/:id', name: 'profile', component: () => import('@/views/ProfileView.vue'), meta: { title: '用户' } },
  { path: '/me', name: 'my-profile', component: () => import('@/views/MyProfileView.vue'), meta: { title: '我的', auth: true } },
  { path: '/groups', name: 'groups', component: () => import('@/views/GroupsView.vue'), meta: { title: '群聊', auth: true } },
  { path: '/messages', name: 'messages', component: () => import('@/views/MessagesView.vue'), meta: { title: '消息', auth: true } },
  { path: '/notifications', name: 'notifications', component: () => import('@/views/NotificationsView.vue'), meta: { title: '通知', auth: true } },
  { path: '/bookmarks', name: 'bookmarks', component: () => import('@/views/BookmarksView.vue'), meta: { title: '收藏夹', auth: true } },
  { path: '/drafts', name: 'drafts', component: () => import('@/views/DraftsView.vue'), meta: { title: '草稿箱', auth: true } },
  { path: '/tag/:name', name: 'tag', component: () => import('@/views/TagView.vue'), meta: { title: '标签' } },
  { path: '/search', name: 'search', component: () => import('@/views/SearchView.vue'), meta: { title: '搜索' } },
  { path: '/videos', name: 'videos', component: () => import('@/views/VideosView.vue'), meta: { title: '视频' } },
  { path: '/videos/:id', name: 'video', component: () => import('@/views/VideosView.vue'), meta: { title: '视频' } },
  { path: '/live', name: 'live', component: () => import('@/views/LiveView.vue'), meta: { title: '直播' } },
  { path: '/live/:id', name: 'live-room', component: () => import('@/views/LiveRoomView.vue'), meta: { title: '直播间' } },
  { path: '/collections', name: 'collections', component: () => import('@/views/CollectionsView.vue'), meta: { title: '合集' } },
  { path: '/collections/:slug', name: 'collection', component: () => import('@/views/CollectionView.vue'), meta: { title: '合集' } },
  { path: '/channels', name: 'channels', component: () => import('@/views/ChannelsView.vue'), meta: { title: '频道' } },
  { path: '/c/:slug', name: 'channel', component: () => import('@/views/ChannelView.vue'), meta: { title: '频道' } },
  { path: '/market', name: 'market', component: () => import('@/views/MarketplaceView.vue'), meta: { title: '市场' } },
  { path: '/market/:id', name: 'listing', component: () => import('@/views/MarketplaceView.vue'), meta: { title: '市场' } },
  { path: '/verify', name: 'verify', component: () => import('@/views/CertificationView.vue'), meta: { title: '认证中心' } },
  { path: '/points', name: 'points', component: () => import('@/views/PointsView.vue'), meta: { title: '积分', auth: true } },
  { path: '/settings', name: 'settings', component: () => import('@/views/SettingsView.vue'), meta: { title: '设置', auth: true } },
  { path: '/moderation', name: 'moderation', component: () => import('@/views/ModerationView.vue'), meta: { title: '审核台', auth: true } },
  { path: '/admin', name: 'admin', component: () => import('@/views/AdminView.vue'), meta: { title: '后台', auth: true, staff: true } },
  { path: '/:pathMatch(.*)*', name: 'not-found', component: () => import('@/views/NotFoundView.vue'), meta: { title: '未找到', bare: true } },
]

const router = createRouter({
  history: createWebHistory(),
  routes,
  scrollBehavior: (_to, _from, saved) => saved || { top: 0 },
})

router.beforeEach(async (to) => {
  const auth = useAuthStore()
  if (!auth.ready) await auth.bootstrap()
  document.title = to.meta.title ? `${to.meta.title} · OpenForum` : 'OpenForum'
  if (to.meta.auth && !auth.isAuthed) {
    return { name: 'login', query: { next: to.fullPath } }
  }
  if (to.meta.guestOnly && auth.isAuthed) return { name: 'home' }
  if (to.meta.staff && !auth.isStaff) return { name: 'home' }
  return true
})

export default router
