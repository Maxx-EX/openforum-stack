<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import EmptyState from '@/components/EmptyState.vue'
import UserAvatar from '@/components/UserAvatar.vue'
import { errorMessage } from '@/api/http'
import { api } from '@/api/http'
import { formatDate } from '@/utils/time'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'

/**
 * 审核台。和「管理后台」分开：这里只有内容治理相关的东西——
 * 待审内容、举报、认证材料，一屏处理完，不掺用户管理、插件、系统设置。
 * 权限仍是 report.handle / certification.review，普通用户进不来。
 */
type Tab = 'queue' | 'reports' | 'certs'
const auth = useAuthStore()
const ui = useUiStore()

const tab = ref<Tab>('queue')
const loading = ref(true)
const pending = ref<Record<string, any>>({ posts: [], comments: [], counts: {} })
const reports = ref<Array<Record<string, any>>>([])
const certs = ref<Array<Record<string, any>>>([])
const note = ref('')
const hit = ref('')
const busyId = ref('')
const selected = ref<string[]>([])
const cursor = ref(0)
const batching = ref(false)

type Item = { kind: 'post' | 'comment'; id: number }
const queueItems = computed<Item[]>(() => [
  ...(pending.value.posts || []).map((p: any) => ({ kind: 'post' as const, id: p.id })),
  ...(pending.value.comments || []).map((c: any) => ({ kind: 'comment' as const, id: c.id })),
])
const allSelected = computed(() => queueItems.value.length > 0 && selected.value.length === queueItems.value.length)

function keyOf(kind: string, id: number) {
  return `${kind}-${id}`
}
function selectAll() {
  selected.value = allSelected.value ? [] : queueItems.value.map((i) => keyOf(i.kind, i.id))
}
function toggleSelect(kind: string, id: number) {
  const k = keyOf(kind, id)
  selected.value = selected.value.includes(k) ? selected.value.filter((x) => x !== k) : [...selected.value, k]
}
function moveCursor(delta: number) {
  const n = queueItems.value.length
  if (!n) return
  cursor.value = Math.min(n - 1, Math.max(0, cursor.value + delta))
  document.getElementById(`mod-item-${cursor.value}`)?.scrollIntoView({ block: 'center', behavior: 'smooth' })
}
async function batch(approve: boolean) {
  if (!selected.value.length || batching.value) return
  batching.value = true
  const targets = queueItems.value.filter((i) => selected.value.includes(keyOf(i.kind, i.id)))
  let ok = 0
  for (const t of targets) {
    try {
      await api.post(`/admin/moderation/${t.kind}/${t.id}`, { approve, note: note.value.trim() })
      const key = t.kind === 'post' ? 'posts' : 'comments'
      if (t.kind === 'post') pending.value.posts = pending.value.posts.filter((x: any) => x.id !== t.id)
      else pending.value.comments = pending.value.comments.filter((x: any) => x.id !== t.id)
      pending.value.counts[key] = Math.max(0, (pending.value.counts[key] || 1) - 1)
      ok++
    } catch (e) {
      ui.toast(errorMessage(e), 'error')
    }
  }
  selected.value = []
  batching.value = false
  if (ok) ui.toast(approve ? `已通过 ${ok} 条` : `已驳回 ${ok} 条`, 'success')
}
function onKey(e: KeyboardEvent) {
  if (tab.value !== 'queue') return
  const el = e.target as HTMLElement | null
  if (el && (el.tagName === 'INPUT' || el.tagName === 'TEXTAREA')) return
  if (e.key === 'j') { e.preventDefault(); moveCursor(1) }
  else if (e.key === 'k') { e.preventDefault(); moveCursor(-1) }
  else if (e.key === 'x') {
    const it = queueItems.value[cursor.value]
    if (it) { e.preventDefault(); toggleSelect(it.kind, it.id) }
  } else if (e.key === 'a') {
    const it = queueItems.value[cursor.value]
    if (it) { e.preventDefault(); review(it.kind, it.id, true) }
  } else if (e.key === 'r') {
    const it = queueItems.value[cursor.value]
    if (it) { e.preventDefault(); review(it.kind, it.id, false) }
  }
}

const tabs = computed(() =>
  [
    { key: 'queue', label: `待审内容 ${pending.value.counts?.posts ?? 0}/${pending.value.counts?.comments ?? 0}`, perm: 'report.handle' },
    { key: 'reports', label: `举报 ${pending.value.counts?.reports ?? 0}`, perm: 'report.handle' },
    { key: 'certs', label: `认证 ${pending.value.counts?.certifications ?? 0}`, perm: 'certification.review' },
  ].filter((t) => !auth.user?.permissions?.length || auth.user.permissions.includes(t.perm)),
)

async function load() {
  loading.value = true
  selected.value = []
  cursor.value = 0
  try {
    if (tab.value === 'queue') {
      pending.value = await api.get('/admin/moderation', { page: 1, page_size: 30, hit: hit.value.trim() || undefined })
    } else if (tab.value === 'reports') {
      const res: any = await api.get('/admin/reports', { status: 'pending', page: 1, page_size: 30 })
      reports.value = res.items
    } else {
      const res: any = await api.get('/admin/certifications', { status: 'pending', page: 1, page_size: 30 })
      certs.value = res.items
    }
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    loading.value = false
  }
}

async function review(kind: 'post' | 'comment', id: number, approve: boolean) {
  busyId.value = `${kind}-${id}`
  try {
    await api.post(`/admin/moderation/${kind}/${id}`, { approve, note: note.value.trim() })
    const list = kind === 'post' ? pending.value.posts : pending.value.comments
    if (kind === 'post') pending.value.posts = list.filter((x: any) => x.id !== id)
    else pending.value.comments = list.filter((x: any) => x.id !== id)
    const key = kind === 'post' ? 'posts' : 'comments'
    pending.value.counts[key] = Math.max(0, (pending.value.counts[key] || 1) - 1)
    ui.toast(approve ? '已通过' : '已驳回', 'success')
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    busyId.value = ''
  }
}

async function handleReport(id: number, accept: boolean) {
  busyId.value = `report-${id}`
  try {
    await api.post(`/admin/reports/${id}`, {
      accept,
      action: accept ? 'remove' : 'dismiss',
      result: accept ? '内容已隐藏' : '举报不成立',
    })
    reports.value = reports.value.filter((r) => r.id !== id)
    ui.toast('已处理举报', 'success')
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    busyId.value = ''
  }
}

async function reviewCert(id: number, approve: boolean) {
  busyId.value = `cert-${id}`
  try {
    await api.post(`/admin/certifications/${id}`, { approve, note: approve ? '材料齐全' : '材料不足' })
    certs.value = certs.value.filter((c) => c.id !== id)
    ui.toast('已提交审核结果', 'success')
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    busyId.value = ''
  }
}

onMounted(() => {
  load()
  window.addEventListener('keydown', onKey)
})
onUnmounted(() => window.removeEventListener('keydown', onKey))
</script>

<template>
  <div class="page">
    <header class="head">
      <div>
        <h1 style="margin: 0">审核台</h1>
        <p class="faint" style="margin: 4px 0 0; font-size: 13px">只处理内容与资质，其他管理项在管理后台</p>
      </div>
      <router-link v-if="auth.isStaff" to="/admin" class="btn btn--sm">管理后台</router-link>
    </header>

    <div class="seg">
      <button v-for="t in tabs" :key="t.key" :class="{ on: tab === t.key }" @click="tab = t.key as Tab; load()">{{ t.label }}</button>
    </div>

    <div v-if="tab === 'queue'" class="filter">
      <input v-model="hit" class="input" placeholder="按命中词筛选，例如：广告 / 引战 / 加微信" @keydown.enter="load" />
      <button class="btn btn--sm" @click="load">筛选</button>
      <button v-if="hit" class="btn btn--sm btn--ghost" @click="hit = ''; load()">清空</button>
    </div>

    <label class="note">
      <span class="faint">审核备注（通过/驳回都会记进审计日志，可留空）</span>
      <input v-model="note" class="input" maxlength="120" placeholder="例如：引战，删除；或：材料齐全" />
    </label>

    <div v-if="loading" class="card card--pad faint">加载中…</div>

    <template v-else-if="tab === 'queue'">
      <div class="bulk">
        <label class="bulk__all"><input type="checkbox" :checked="allSelected" @change="selectAll" /> 全选（{{ selected.length }}/{{ queueItems.length }}）</label>
        <button class="btn btn--sm btn--primary" :disabled="!selected.length || batching" @click="batch(true)">批量通过</button>
        <button class="btn btn--sm btn--danger" :disabled="!selected.length || batching" @click="batch(false)">批量驳回</button>
        <span class="faint bulk__hint">快捷键：J/K 切换 · A 通过 · R 驳回 · X 勾选</span>
      </div>
      <h3 class="sec">待审帖子</h3>
      <EmptyState v-if="!pending.posts?.length" title="没有待审帖子" />
      <div v-else class="col" style="gap: 10px">
        <article
          v-for="(p, idx) in pending.posts"
          :id="`mod-item-${idx}`"
          :key="p.id"
          class="card card--pad"
          :class="{ on: cursor === idx }"
          @click="cursor = idx"
        >
          <div class="row row--between" style="gap: 8px; flex-wrap: wrap">
            <span class="row" style="gap: 8px">
              <input type="checkbox" :checked="selected.includes(keyOf('post', p.id))" @click.stop="toggleSelect('post', p.id)" />
              <strong>{{ p.title }}</strong>
            </span>
            <span class="faint" style="font-size: 12px">#{{ p.id }} · 作者 {{ p.author_id }} · {{ formatDate(p.created_at) }}</span>
          </div>
          <p class="muted" style="font-size: 13.5px; margin: 8px 0">{{ p.summary || p.content_text || '（无正文）' }}</p>
          <div v-if="p.hits?.length" class="hits">
            <span v-for="w in p.hits" :key="w" class="hit">命中：{{ w }}</span>
          </div>
          <div class="row">
            <button class="btn btn--sm btn--primary" :disabled="busyId === `post-${p.id}`" @click="review('post', p.id, true)">通过</button>
            <button class="btn btn--sm btn--danger" :disabled="busyId === `post-${p.id}`" @click="review('post', p.id, false)">驳回</button>
            <router-link :to="`/p/${p.id}`" class="btn btn--sm btn--ghost" target="_blank">预览</router-link>
          </div>
        </article>
      </div>

      <h3 class="sec">待审评论</h3>
      <EmptyState v-if="!pending.comments?.length" title="没有待审评论" />
      <div v-else class="col" style="gap: 8px">
        <article
          v-for="(c, cidx) in pending.comments"
          :id="`mod-item-${(pending.posts?.length || 0) + cidx}`"
          :key="c.id"
          class="card card--pad"
          :class="{ on: cursor === (pending.posts?.length || 0) + cidx }"
          @click="cursor = (pending.posts?.length || 0) + cidx"
        >
          <div class="row" style="gap: 8px; margin-bottom: 6px">
            <input type="checkbox" :checked="selected.includes(keyOf('comment', c.id))" @click.stop="toggleSelect('comment', c.id)" />
            <p class="faint" style="font-size: 12px; margin: 0">#{{ c.id }} · 帖子 {{ c.post_id }} · 作者 {{ c.author_id }}</p>
          </div>
          <p style="margin: 0 0 8px; font-size: 13.5px">{{ c.body || c.content }}</p>
          <div v-if="c.hits?.length" class="hits">
            <span v-for="w in c.hits" :key="w" class="hit">命中：{{ w }}</span>
          </div>
          <div class="row">
            <button class="btn btn--sm btn--primary" :disabled="busyId === `comment-${c.id}`" @click="review('comment', c.id, true)">通过</button>
            <button class="btn btn--sm btn--danger" :disabled="busyId === `comment-${c.id}`" @click="review('comment', c.id, false)">驳回</button>
          </div>
        </article>
      </div>
    </template>

    <template v-else-if="tab === 'reports'">
      <EmptyState v-if="!reports.length" title="没有待处理举报" />
      <div v-else class="col" style="gap: 10px">
        <article v-for="r in reports" :key="r.id" class="card card--pad">
          <div class="row row--between">
            <strong>{{ r.reason || r.category || '违规举报' }}</strong>
            <span class="faint" style="font-size: 12px">{{ r.target_type }} #{{ r.target_id }} · {{ formatDate(r.created_at) }}</span>
          </div>
          <p class="muted" style="font-size: 13.5px; margin: 8px 0">{{ r.detail || '（举报人未填详情）' }}</p>
          <div class="row">
            <router-link v-if="r.target_type === 'post'" :to="`/p/${r.target_id}`" target="_blank" class="btn btn--sm btn--ghost">查看原帖</router-link>
            <button class="btn btn--sm btn--danger" :disabled="busyId === `report-${r.id}`" @click="handleReport(r.id, true)">成立并隐藏内容</button>
            <button class="btn btn--sm" :disabled="busyId === `report-${r.id}`" @click="handleReport(r.id, false)">不成立</button>
          </div>
        </article>
      </div>
    </template>

    <template v-else>
      <EmptyState v-if="!certs.length" title="没有待审认证" />
      <div v-else class="col" style="gap: 10px">
        <article v-for="c in certs" :key="c.id" class="card card--pad">
          <div class="row" style="gap: 10px">
            <UserAvatar :src="c.avatar_url" :name="c.username" :size="36" />
            <div class="grow">
              <strong>{{ c.username }}</strong>
              <p class="faint" style="font-size: 12.5px; margin: 2px 0 0">
                {{ c.type_name || c.type_code }} · {{ formatDate(c.created_at) }}
              </p>
            </div>
          </div>
          <p class="muted" style="font-size: 13px; margin: 8px 0">{{ c.detail || c.real_name || '（未填材料说明）' }}</p>
          <div class="row">
            <button class="btn btn--sm btn--primary" :disabled="busyId === `cert-${c.id}`" @click="reviewCert(c.id, true)">通过</button>
            <button class="btn btn--sm btn--danger" :disabled="busyId === `cert-${c.id}`" @click="reviewCert(c.id, false)">驳回</button>
          </div>
        </article>
      </div>
    </template>
  </div>
</template>

<style scoped>
.head { display: flex; align-items: flex-start; justify-content: space-between; gap: 12px; }
.seg { display: inline-flex; padding: 3px; border-radius: 999px; background: var(--bg-soft); margin: 14px 0; }
.seg button { border: 0; background: transparent; color: var(--text-soft); padding: 6px 14px; border-radius: 999px; font-size: 13px; cursor: pointer; }
.seg button.on { background: var(--bg-elev); color: var(--text); }
.bulk { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; margin-bottom: 12px; }
.bulk__all { display: inline-flex; align-items: center; gap: 6px; font-size: 12.5px; color: var(--text-soft); }
.bulk__hint { font-size: 11.5px; margin-left: auto; }
.card.on { outline: 1px solid color-mix(in srgb, var(--accent) 55%, transparent); }
.filter { display: flex; gap: 8px; margin-bottom: 12px; }
.filter .input { max-width: 320px; }
.hits { display: flex; flex-wrap: wrap; gap: 6px; margin: 0 0 8px; }
.hit { font-size: 11.5px; padding: 2px 7px; border-radius: 999px; color: #f0a020; border: 1px solid color-mix(in srgb, #f0a020 40%, transparent); }
.note { display: flex; flex-direction: column; gap: 6px; margin-bottom: 14px; font-size: 12.5px; }
.sec { margin: 18px 0 10px; font-size: 14px; }
</style>
