<script setup lang="ts">
import { onMounted, ref } from 'vue'
import EmptyState from '@/components/EmptyState.vue'
import UserAvatar from '@/components/UserAvatar.vue'
import { pointsApi, type PublicUser } from '@/api'
import { errorMessage } from '@/api/http'
import { useUiStore } from '@/stores/ui'
import { useAuthStore } from '@/stores/auth'

const ui = useUiStore()
const auth = useAuthStore()

const overview = ref<Record<string, any>>({})
const tasks = ref<any[]>([])
const badges = ref<{ catalogue: any[]; mine: any[] }>({ catalogue: [], mine: [] })
const leaders = ref<PublicUser[]>([])
const loading = ref(true)
const checking = ref(false)

async function load() {
  loading.value = true
  try {
    const [o, t, b, l] = await Promise.allSettled([
      pointsApi.overview(),
      pointsApi.tasks(),
      pointsApi.badges(),
      pointsApi.leaderboard(),
    ])
    if (o.status === 'fulfilled') overview.value = o.value as Record<string, any>
    if (t.status === 'fulfilled') tasks.value = t.value
    if (b.status === 'fulfilled') badges.value = b.value
    if (l.status === 'fulfilled') leaders.value = l.value
  } finally {
    loading.value = false
  }
}

async function checkin() {
  checking.value = true
  try {
    const res = await pointsApi.checkin()
    ui.toast(`签到成功 +${res.reward} 积分（连续 ${res.streak} 天）`, 'success')
    await load()
    if (auth.user) auth.user.points = (auth.user.points || 0) + res.reward
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    checking.value = false
  }
}

async function claim(code: string) {
  try {
    const res = await pointsApi.claim(code)
    ui.toast(`领取成功 +${res.points} 积分`, 'success')
    await load()
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  }
}

onMounted(load)
</script>

<template>
  <div class="page">
    <div v-if="loading" class="card card--pad faint">加载中…</div>
    <template v-else>
      <section class="card hero">
        <div>
          <p class="faint" style="margin: 0; font-size: 12px; letter-spacing: 0.08em; text-transform: uppercase">我的积分</p>
          <div class="hero__num">{{ auth.user?.points ?? overview.points ?? 0 }}</div>
          <p class="muted" style="margin: 0; font-size: 13px">
            Lv.{{ auth.user?.level ?? overview.level ?? 1 }} · 连续签到 {{ overview.streak ?? 0 }} 天
          </p>
        </div>
        <button class="btn btn--primary" :disabled="checking" @click="checkin">
          {{ checking ? '签到中…' : '每日签到' }}
        </button>
      </section>

      <h3 class="sec">任务</h3>
      <div v-if="!tasks.length" class="card card--pad faint">暂无任务</div>
      <ul v-else class="card task-list">
        <li v-for="t in tasks" :key="t.task.code" class="task">
          <div class="grow">
            <strong style="font-size: 14px">{{ t.task.title }}</strong>
            <p class="faint" style="margin: 2px 0 6px; font-size: 12.5px">{{ t.task.description }} · +{{ t.task.reward }} 积分</p>
            <div class="bar"><i :style="{ width: `${Math.min(100, (t.progress / Math.max(1, t.task.target)) * 100)}%` }" /></div>
            <span class="faint" style="font-size: 11.5px">{{ t.progress }} / {{ t.task.target }}</span>
          </div>
          <button class="btn btn--sm" :class="{ 'btn--primary': t.done && !t.claimed }" :disabled="!t.done || t.claimed" @click="claim(t.task.code)">
            {{ t.claimed ? '已领取' : t.done ? '领取' : '未完成' }}
          </button>
        </li>
      </ul>

      <h3 class="sec">徽章</h3>
      <div v-if="!badges.catalogue.length" class="card card--pad faint">暂无徽章</div>
      <div v-else class="grid grid--3">
        <div v-for="b in badges.catalogue" :key="b.code" class="card card--pad badge" :class="{ owned: badges.mine.some((m) => m.code === b.code) }">
          <strong style="font-size: 14px">{{ b.name || b.code }}</strong>
          <p class="faint" style="font-size: 12.5px; margin: 4px 0 0">{{ b.description }}</p>
        </div>
      </div>

      <h3 class="sec">积分榜</h3>
      <EmptyState v-if="!leaders.length" title="还没有排行数据" />
      <ol v-else class="card rank">
        <li v-for="(u, i) in leaders" :key="u.id" class="rank__row">
          <span class="rank__no" :class="{ top: i < 3 }">{{ i + 1 }}</span>
          <UserAvatar :src="u.avatar_url" :name="u.nickname || u.username" :size="30" />
          <router-link :to="`/u/${u.username}`" class="grow">{{ u.nickname || u.username }}</router-link>
          <strong style="font-variant-numeric: tabular-nums">{{ u.points }}</strong>
        </li>
      </ol>
    </template>
  </div>
</template>

<style scoped>
.hero { display: flex; align-items: center; justify-content: space-between; gap: 16px; padding: 22px 24px; }
.hero__num { font-size: 40px; font-weight: 750; letter-spacing: -0.03em; line-height: 1.1; }
.sec { font-size: 13px; text-transform: uppercase; letter-spacing: 0.06em; color: var(--text-faint); margin: 22px 0 10px; }
.task-list { list-style: none; margin: 0; padding: 6px; }
.task { display: flex; align-items: center; gap: 14px; padding: 12px 14px; border-radius: 12px; }
.task:hover { background: var(--bg-soft); }
.bar { height: 6px; border-radius: 6px; background: var(--bg-soft); overflow: hidden; margin-bottom: 4px; }
.bar i { display: block; height: 100%; background: linear-gradient(90deg, var(--accent), var(--accent-2)); }
.badge { opacity: 0.55; }
.badge.owned { opacity: 1; border-color: rgba(110, 231, 183, 0.35); }
.rank { list-style: none; margin: 0; padding: 6px; }
.rank__row { display: flex; align-items: center; gap: 10px; padding: 9px 12px; }
.rank__no { width: 22px; text-align: center; font-size: 13px; color: var(--text-faint); font-variant-numeric: tabular-nums; }
.rank__no.top { color: var(--accent); font-weight: 700; }
</style>
