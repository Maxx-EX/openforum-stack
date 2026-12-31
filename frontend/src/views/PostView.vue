<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ChatDotRound, Pointer, Share, Star, View } from '@element-plus/icons-vue'
import UserAvatar from '@/components/UserAvatar.vue'
import CommentThread from '@/components/CommentThread.vue'
import EmptyState from '@/components/EmptyState.vue'
import { contentApi, marketplaceApi, userApi, type Post } from '@/api'
import { errorMessage } from '@/api/http'
import { compactNumber, formatDate } from '@/utils/time'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'

const route = useRoute()
const router = useRouter()
const auth = useAuthStore()
const ui = useUiStore()

const post = ref<Post | null>(null)
const loading = ref(true)
const notFound = ref(false)
const followBusy = ref(false)
const buying = ref(false)
const following = ref(false)
const related = ref<Post[]>([])

const authorName = computed(() => post.value?.author_name || `用户 #${post.value?.author_id}`)
const authorHref = computed(() => `/u/${post.value?.author_name || post.value?.author_id}`)
const tags = computed(() => post.value?.tag_list || [])

async function unlock() {
  const pw = post.value?.paywall
  if (!pw) return
  if (!auth.isAuthed) {
    router.push({ name: 'login', query: { next: route.fullPath } })
    return
  }
  buying.value = true
  try {
    const order = await marketplaceApi.purchase(pw.listing_id)
    if (order.status === 'paid') {
      ui.toast('已解锁全文', 'success')
      await load()
      return
    }
    const res = await marketplaceApi.pay(order.order_no, 'manual')
    if (res.checkout_url) {
      window.location.href = res.checkout_url as string
      return
    }
    ui.toast(`订单 ${order.order_no} 已创建，管理员确认后解锁`, 'info')
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    buying.value = false
  }
}

async function load() {
  loading.value = true
  notFound.value = false
  try {
    const res = await contentApi.post(route.params.id as string)
    post.value = res
    contentApi.related(res.id).then((r) => (related.value = r.items || [])).catch(() => undefined)
    if (auth.isAuthed && res.author_id && res.author_id !== auth.user?.id) {
      try {
        const prof = await userApi.profile(res.author_id)
        following.value = Boolean((prof as any).is_following)
      } catch {
        /* non-critical */
      }
    }
  } catch (e) {
    notFound.value = true
    ui.toast(errorMessage(e), 'error')
  } finally {
    loading.value = false
  }
}

async function toggleLike() {
  if (!auth.isAuthed || !post.value) return router.push({ name: 'login', query: { next: route.fullPath } })
  try {
    const res = await contentApi.likePost(post.value.id)
    post.value.liked = res.liked
    post.value.like_count = res.like_count
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  }
}

async function toggleFollow() {
  if (!auth.isAuthed || !post.value) return router.push({ name: 'login' })
  followBusy.value = true
  try {
    if (following.value) {
      await userApi.unfollow(post.value.author_id)
      following.value = false
    } else {
      await userApi.follow(post.value.author_id)
      following.value = true
    }
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    followBusy.value = false
  }
}

async function share() {
  const url = location.href
  try {
    if (navigator.share) await navigator.share({ title: post.value?.title, url })
    else {
      await navigator.clipboard.writeText(url)
      ui.toast('链接已复制', 'success')
    }
  } catch {
    /* user cancelled */
  }
}

watch(() => route.params.id, load)
onMounted(load)
</script>

<template>
  <div class="page">
    <div v-if="loading" class="card card--pad faint">加载中…</div>
    <EmptyState v-else-if="notFound" title="帖子不存在或已删除">
      <router-link to="/" class="btn" style="margin-top: 10px">回到首页</router-link>
    </EmptyState>
    <template v-else-if="post">
      <article class="card article">
        <header class="article__head">
          <router-link :to="authorHref" class="row" style="gap: 10px">
            <UserAvatar :src="post.author_avatar" :name="authorName" :size="42" />
            <span class="col" style="gap: 0">
              <strong style="font-size: 14.5px">{{ authorName }}</strong>
              <span class="faint" style="font-size: 12px">
                {{ formatDate(post.published_at || post.created_at) }} · {{ compactNumber(post.view_count || 0) }} 次浏览
              </span>
            </span>
          </router-link>
          <button
            v-if="auth.isAuthed && post.author_id !== auth.user?.id"
            class="btn btn--sm"
            :class="{ 'btn--primary': !following }"
            :disabled="followBusy"
            @click="toggleFollow"
          >
            {{ following ? '已关注' : '关注' }}
          </button>
        </header>

        <h1 class="article__title">{{ post.title }}</h1>
        <div v-if="post.collections?.length" class="row wrap" style="gap: 6px; margin-bottom: 8px">
          <router-link
            v-for="c in post.collections"
            :key="c.id"
            :to="`/collections/${c.slug}`"
            class="pill pill--accent"
          >
            收录于《{{ c.title }}》第 {{ c.position }} 篇
          </router-link>
        </div>
        <div class="row wrap" style="gap: 6px">
          <span v-if="post.category_name" class="pill">{{ post.category_name }}</span>
          <router-link v-for="t in tags" :key="t" :to="`/tag/${encodeURIComponent(t)}`" class="pill"># {{ t }}</router-link>
        </div>

        <div v-if="post.locked && post.paywall" class="paywall">
          <p class="paywall__tag">付费内容</p>
          <h3 class="paywall__title">{{ post.paywall.title }}</h3>
          <p class="muted paywall__hint">
            作者 {{ post.paywall.seller_name || '创作者' }} 将这篇文章设为付费阅读，购买后可永久查看全文。
          </p>
          <div class="paywall__row">
            <strong class="paywall__price">
              {{ post.paywall.price_cents === 0 ? '免费' : `¥${(post.paywall.price_cents / 100).toFixed(2)}` }}
            </strong>
            <button class="btn btn--primary" :disabled="buying" @click="unlock">
              {{ buying ? '处理中…' : post.paywall.price_cents === 0 ? '免费领取并阅读' : '购买解锁全文' }}
            </button>
            <router-link :to="`/market?q=${encodeURIComponent(post.paywall.title)}`" class="btn btn--ghost">更多作品</router-link>
          </div>
        </div>
        <div v-else class="prose article__body" v-html="post.content_html" />

        <footer class="article__foot">
          <button class="btn" :class="{ 'btn--primary': post.liked }" @click="toggleLike">
            <el-icon><Pointer /></el-icon> {{ post.liked ? '已赞' : '点赞' }} {{ compactNumber(post.like_count || 0) }}
          </button>
          <span class="pill"><el-icon><ChatDotRound /></el-icon>{{ compactNumber(post.comment_count || 0) }}</span>
          <span class="pill"><el-icon><View /></el-icon>{{ compactNumber(post.view_count || 0) }}</span>
          <button class="btn btn--ghost" @click="share"><el-icon><Share /></el-icon>分享</button>
          <router-link v-if="post.can_edit" :to="{ name: 'compose', query: { edit: post.id } }" class="btn btn--ghost" style="margin-left: auto">
            编辑
          </router-link>
        </footer>
      </article>

      <CommentThread :post-id="post.id" :locked="post.allow_comment === false" />

      <section v-if="related.length" class="related">
        <h2 class="related__title">接着读</h2>
        <div class="related__grid">
          <router-link v-for="r in related" :key="r.id" :to="`/p/${r.public_id || r.id}`" class="card card--pad related__card">
            <strong>{{ r.title }}</strong>
            <p class="faint related__sum">{{ (r.summary || '').slice(0, 80) }}</p>
            <span class="faint related__meta">{{ r.author_name || '' }} · {{ compactNumber(r.like_count || 0) }} 赞</span>
          </router-link>
        </div>
      </section>
    </template>
  </div>
</template>

<style scoped>
.article { padding: 22px 26px; }
.article__head { display: flex; align-items: center; justify-content: space-between; gap: 12px; }
.article__title { font-size: 27px; margin: 18px 0 10px; letter-spacing: -0.02em; }
.article__body { margin-top: 20px; font-size: 15.5px; line-height: 1.78; }
.paywall {
  margin-top: 20px; padding: 26px 24px; border-radius: var(--radius); border: 1px solid rgba(110, 231, 183, 0.28);
  background: linear-gradient(160deg, rgba(110, 231, 183, 0.1), rgba(110, 231, 183, 0.02));
  display: flex; flex-direction: column; gap: 8px;
}
.paywall__tag { margin: 0; font-size: 11px; letter-spacing: 0.16em; color: var(--accent); text-transform: uppercase; }
.paywall__title { margin: 0; font-size: 19px; }
.paywall__hint { margin: 0; font-size: 13.5px; line-height: 1.7; }
.paywall__row { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; margin-top: 8px; }
.paywall__price { font-size: 24px; color: var(--accent); letter-spacing: -0.02em; }
.related { margin-top: 26px; }
.related__title { font-size: 15px; margin: 0 0 10px; color: var(--text-faint); letter-spacing: 0.06em; text-transform: uppercase; }
.related__grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(200px, 1fr)); gap: 10px; }
.related__card { display: flex; flex-direction: column; gap: 4px; text-decoration: none; color: var(--text); transition: border-color 0.15s ease; }
.related__card:hover { border-color: var(--line-strong); }
.related__sum { margin: 0; font-size: 12.5px; }
.related__meta { font-size: 11.5px; }
.article__foot { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; margin-top: 24px; padding-top: 16px; border-top: 1px solid var(--line); }
@media (max-width: 640px) {
  .article { padding: 18px 16px; }
  .article__title { font-size: 22px; }
}
</style>
