<script setup lang="ts">
import { ref } from 'vue'
import { useRouter } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import { useI18n } from '@/i18n'

const router = useRouter()
const auth = useAuthStore()
const { t } = useI18n()
const q = ref('')

const quick = [
  { to: '/', label: 'nav.home', hint: 'home.latest' },
  { to: '/channels', label: 'nav.channels' },
  { to: '/videos', label: 'nav.videos' },
  { to: '/market', label: 'nav.market' },
]

function search() {
  const term = q.value.trim()
  if (!term) return
  router.push({ path: '/search', query: { q: term } })
}
</script>

<template>
  <div class="nf">
    <!-- Faint drifting shards: same glass language as the rest of the site,
         but slow enough that it never competes with the message. -->
    <div class="nf__aura" aria-hidden="true">
      <i v-for="n in 7" :key="n" :style="{ '--i': n }" />
    </div>

    <section class="nf__panel">
      <p class="nf__eyebrow">{{ t('notfound.eyebrow') }}</p>
      <div class="nf__code" aria-hidden="true">404</div>
      <h1>{{ t('notfound.title') }}</h1>
      <p class="nf__lead">
        {{ t('notfound.lead') }}
        <span class="nf__slogan">开放 · 协作 · 共享</span>
      </p>

      <form class="nf__search" @submit.prevent="search">
        <input v-model="q" class="input" type="search" :placeholder="t('notfound.search')" aria-label="Search" />
        <button class="btn btn--primary" type="submit">{{ t('common.search') }}</button>
      </form>

      <div class="nf__actions">
        <button class="btn" type="button" @click="router.back()">{{ t('common.back') }}</button>
        <router-link to="/" class="btn btn--ghost">{{ t('common.home') }}</router-link>
        <router-link v-if="!auth.isAuthed" to="/login" class="btn btn--ghost">{{ t('common.goLogin') }}</router-link>
      </div>

      <nav class="nf__quick" :aria-label="t('notfound.quick')">
        <router-link v-for="l in quick" :key="l.to" :to="l.to" class="nf__chip">
          <strong>{{ t(l.label) }}</strong>
          <small v-if="l.hint">{{ t(l.hint) }}</small>
        </router-link>
      </nav>

      <p class="nf__foot">© OpenForum · 开放 · 协作 · 共享</p>
    </section>
  </div>
</template>

<style scoped>
.nf {
  position: relative; min-height: 100vh; display: grid; place-items: center;
  padding: 32px 20px; overflow: hidden;
}
.nf__aura { position: absolute; inset: 0; pointer-events: none; filter: blur(0.3px); }
.nf__aura i {
  position: absolute; width: 180px; height: 180px; border-radius: 28px;
  border: 1px solid rgba(140, 200, 230, 0.08);
  background: linear-gradient(150deg, rgba(120, 200, 220, 0.05), transparent 70%);
  left: 6%; top: 12%;
  transform: rotate(6deg);
  animation: drift 20s ease-in-out infinite alternate;
}
.nf__aura i:nth-child(2) { left: 22%; top: 62%; width: 120px; height: 120px; animation-delay: -3s; }
.nf__aura i:nth-child(3) { left: 40%; top: 4%; width: 84px; height: 84px; border-radius: 50%; animation-delay: -6s; }
.nf__aura i:nth-child(4) { left: 58%; top: 72%; width: 150px; height: 150px; animation-delay: -9s; }
.nf__aura i:nth-child(5) { left: 74%; top: 18%; width: 110px; height: 110px; animation-delay: -12s; }
.nf__aura i:nth-child(6) { left: 86%; top: 58%; width: 76px; height: 76px; border-radius: 20px; animation-delay: -15s; }
.nf__aura i:nth-child(7) { left: 14%; top: 84%; width: 64px; height: 64px; border-radius: 50%; animation-delay: -18s; }
.nf__aura i:nth-child(even) { width: 96px; height: 96px; border-radius: 50%; }
@keyframes drift {
  from { translate: 0 0; opacity: 0.5; }
  to { translate: 0 -18px; opacity: 0.9; }
}

.nf__panel {
  position: relative; z-index: 1; width: min(600px, 100%);
  padding: 34px 30px 24px; border-radius: 24px; text-align: center;
  border: 1px solid var(--line); background: color-mix(in srgb, var(--bg-soft) 88%, transparent);
  box-shadow: 0 24px 80px rgba(0, 0, 0, 0.45);
  backdrop-filter: blur(14px);
}
.nf__eyebrow { margin: 0; font-size: 12px; letter-spacing: 0.18em; padding-left: 0.18em; color: var(--text-dim); }
.nf__code {
  font-size: clamp(72px, 16vw, 120px); line-height: 1; font-weight: 800; letter-spacing: -0.06em;
  background: linear-gradient(140deg, var(--accent), var(--accent-2, #7dd3fc));
  -webkit-background-clip: text; background-clip: text; color: transparent;
  margin: 6px 0 2px;
}
.nf__panel h1 { margin: 0 0 10px; font-size: 22px; font-weight: 680; }
.nf__lead { margin: 0 auto 18px; font-size: 14px; line-height: 1.7; color: var(--text-dim); max-width: 40em; }
.nf__slogan {
  color: var(--accent); font-weight: 600; padding: 0 2px;
  border-bottom: 1px dashed color-mix(in srgb, var(--accent) 45%, transparent);
}
.nf__search { display: flex; gap: 8px; margin: 0 auto 14px; max-width: 430px; }
.nf__search .input { flex: 1; }
.nf__actions { display: flex; flex-wrap: wrap; gap: 8px; justify-content: center; margin-bottom: 18px; }
.nf__quick { display: grid; grid-template-columns: repeat(auto-fit, minmax(120px, 1fr)); gap: 8px; margin-bottom: 16px; }
.nf__chip {
  display: flex; flex-direction: column; gap: 2px; padding: 10px 12px; border-radius: 12px;
  border: 1px solid var(--line); color: var(--text); text-decoration: none;
  background: color-mix(in srgb, var(--bg-elev) 55%, transparent);
  transition: transform 0.15s ease, border-color 0.2s ease;
}
.nf__chip:hover { transform: translateY(-2px); border-color: var(--accent); }
.nf__chip strong { font-size: 13.5px; }
.nf__chip small { font-size: 11.5px; color: var(--text-dim); }
.nf__foot { margin: 0; font-size: 11.5px; color: var(--text-dim); }

@media (max-width: 520px) {
  .nf__panel { padding: 26px 18px 20px; border-radius: 18px; }
  .nf__lead { font-size: 13px; }
}
</style>
