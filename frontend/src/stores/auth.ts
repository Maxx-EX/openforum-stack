import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import { authApi, type AuthResult, type PublicUser } from '@/api'
import { tokenStore } from '@/api/http'
import { preferencesApi } from '@/api'
import { hasLocalChoice, setLocale } from '@/i18n'

export const useAuthStore = defineStore('auth', () => {
  const user = ref<PublicUser | null>(null)
  const loading = ref(false)
  const ready = ref(false)

  const isAuthed = computed(() => Boolean(tokenStore.access()))
  const isStaff = computed(() => {
    const role = user.value?.role || ''
    return ['moderator', 'verifier', 'support', 'admin'].includes(role)
  })
  const isAdmin = computed(() => user.value?.role === 'admin')

  function apply(result: AuthResult) {
    tokenStore.set(result.access_token, result.refresh_token)
    user.value = result.user
    ready.value = true
  }

  async function login(identifier: string, password: string, totp = '', captchaTicket = '') {
    loading.value = true
    try {
      apply(await authApi.login(identifier, password, totp, captchaTicket))
    } finally {
      loading.value = false
    }
  }

  async function register(payload: {
    username: string
    email: string
    password: string
    agree_terms: boolean
    code?: string
    captcha_ticket?: string
  }) {
    loading.value = true
    try {
      apply(await authApi.register(payload))
    } finally {
      loading.value = false
    }
  }

  /** OAuth callback lands as /#access_token=…&refresh_token=…; consume it once. */
  function consumeOAuthFragment() {
    const hash = window.location.hash
    if (!hash.includes('access_token=')) return
    const params = new URLSearchParams(hash.slice(1))
    const access = params.get('access_token')
    const refresh = params.get('refresh_token')
    if (access) {
      tokenStore.set(access, refresh || '')
      window.history.replaceState(null, '', window.location.pathname + window.location.search)
    }
  }

  async function bootstrap() {
    if (ready.value) return
    consumeOAuthFragment()
    if (!tokenStore.access()) {
      ready.value = true
      return
    }
    try {
      user.value = await authApi.me()
      // The account language follows the person across devices, but an explicit
      // choice on this device (shared computer) stays in charge.
      if (!hasLocalChoice()) {
        try {
          const prefs = await preferencesApi.get()
          if (prefs.locale) setLocale(prefs.locale)
        } catch {
          /* preferences are optional; keep the detected language */
        }
      }
    } catch {
      tokenStore.clear()
      user.value = null
    } finally {
      ready.value = true
    }
  }

  async function logout() {
    try {
      await authApi.logout()
    } catch {
      /* the local session is cleared regardless */
    }
    tokenStore.clear()
    user.value = null
  }

  function reset() {
    tokenStore.clear()
    user.value = null
  }

  return { user, loading, ready, isAuthed, isStaff, isAdmin, login, register, bootstrap, logout, reset }
})
