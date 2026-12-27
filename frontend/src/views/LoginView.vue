<script setup lang="ts">
import { ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import { errorMessage, ApiError } from '@/api/http'
import { useUiStore } from '@/stores/ui'
import CaptchaField from '@/components/CaptchaField.vue'

const route = useRoute()
const router = useRouter()
const auth = useAuthStore()
const ui = useUiStore()

const identifier = ref('')
const password = ref('')
const totp = ref('')
const needTotp = ref(false)
const needCaptcha = ref(false)
const captchaTicket = ref('')
const error = ref('')

async function submit() {
  error.value = ''
  try {
    await auth.login(identifier.value.trim(), password.value, totp.value.trim(), captchaTicket.value)
    ui.toast('欢迎回来', 'success')
    const next = (route.query.next as string) || '/'
    router.replace(next)
  } catch (e) {
    const msg = errorMessage(e)
    if (msg.toLowerCase().includes('totp') || msg.includes('两步')) needTotp.value = true
    // Repeated failures on one account force a human check before the next
    // password attempt; the ticket is single-use.
    if (e instanceof ApiError && e.code === 40003) {
      needCaptcha.value = true
      captchaTicket.value = ''
      error.value = '失败次数过多，请先完成人机验证'
      return
    }
    error.value = msg
  }
}

function onCaptchaSolved(ticket: string) {
  captchaTicket.value = ticket
  error.value = ''
  submit()
}
</script>

<template>
  <div class="auth">
    <section class="auth__art">
      <router-link to="/" class="brand"><span class="brand__mark">OF</span> OpenForum</router-link>
      <div class="auth__pitch">
        <h1>把讨论留在你自己的服务器上。</h1>
        <p class="muted">论坛、频道、视频、私信与 AI 审核，一套开源栈，随时自托管。</p>
        <ul class="auth__points">
          <li>Go 后端 + Python AI 服务</li>
          <li>响应式 Web 与 PWA，无需安装原生应用</li>
          <li>模块可插拔：按需启用功能</li>
        </ul>
      </div>
      <p class="faint" style="font-size: 12px">© OpenForum</p>
    </section>

    <section class="auth__panel">
      <div class="auth__card">
        <h2>登录</h2>
        <p class="muted" style="font-size: 14px">使用用户名或邮箱继续。</p>

        <form @submit.prevent="submit">
          <div class="field">
            <label for="ident">用户名或邮箱</label>
            <input id="ident" v-model="identifier" class="input" autocomplete="username" placeholder="you@example.com" required />
          </div>
          <div class="field">
            <label for="pwd">密码</label>
            <input id="pwd" v-model="password" type="password" class="input" autocomplete="current-password" placeholder="••••••••" required />
          </div>
          <div v-if="needTotp" class="field">
            <label for="totp">两步验证码</label>
            <input id="totp" v-model="totp" class="input" inputmode="numeric" autocomplete="one-time-code" placeholder="123456" />
          </div>
          <div v-if="needCaptcha" class="field">
            <label>人机验证</label>
            <CaptchaField @solved="onCaptchaSolved" />
          </div>
          <p v-if="error" class="err">{{ error }}</p>
          <button class="btn btn--primary auth__submit" :disabled="auth.loading">
            {{ auth.loading ? '登录中…' : '登录' }}
          </button>
        </form>

        <p class="muted auth__alt">
          还没有账号？<router-link to="/register" class="link">立即注册</router-link>
        </p>
      </div>
    </section>
  </div>
</template>

<style scoped>
.auth { min-height: 100vh; display: grid; grid-template-columns: 1.05fr 1fr; }
.auth__art {
  display: flex; flex-direction: column; justify-content: space-between; padding: 32px;
  background:
    radial-gradient(700px 380px at 20% 10%, rgba(110, 231, 183, 0.16), transparent 60%),
    radial-gradient(600px 360px at 80% 90%, rgba(125, 211, 252, 0.12), transparent 60%),
    var(--bg-elev);
  border-right: 1px solid var(--line);
}
.brand { display: inline-flex; align-items: center; gap: 9px; font-weight: 750; }
.brand__mark { width: 30px; height: 30px; border-radius: 10px; display: grid; place-items: center; font-size: 12px; color: var(--accent-ink); background: linear-gradient(140deg, var(--accent), var(--accent-2)); }
.auth__pitch h1 { font-size: 30px; max-width: 420px; letter-spacing: -0.02em; }
.auth__points { list-style: none; padding: 0; margin: 18px 0 0; display: flex; flex-direction: column; gap: 10px; color: var(--text-soft); font-size: 14px; }
.auth__points li::before { content: '—'; margin-right: 10px; color: var(--accent); }
.auth__panel { display: grid; place-items: center; padding: 32px 20px; }
.auth__card { width: 100%; max-width: 380px; }
.auth__card h2 { font-size: 24px; }
.auth__submit { width: 100%; height: 44px; margin-top: 6px; }
.auth__alt { text-align: center; margin-top: 18px; font-size: 13.5px; }
.link { color: var(--accent); font-weight: 600; }
.err { color: var(--danger); font-size: 13px; margin: -4px 0 12px; }
@media (max-width: 900px) {
  .auth { grid-template-columns: 1fr; }
  .auth__art { display: none; }
  .auth__panel { min-height: 100vh; padding: 24px 18px; align-content: center; }
}
</style>
