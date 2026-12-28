<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import CaptchaField from '@/components/CaptchaField.vue'
import { authApi, verificationApi } from '@/api'
import { useAuthStore } from '@/stores/auth'
import { useI18n } from '@/i18n'
import { errorMessage } from '@/api/http'
import { useUiStore } from '@/stores/ui'

const router = useRouter()
const auth = useAuthStore()
const { t } = useI18n()
const ui = useUiStore()

const username = ref('')
const email = ref('')
const password = ref('')
const confirm = ref('')
const agree = ref(false)
const error = ref('')
const code = ref('')
const captchaTicket = ref('')
const captchaRef = ref<InstanceType<typeof CaptchaField> | null>(null)

const config = reactive({
  ready: false,
  registration_enabled: true,
  email_code_required: false,
  captcha_required: true,
  captcha_kind: 'glyph' as 'glyph' | 'orbit',
  mail_configured: false,
  mail_driver: '',
  password_min_length: 8,
})

const usernameState = ref<'idle' | 'checking' | 'ok' | 'bad'>('idle')
const usernameReason = ref('')
let usernameTimer: number | null = null

const reasonText: Record<string, string> = {
  too_short: '用户名至少 3 位',
  too_long: '用户名最多 32 位',
  invalid_characters: '只能用字母、数字和下划线',
  reserved: '这个用户名保留给站方，换一个吧',
  taken: '这个用户名已经被占用了，换一个吧',
}

/** Inline check so the red line points at the field instead of a generic error. */
async function checkUsername() {
  const name = username.value.trim()
  usernameState.value = 'idle'
  usernameReason.value = ''
  if (name.length < 3) return
  usernameState.value = 'checking'
  try {
    const res = await authApi.available(name)
    if (res.available) {
      usernameState.value = 'ok'
    } else {
      usernameState.value = 'bad'
      usernameReason.value = reasonText[res.reason] || '这个用户名不可用'
    }
  } catch {
    usernameState.value = 'idle'
  }
}

function onUsernameInput() {
  usernameState.value = 'idle'
  usernameReason.value = ''
  if (usernameTimer) window.clearTimeout(usernameTimer)
  usernameTimer = window.setTimeout(checkUsername, 450)
}

const sending = ref(false)
const cooldown = ref(0)
const devCode = ref('')
let timer: number | null = null

function startCooldown(seconds = 60) {
  cooldown.value = seconds
  if (timer) window.clearInterval(timer)
  timer = window.setInterval(() => {
    if (cooldown.value <= 1) {
      cooldown.value = 0
      if (timer) window.clearInterval(timer)
      timer = null
    } else {
      cooldown.value -= 1
    }
  }, 1000)
}

async function sendCode() {
  error.value = ''
  if (!email.value.trim()) {
    error.value = '请先填写邮箱'
    return
  }
  if (config.captcha_required && !captchaTicket.value) {
    error.value = '请先完成人机验证再获取验证码'
    return
  }
  sending.value = true
  try {
    const res = await verificationApi.send({
      channel: 'email',
      target: email.value.trim(),
      purpose: 'register',
      captcha_ticket: captchaTicket.value,
    })
    ui.toast('验证码已发送，5 分钟内有效', 'success')
    if (res.dev_code) {
      devCode.value = res.dev_code
      code.value = res.dev_code
    }
    startCooldown(60)
    // The ticket was consumed by the send call.
    await captchaRef.value?.refresh()
  } catch (e) {
    error.value = errorMessage(e)
    await captchaRef.value?.refresh()
  } finally {
    sending.value = false
  }
}

const strength = computed(() => {
  const v = password.value
  let score = 0
  if (v.length >= 8) score++
  if (/[a-z]/.test(v) && /[A-Z]/.test(v)) score++
  if (/\d/.test(v)) score++
  if (/[^\w\s]/.test(v)) score++
  return score
})
// Hide the meter until the user types: a red "太短" under an untouched field
// reads like an error the visitor already made.
const strengthLabel = computed(() =>
  password.value ? ['太短', '偏弱', '一般', '不错', '很强'][strength.value] : '',
)

onMounted(async () => {
  try {
    Object.assign(config, await authApi.config(), { ready: true })
  } catch {
    config.ready = true
  }
})
onUnmounted(() => {
  if (timer) window.clearInterval(timer)
})

async function submit() {
  error.value = ''
  if (password.value !== confirm.value) {
    error.value = '两次输入的密码不一致'
    return
  }
  if (!agree.value) {
    error.value = '请先同意社区规范'
    return
  }
  if (username.value.trim().length < 3) {
    error.value = '用户名至少 3 位'
    return
  }
  if (usernameState.value === 'bad') {
    error.value = usernameReason.value
    return
  }
  if (password.value.length < config.password_min_length) {
    error.value = `密码至少 ${config.password_min_length} 位`
    return
  }
  if (config.email_code_required && !code.value.trim()) {
    error.value = '请填写邮箱验证码'
    return
  }
  if (config.captcha_required && !captchaTicket.value) {
    error.value = '请先完成人机验证'
    return
  }
  try {
    await auth.register({
      username: username.value.trim(),
      email: email.value.trim(),
      password: password.value,
      agree_terms: true,
      code: code.value.trim() || undefined,
      captcha_ticket: captchaTicket.value || undefined,
    })
    ui.toast('注册成功，欢迎加入', 'success')
    router.replace('/')
  } catch (e) {
    error.value = friendlyError(e)
    await captchaRef.value?.refresh()
    if (error.value.includes('用户名')) await checkUsername()
  }
}

/**
 * Mirror the server's registration errors in Chinese. Before this, a taken
 * username surfaced as an English technical line in red ("conflict" / a raw
 * unique-constraint message), which looked like a bug to the user.
 */
function friendlyError(e: unknown): string {
  const err = e as { code?: number; message?: string }
  const msg = (err?.message || '').toLowerCase()
  if (err?.code === 40902 || msg.includes('username is already taken')) return '这个用户名已经被占用了，换一个吧'
  if (msg.includes('email is already registered')) return '这个邮箱已经注册过了，直接登录吧'
  if (msg.includes('phone number is already registered')) return '这个手机号已经注册过了'
  if (msg.includes('username is reserved')) return '这个用户名保留给站方，换一个吧'
  if (err?.code === 40003) return '请先完成人机验证再提交'
  if (msg.includes('invalid or expired captcha')) return '人机验证已过期，请重新验证'
  if (msg.includes('code is invalid') || msg.includes('verification code')) return '邮箱验证码不正确或已过期'
  if (msg.includes('password')) return '密码强度不够：至少 8 位，建议字母加数字'
  if (msg.includes('registration is currently disabled')) return '本站当前关闭了注册'
  return errorMessage(e)
}
</script>

<template>
  <div class="auth">
    <section class="auth__art">
      <router-link to="/" class="brand"><span class="brand__mark">OF</span> OpenForum</router-link>
      <div class="auth__pitch">
        <h1>加入一场慢一点的讨论。</h1>
        <p class="muted">没有算法投喂，没有原生产品绑架。发帖、回复、订阅你关心的频道。</p>
        <p class="register-slogan">开放 · 协作 · 共享</p>
      </div>
      <p class="faint" style="font-size: 12px">© OpenForum</p>
    </section>

    <section class="auth__panel">
      <div class="auth__card">
        <h2>{{ t('auth.register') }}</h2>
        <p v-if="config.ready && !config.registration_enabled" class="err">
          本站当前关闭了注册，请联系管理员开通账号。
        </p>
        <form @submit.prevent="submit">
          <div class="field">
            <label for="u">{{ t('auth.identifier') }}</label>
            <input
              id="u"
              v-model="username"
              class="input"
              autocomplete="username"
              placeholder="3-32 位字母、数字或下划线"
              required
              @input="onUsernameInput"
              @blur="checkUsername"
            />
            <p v-if="usernameState === 'checking'" class="faint hint">正在检查用户名…</p>
            <p v-else-if="usernameState === 'ok'" class="hint hint--ok">这个用户名可以用</p>
            <p v-else-if="usernameState === 'bad'" class="hint hint--bad">{{ usernameReason }}</p>
          </div>
          <div class="field">
            <label for="e">Email</label>
            <input id="e" v-model="email" type="email" class="input" autocomplete="email" placeholder="you@example.com" required />
          </div>
          <div class="field">
            <label for="code">{{ t('auth.emailCode') }}</label>
            <div class="row" style="gap: 8px">
              <input id="code" v-model="code" class="input" inputmode="numeric" maxlength="6" autocomplete="one-time-code" :placeholder="config.email_code_required ? '必填，6 位数字' : '可选，用于验证邮箱'" />
              <button type="button" class="btn btn--sm btn--ghost" :disabled="sending || cooldown > 0" @click="sendCode">
                {{ cooldown > 0 ? `${cooldown}s` : sending ? '发送中…' : '获取验证码' }}
              </button>
            </div>
            <p v-if="devCode" class="faint" style="font-size: 11.5px; margin: 4px 0 0">
              开发模式：未配置邮件服务，验证码已返回并自动填入（{{ devCode }}）
            </p>
            <p v-else-if="config.mail_driver === 'log'" class="faint" style="font-size: 11.5px; margin: 4px 0 0">
              当前实例使用日志邮件驱动，验证码会打印在服务器日志中
            </p>
          </div>
          <div class="field">
            <label for="p">{{ t('auth.password') }}</label>
            <input id="p" v-model="password" type="password" class="input" autocomplete="new-password" placeholder="至少 8 位，包含字母与数字" required />
            <div v-if="password" class="meter">
              <i :style="{ width: `${strength * 25}%` }" /><span class="faint">{{ strengthLabel }}</span>
            </div>
          </div>
          <div class="field">
            <label for="c">{{ t('auth.password') }}*</label>
            <input id="c" v-model="confirm" type="password" class="input" autocomplete="new-password" required />
          </div>
          <div v-if="config.captcha_required" class="field">
            <label>{{ t('auth.captcha') }}</label>
            <CaptchaField ref="captchaRef" :kind="config.captcha_kind" @update:ticket="captchaTicket = $event" />
          </div>
          <label class="agree">
            <input v-model="agree" type="checkbox" />
            <span>我已阅读并同意社区规范与隐私政策</span>
          </label>
          <p v-if="error" class="err">{{ error }}</p>
          <button class="btn btn--primary auth__submit" :disabled="auth.loading">
            {{ auth.loading ? '创建中…' : '注册' }}
          </button>
        </form>
        <p class="muted auth__alt">{{ t('auth.haveAccount') }} <router-link to="/login" class="link">{{ t('nav.login') }}</router-link></p>
      </div>
    </section>
  </div>
</template>

<style scoped>
.auth { min-height: 100vh; display: grid; grid-template-columns: 1.05fr 1fr; }
.auth__art {
  display: flex; flex-direction: column; justify-content: space-between; padding: 32px;
  background:
    radial-gradient(700px 380px at 25% 15%, rgba(125, 211, 252, 0.14), transparent 60%),
    radial-gradient(600px 360px at 75% 85%, rgba(110, 231, 183, 0.14), transparent 60%),
    var(--bg-elev);
  border-right: 1px solid var(--line);
}
.brand { display: inline-flex; align-items: center; gap: 9px; font-weight: 750; }
.brand__mark { width: 30px; height: 30px; border-radius: 10px; display: grid; place-items: center; font-size: 12px; color: var(--accent-ink); background: linear-gradient(140deg, var(--accent), var(--accent-2)); }
.auth__pitch h1 { font-size: 30px; max-width: 400px; letter-spacing: -0.02em; }
.auth__panel { display: grid; place-items: center; padding: 32px 20px; }
.auth__card { width: 100%; max-width: 400px; }
.auth__card h2 { font-size: 24px; }
.meter { display: flex; align-items: center; gap: 8px; margin-top: 4px; height: 14px; position: relative; }
.meter::before { content: ''; position: absolute; left: 0; right: 46px; height: 4px; border-radius: 4px; background: var(--bg-soft); }
.meter i { position: relative; height: 4px; max-width: calc(100% - 46px); border-radius: 4px; background: linear-gradient(90deg, var(--danger), var(--accent)); transition: width 0.2s ease; }
.meter span { margin-left: auto; font-size: 11.5px; }
.agree { display: flex; align-items: flex-start; gap: 8px; font-size: 13px; color: var(--text-soft); margin: 4px 0 14px; }
.auth__submit { width: 100%; height: 44px; }
.auth__alt { text-align: center; margin-top: 18px; font-size: 13.5px; }
.link { color: var(--accent); font-weight: 600; }
.err { color: var(--danger); font-size: 13px; margin: 0 0 10px; }
.register-slogan { margin: 14px 0 0; font-size: 13px; letter-spacing: 0.12em; color: var(--accent); }
.hint { font-size: 12px; margin: 5px 0 0; }
.hint--ok { color: var(--accent-2, #22c55e); }
.hint--bad { color: var(--danger); }
@media (max-width: 900px) {
  .auth { grid-template-columns: 1fr; }
  .auth__art { display: none; }
  .auth__panel { min-height: 100vh; padding: 24px 18px; align-content: center; }
}
</style>
