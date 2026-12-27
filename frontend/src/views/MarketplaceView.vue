<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessageBox } from 'element-plus'
import EmptyState from '@/components/EmptyState.vue'
import UserAvatar from '@/components/UserAvatar.vue'
import { contentApi, marketplaceApi, type Entitlement, type Listing, type Post } from '@/api'
import { errorMessage } from '@/api/http'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'
import { formatDate } from '@/utils/time'

const route = useRoute()
const router = useRouter()
const auth = useAuthStore()
const ui = useUiStore()

const tab = ref<'browse' | 'mine' | 'sales'>(auth.isAuthed ? 'browse' : 'browse')
const kind = ref('')
const sort = ref('new')
const q = ref(String(route.query.q || ''))
const items = ref<Listing[]>([])
const entitlements = ref<Entitlement[]>([])
const stats = ref<Record<string, number>>({})
const loading = ref(true)
const busy = ref(0)
const page = ref(1)
const hasMore = ref(false)

const publishOpen = ref(false)
const publishing = ref(false)
const myPosts = ref<Post[]>([])
const form = reactive({ kind: 'post', target_id: 0, price: 0, title: '', summary: '', cover_url: '' })

const priceText = (cents: number) => (cents === 0 ? '免费' : `¥${(cents / 100).toFixed(2)}`)

async function load() {
  loading.value = true
  page.value = 1
  try {
    if (tab.value === 'sales') {
      const [s, l] = await Promise.all([marketplaceApi.stats(), marketplaceApi.listings({ seller_id: auth.user?.id, sort: 'new' })])
      stats.value = s as unknown as Record<string, number>
      items.value = l.items
      hasMore.value = l.page?.has_more ?? false
    } else if (tab.value === 'mine') {
      const e = await marketplaceApi.entitlements()
      entitlements.value = e.items
    } else {
      const res = await marketplaceApi.listings({ kind: kind.value, sort: sort.value, q: q.value, page: 1 })
      items.value = res.items
      hasMore.value = res.page?.has_more ?? false
    }
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    loading.value = false
  }
}

async function loadMore() {
  page.value += 1
  const res = await marketplaceApi.listings({ kind: kind.value, sort: sort.value, q: q.value, page: page.value })
  items.value = [...items.value, ...res.items]
  hasMore.value = res.page?.has_more ?? false
}

async function buy(l: Listing) {
  if (!auth.isAuthed) {
    router.push({ name: 'login', query: { next: route.fullPath } })
    return
  }
  busy.value = l.id
  try {
    const order = await marketplaceApi.purchase(l.id)
    if (order.status === 'paid') {
      ui.toast('已获得访问权限', 'success')
      await load()
      return
    }
    const res = await marketplaceApi.pay(order.order_no, 'manual')
    if (res.checkout_url) {
      window.location.href = res.checkout_url as string
      return
    }
    await ElMessageBox.alert(
      `订单 ${order.order_no} 已创建，金额 ${priceText(order.amount_cents ?? l.price_cents)}。请联系管理员确认转账后即可解锁。`,
      '待支付',
      { confirmButtonText: '知道了' },
    )
    await load()
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    busy.value = 0
  }
}

async function archive(l: Listing) {
  try {
    await ElMessageBox.confirm(`下架「${l.title}」？已购买的读者仍可访问。`, '下架', { type: 'warning' })
  } catch {
    return
  }
  try {
    await marketplaceApi.archive(l.id)
    ui.toast('已下架', 'success')
    await load()
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  }
}

async function openPublish() {
  publishOpen.value = true
  if (myPosts.value.length) return
  try {
    const res = await contentApi.posts({ author_id: auth.user?.id, page_size: 50 })
    myPosts.value = res.items
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  }
}

watch([tab, kind, sort], () => {
  if (tab.value !== 'mine') load()
})
watch(tab, (v) => {
  if (v === 'mine') load()
})

function submitPublish() {
  if (!form.target_id) {
    ui.toast('请选择要售卖的内容', 'error')
    return
  }
  publishing.value = true
  marketplaceApi
    .create({
      kind: form.kind,
      target_id: form.target_id,
      price_cents: Math.round(Number(form.price) * 100),
      title: form.title,
      summary: form.summary,
      cover_url: form.cover_url,
    })
    .then(() => {
      ui.toast('已上架', 'success')
      publishOpen.value = false
      form.title = ''
      form.summary = ''
      form.price = 0
      tab.value = 'sales'
      load()
    })
    .catch((e) => ui.toast(errorMessage(e), 'error'))
    .finally(() => (publishing.value = false))
}

const emptyText = computed(() =>
  tab.value === 'mine' ? '还没有购买任何内容' : tab.value === 'sales' ? '你还没有上架任何内容' : '市场还没有内容',
)

onMounted(load)
</script>

<template>
  <div class="page">
    <section class="card mk-hero">
      <div class="grow">
        <p class="faint mk-kicker">MARKETPLACE</p>
        <h1 class="mk-title">内容市场</h1>
        <p class="muted mk-sub">创作者把深度文章或频道设为付费，读者一次购买永久解锁。</p>
      </div>
      <button v-if="auth.isAuthed" class="btn btn--primary" @click="openPublish">上架内容</button>
    </section>

    <div class="mk-bar">
      <div class="mk-tabs">
        <button class="chip" :class="{ 'is-on': tab === 'browse' }" @click="tab = 'browse'">逛市场</button>
        <button v-if="auth.isAuthed" class="chip" :class="{ 'is-on': tab === 'mine' }" @click="tab = 'mine'">我买到的</button>
        <button v-if="auth.isAuthed" class="chip" :class="{ 'is-on': tab === 'sales' }" @click="tab = 'sales'">我的收益</button>
      </div>
      <template v-if="tab === 'browse'">
        <select v-model="kind" class="input mk-select">
          <option value="">全部类型</option>
          <option value="post">文章</option>
          <option value="channel">频道</option>
        </select>
        <select v-model="sort" class="input mk-select">
          <option value="new">最新</option>
          <option value="hot">最热</option>
          <option value="price_asc">价格从低到高</option>
          <option value="price_desc">价格从高到低</option>
        </select>
        <input v-model="q" class="input mk-search" placeholder="搜索标题…" @keyup.enter="load" />
      </template>
    </div>

    <div v-if="loading" class="card card--pad faint">加载中…</div>

    <template v-else-if="tab === 'browse'">
      <EmptyState v-if="!items.length" :title="emptyText" />
      <div v-else class="mk-grid">
        <article v-for="l in items" :key="l.id" class="card mk-card">
          <router-link :to="l.target_url || `/market/${l.id}`" class="mk-card__cover">
            <img v-if="l.cover_url" :src="l.cover_url" :alt="l.title" loading="lazy" />
            <span v-else class="mk-card__ph">{{ l.kind === 'channel' ? '频道' : '文章' }}</span>
          </router-link>
          <div class="mk-card__body">
            <router-link :to="l.target_url || `/market/${l.id}`" class="mk-card__title">{{ l.title }}</router-link>
            <p class="faint mk-card__sum">{{ l.summary || l.target_title }}</p>
            <div class="mk-card__foot">
              <router-link :to="`/u/${l.seller_id}`" class="row" style="gap: 6px">
                <UserAvatar :src="l.seller_avatar" :name="l.seller_name || '作者'" :size="22" />
                <span class="faint" style="font-size: 12px">{{ l.seller_name || '作者' }}</span>
              </router-link>
              <strong class="mk-price">{{ priceText(l.price_cents) }}</strong>
            </div>
            <div class="mk-card__actions">
              <span v-if="l.is_seller" class="pill">我的作品</span>
              <template v-else-if="l.owned">
                <router-link :to="l.target_url || `/market/${l.id}`" class="btn btn--sm btn--primary">已购买 · 去阅读</router-link>
              </template>
              <button v-else class="btn btn--sm btn--primary" :disabled="busy === l.id" @click="buy(l)">
                {{ busy === l.id ? '处理中…' : l.price_cents === 0 ? '免费领取' : '购买' }}
              </button>
            </div>
          </div>
        </article>
      </div>
      <div v-if="hasMore" class="row" style="justify-content: center; margin-top: 14px">
        <button class="btn" @click="loadMore">加载更多</button>
      </div>
    </template>

    <template v-else-if="tab === 'mine'">
      <EmptyState v-if="!entitlements.length" :title="emptyText" />
      <ul v-else class="card mk-list">
        <li v-for="e in entitlements" :key="e.id" class="mk-row">
          <div class="grow">
            <strong style="font-size: 14px">{{ e.listing?.title || e.kind + ' #' + e.target_id }}</strong>
            <p class="faint" style="margin: 2px 0 0; font-size: 12px">
              {{ e.kind === 'channel' ? '频道' : '文章' }} · 获得于 {{ formatDate(e.granted_at) }}
            </p>
          </div>
          <router-link :to="e.listing?.target_url || `/p/${e.target_id}`" class="btn btn--sm">去阅读</router-link>
        </li>
      </ul>
    </template>

    <template v-else>
      <section class="card mk-stats">
        <div><span class="faint">上架</span><strong>{{ stats.listings ?? 0 }}</strong></div>
        <div><span class="faint">在售</span><strong>{{ stats.active ?? 0 }}</strong></div>
        <div><span class="faint">售出</span><strong>{{ stats.sales ?? 0 }}</strong></div>
        <div><span class="faint">收入</span><strong>{{ priceText(stats.revenue_cents ?? 0) }}</strong></div>
      </section>
      <EmptyState v-if="!items.length" :title="emptyText" />
      <ul v-else class="card mk-list">
        <li v-for="l in items" :key="l.id" class="mk-row">
          <div class="grow">
            <strong style="font-size: 14px">{{ l.title }}</strong>
            <p class="faint" style="margin: 2px 0 0; font-size: 12px">
              {{ l.status === 'active' ? '在售' : l.status === 'draft' ? '草稿' : '已下架' }} · {{ priceText(l.price_cents) }} · 售出
              {{ l.sales }} 份
            </p>
          </div>
          <router-link v-if="l.target_url" :to="l.target_url" class="btn btn--sm btn--ghost">查看</router-link>
          <button v-if="l.status !== 'archived'" class="btn btn--sm btn--ghost" @click="archive(l)">下架</button>
        </li>
      </ul>
    </template>

    <el-dialog v-model="publishOpen" title="上架内容" width="520px">
      <div class="col" style="gap: 12px">
        <label class="col" style="gap: 6px">
          <span class="faint" style="font-size: 12px">选择文章</span>
          <select v-model.number="form.target_id" class="input">
            <option :value="0" disabled>选择一篇你发布的文章</option>
            <option v-for="p in myPosts" :key="p.id" :value="p.id">{{ p.title }}</option>
          </select>
        </label>
        <label class="col" style="gap: 6px">
          <span class="faint" style="font-size: 12px">售价（元，0 表示免费）</span>
          <input v-model.number="form.price" type="number" min="0" step="0.01" class="input" />
        </label>
        <label class="col" style="gap: 6px">
          <span class="faint" style="font-size: 12px">卖点标题（留空则用文章标题）</span>
          <input v-model="form.title" class="input" placeholder="例如：万字长文：从零设计一个论坛" />
        </label>
        <label class="col" style="gap: 6px">
          <span class="faint" style="font-size: 12px">简介</span>
          <textarea v-model="form.summary" class="input" rows="3" placeholder="读者能获得什么" />
        </label>
      </div>
      <template #footer>
        <button class="btn" @click="publishOpen = false">取消</button>
        <button class="btn btn--primary" :disabled="publishing" @click="submitPublish">
          {{ publishing ? '提交中…' : '上架' }}
        </button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.mk-hero { display: flex; align-items: center; gap: 18px; padding: 24px 26px; }
.mk-kicker { margin: 0; font-size: 11px; letter-spacing: 0.16em; }
.mk-title { font-size: 26px; margin: 6px 0 4px; letter-spacing: -0.02em; }
.mk-sub { margin: 0; font-size: 13.5px; }
.mk-bar { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; margin: 16px 0; }
.mk-tabs { display: flex; gap: 6px; }
.chip { padding: 7px 14px; border-radius: 999px; border: 1px solid var(--line); background: transparent; color: var(--text-dim); font-size: 13px; cursor: pointer; }
.chip.is-on { background: rgba(110, 231, 183, 0.12); border-color: rgba(110, 231, 183, 0.4); color: var(--accent); }
.mk-select { width: 132px; }
.mk-search { flex: 1; min-width: 160px; }
.mk-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(250px, 1fr)); gap: 14px; }
.mk-card { overflow: hidden; display: flex; flex-direction: column; }
.mk-card__cover { display: block; aspect-ratio: 16 / 9; background: var(--bg-soft); display: grid; place-items: center; }
.mk-card__cover img { width: 100%; height: 100%; object-fit: cover; }
.mk-card__ph { color: var(--text-dim); font-size: 13px; letter-spacing: 0.1em; }
.mk-card__body { padding: 14px 16px 16px; display: flex; flex-direction: column; gap: 8px; flex: 1; }
.mk-card__title { font-size: 15px; font-weight: 600; color: var(--text); text-decoration: none; line-height: 1.4; }
.mk-card__title:hover { color: var(--accent); }
.mk-card__sum { margin: 0; font-size: 12.5px; display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
.mk-card__foot { display: flex; align-items: center; justify-content: space-between; margin-top: auto; }
.mk-price { color: var(--accent); font-size: 14.5px; }
.mk-card__actions { display: flex; align-items: center; gap: 8px; }
.mk-list { list-style: none; padding: 6px 0; margin: 0; }
.mk-row { display: flex; align-items: center; gap: 10px; padding: 13px 18px; border-bottom: 1px solid var(--line); }
.mk-row:last-child { border-bottom: 0; }
.mk-stats { display: grid; grid-template-columns: repeat(4, 1fr); gap: 12px; padding: 20px 22px; margin-bottom: 14px; }
.mk-stats div { display: flex; flex-direction: column; gap: 4px; font-size: 12px; }
.mk-stats strong { font-size: 20px; color: var(--text); letter-spacing: -0.01em; }
@media (max-width: 640px) {
  .mk-hero { padding: 18px 16px; flex-direction: column; align-items: flex-start; }
  .mk-stats { grid-template-columns: repeat(2, 1fr); }
}
</style>
