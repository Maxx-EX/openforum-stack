<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import UserAvatar from '@/components/UserAvatar.vue'
import { apiKeyApi, authApi, notificationApi, preferencesApi, systemApi, webhookApi, type APIKey, type UserPreferences, type Webhook, type WebhookDelivery } from '@/api'
import { api, errorMessage } from '@/api/http'
import { useAuthStore } from '@/stores/auth'
import { useNotificationStore } from '@/stores/notifications'
import { useUiStore } from '@/stores/ui'
import { formatDate } from '@/utils/time'
import { useI18n } from '@/i18n'

const auth = useAuthStore()
const ui = useUiStore()
const { t, locale, setLocale } = useI18n()

function chooseLocale(l: 'zh' | 'en') {
  setLocale(l)
  preferencesApi.setLocale(l).catch(() => {})
}
const notifications = useNotificationStore()
const router = useRouter()

const tab = ref<'profile' | 'account' | 'notifications' | 'watermark' | 'sessions' | 'api' | 'webhooks' | 'appearance'>('profile')
const saving = ref(false)
const sessions = ref<Array<Record<string, any>>>([])
const prefs = ref<Record<string, boolean>>({})
const passwords = reactive({ old_password: '', new_password: '', confirm: '' })
const watermark = ref<UserPreferences | null>(null)
const watermarkMode = ref<'off' | 'name' | 'id'>('name')
const watermarkBusy = ref(false)
const sessionsBusy = ref(false)

// --- API tokens ---------------------------------------------------------
const keys = ref<APIKey[]>([])
const keysBusy = ref(false)
const keyForm = ref({ name: '', scopes: [] as string[], expires_days: 0, ip_whitelist: '' })
const freshKey = ref('')
const scopeOptions = [
  { value: 'post.create', label: '发帖' },
  { value: 'comment.create', label: '评论' },
  { value: 'like.create', label: '点赞 / 收藏' },
  { value: 'follow.create', label: '关注' },
  { value: 'message.send', label: '发私信' },
  { value: 'post.*', label: '帖子全部权限' },
]

function toggleScope(scope: string) {
  const list = keyForm.value.scopes
  keyForm.value.scopes = list.includes(scope) ? list.filter((x) => x !== scope) : [...list, scope]
}

async function loadKeys() {
  keysBusy.value = true
  try {
    keys.value = (await apiKeyApi.list()).items
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    keysBusy.value = false
  }
}

async function createKey() {
  if (!keyForm.value.name.trim()) return
  keysBusy.value = true
  try {
    const key = await apiKeyApi.create({ ...keyForm.value })
    freshKey.value = key.key || ''
    keyForm.value = { name: '', scopes: [], expires_days: 0, ip_whitelist: '' }
    await loadKeys()
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    keysBusy.value = false
  }
}

async function revokeKey(key: APIKey) {
  if (!window.confirm(`吊销「${key.name}」？用它的脚本会立刻失效。`)) return
  try {
    await apiKeyApi.revoke(key.id)
    await loadKeys()
    ui.toast('已吊销', 'success')
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  }
}

// --- Webhooks -----------------------------------------------------------
const hooks = ref<Webhook[]>([])
const hookCatalogue = ref<string[]>([])
const hookBusy = ref(false)
const hookForm = ref({ url: '', events: [] as string[] })
const freshSecret = ref('')
const deliveryMap = ref<Record<number, WebhookDelivery[]>>({})

function toggleHookEvent(ev: string) {
  const list = hookForm.value.events
  hookForm.value.events = list.includes(ev) ? list.filter((x) => x !== ev) : [...list, ev]
}

async function loadHooks() {
  hookBusy.value = true
  try {
    const res = await webhookApi.list()
    hooks.value = res.items
    hookCatalogue.value = res.catalogue
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    hookBusy.value = false
  }
}

async function createHook() {
  hookBusy.value = true
  try {
    const res = await webhookApi.create({ ...hookForm.value })
    freshSecret.value = res.secret
    hookForm.value = { url: '', events: [] }
    await loadHooks()
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    hookBusy.value = false
  }
}

async function toggleHook(h: Webhook) {
  try {
    await webhookApi.update(h.id, { active: !h.active })
    await loadHooks()
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  }
}

async function testHook(h: Webhook) {
  hookBusy.value = true
  try {
    await webhookApi.test(h.id)
    ui.toast('测试 ping 已送达', 'success')
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    hookBusy.value = false
  }
}

async function showDeliveries(h: Webhook) {
  if (deliveryMap.value[h.id]) {
    const next = { ...deliveryMap.value }
    delete next[h.id]
    deliveryMap.value = next
    return
  }
  try {
    const res = await webhookApi.deliveries(h.id)
    deliveryMap.value = { ...deliveryMap.value, [h.id]: res.items }
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  }
}

async function removeHook(h: Webhook) {
  if (!window.confirm(`删除这个 Webhook？之后不再投递任何事件。`)) return
  try {
    await webhookApi.remove(h.id)
    await loadHooks()
    ui.toast('已删除', 'success')
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  }
}

function copyFresh() {
  navigator.clipboard?.writeText(freshKey.value).then(() => ui.toast('已复制', 'success'), () => undefined)
}

const form = reactive({
  nickname: '',
  signature: '',
  bio: '',
  region: '',
  avatar_url: '',
  background_url: '',
  tags: '',
  links: '',
  privacy_private: false,
})

const profile = computed(() => auth.user)

async function loadWatermark() {
  try {
    watermark.value = await preferencesApi.get()
    watermarkMode.value = (watermark.value.watermark_mode as any) || 'name'
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  }
}

async function saveWatermark() {
  watermarkBusy.value = true
  try {
    watermark.value = await preferencesApi.setWatermark(watermarkMode.value)
    ui.toast('水印偏好已保存', 'success')
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    watermarkBusy.value = false
  }
}

async function loadProfile() {
  if (!auth.user) return
  try {
    const me: any = await api.get(`/users/${auth.user.username}`)
    form.nickname = me.nickname || ''
    form.signature = me.signature || ''
    form.bio = me.bio || ''
    form.region = me.region || ''
    form.avatar_url = me.avatar_url || ''
    form.background_url = me.background_url || ''
    form.tags = (me.tags || []).join(', ')
    form.links = (me.links || []).join('\n')
    form.privacy_private = Boolean(me.private)
  } catch {
    /* profile extras are optional */
  }
}

async function saveProfile() {
  saving.value = true
  try {
    const payload = {
      nickname: form.nickname.trim(),
      signature: form.signature.trim(),
      bio: form.bio.trim(),
      region: form.region.trim(),
      avatar_url: form.avatar_url.trim(),
      background_url: form.background_url.trim(),
      tags: form.tags.split(',').map((t) => t.trim()).filter(Boolean),
      links: form.links.split('\n').map((t) => t.trim()).filter(Boolean),
      privacy_private: form.privacy_private,
    }
    await authApi.updateProfile(payload)
    ui.toast('资料已保存', 'success')
    const me = await authApi.me()
    auth.user = me
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    saving.value = false
  }
}

async function uploadAvatar(e: Event, field: 'avatar_url' | 'background_url') {
  const file = (e.target as HTMLInputElement).files?.[0]
  if (!file) return
  try {
    const f = new FormData()
    f.append('file', file, file.name)
    f.append('kind', 'image')
    f.append('filename', file.name)
    // Avatars and banners stay clean: a mark there would only be cropped.
    f.append('watermark', 'off')
    const res = await api.upload<{ url: string }>('/media', f)
    form[field] = res.url
    ui.toast('图片已上传，记得保存', 'success')
  } catch (err) {
    ui.toast(errorMessage(err), 'error')
  }
}

async function changePassword() {
  if (passwords.new_password !== passwords.confirm) return ui.toast('两次输入的新密码不一致', 'error')
  saving.value = true
  try {
    await authApi.changePassword(passwords.old_password, passwords.new_password)
    ui.toast('密码已更新，请重新登录', 'success')
    await auth.logout()
    router.push('/login')
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    saving.value = false
  }
}

async function loadSessions() {
  sessionsBusy.value = true
  try {
    sessions.value = await authApi.sessions()
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    sessionsBusy.value = false
  }
}

async function revoke(id: number) {
  try {
    await api.del(`/auth/sessions/${id}`)
    sessions.value = sessions.value.filter((s) => s.id !== id)
    ui.toast('已下线该设备', 'success')
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  }
}

async function loadPrefs() {
  try {
    prefs.value = await notificationApi.prefs()
  } catch {
    prefs.value = {}
  }
}

async function savePrefs() {
  try {
    await notificationApi.savePrefs(prefs.value)
    ui.toast('通知偏好已保存', 'success')
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  }
}

const prefLabels: Record<string, string> = {
  reply: '回复与评论',
  like: '点赞',
  follow: '新的关注者',
  mention: '被提及',
  system: '系统公告',
  moderation: '审核结果',
  collection: '合集更新',
  email: '邮件通知',
  push: '浏览器推送',
}

onMounted(async () => {
  await Promise.allSettled([loadProfile(), loadPrefs(), loadSessions(), loadWatermark()])
})
</script>

<template>
  <div class="page settings">
    <h1>设置</h1>
    <div class="settings__grid">
      <nav class="card nav">
        <button :class="{ on: tab === 'profile' }" @click="tab = 'profile'">资料</button>
        <button :class="{ on: tab === 'account' }" @click="tab = 'account'">账号安全</button>
        <button :class="{ on: tab === 'notifications' }" @click="tab = 'notifications'">通知</button>
        <button :class="{ on: tab === 'watermark' }" @click="tab = 'watermark'">图片水印</button>
        <button :class="{ on: tab === 'sessions' }" @click="tab = 'sessions'">登录设备</button>
        <button :class="{ on: tab === 'api' }" @click="tab = 'api'; !keys.length && loadKeys()">API 令牌</button>
        <button :class="{ on: tab === 'webhooks' }" @click="tab = 'webhooks'; !hooks.length && loadHooks()">Webhook</button>
        <button :class="{ on: tab === 'appearance' }" @click="tab = 'appearance'">外观</button>
      </nav>

      <section class="card card--pad pane">
        <template v-if="tab === 'profile'">
          <h2>公开资料</h2>
          <div class="row" style="margin: 12px 0 18px">
            <UserAvatar :src="form.avatar_url" :name="form.nickname || profile?.username" :size="64" />
            <label class="btn btn--sm">更换头像<input type="file" accept="image/*" hidden @change="uploadAvatar($event, 'avatar_url')" /></label>
            <label class="btn btn--sm btn--ghost">更换背景<input type="file" accept="image/*" hidden @change="uploadAvatar($event, 'background_url')" /></label>
          </div>
          <div class="grid grid--2">
            <div class="field"><label>昵称</label><input v-model="form.nickname" class="input" maxlength="48" /></div>
            <div class="field"><label>所在地</label><input v-model="form.region" class="input" placeholder="例如：四川 · 南充" /></div>
          </div>
          <div class="field"><label>一句话签名</label><input v-model="form.signature" class="input" maxlength="120" /></div>
          <div class="field"><label>简介</label><textarea v-model="form.bio" class="textarea" rows="4" maxlength="1000" /></div>
          <div class="field"><label>标签（逗号分隔）</label><input v-model="form.tags" class="input" placeholder="Go, 摄影, 独立开发" /></div>
          <div class="field"><label>链接（每行一个）</label><textarea v-model="form.links" class="textarea" rows="3" placeholder="https://example.com" /></div>
          <label class="row" style="gap: 8px; font-size: 13.5px; color: var(--text-soft)">
            <input v-model="form.privacy_private" type="checkbox" /> 隐藏我的主页（仅关注者可见）
          </label>
          <div class="row" style="margin-top: 18px">
            <button class="btn btn--primary" :disabled="saving" @click="saveProfile">{{ saving ? '保存中…' : '保存资料' }}</button>
          </div>
        </template>

        <template v-else-if="tab === 'account'">
          <h2>账号安全</h2>
          <p class="faint" style="font-size: 13px">
            账号 {{ auth.user?.username }} · 邮箱 {{ auth.user?.email || '未绑定' }} · 注册于 {{ formatDate(auth.user?.created_at, 'YYYY-MM-DD') }}
          </p>
          <div class="divider" />
          <h3 style="font-size: 15px">修改密码</h3>
          <div class="field"><label>当前密码</label><input v-model="passwords.old_password" type="password" class="input" autocomplete="current-password" /></div>
          <div class="field"><label>新密码</label><input v-model="passwords.new_password" type="password" class="input" autocomplete="new-password" />
            <span class="faint" style="font-size: 12px">至少 10 位，包含大小写、数字与符号更安全</span>
          </div>
          <div class="field"><label>确认新密码</label><input v-model="passwords.confirm" type="password" class="input" autocomplete="new-password" /></div>
          <button class="btn btn--primary" :disabled="saving || !passwords.old_password || !passwords.new_password" @click="changePassword">更新密码</button>
          <div class="divider" />
          <div class="row row--between">
            <div>
              <strong style="font-size: 14px">退出登录</strong>
              <p class="faint" style="margin: 2px 0 0; font-size: 12.5px">当前设备立即失效</p>
            </div>
            <button class="btn btn--danger" @click="auth.logout().then(() => router.push('/login'))">退出</button>
          </div>
        </template>

        <template v-else-if="tab === 'notifications'">
          <h2>通知偏好</h2>
          <p class="faint" style="font-size: 13px">选择哪些事件需要提醒你。</p>
          <ul class="prefs">
            <li v-for="(label, key) in prefLabels" :key="key" class="pref">
              <span>{{ label }}</span>
              <el-switch v-model="prefs[key]" />
            </li>
          </ul>
          <div class="row" style="margin-top: 16px">
            <button class="btn btn--primary" @click="savePrefs">保存偏好</button>
            <button class="btn btn--ghost" @click="notifications.markRead([], true).then(() => ui.toast('已全部已读', 'success'))">全部标记已读</button>
          </div>
        </template>

        <template v-else-if="tab === 'watermark'">
          <h2>图片水印</h2>
          <p class="faint" style="font-size: 13px; margin-bottom: 14px">
            新上传的图片会在右下角烙上一枚半透明水印，浏览器下载、转发后依然在。头像与背景图默认不打水印。
          </p>
          <div v-if="!watermark?.supported" class="notice">
            当前服务器找不到可用字体，水印暂不可用。请联系管理员安装中文字体，或设置 OF_WATERMARK_FONT。
          </div>
          <div class="col" style="gap: 10px">
            <label class="wm-option" :class="{ on: watermarkMode === 'off' }">
              <input v-model="watermarkMode" type="radio" value="off" />
              <span>
                <strong>不打水印</strong>
                <small class="faint">原始图片，适合纯素材分享</small>
              </span>
            </label>
            <label class="wm-option" :class="{ on: watermarkMode === 'name' }">
              <input v-model="watermarkMode" type="radio" value="name" />
              <span>
                <strong>打作者名</strong>
                <small class="faint">显示为 {{ watermark?.watermark_name || '© 你的昵称' }}</small>
              </span>
            </label>
            <label class="wm-option" :class="{ on: watermarkMode === 'id' }">
              <input v-model="watermarkMode" type="radio" value="id" />
              <span>
                <strong>打作者专属 ID</strong>
                <small class="faint">显示为 {{ watermark?.watermark_id || 'OF-XXXXXXXX' }}，换昵称也不变</small>
              </span>
            </label>
          </div>
          <div class="wm-preview">
            <span class="wm-preview__plate">{{ watermarkMode === 'off' ? '无水印' : watermarkMode === 'id' ? watermark?.watermark_id : watermark?.watermark_name }}</span>
          </div>
          <div class="row" style="margin-top: 16px">
            <button class="btn btn--primary" :disabled="watermarkBusy || !watermark?.supported" @click="saveWatermark">
              {{ watermarkBusy ? '保存中…' : '保存水印偏好' }}
            </button>
          </div>
        </template>

        <template v-else-if="tab === 'sessions'">
          <div class="row row--between">
            <h2 style="margin: 0">登录设备</h2>
            <button class="btn btn--sm" :disabled="sessionsBusy" @click="loadSessions">刷新</button>
          </div>
          <p class="faint" style="font-size: 13px">发现可疑设备时，直接让它下线。</p>
          <ul v-if="sessions.length" class="sessions">
            <li v-for="s in sessions" :key="s.id" class="session">
              <div class="grow">
                <strong style="font-size: 13.5px">{{ s.device_name || s.user_agent || '未知设备' }}</strong>
                <p class="faint" style="margin: 2px 0 0; font-size: 12px">最近活跃 {{ formatDate(s.last_seen_at || s.created_at) }} · IP {{ s.ip || '—' }}</p>
              </div>
              <span v-if="s.current" class="pill pill--accent">当前</span>
              <button v-else class="btn btn--sm btn--danger" @click="revoke(s.id)">下线</button>
            </li>
          </ul>
          <p v-else class="faint">暂无其他登录记录。</p>
        </template>

        <template v-else-if="tab === 'api'">
          <h2>API 令牌</h2>
          <p class="faint" style="font-size: 13px">
            给脚本或第三方应用发一个令牌，请求时带 <code>X-API-Key</code> 头即可代替登录态。令牌只在创建时显示一次，服务端只存哈希。
          </p>

          <div v-if="freshKey" class="notice" style="background: rgba(110,231,183,0.1); color: var(--accent)">
            <div style="font-size: 13px; margin-bottom: 6px">复制保存，离开页面就看不到了：</div>
            <div class="row" style="gap: 8px">
              <code style="flex: 1 1 auto; word-break: break-all; font-size: 12.5px">{{ freshKey }}</code>
              <button class="btn btn--sm" @click="copyFresh">复制</button>
            </div>
          </div>

          <div class="grid grid--2">
            <div class="field"><label>令牌名称</label><input v-model="keyForm.name" class="input" maxlength="80" placeholder="例如：CI 自动发帖" /></div>
            <div class="field"><label>有效天数（0 表示长期）</label><input v-model.number="keyForm.expires_days" class="input" type="number" min="0" max="3650" /></div>
          </div>
          <div class="field">
            <label>权限范围</label>
            <div class="row wrap" style="gap: 8px">
              <label v-for="sc in scopeOptions" :key="sc.value" class="pill" style="cursor: pointer; gap: 6px">
                <input type="checkbox" :checked="keyForm.scopes.includes(sc.value)" @change="toggleScope(sc.value)" />
                {{ sc.label }}
              </label>
            </div>
            <span class="faint" style="font-size: 12px">不勾任何范围时只能读取公开数据；令牌永远不会被允许进入管理后台。</span>
          </div>
          <div class="field"><label>IP 白名单（可选，逗号分隔）</label><input v-model="keyForm.ip_whitelist" class="input" placeholder="203.0.113.7, 10.0.0.0" /></div>
          <button class="btn btn--primary" :disabled="keysBusy || !keyForm.name.trim()" @click="createKey">创建令牌</button>

          <div class="divider" />
          <h3 style="font-size: 15px">已有令牌</h3>
          <p v-if="!keys.length" class="faint" style="font-size: 13px">还没有任何令牌。</p>
          <ul class="sessions">
            <li v-for="k in keys" :key="k.id" class="session">
              <div class="grow">
                <div style="font-size: 14px">
                  {{ k.name }}
                  <span class="pill" style="margin-left: 6px">{{ k.prefix }}…</span>
                  <span v-if="k.revoked_at" class="pill pill--warn" style="margin-left: 6px">已吊销</span>
                </div>
                <div class="faint" style="font-size: 12px; margin-top: 3px">
                  {{ k.scopes.length ? k.scopes.join(' · ') : '只读' }} ·
                  调用 {{ k.call_count }} 次
                  <span v-if="k.last_used_at"> · 最近 {{ formatDate(k.last_used_at, 'YYYY-MM-DD HH:mm') }}</span>
                  <span v-if="k.expires_at"> · 到期 {{ formatDate(k.expires_at, 'YYYY-MM-DD') }}</span>
                </div>
              </div>
              <button v-if="!k.revoked_at" class="btn btn--sm btn--danger" :disabled="keysBusy" @click="revokeKey(k)">吊销</button>
            </li>
          </ul>
        </template>

        <template v-else-if="tab === 'webhooks'">
          <h2>Webhook</h2>
          <p class="faint" style="font-size: 13px">
            帖子发布、评论、直播开播等事件发生时，向你的地址 POST 一份 JSON。请求带
            <code>X-OpenForum-Signature: sha256=…</code>，用创建时给的密钥对原始 body 做 HMAC-SHA256 即可校验。
          </p>

          <div v-if="freshSecret" class="notice" style="background: rgba(110,231,183,0.1); color: var(--accent)">
            <div style="font-size: 13px; margin-bottom: 6px">签名密钥（只显示这一次，请保存）：</div>
            <code style="word-break: break-all; font-size: 12.5px">{{ freshSecret }}</code>
          </div>

          <div class="field">
            <label>接收地址（https 推荐，必须是公网可访问的 http(s) 地址）</label>
            <input v-model="hookForm.url" class="input" placeholder="https://example.com/openforum/hook" />
          </div>
          <div class="field">
            <label>订阅事件</label>
            <div class="row wrap" style="gap: 8px">
              <label v-for="ev in hookCatalogue" :key="ev" class="pill" style="cursor: pointer; gap: 6px">
                <input type="checkbox" :checked="hookForm.events.includes(ev)" @change="toggleHookEvent(ev)" />
                {{ ev }}
              </label>
            </div>
            <span class="faint" style="font-size: 12px">也可以在请求体里用 <code>"*"</code> 订阅全部；没人订阅时事件不产生任何开销。</span>
          </div>
          <button class="btn btn--primary" :disabled="hookBusy || !hookForm.url.trim() || !hookForm.events.length" @click="createHook">创建 Webhook</button>

          <div class="divider" />
          <h3 style="font-size: 15px">已有订阅</h3>
          <p v-if="!hooks.length" class="faint" style="font-size: 13px">还没有任何 Webhook。</p>
          <ul class="sessions">
            <li v-for="h in hooks" :key="h.id" class="session" style="display: block">
              <div class="row row--between wrap" style="gap: 8px">
                <div style="min-width: 0">
                  <div style="font-size: 14px; word-break: break-all">{{ h.url }}</div>
                  <div class="faint" style="font-size: 12px; margin-top: 3px">
                    {{ h.events.split(',').join(' · ') }}
                    <span v-if="h.fail_count"> · 连续失败 {{ h.fail_count }} 次</span>
                  </div>
                </div>
                <div class="row" style="gap: 6px">
                  <button class="btn btn--sm" :disabled="hookBusy" @click="testHook(h)">发测试</button>
                  <button class="btn btn--sm" @click="showDeliveries(h)">投递记录</button>
                  <button class="btn btn--sm" :class="{ 'btn--danger': h.active }" :disabled="hookBusy" @click="toggleHook(h)">
                    {{ h.active ? '暂停' : '启用' }}
                  </button>
                  <button class="btn btn--sm btn--danger" :disabled="hookBusy" @click="removeHook(h)">删除</button>
                </div>
              </div>
              <div v-if="deliveryMap[h.id]" style="margin-top: 8px">
                <p v-if="!deliveryMap[h.id].length" class="faint" style="font-size: 12px; margin: 0">还没有投递记录。</p>
                <div v-for="d in deliveryMap[h.id]" :key="d.id" class="faint" style="font-size: 12px; padding: 3px 0">
                  {{ new Date(d.created_at).toLocaleString() }} · {{ d.event }} ·
                  <span :style="{ color: d.status === 'success' ? 'var(--accent)' : d.status === 'failed' ? 'var(--danger)' : undefined }">{{ d.status }}</span>
                  · {{ d.attempts }} 次
                  <span v-if="d.last_error"> · {{ d.last_error }}</span>
                </div>
              </div>
            </li>
          </ul>
        </template>

        <template v-else-if="tab === 'appearance'">
          <h2>外观</h2>
          <p class="faint" style="font-size: 13px">跟随系统或手动选择深色 / 浅色主题。</p>
          <div class="row" style="gap: 10px; margin-top: 12px">
            <button class="theme-card" :class="{ on: ui.theme === 'dark' }" @click="ui.theme = 'dark'; ui.applyTheme()">
              <div class="theme-preview dark" />深色
            </button>
            <button class="theme-card" :class="{ on: ui.theme === 'light' }" @click="ui.theme = 'light'; ui.applyTheme()">
              <div class="theme-preview light" />浅色
            </button>
          </div>
          <div class="divider" />
          <h3 style="font-size: 15px; margin: 4px 0 2px">{{ t('settings.language') }}</h3>
          <p class="faint" style="font-size: 13px; margin: 0 0 10px">{{ t('settings.languageHint') }}</p>
          <div class="row" style="gap: 10px">
            <button class="btn btn--sm" :class="{ 'btn--primary': locale === 'zh' }" @click="chooseLocale('zh')">中文</button>
            <button class="btn btn--sm" :class="{ 'btn--primary': locale === 'en' }" @click="chooseLocale('en')">English</button>
          </div>
          <p v-if="systemApi" class="faint" style="font-size: 12px; margin-top: 14px">OpenForum · AGPL-3.0 · 开放 · 协作 · 共享</p>
        </template>
      </section>
    </div>
  </div>
</template>

<style scoped>
.wm-option { display: flex; gap: 10px; align-items: flex-start; padding: 10px 12px; border: 1px solid var(--line); border-radius: 12px; cursor: pointer; font-size: 13.5px; }
.wm-option.on { border-color: var(--accent); background: color-mix(in srgb, var(--accent) 8%, transparent); }
.wm-option small { display: block; margin-top: 2px; font-size: 12px; }
.wm-preview { margin-top: 14px; height: 96px; border-radius: 12px; background: linear-gradient(135deg, #4b5563, #1f2937); position: relative; overflow: hidden; }
.wm-preview__plate { position: absolute; right: 12px; bottom: 12px; padding: 5px 10px; border-radius: 6px; background: rgba(12, 14, 18, 0.55); color: #fff; font-size: 12px; }
.notice { padding: 10px 12px; border-radius: 10px; background: color-mix(in srgb, var(--danger) 10%, transparent); color: var(--danger); font-size: 13px; margin-bottom: 12px; }
.settings__grid { display: grid; grid-template-columns: 200px minmax(0, 1fr); gap: 16px; align-items: start; margin-top: 14px; }
.nav { padding: 6px; display: flex; flex-direction: column; gap: 2px; position: sticky; top: calc(var(--header-h) + 16px); }
.nav button { text-align: left; border: 0; background: transparent; color: var(--text-soft); padding: 10px 12px; border-radius: 9px; font-size: 13.5px; cursor: pointer; }
.nav button:hover { background: var(--bg-soft); color: var(--text); }
.nav button.on { background: rgba(110, 231, 183, 0.12); color: var(--accent); }
.pane h2 { font-size: 19px; margin-bottom: 4px; }
.prefs { list-style: none; margin: 12px 0 0; padding: 0; }
.pref { display: flex; align-items: center; justify-content: space-between; padding: 11px 0; border-bottom: 1px solid var(--line); font-size: 14px; }
.sessions { list-style: none; margin: 12px 0 0; padding: 0; }
.session { display: flex; align-items: center; gap: 12px; padding: 11px 0; border-bottom: 1px solid var(--line); }
.theme-card { display: flex; flex-direction: column; gap: 8px; align-items: center; padding: 10px; border-radius: 12px; border: 1px solid var(--line); background: var(--bg-soft); color: var(--text-soft); cursor: pointer; font-size: 12.5px; }
.theme-card.on { border-color: var(--accent); color: var(--accent); }
.theme-preview { width: 96px; height: 56px; border-radius: 8px; }
.theme-preview.dark { background: linear-gradient(140deg, #111821, #0b0f14); border: 1px solid rgba(255,255,255,0.1); }
.theme-preview.light { background: linear-gradient(140deg, #ffffff, #eef2f7); border: 1px solid rgba(15,23,42,0.1); }
@media (max-width: 860px) {
  .settings__grid { grid-template-columns: 1fr; }
  .nav { position: static; flex-direction: row; overflow-x: auto; }
  .nav button { white-space: nowrap; }
}
</style>
