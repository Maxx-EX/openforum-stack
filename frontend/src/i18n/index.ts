// Lightweight i18n: no runtime dependency, one dictionary per locale, and a
// reactive locale so the shell can flip languages without a reload.
//
// Coverage policy: every string that is part of the frame (navigation, auth,
// empty states, settings chrome) lives here. Long-form editorial copy stays in
// the views it belongs to and is translated in place where needed.
import { computed, ref } from 'vue'

export type Locale = 'zh' | 'en'

const STORAGE_KEY = 'of:locale'

type Dict = Record<string, string>

const zh: Dict = {
  'nav.home': '首页',
  'nav.channels': '频道',
  'nav.messages': '私信',
  'nav.groups': '群聊',
  'nav.me': '我的',
  'nav.videos': '视频',
  'nav.live': '直播',
  'nav.collections': '合集',
  'nav.announcement': '公告',
  'nav.notifications': '通知',
  'nav.bookmarks': '收藏',
  'nav.drafts': '草稿',
  'nav.market': '市场',
  'nav.verify': '认证',
  'nav.points': '积分',
  'nav.moderation': '审核台',
  'nav.compose': '发布',
  'nav.admin': '管理后台',
  'nav.settings': '设置',
  'nav.login': '登录',
  'nav.register': '注册',
  'nav.logout': '退出登录',
  'search.placeholder': '搜索帖子、用户、频道…',

  'live.title': '直播',
  'live.subtitle': '开一场直播、预约提醒、边看边聊。视频流交给 OBS 或任何可嵌入的播放器，社区负责把人聚起来。',
  'live.onAir': '正在直播',
  'live.upcoming': '即将开始',
  'live.ended': '已结束',
  'live.remind': '预约提醒',
  'live.reminded': '已预约',
  'live.watch': '进入直播间',
  'live.chat': '聊天',
  'live.chatClosed': '开播后才能发言',
  'live.empty': '还没有直播',
  'live.emptyHint': '想开播就点右上角的「开播」，填个标题和播放器地址即可。',
  'live.viewers': '人在看',
  'live.reminders': '人已预约',
  'live.goLive': '开始直播',
  'live.endLive': '结束直播',

  'theme.toLight': '浅色模式',
  'theme.toDark': '深色模式',
  'lang.label': '语言',
  'lang.zh': '中文',
  'lang.en': 'English',
  'lang.switched': '界面语言已切换',

  'auth.pitch': '把讨论留在你自己的服务器上。',
  'auth.sub': '论坛、频道、视频、私信与 AI 审核，一套开源栈，随时自托管。',
  'auth.point1': 'Go 后端 + Python AI 服务',
  'auth.point2': '响应式 Web 与 PWA，无需安装原生应用',
  'auth.point3': '模块可插拔：按需启用功能',
  'auth.loginSub': '使用用户名或邮箱继续。',
  'pwa.install': '把 OpenForum 添加到主屏幕，获得更接近原生应用的体验。',
  'pwa.later': '以后再说',
  'pwa.add': '添加',
  'auth.login': '登录',
  'auth.register': '注册',
  'auth.identifier': '邮箱或用户名',
  'auth.password': '密码',
  'auth.totp': '两步验证码（如已开启）',
  'auth.forgot': '忘记密码？',
  'auth.submitLogin': '登录',
  'auth.submitRegister': '创建账号',
  'auth.haveAccount': '已有账号？',
  'auth.noAccount': '还没有账号？',
  'auth.or': '或使用第三方账号',
  'auth.oauthHint': '授权成功后自动登录；首次使用会创建一个本站账号。',
  'auth.oauthDenied': '你取消了授权',
  'auth.oauthFailed': '第三方登录失败，请重试或用账号密码登录',
  'auth.captcha': '人机验证',
  'auth.captchaRefresh': '换一张',
  'auth.emailCode': '邮箱验证码',
  'auth.sendCode': '获取验证码',
  'auth.resend': '重新发送',

  'home.heroSub': '发帖、评论、频道、视频、私信，一套 API 全部覆盖。',
  'home.latest': '最新讨论',
  'home.best': '最佳',
  'home.createAccount': '创建账号',
  'home.browseChannels': '浏览频道',
  'home.noTags': '暂无标签',
  'home.suggested': '值得关注',
  'home.about': '关于',
  'home.aboutText': '由 Go + Python + Vue 构建，支持 PWA 安装与浏览器推送，无任何原生客户端。',
  'home.quiet': '这个人很安静',
  'home.hot': '热门',
  'home.following': '关注',
  'home.trendingTags': '热门标签',
  'home.followedTags': '我关注的标签',
  'home.community': '社区',
  'home.emptyFeed': '这里还很安静，发第一帖吧。',

  'me.title': '我的',
  'me.overview': '数据总览',
  'me.posts': '我的帖子',
  'me.channels': '我的频道',
  'me.shortcuts': '常用入口',
  'me.empty': '你还没有发过内容。',

  'common.search': '搜索',
  'common.back': '返回上一页',
  'common.home': '回到首页',
  'common.goLogin': '去登录',
  'common.save': '保存',
  'common.saving': '保存中…',
  'common.cancel': '取消',
  'common.confirm': '确定',
  'common.delete': '删除',
  'common.more': '更多',
  'common.all': '全部',
  'common.loading': '加载中…',
  'common.retry': '重试',
  'common.copy': '复制',
  'common.copied': '已复制',

  'notfound.eyebrow': '404 · 页面不存在',
  'notfound.title': '这条链接断在了半路',
  'notfound.lead': '页面可能被删了、改名了，或者你手抖少打了一个字符。先回首页，慢慢找。',
  'notfound.quick': '常用入口',
  'notfound.search': '搜帖子、频道、用户…',

  'settings.language': '界面语言',
  'settings.languageHint': '只影响你这台设备的界面文案，不改站点内容。',
}

const en: Dict = {
  'nav.home': 'Home',
  'nav.channels': 'Channels',
  'nav.messages': 'Messages',
  'nav.groups': 'Groups',
  'nav.me': 'Me',
  'nav.videos': 'Videos',
  'nav.live': 'Live',
  'nav.collections': 'Collections',
  'nav.announcement': 'Notice',
  'nav.notifications': 'Alerts',
  'nav.bookmarks': 'Saved',
  'nav.drafts': 'Drafts',
  'nav.market': 'Market',
  'nav.verify': 'Verify',
  'nav.points': 'Points',
  'nav.moderation': 'Moderation',
  'nav.compose': 'Post',
  'nav.admin': 'Admin',
  'nav.settings': 'Settings',
  'nav.login': 'Sign in',
  'nav.register': 'Sign up',
  'nav.logout': 'Sign out',
  'search.placeholder': 'Search posts, people, channels…',

  'live.title': 'Live',
  'live.subtitle': 'Open a room, take reminders, chat while you watch. The video comes from OBS or any embeddable player; the community brings the people.',
  'live.onAir': 'On air',
  'live.upcoming': 'Upcoming',
  'live.ended': 'Ended',
  'live.remind': 'Remind me',
  'live.reminded': 'Reminder set',
  'live.watch': 'Enter room',
  'live.chat': 'Chat',
  'live.chatClosed': 'Chat opens when the stream starts',
  'live.empty': 'No live rooms yet',
  'live.emptyHint': 'Hit “Go live” top right: a title and a player URL is all you need.',
  'live.viewers': 'watching',
  'live.reminders': 'reminders',
  'live.goLive': 'Go live',
  'live.endLive': 'End stream',

  'theme.toLight': 'Light mode',
  'theme.toDark': 'Dark mode',
  'lang.label': 'Language',
  'lang.zh': '中文',
  'lang.en': 'English',
  'lang.switched': 'Interface language updated',

  'auth.pitch': 'Keep the conversation on your own server.',
  'auth.sub': 'Forums, channels, video, DMs and AI moderation — one open stack you can self-host.',
  'auth.point1': 'Go backend + Python AI service',
  'auth.point2': 'Responsive web and PWA, no native app required',
  'auth.point3': 'Pluggable modules: switch features on as needed',
  'auth.loginSub': 'Use your username or email to continue.',
  'pwa.install': 'Add OpenForum to your home screen for an app-like experience.',
  'pwa.later': 'Later',
  'pwa.add': 'Add',
  'auth.login': 'Sign in',
  'auth.register': 'Create account',
  'auth.identifier': 'Email or username',
  'auth.password': 'Password',
  'auth.totp': 'Two-factor code (if enabled)',
  'auth.forgot': 'Forgot password?',
  'auth.submitLogin': 'Sign in',
  'auth.submitRegister': 'Create account',
  'auth.haveAccount': 'Already have an account?',
  'auth.noAccount': 'New here?',
  'auth.or': 'or continue with',
  'auth.oauthHint': 'You are signed in right after approving; first time creates a local account.',
  'auth.oauthDenied': 'Authorization was cancelled',
  'auth.oauthFailed': 'Social sign-in failed. Try again or use your password.',
  'auth.captcha': 'Human check',
  'auth.captchaRefresh': 'New code',
  'auth.emailCode': 'Email code',
  'auth.sendCode': 'Send code',
  'auth.resend': 'Resend',

  'home.heroSub': 'Posts, comments, channels, video and DMs — one API covers it all.',
  'home.latest': 'Latest',
  'home.best': 'Best',
  'home.createAccount': 'Create account',
  'home.browseChannels': 'Browse channels',
  'home.noTags': 'No tags yet',
  'home.suggested': 'Worth following',
  'home.about': 'About',
  'home.aboutText': 'Built with Go + Python + Vue. Installs as a PWA with browser push — no native client at all.',
  'home.quiet': 'Quiet by choice',
  'home.hot': 'Top',
  'home.following': 'Following',
  'home.trendingTags': 'Trending tags',
  'home.followedTags': 'Tags you follow',
  'home.community': 'Community',
  'home.emptyFeed': 'Nothing here yet — write the first post.',

  'me.title': 'Me',
  'me.overview': 'Overview',
  'me.posts': 'My posts',
  'me.channels': 'My channels',
  'me.shortcuts': 'Shortcuts',
  'me.empty': 'You have not posted anything yet.',

  'common.search': 'Search',
  'common.back': 'Go back',
  'common.home': 'Home',
  'common.goLogin': 'Sign in',
  'common.save': 'Save',
  'common.saving': 'Saving…',
  'common.cancel': 'Cancel',
  'common.confirm': 'Confirm',
  'common.delete': 'Delete',
  'common.more': 'More',
  'common.all': 'All',
  'common.loading': 'Loading…',
  'common.retry': 'Retry',
  'common.copy': 'Copy',
  'common.copied': 'Copied',

  'notfound.eyebrow': '404 · Page not found',
  'notfound.title': 'This link broke halfway',
  'notfound.lead': 'The page may have been deleted or renamed, or a character slipped out of the URL. Head home and look around.',
  'notfound.quick': 'Shortcuts',
  'notfound.search': 'Search posts, channels, people…',

  'settings.language': 'Interface language',
  'settings.languageHint': 'Applies to this device only; site content is unchanged.',
}

const dicts: Record<Locale, Dict> = { zh, en }

function detect(): Locale {
  try {
    const saved = localStorage.getItem(STORAGE_KEY)
    if (saved === 'zh' || saved === 'en') return saved
    const nav = navigator.language || ''
    return nav.toLowerCase().startsWith('zh') ? 'zh' : 'en'
  } catch {
    return 'zh'
  }
}

export const locale = ref<Locale>(detect())

/** True when this device has an explicit choice, which outranks the account. */
export function hasLocalChoice(): boolean {
  try {
    const saved = localStorage.getItem(STORAGE_KEY)
    return saved === 'zh' || saved === 'en'
  } catch {
    return false
  }
}

function applyHtmlLang(l: Locale) {
  if (typeof document !== 'undefined') document.documentElement.lang = l === 'zh' ? 'zh-CN' : 'en'
}

applyHtmlLang(locale.value)

export function setLocale(next: Locale) {
  locale.value = next
  try {
    localStorage.setItem(STORAGE_KEY, next)
  } catch {
    /* private mode: keep it in memory */
  }
  applyHtmlLang(next)
}

export function toggleLocale() {
  setLocale(locale.value === 'zh' ? 'en' : 'zh')
}

/** t('nav.home') — falls back to Chinese, then to the key itself. */
export function t(key: string, vars?: Record<string, string | number>): string {
  const table = dicts[locale.value] || zh
  let out = table[key] ?? zh[key] ?? key
  if (vars) {
    for (const [k, v] of Object.entries(vars)) out = out.split(`{${k}}`).join(String(v))
  }
  return out
}

/** Reactive translate for templates: `const { tr } = useI18n()`. */
export function useI18n() {
  const tr = (key: string, vars?: Record<string, string | number>) => {
    // touch the ref so templates re-render on switch
    void locale.value
    return t(key, vars)
  }
  const isZh = computed(() => locale.value === 'zh')
  return { t: tr, locale, isZh, setLocale, toggleLocale }
}
