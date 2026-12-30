<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import EmptyState from '@/components/EmptyState.vue'
import { api, errorMessage } from '@/api/http'
import { adminKeyApi, mailTemplateApi, oauthApi, type AdminKeyInfo, type MailTemplates, type OAuthAdminConfig } from '@/api'
import { formatDate } from '@/utils/time'
import { useUiStore } from '@/stores/ui'
import { useAuthStore } from '@/stores/auth'

const ui = useUiStore()
const auth = useAuthStore()

type Tab = 'overview' | 'users' | 'moderation' | 'reports' | 'certifications' | 'plugins' | 'settings' | 'audit' | 'system'
const tab = ref<Tab>('overview')

const dashboard = ref<Record<string, any>>({})
const stats = ref<Record<string, any>>({})
const users = ref<Array<Record<string, any>>>([])
const userQuery = ref('')
const pending = ref<Record<string, any>>({ posts: [], comments: [], counts: {} })
const reports = ref<Array<Record<string, any>>>([])
const certs = ref<Array<Record<string, any>>>([])
const plugins = ref<Array<Record<string, any>>>([])
const settings = ref<Array<Record<string, any>>>([])

interface MailPreset {
  key: string
  label: string
  driver: string
  host: string
  port: number
  encryption: string
  username_hint: string
  password_hint: string
  note: string
}

const security = ref<{ checks: Array<{ key: string; title: string; status: string; detail: string; next?: string }> }>({ checks: [] })

async function loadSecurity() {
  security.value = await api.get('/admin/security/checklist')
}

const adminKey = ref<AdminKeyInfo | null>(null)
const adminKeyFresh = ref('')
const adminKeyBusy = ref(false)

async function loadAdminKey() {
  adminKey.value = await adminKeyApi.info()
}

async function rotateAdminKey() {
  if (!confirm('生成新密钥会让旧密钥立刻失效，确定继续？')) return
  adminKeyBusy.value = true
  try {
    const res = await adminKeyApi.rotate(auth.user?.username || 'admin')
    adminKeyFresh.value = res.admin_key
    await loadAdminKey()
    ui.toast('新密钥已生成，只显示这一次', 'success')
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    adminKeyBusy.value = false
  }
}

async function clearAdminKey() {
  if (!confirm('清除后只能用密码登录管理后台，确定？')) return
  adminKeyBusy.value = true
  try {
    await adminKeyApi.clear()
    adminKeyFresh.value = ''
    await loadAdminKey()
    ui.toast('已清除管理密钥', 'success')
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    adminKeyBusy.value = false
  }
}

const mailTpl = ref<MailTemplates | null>(null)
const mailTplBusy = ref(false)
const mailTplView = ref<'verify' | 'notify'>('verify')

async function loadMailTemplates() {
  mailTpl.value = await mailTemplateApi.get()
}

function applyMailPreset(ps: { label: string; verify_subject: string; verify_html: string; notify_subject: string; notify_html: string }) {
  if (!mailTpl.value) return
  mailTpl.value = {
    ...mailTpl.value,
    verify_subject: ps.verify_subject,
    verify_html: ps.verify_html,
    notify_subject: ps.notify_subject,
    notify_html: ps.notify_html,
  }
  ui.toast(`已套用「${ps.label}」，记得点保存模板`, 'success')
}

async function saveMailTemplates() {
  if (!mailTpl.value) return
  mailTplBusy.value = true
  try {
    mailTpl.value = await mailTemplateApi.save({
      verify_subject: mailTpl.value.verify_subject,
      verify_html: mailTpl.value.verify_html,
      notify_subject: mailTpl.value.notify_subject,
      notify_html: mailTpl.value.notify_html,
    })
    ui.toast('邮件模板已保存，下一封邮件生效', 'success')
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    mailTplBusy.value = false
  }
}

async function resetMailTemplate(field: 'verify_subject' | 'verify_html' | 'notify_subject' | 'notify_html') {
  if (!mailTpl.value) return
  mailTplBusy.value = true
  try {
    mailTpl.value = await mailTemplateApi.save({ [field]: '-' } as Partial<MailTemplates>)
    ui.toast('已恢复默认', 'success')
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    mailTplBusy.value = false
  }
}

function mailPreview(html: string) {
  const map: Record<string, string> = {
    code: '482913',
    site: 'OpenForum',
    title: 'Verify your email',
    title_zh: '验证你的邮箱',
    expires: '5 minutes',
    body: '有人回复了你的帖子。',
    link: 'https://example.com/p/1',
    username: 'ada',
  }
  return html.split('{{').map((chunk) => {
    const end = chunk.indexOf('}}')
    if (end < 0) return chunk
    const key = chunk.slice(0, end)
    return (map[key] ?? `{{${key}}}`) + chunk.slice(end + 2)
  }).join('')
}

const oauthCfg = ref<OAuthAdminConfig | null>(null)
const oauthBusy = ref('')
const oauthDraft = ref<Record<string, { client_id: string; client_secret: string; redirect_url: string; auth_url: string; token_url: string; user_info_url: string; scopes: string }>>({})

function seedOAuth(cfg: OAuthAdminConfig) {
  const draft: typeof oauthDraft.value = {}
  for (const p of cfg.providers) {
    draft[p.key] = {
      client_id: p.client_id,
      client_secret: '',
      redirect_url: p.redirect_url,
      auth_url: p.auth_url,
      token_url: p.token_url,
      user_info_url: p.user_info_url,
      scopes: p.scopes,
    }
  }
  oauthDraft.value = draft
}

async function loadOAuth() {
  oauthCfg.value = await oauthApi.admin()
  seedOAuth(oauthCfg.value)
}

async function toggleOAuthGlobal() {
  if (!oauthCfg.value) return
  oauthBusy.value = 'global'
  try {
    oauthCfg.value = await oauthApi.configure({ enabled: !oauthCfg.value.enabled })
    seedOAuth(oauthCfg.value)
    ui.toast(oauthCfg.value.enabled ? '已开启第三方登录' : '已关闭第三方登录', 'success')
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    oauthBusy.value = ''
  }
}

async function saveOAuth(key: string, enable: boolean) {
  const d = oauthDraft.value[key]
  if (!d) return
  oauthBusy.value = key
  try {
    const cfg = await oauthApi.configure({
      provider: key,
      provider_enabled: enable,
      client_id: d.client_id,
      client_secret: d.client_secret,
      redirect_url: d.redirect_url,
      auth_url: d.auth_url,
      token_url: d.token_url,
      user_info_url: d.user_info_url,
      scopes: d.scopes,
    })
    oauthCfg.value = cfg
    seedOAuth(cfg)
    ui.toast(enable ? '已启用该登录方式' : '已停用', 'success')
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    oauthBusy.value = ''
  }
}

async function copyText(text: string, label: string) {
  try {
    await navigator.clipboard.writeText(text)
    ui.toast(`已复制${label}`, 'success')
  } catch {
    ui.toast('复制失败，请手动选中复制', 'error')
  }
}

const mailCheck = computed(() => security.value.checks.find((c) => c.key === 'mail'))
const mailReady = computed(() => mailCheck.value?.status === 'done')
function focusMail() {
  document.getElementById('mail-config')?.scrollIntoView({ behavior: 'smooth', block: 'start' })
}

const mailPresets = ref<MailPreset[]>([])
const mailBusy = ref(false)
const mailResult = ref<Record<string, any> | null>(null)
const mailForm = reactive({
  provider: 'qq',
  driver: 'smtp',
  host: '',
  port: 0,
  encryption: 'ssl',
  username: '',
  password: '',
  from: '',
  api_key: '',
  require_code: true,
  test: true,
  test_to: '',
})

const activePreset = computed(() => mailPresets.value.find((p) => p.key === mailForm.provider))

async function loadMailPresets() {
  const res = await api.get<{ presets: MailPreset[] }>('/admin/mail/presets')
  mailPresets.value = res.presets
  applyPreset()
}

function applyPreset() {
  const p = activePreset.value
  if (!p) return
  mailForm.driver = p.driver
  mailForm.host = p.host
  mailForm.port = p.port
  mailForm.encryption = p.encryption
  if (!mailForm.from && mailForm.username) mailForm.from = mailForm.username
}

async function saveMail() {
  if (mailBusy.value) return
  mailBusy.value = true
  mailResult.value = null
  try {
    const payload: Record<string, any> = {
      provider: mailForm.provider,
      host: mailForm.host || undefined,
      port: mailForm.port || undefined,
      encryption: mailForm.encryption,
      username: mailForm.username,
      password: mailForm.password,
      from: mailForm.from || mailForm.username,
      api_key: mailForm.api_key || undefined,
      require_code: mailForm.require_code,
      test: mailForm.test,
      test_to: mailForm.test_to || undefined,
    }
    mailResult.value = await api.post<Record<string, any>>('/admin/mail/configure', payload)
    if (mailResult.value?.tested) ui.toast('已保存，测试邮件已发出', 'success')
    else if (mailForm.test) ui.toast(`已保存，但测试失败：${mailResult.value?.test_error || '未知原因'}`, 'error')
    else ui.toast('邮件配置已保存', 'success')
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    mailBusy.value = false
  }
}
const audit = ref<Array<Record<string, any>>>([])
const official = ref<{ items: Array<Record<string, any>>; auto_follow: boolean }>({ items: [], auto_follow: true })
const broadcast = ref({ title: '', body: '', busy: false })
async function sendBroadcast() {
  if (!broadcast.value.body.trim() || broadcast.value.busy) return
  broadcast.value.busy = true
  try {
    const res: any = await api.post('/admin/official/broadcast', { title: broadcast.value.title, body: broadcast.value.body })
    ui.toast(`已发送 ${res.sent} 人${res.failed ? `，失败 ${res.failed}` : ''}`, 'success')
    broadcast.value.title = ''
    broadcast.value.body = ''
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    broadcast.value.busy = false
  }
}
const modDraft = ref<Record<string, string>>({ post: 'risk', comment: 'risk' })
const captchaDiff = ref<'easy' | 'medium' | 'hard'>('medium')
const loading = ref(false)
const settingDraft = ref<Record<string, string>>({})

const tabs = computed(() =>
  [
    { key: 'overview', label: '概览', perm: 'admin.dashboard' },
    { key: 'users', label: '用户', perm: 'admin.users' },
    { key: 'moderation', label: '审核队列', perm: 'report.handle' },
    { key: 'reports', label: '举报', perm: 'report.handle' },
    { key: 'certifications', label: '认证', perm: 'certification.review' },
    { key: 'plugins', label: '插件', perm: 'admin.plugins' },
    { key: 'settings', label: '站点设置', perm: 'admin.settings' },
    { key: 'audit', label: '审计日志', perm: 'admin.audit' },
    { key: 'system', label: '系统', perm: 'admin.system' },
  ].filter((t) => !auth.user?.permissions?.length || auth.user.permissions.includes(t.perm)),
)

async function guard<T>(fn: () => Promise<T>): Promise<T | undefined> {
  loading.value = true
  try {
    return await fn()
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
    return undefined
  } finally {
    loading.value = false
  }
}

async function loadTab() {
  await guard(async () => {
    if (tab.value === 'overview') {
      dashboard.value = await api.get('/admin/dashboard')
    } else if (tab.value === 'users') {
      const res: any = await api.get('/admin/users', { q: userQuery.value || undefined, page: 1, page_size: 30 })
      users.value = res.items
      official.value = await api.get('/admin/official')
    } else if (tab.value === 'moderation') {
      pending.value = await api.get('/admin/moderation')
      await loadModPolicy()
    } else if (tab.value === 'reports') {
      const res: any = await api.get('/admin/reports', { status: 'pending', page: 1, page_size: 30 })
      reports.value = res.items
    } else if (tab.value === 'certifications') {
      const res: any = await api.get('/admin/certifications', { status: 'pending', page: 1, page_size: 30 })
      certs.value = res.items
    } else if (tab.value === 'plugins') {
      plugins.value = await api.get('/admin/plugins')
    } else if (tab.value === 'settings') {
      if (!mailPresets.value.length) await loadMailPresets()
      if (!security.value.checks.length) await loadSecurity()
      await loadOAuth()
      await loadMailTemplates()
      await loadAdminKey()
      settings.value = await api.get('/admin/settings')
      settingDraft.value = Object.fromEntries(settings.value.map((s) => [s.key, s.value]))
    } else if (tab.value === 'audit') {
      const res: any = await api.get('/admin/audit', { page: 1, page_size: 40 })
      audit.value = res.items
    } else if (tab.value === 'system') {
      stats.value = await api.get('/admin/system/stats')
    }
  })
}

async function setUserStatus(id: number, status: string) {
  await guard(async () => {
    await api.post(`/admin/users/${id}/status`, { status, reason: 'admin action' })
    ui.toast('已更新用户状态', 'success')
    users.value = users.value.map((u) => (u.id === id ? { ...u, status } : u))
  })
}

async function review(kind: 'post' | 'comment', id: number, action: 'approve' | 'reject') {
  await guard(async () => {
    await api.post(`/admin/moderation/${kind}/${id}`, { action, reason: '' })
    if (kind === 'post') pending.value.posts = pending.value.posts.filter((p: any) => p.id !== id)
    else pending.value.comments = pending.value.comments.filter((c: any) => c.id !== id)
    ui.toast('已处理', 'success')
  })
}

async function loadModPolicy() {
  const rows: any = await api.get('/admin/settings')
  const pick = (k: string, def: string) => rows.find((r: any) => r.key === k)?.value ?? def
  modDraft.value = { post: pick('moderation.post_mode', 'risk'), comment: pick('moderation.comment_mode', 'risk') }
  captchaDiff.value = pick('captcha.difficulty', 'medium')
}

async function saveModPolicy() {
  await guard(async () => {
    await api.put('/admin/settings', { key: 'moderation.post_mode', value: modDraft.value.post })
    await api.put('/admin/settings', { key: 'moderation.comment_mode', value: modDraft.value.comment })
    await api.put('/admin/settings', { key: 'captcha.difficulty', value: captchaDiff.value })
    ui.toast('审核策略已保存', 'success')
  })
}

async function markOfficial(id: number, isOfficial: boolean) {
  await guard(async () => {
    const res: any = await api.post(`/admin/users/${id}/official`, { official: isOfficial })
    ui.toast(isOfficial ? `已设为官方账号，新增关注 ${res.follows_created ?? 0}` : '已取消官方账号', 'success')
    official.value = await api.get('/admin/official')
  })
}

async function backfillOfficial() {
  await guard(async () => {
    const res: any = await api.post('/admin/official/backfill', {})
    ui.toast(`已让 ${res.users} 位用户关注官方账号（新增 ${res.follows_created} 条）`, 'success')
  })
}

async function handleReport(id: number, accept: boolean) {
  await guard(async () => {
    await api.post(`/admin/reports/${id}`, { accept, action: accept ? 'remove' : 'dismiss', result: accept ? '内容已隐藏' : '举报不成立' })
    reports.value = reports.value.filter((r) => r.id !== id)
    ui.toast('已处理举报', 'success')
  })
}

async function reviewCert(id: number, approve: boolean) {
  await guard(async () => {
    await api.post(`/admin/certifications/${id}`, { approve, note: approve ? '材料齐全' : '材料不足' })
    certs.value = certs.value.filter((c) => c.id !== id)
    ui.toast('已提交审核结果', 'success')
  })
}

async function togglePlugin(item: Record<string, any>, enable: boolean) {
  await guard(async () => {
    await api.post(`/admin/plugins/${item.plugin.id}/${enable ? 'enable' : 'disable'}`)
    item.plugin.enabled = enable
    ui.toast(enable ? '已启用' : '已停用', 'success')
  })
}

async function saveSiteIdentity() {
  try {
    await api.put('/admin/settings', { key: 'site.name', value: settingDraft.value['site.name'] || '' })
    await api.put('/admin/settings', { key: 'site.tagline', value: settingDraft.value['site.tagline'] || '' })
    await api.put('/admin/settings', { key: 'site.notice', value: settingDraft.value['site.notice'] || '' })
    await api.put('/admin/settings', { key: 'site.notice_url', value: settingDraft.value['site.notice_url'] || '' })
    ui.toast('站点信息已更新', 'success')
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  }
}

async function saveSetting(key: string) {
  await guard(async () => {
    await api.put('/admin/settings', { key, value: settingDraft.value[key] })
    ui.toast(`已保存 ${key}`, 'success')
  })
}

// Security switches that may not exist yet on older installations: the admin
// panel upserts them on demand so they can be turned on without the CLI.
const securityToggles = [
  { key: 'captcha.required', label: '注册/找回需要人机验证', hint: '开启后匿名写操作必须通过图形或滑块验证' },
  { key: 'registration.email_code', label: '注册需要邮箱验证码', hint: '需要同时配置可用的邮件服务，否则没人能注册' },
  { key: 'registration.enabled', label: '允许开放注册', hint: '关闭后仅管理员可创建账号' },
]

function toggleValue(key: string): string {
  const row = settings.value.find((s) => s.key === key)
  return row?.value ?? 'true'
}

async function setToggle(key: string, on: boolean) {
  await guard(async () => {
    await api.put('/admin/settings', { key, value: on ? 'true' : 'false' })
    const row = settings.value.find((s) => s.key === key)
    if (row) row.value = on ? 'true' : 'false'
    else {
      settings.value.push({ key, value: on ? 'true' : 'false', group: key.split('.')[0] })
      settingDraft.value[key] = on ? 'true' : 'false'
    }
    ui.toast(`${key} 已${on ? '开启' : '关闭'}`, 'success')
  })
}

function switchTab(t: Tab) {
  tab.value = t
  loadTab()
}

onMounted(loadTab)
</script>

<template>
  <div class="page admin">
    <div class="row row--between" style="margin-bottom: 14px">
      <div>
        <h1 style="margin-bottom: 2px">管理后台</h1>
        <p class="faint" style="margin: 0; font-size: 13px">当前身份：{{ auth.user?.role }} · 所有操作都会写入审计日志</p>
      </div>
      <button class="btn btn--sm" :disabled="loading" @click="loadTab">{{ loading ? '刷新中…' : '刷新' }}</button>
    </div>

    <div class="admin__grid">
      <nav class="card nav">
        <button v-for="t in tabs" :key="t.key" :class="{ on: tab === t.key }" @click="switchTab(t.key as Tab)">{{ t.label }}</button>
      </nav>

      <section class="main">
        <template v-if="tab === 'overview'">
          <div class="stats">
            <div class="card card--pad stat"><span class="faint">用户</span><strong>{{ dashboard.users ?? '—' }}</strong><span class="faint tiny">今日 +{{ dashboard.new_users_today ?? 0 }}</span></div>
            <div class="card card--pad stat"><span class="faint">在线</span><strong>{{ dashboard.online ?? 0 }}</strong><span class="faint tiny">实时连接</span></div>
            <div class="card card--pad stat"><span class="faint">帖子</span><strong>{{ dashboard.posts ?? '—' }}</strong><span class="faint tiny">今日 +{{ dashboard.posts_today ?? 0 }}</span></div>
            <div class="card card--pad stat"><span class="faint">待审</span><strong>{{ dashboard.pending_review ?? 0 }}</strong><span class="faint tiny">需要人工处理</span></div>
            <div class="card card--pad stat"><span class="faint">举报</span><strong>{{ dashboard.open_reports ?? 0 }}</strong><span class="faint tiny">未处理</span></div>
            <div class="card card--pad stat"><span class="faint">被封禁</span><strong>{{ dashboard.banned_users ?? 0 }}</strong><span class="faint tiny">账号</span></div>
            <div class="card card--pad stat"><span class="faint">订单</span><strong>{{ dashboard.orders ?? 0 }}</strong><span class="faint tiny">累计</span></div>
            <div class="card card--pad stat"><span class="faint">收入</span><strong>¥{{ ((dashboard.revenue_cents || 0) / 100).toFixed(2) }}</strong><span class="faint tiny">累计</span></div>
          </div>
        </template>

        <template v-else-if="tab === 'users'">
          <form class="row" style="margin-bottom: 12px" @submit.prevent="loadTab">
            <input v-model="userQuery" class="input" placeholder="搜索用户名 / 邮箱" />
            <button class="btn">搜索</button>
          </form>
          <div class="card table">
            <div class="tr th"><span>用户</span><span>角色</span><span>状态</span><span>操作</span></div>
            <div v-for="u in users" :key="u.id" class="tr">
              <span>
                <strong>{{ u.username }}</strong>
                <small class="faint">{{ u.email }}</small>
              </span>
              <span class="pill">{{ u.role }}</span>
              <span class="pill" :class="{ 'pill--accent': u.status === 'normal' }">{{ u.status }}</span>
              <span class="row" style="gap: 6px">
                <button v-if="u.status !== 'banned'" class="btn btn--sm btn--danger" @click="setUserStatus(u.id, 'banned')">封禁</button>
                <button v-else class="btn btn--sm" @click="setUserStatus(u.id, 'normal')">解除</button>
                <button v-if="u.status === 'normal'" class="btn btn--sm" @click="setUserStatus(u.id, 'muted')">禁言</button>
                <button class="btn btn--sm" @click="markOfficial(u.id, true)">设为官方</button>
              </span>
            </div>
            <EmptyState v-if="!users.length" title="没有匹配的用户" />
          </div>

          <section class="card card--pad" style="margin-top: 14px">
            <div class="row row--between">
              <div>
                <h3 style="margin: 0 0 4px; font-size: 14px">官方账号 · 全站默认关注</h3>
                <p class="faint" style="margin: 0; font-size: 12px">
                  官方账号（{{ official.items.length }} 个）会被新注册用户自动关注；新增官方账号时还会补一次全站关注。
                </p>
              </div>
              <button class="btn btn--sm" @click="backfillOfficial">补齐全站关注</button>
            </div>
            <div v-if="official.items.length" class="col" style="gap: 8px; margin-top: 10px">
              <div v-for="o in official.items" :key="o.id" class="row row--between" style="font-size: 13px">
                <span><strong>{{ o.username }}</strong> <span class="pill" style="margin-left: 6px">{{ o.role }}</span></span>
                <span class="row" style="gap: 8px">
                  <span class="faint">粉丝 {{ o.followers }}</span>
                  <button class="btn btn--sm btn--danger" @click="markOfficial(o.id, false)">取消官方</button>
                </span>
              </div>
            </div>
            <p v-else class="faint" style="margin: 10px 0 0; font-size: 12px">还没有官方账号，可在上方用户列表点“设为官方”。</p>
            <form class="broadcast" @submit.prevent="sendBroadcast">
              <h4 style="margin: 14px 0 6px; font-size: 13px">官方群发（走私信收件箱）</h4>
              <input v-model="broadcast.title" class="input" placeholder="标题（可空，会作为首行）" maxlength="60" />
              <textarea v-model="broadcast.body" class="input" rows="3" placeholder="正文，发到每个成员的私信里" maxlength="1000" />
              <div class="row" style="justify-content: flex-end">
                <button class="btn btn--primary btn--sm" :disabled="broadcast.busy || !broadcast.body.trim()">
                  {{ broadcast.busy ? '发送中…' : '群发' }}
                </button>
              </div>
            </form>
          </section>
        </template>

        <template v-else-if="tab === 'moderation'">
          <section class="card card--pad" style="margin-bottom: 14px">
            <h3 style="margin: 0 0 10px; font-size: 14px">审核策略</h3>
            <div class="row" style="gap: 14px; flex-wrap: wrap">
              <div class="field" style="flex: 1; min-width: 220px">
                <label>帖子发布前审核</label>
                <select v-model="modDraft.post" class="input">
                  <option value="risk">风控模式：命中词表/AI 才转人工（默认）</option>
                  <option value="all">先审后发：全部帖子等人工通过（管理团队免审）</option>
                  <option value="off">不预审：直接发布，词表命中仍拦截</option>
                </select>
              </div>
              <div class="field" style="flex: 1; min-width: 220px">
                <label>评论审核</label>
                <select v-model="modDraft.comment" class="input">
                  <option value="risk">风控模式：命中才挂起（默认）</option>
                  <option value="all">全部评论等审核（管理团队免审）</option>
                  <option value="off">直接显示</option>
                </select>
              </div>
            </div>
            <div class="field" style="margin-top: 12px; max-width: 320px">
              <label>图形验证码辨识度</label>
              <select v-model="captchaDiff" class="input">
                <option value="easy">清晰：几乎无干扰，适合老人与低端机</option>
                <option value="medium">中等：一眼能认，机器难过（默认）</option>
                <option value="hard">困难：强干扰，安全优先</option>
              </select>
            </div>
            <button class="btn btn--primary btn--sm" style="margin-top: 8px" @click="saveModPolicy">保存策略</button>
          </section>
          <div class="counts">
            <span class="pill">帖子 {{ pending.counts?.posts ?? 0 }}</span>
            <span class="pill">评论 {{ pending.counts?.comments ?? 0 }}</span>
            <span class="pill">举报 {{ pending.counts?.reports ?? 0 }}</span>
            <span class="pill">认证 {{ pending.counts?.certifications ?? 0 }}</span>
            <span class="pill">词典规则 {{ pending.dictionary?.rules ?? 0 }}</span>
            <span class="pill">自定义词 {{ pending.dictionary?.custom_rules ?? 0 }}</span>
          </div>
          <h3 class="sec">待审帖子</h3>
          <EmptyState v-if="!pending.posts?.length" title="没有待审帖子" />
          <div v-else class="col" style="gap: 10px">
            <article v-for="p in pending.posts" :key="p.id" class="card card--pad">
              <strong>{{ p.title }}</strong>
              <p class="faint" style="font-size: 12.5px; margin: 4px 0 8px">作者 #{{ p.author_id }} · {{ formatDate(p.created_at) }}</p>
              <p class="muted" style="font-size: 13.5px">{{ p.summary }}</p>
              <div class="row">
                <button class="btn btn--sm btn--primary" @click="review('post', p.id, 'approve')">通过</button>
                <button class="btn btn--sm btn--danger" @click="review('post', p.id, 'reject')">驳回</button>
              </div>
            </article>
          </div>
          <h3 class="sec">待审评论</h3>
          <EmptyState v-if="!pending.comments?.length" title="没有待审评论" />
          <div v-else class="col" style="gap: 8px">
            <div v-for="c in pending.comments" :key="c.id" class="card card--pad row" style="align-items: center">
              <p class="grow" style="margin: 0; font-size: 13.5px">{{ c.content }}</p>
              <button class="btn btn--sm btn--primary" @click="review('comment', c.id, 'approve')">通过</button>
              <button class="btn btn--sm btn--danger" @click="review('comment', c.id, 'reject')">驳回</button>
            </div>
          </div>
        </template>

        <template v-else-if="tab === 'reports'">
          <EmptyState v-if="!reports.length" title="没有待处理举报" />
          <div v-else class="col" style="gap: 10px">
            <article v-for="r in reports" :key="r.id" class="card card--pad">
              <div class="row row--between">
                <strong>{{ r.reason }}</strong>
                <span class="faint" style="font-size: 12px">{{ formatDate(r.created_at) }}</span>
              </div>
              <p class="faint" style="font-size: 12.5px; margin: 4px 0">目标：{{ r.target_type }} #{{ r.target_id }} · 举报人 #{{ r.reporter_id }}</p>
              <p v-if="r.detail" class="muted" style="font-size: 13.5px">{{ r.detail }}</p>
              <div class="row">
                <button class="btn btn--sm btn--primary" @click="handleReport(r.id, true)">成立并处理</button>
                <button class="btn btn--sm" @click="handleReport(r.id, false)">不成立</button>
              </div>
            </article>
          </div>
        </template>

        <template v-else-if="tab === 'certifications'">
          <EmptyState v-if="!certs.length" title="没有待审认证" />
          <div v-else class="col" style="gap: 10px">
            <article v-for="c in certs" :key="c.id" class="card card--pad">
              <strong>{{ c.type_name || c.type }} · 用户 #{{ c.user_id }}</strong>
              <p class="faint" style="font-size: 12.5px; margin: 4px 0">{{ formatDate(c.created_at) }}</p>
              <p class="muted" style="font-size: 13.5px">
                姓名 {{ c.real_name_masked || '—' }} · 证件 {{ c.id_masked || '—' }}
                <template v-if="c.org_name"> · {{ c.org_name }}</template>
              </p>
              <p v-if="c.contact" class="faint" style="font-size: 12.5px">联系方式：{{ c.contact }}</p>
              <p v-if="c.realname && c.realname.method" class="faint" style="font-size: 12.5px">
                实名渠道 {{ c.realname.method }}<template v-if="c.realname.message"> · {{ c.realname.message }}</template>
              </p>
              <div class="row wrap" style="gap: 6px">
                <a
                  v-for="m in c.materials || []"
                  :key="m.id"
                  class="pill"
                  :href="`/api/v1/certification/materials/${m.id}/url`"
                  target="_blank"
                  rel="noopener"
                >{{ m.kind }}</a>
              </div>
              <div class="row">
                <button class="btn btn--sm btn--primary" @click="reviewCert(c.id, true)">通过</button>
                <button class="btn btn--sm btn--danger" @click="reviewCert(c.id, false)">驳回</button>
              </div>
            </article>
          </div>
        </template>

        <template v-else-if="tab === 'plugins'">
          <EmptyState v-if="!plugins.length" title="还没有安装插件" hint="插件安装后默认不授予任何权限" />
          <div v-else class="col" style="gap: 10px">
            <article v-for="item in plugins" :key="item.plugin.id" class="card card--pad">
              <div class="row row--between">
                <strong>{{ item.plugin.name }} <span class="faint" style="font-size: 12px">v{{ item.plugin.version }}</span></strong>
                <span v-if="item.plugin.official" class="pill pill--accent">官方</span>
              </div>
              <p class="muted" style="font-size: 13.5px">{{ item.plugin.description }}</p>
              <div class="row wrap" style="gap: 6px">
                <span v-for="g in item.permissions" :key="g.id" class="pill">{{ g.scope }}{{ g.granted ? ' ✓' : '' }}</span>
              </div>
              <div class="row" style="margin-top: 10px">
                <button class="btn btn--sm" :class="{ 'btn--primary': !item.plugin.enabled }" @click="togglePlugin(item, !item.plugin.enabled)">
                  {{ item.plugin.enabled ? '停用' : '启用' }}
                </button>
              </div>
            </article>
          </div>
        </template>

        <template v-else-if="tab === 'settings'">
          <section class="card card--pad" style="margin-bottom: 14px">
            <div class="row row--between">
              <h3 style="margin: 0 0 10px; font-size: 14px">安全自检</h3>
              <button class="btn btn--sm" @click="loadSecurity">刷新</button>
            </div>
            <div v-for="c in security.checks" :key="c.key" class="sec__row">
              <span class="pill" :class="c.status === 'done' ? 'pill--ok' : c.status === 'partial' ? 'pill--warn' : 'pill--soft'">
                {{ c.status === 'done' ? '已实施' : c.status === 'partial' ? '部分' : '待办' }}
              </span>
              <div>
                <strong>{{ c.title }}</strong>
                <p class="muted" style="font-size: 12.5px; margin: 2px 0 0">{{ c.detail }}</p>
                <p v-if="c.next" class="faint" style="font-size: 12px; margin: 2px 0 0">下一步：{{ c.next }}</p>
              </div>
            </div>
          </section>

          <section v-if="adminKey" class="card card--pad" style="margin-bottom: 14px">
            <div class="row row--between" style="gap: 10px; flex-wrap: wrap">
              <div>
                <strong style="font-size: 13.5px">管理后台密钥</strong>
                <p class="faint" style="margin: 3px 0 0; font-size: 12.5px">
                  忘密码、邮件发不出去时的备用入口：登录页用管理员用户名 + 这把密钥当密码。
                  {{ adminKey.configured ? `当前绑定 ${adminKey.username}（${adminKey.created_at}）` : '当前未设置。' }}
                </p>
              </div>
              <div class="row" style="gap: 8px">
                <button class="btn btn--sm btn--primary" :disabled="adminKeyBusy" @click="rotateAdminKey">
                  {{ adminKey.configured ? '重新生成' : '生成密钥' }}
                </button>
                <button v-if="adminKey.configured" class="btn btn--sm btn--danger" :disabled="adminKeyBusy" @click="clearAdminKey">清除</button>
              </div>
            </div>
            <div v-if="adminKeyFresh" class="row" style="gap: 8px; margin-top: 10px; flex-wrap: wrap">
              <code style="font-size: 13px; padding: 8px 10px; border-radius: 8px; background: var(--bg-soft); border: 1px solid var(--line)">{{ adminKeyFresh }}</code>
              <button class="btn btn--sm" @click="copyText(adminKeyFresh, '密钥')">复制</button>
              <span class="faint" style="font-size: 12px; align-self: center">只显示这一次，关掉就看不到了</span>
            </div>
          </section>

          <section class="card card--pad mail-banner" :class="{ bad: !mailReady }" style="margin-bottom: 14px">
            <div class="row row--between" style="gap: 10px; flex-wrap: wrap">
              <div>
                <strong style="font-size: 13.5px">{{ mailReady ? '邮件服务已就绪' : '先配置邮箱授权码' }}</strong>
                <p class="faint" style="margin: 3px 0 0; font-size: 12.5px">
                  {{ mailReady
                    ? '注册验证码、找回密码、审核与认证通知都已可正常发信。'
                    : '注册邮箱验证码、找回密码、审核结果通知都依赖发信配置；没配好就打开「注册必须邮箱验证码」会把新用户挡在门外。' }}
                </p>
              </div>
              <button class="btn btn--sm" :class="{ 'btn--primary': !mailReady }" @click="focusMail">
                {{ mailReady ? '查看配置' : '去填授权码' }}
              </button>
            </div>
          </section>

          <section id="mail-config" class="card card--pad" style="margin-bottom: 14px">
            <h3 style="margin: 0 0 4px; font-size: 14px">邮箱一键配置</h3>
            <p class="faint" style="margin: 0 0 12px; font-size: 12px">
              选服务商、填邮箱和授权码即可完成发信配置，保存后立即生效，无需重启。
            </p>
            <div class="field">
              <label>服务商</label>
              <select v-model="mailForm.provider" class="input" @change="applyPreset">
                <option v-for="p in mailPresets" :key="p.key" :value="p.key">{{ p.label }}</option>
              </select>
            </div>
            <p v-if="activePreset" class="faint" style="font-size: 12px; margin: 4px 0 10px">
              {{ activePreset.note || `${activePreset.host}:${activePreset.port}（${activePreset.encryption}）` }}
            </p>
            <div v-if="mailForm.driver === 'smtp'" class="row" style="gap: 10px; flex-wrap: wrap">
              <div class="field" style="flex: 2; min-width: 220px">
                <label>SMTP 主机</label>
                <input v-model="mailForm.host" class="input" placeholder="smtp.qq.com（不要带端口和协议）" />
              </div>
              <div class="field" style="flex: 1; min-width: 110px">
                <label>端口</label>
                <input v-model.number="mailForm.port" class="input" inputmode="numeric" placeholder="465" />
              </div>
              <div class="field" style="flex: 1; min-width: 150px">
                <label>加密方式</label>
                <select v-model="mailForm.encryption" class="input">
                  <option value="ssl">SSL（465）</option>
                  <option value="starttls">STARTTLS（587）</option>
                  <option value="none">不加密（25，仅内网）</option>
                </select>
              </div>
            </div>
            <div class="row" style="gap: 10px; flex-wrap: wrap">
              <div class="field" style="flex: 1; min-width: 220px">
                <label>发信邮箱</label>
                <input v-model="mailForm.username" class="input" :placeholder="activePreset?.username_hint" />
              </div>
              <div class="field" style="flex: 1; min-width: 220px">
                <label>授权码 / 密码</label>
                <input v-model="mailForm.password" type="password" class="input" :placeholder="activePreset?.password_hint" autocomplete="new-password" />
              </div>
            </div>
            <div class="row" style="gap: 10px; flex-wrap: wrap">
              <div class="field" style="flex: 1; min-width: 220px">
                <label>显示发件人（可选）</label>
                <input v-model="mailForm.from" class="input" placeholder="OpenForum <no-reply@example.com>" />
              </div>
              <div class="field" style="flex: 1; min-width: 220px">
                <label>测试收件地址（可选）</label>
                <input v-model="mailForm.test_to" class="input" placeholder="留空则发给自己" />
              </div>
            </div>
            <div class="row" style="gap: 16px; flex-wrap: wrap; margin: 6px 0 12px; font-size: 13px">
              <label class="row" style="gap: 6px"><input v-model="mailForm.require_code" type="checkbox" />注册必须邮箱验证码</label>
              <label class="row" style="gap: 6px"><input v-model="mailForm.test" type="checkbox" />保存后发一封测试邮件</label>
            </div>
            <button class="btn btn--primary" :disabled="mailBusy" @click="saveMail">
              {{ mailBusy ? '保存并测试中…' : '保存并测试' }}
            </button>
            <p v-if="mailResult" class="faint" style="font-size: 12px; margin: 10px 0 0">
              {{ mailResult.driver }} · {{ mailResult.host }}{{ mailResult.port ? ':' + mailResult.port : '' }} ·
              {{ mailResult.tested ? `测试邮件已发给 ${mailResult.test_to}` : mailResult.test_error ? `测试失败：${mailResult.test_error}` : '未测试' }}
            </p>
          </section>

          <section v-if="mailTpl" class="card card--pad" id="mail-templates" style="margin-bottom: 14px">
            <h3 style="margin: 0 0 4px; font-size: 14px">邮件内容（可自定义）</h3>
            <p class="faint" style="margin: 0; font-size: 12px">
              改完保存即生效，下一封邮件就用新模板。占位符：
              <code v-for="v in mailTpl.vars" :key="v" style="margin-right: 6px">{{ v }}</code>
            </p>
            <div class="row" style="gap: 8px; margin: 12px 0 6px; flex-wrap: wrap; align-items: center">
              <span class="faint" style="font-size: 12px">套用模板：</span>
              <button
                v-for="ps in mailTpl.presets"
                :key="ps.key"
                class="btn btn--sm"
                :title="ps.note"
                :disabled="mailTplBusy"
                @click="applyMailPreset(ps)"
              >
                {{ ps.label }}
              </button>
            </div>
            <div class="row" style="gap: 8px; margin: 10px 0 12px">
              <button class="btn btn--sm" :class="{ 'btn--primary': mailTplView === 'verify' }" @click="mailTplView = 'verify'">验证码邮件</button>
              <button class="btn btn--sm" :class="{ 'btn--primary': mailTplView === 'notify' }" @click="mailTplView = 'notify'">通知邮件</button>
            </div>
            <template v-if="mailTplView === 'verify'">
              <div class="field">
                <label v-pre>标题</label>
                <div class="row" style="gap: 6px">
                  <input v-model="mailTpl.verify_subject" class="input" />
                  <button class="btn btn--sm" :disabled="mailTplBusy" @click="resetMailTemplate('verify_subject')">默认</button>
                </div>
              </div>
              <div class="field">
                <label v-pre>正文 HTML（必须含 {{code}}）</label>
                <textarea v-model="mailTpl.verify_html" class="input" rows="10" style="font-family: ui-monospace, monospace; font-size: 12px" />
                <div class="row" style="gap: 6px; margin-top: 6px">
                  <button class="btn btn--sm" :disabled="mailTplBusy" @click="resetMailTemplate('verify_html')">恢复默认正文</button>
                </div>
              </div>
              <details style="margin-top: 8px">
                <summary class="faint" style="font-size: 12.5px; cursor: pointer">预览（示例数据）</summary>
                <div class="mail-preview" v-html="mailPreview(mailTpl.verify_html)" />
              </details>
            </template>
            <template v-else>
              <div class="field">
                <label>标题</label>
                <div class="row" style="gap: 6px">
                  <input v-model="mailTpl.notify_subject" class="input" />
                  <button class="btn btn--sm" :disabled="mailTplBusy" @click="resetMailTemplate('notify_subject')">默认</button>
                </div>
              </div>
              <div class="field">
                <label v-pre>正文 HTML（必须含 {{body}}）</label>
                <textarea v-model="mailTpl.notify_html" class="input" rows="10" style="font-family: ui-monospace, monospace; font-size: 12px" />
                <div class="row" style="gap: 6px; margin-top: 6px">
                  <button class="btn btn--sm" :disabled="mailTplBusy" @click="resetMailTemplate('notify_html')">恢复默认正文</button>
                </div>
              </div>
              <details style="margin-top: 8px">
                <summary class="faint" style="font-size: 12.5px; cursor: pointer">预览（示例数据）</summary>
                <div class="mail-preview" v-html="mailPreview(mailTpl.notify_html)" />
              </details>
            </template>
            <div class="row" style="gap: 8px; margin-top: 12px">
              <button class="btn btn--primary btn--sm" :disabled="mailTplBusy" @click="saveMailTemplates">保存模板</button>
              <span class="faint" style="font-size: 12px">留空不修改；点「默认」只重置那一项。</span>
            </div>
          </section>

          <section class="card card--pad" style="margin-bottom: 14px">
            <div class="row row--between" style="gap: 10px; flex-wrap: wrap">
              <div>
                <h3 style="margin: 0 0 4px; font-size: 14px">第三方网页授权（OAuth）</h3>
                <p class="faint" style="margin: 0; font-size: 12px">
                  填 Client ID / Secret 并启用后，登录页会出现对应按钮；回调地址要原样填到服务商后台。
                </p>
              </div>
              <button class="btn btn--sm" :class="{ 'btn--primary': oauthCfg?.enabled }" :disabled="oauthBusy === 'global'" @click="toggleOAuthGlobal">
                {{ oauthCfg?.enabled ? '总开关：已开启' : '总开关：已关闭' }}
              </button>
            </div>
            <p v-if="oauthCfg" class="faint" style="font-size: 12px; margin: 8px 0 0">
              站点回调前缀：<code>{{ oauthCfg.callback_url }}</code>
            </p>
            <div v-if="oauthCfg" class="oauth-grid">
              <article v-for="p in oauthCfg.providers" :key="p.key" class="oauth-card">
                <div class="row row--between">
                  <strong>{{ p.label }}</strong>
                  <span class="pill" :class="{ 'pill--accent': p.enabled && p.configured }">
                    {{ p.configured ? (p.enabled ? '已启用' : '已配置') : '未配置' }}
                  </span>
                </div>
                <p class="faint" style="font-size: 11.5px; margin: 4px 0 8px">{{ p.note }}</p>
                <div class="field">
                  <label>Client ID</label>
                  <input v-model="oauthDraft[p.key].client_id" class="input" :placeholder="p.key === 'custom' ? '客户端 ID' : '服务商控制台里的 Client ID'" />
                </div>
                <div class="field">
                  <label>Client Secret</label>
                  <input v-model="oauthDraft[p.key].client_secret" type="password" class="input" autocomplete="new-password" :placeholder="p.configured ? '已保存，留空则不修改' : 'Client Secret'" />
                </div>
                <div class="field">
                  <label>回调地址（填到服务商后台）</label>
                  <div class="row" style="gap: 6px">
                    <input :value="p.redirect_url || p.callback_url" readonly class="input" />
                    <button class="btn btn--sm" @click="copyText(p.redirect_url || p.callback_url, '回调地址')">复制</button>
                  </div>
                </div>
                <div class="field">
                  <label>自定义回调覆盖（可空）</label>
                  <input v-model="oauthDraft[p.key].redirect_url" class="input" placeholder="留空使用上面的默认回调" />
                </div>
                <template v-if="p.key === 'custom'">
                  <div class="field"><label>授权地址</label><input v-model="oauthDraft[p.key].auth_url" class="input" /></div>
                  <div class="field"><label>Token 地址</label><input v-model="oauthDraft[p.key].token_url" class="input" /></div>
                  <div class="field"><label>用户信息地址</label><input v-model="oauthDraft[p.key].user_info_url" class="input" /></div>
                  <div class="field"><label>Scope</label><input v-model="oauthDraft[p.key].scopes" class="input" /></div>
                </template>
                <div class="row" style="gap: 8px; margin-top: 6px">
                  <button class="btn btn--sm btn--primary" :disabled="oauthBusy === p.key" @click="saveOAuth(p.key, true)">保存并启用</button>
                  <button class="btn btn--sm" :disabled="oauthBusy === p.key" @click="saveOAuth(p.key, false)">停用</button>
                  <a v-if="p.console_hint" :href="p.console_hint" target="_blank" rel="noopener" class="faint" style="font-size: 11.5px; margin-left: auto">服务商后台</a>
                </div>
              </article>
            </div>
          </section>

          <section class="card card--pad" style="margin-bottom: 14px">
            <h3 style="margin: 0 0 10px; font-size: 14px">站点身份</h3>
            <p class="faint" style="margin: 0 0 10px; font-size: 12px">
              这是开源项目，名字随你改：站点名会出现在首页、发信标题、页脚和 PWA 名称里。
            </p>
            <div class="row" style="gap: 10px; flex-wrap: wrap">
              <div class="field" style="flex: 1; min-width: 220px">
                <label>站点名称</label>
                <input v-model="settingDraft['site.name']" class="input" placeholder="OpenForum" />
              </div>
              <div class="field" style="flex: 1; min-width: 220px">
                <label>一句话标语</label>
                <input v-model="settingDraft['site.tagline']" class="input" placeholder="开放 · 协作 · 共享" />
              </div>
            </div>
            <div class="row" style="gap: 10px; flex-wrap: wrap">
              <div class="field" style="flex: 1; min-width: 300px">
                <label>首页公告（留空则不显示，观众可点 × 关掉）</label>
                <input v-model="settingDraft['site.notice']" class="input" placeholder="例如：本周六晚八点社区线上直播" />
              </div>
              <div class="field" style="flex: 1; min-width: 220px">
                <label>公告链接（可选）</label>
                <input v-model="settingDraft['site.notice_url']" class="input" placeholder="https://… 或 /live/1" />
              </div>
            </div>
            <div class="row" style="gap: 8px; margin-top: 8px">
              <button class="btn btn--sm btn--primary" @click="saveSiteIdentity">保存站点信息</button>
              <span class="faint" style="font-size: 12px; align-self: center">发信里的 <code v-pre>{{site}}</code> 占位符会自动换成新名字</span>
            </div>
          </section>

          <section class="card card--pad" style="margin-bottom: 14px">
            <h3 style="margin: 0 0 10px; font-size: 14px">安全与注册</h3>
            <div v-for="t in securityToggles" :key="t.key" class="setting-row" style="padding: 8px 0">
              <div>
                <strong style="font-size: 13.5px">{{ t.label }}</strong>
                <p class="faint" style="margin: 2px 0 0; font-size: 12px">{{ t.hint }}</p>
              </div>
              <button class="btn btn--sm" :class="{ 'btn--primary': toggleValue(t.key) === 'true' }" @click="setToggle(t.key, toggleValue(t.key) !== 'true')">
                {{ toggleValue(t.key) === 'true' ? '已开启' : '已关闭' }}
              </button>
            </div>
          </section>
          <div class="settings-list">
            <div v-for="s in settings" :key="s.key" class="setting-row">
              <div>
                <strong style="font-size: 13.5px">{{ s.key }}</strong>
                <p class="faint" style="margin: 2px 0 0; font-size: 12px">{{ s.description || s.group }}</p>
              </div>
              <div class="row">
                <input v-model="settingDraft[s.key]" class="input" style="width: 220px" />
                <button class="btn btn--sm" @click="saveSetting(s.key)">保存</button>
              </div>
            </div>
          </div>
        </template>

        <template v-else-if="tab === 'audit'">
          <div class="card table">
            <div class="tr th"><span>时间</span><span>操作</span><span>对象</span></div>
            <div v-for="a in audit" :key="a.id" class="tr">
              <span class="faint">{{ formatDate(a.created_at) }}</span>
              <span>{{ a.action }}</span>
              <span class="faint">{{ a.target_type }} #{{ a.target_id }}</span>
            </div>
            <EmptyState v-if="!audit.length" title="暂无审计记录" />
          </div>
        </template>

        <template v-else>
          <div class="stats">
            <div class="card card--pad stat"><span class="faint">运行时长</span><strong>{{ Math.floor((stats.uptime_seconds || 0) / 3600) }}h</strong></div>
            <div class="card card--pad stat"><span class="faint">内存占用</span><strong>{{ Math.round(stats.heap_used_mb || 0) }} MB</strong></div>
            <div class="card card--pad stat"><span class="faint">协程</span><strong>{{ stats.go_routines ?? '—' }}</strong></div>
            <div class="card card--pad stat"><span class="faint">负载 1m</span><strong>{{ (stats.load1 || 0).toFixed?.(2) ?? stats.load1 }}</strong></div>
            <div class="card card--pad stat"><span class="faint">磁盘剩余</span><strong>{{ Math.round(stats.disk_free_gb || 0) }} GB</strong></div>
            <div class="card card--pad stat"><span class="faint">Go 版本</span><strong style="font-size: 15px">{{ stats.go_version }}</strong></div>
          </div>
        </template>
      </section>
    </div>
  </div>
</template>

<style scoped>
.mail-banner { border-left: 3px solid var(--accent); }
.mail-preview { margin-top: 8px; border: 1px solid var(--line); border-radius: 10px; padding: 14px; background: #fff; color: #111; }
.oauth-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(260px, 1fr)); gap: 12px; margin-top: 12px; }
.oauth-card { border: 1px solid var(--line); border-radius: 12px; padding: 12px; background: var(--bg-soft); }
.oauth-card .field { margin-bottom: 8px; }
.oauth-card .field label { font-size: 11.5px; }
.oauth-card .input { padding: 7px 9px; font-size: 12.5px; }
.mail-banner.bad { border-left-color: #f0a020; background: color-mix(in srgb, #f0a020 7%, var(--bg-elev)); }

.broadcast { display: flex; flex-direction: column; gap: 8px; margin-top: 12px; padding-top: 12px; border-top: 1px dashed var(--line); }
.broadcast textarea { resize: vertical; }

.admin__grid { display: grid; grid-template-columns: 190px minmax(0, 1fr); gap: 16px; align-items: start; }
.nav { padding: 6px; display: flex; flex-direction: column; gap: 2px; position: sticky; top: calc(var(--header-h) + 16px); }
.nav button { text-align: left; border: 0; background: transparent; color: var(--text-soft); padding: 9px 12px; border-radius: 9px; font-size: 13.5px; cursor: pointer; }
.nav button:hover { background: var(--bg-soft); color: var(--text); }
.nav button.on { background: rgba(110, 231, 183, 0.12); color: var(--accent); }
.stats { display: grid; grid-template-columns: repeat(auto-fill, minmax(150px, 1fr)); gap: 10px; }
.stat { display: flex; flex-direction: column; gap: 2px; }
.stat strong { font-size: 24px; letter-spacing: -0.02em; }
.tiny { font-size: 11.5px; }
.sec { font-size: 13px; text-transform: uppercase; letter-spacing: 0.06em; color: var(--text-faint); margin: 20px 0 10px; }
.counts { display: flex; gap: 8px; flex-wrap: wrap; }
.table { padding: 6px; overflow-x: auto; }
.tr { display: grid; grid-template-columns: 2fr 1fr 1fr 1.4fr; gap: 10px; padding: 10px 12px; align-items: center; font-size: 13.5px; border-bottom: 1px solid var(--line); }
.tr:last-child { border-bottom: 0; }
.tr.th { color: var(--text-faint); font-size: 12px; text-transform: uppercase; letter-spacing: 0.05em; }
.tr span small { display: block; font-size: 11.5px; }
.settings-list { display: flex; flex-direction: column; gap: 2px; }
.setting-row { display: flex; align-items: center; justify-content: space-between; gap: 14px; padding: 12px; border-bottom: 1px solid var(--line); flex-wrap: wrap; }
@media (max-width: 900px) {
  .admin__grid { grid-template-columns: 1fr; }
  .nav { position: static; flex-direction: row; overflow-x: auto; }
  .nav button { white-space: nowrap; }
  .tr { grid-template-columns: 1fr 1fr; }
}
</style>
