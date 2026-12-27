<script setup lang="ts">
import { onMounted, ref } from 'vue'
import EmptyState from '@/components/EmptyState.vue'
import UserAvatar from '@/components/UserAvatar.vue'
import { channelApi, type Channel, type ChannelRequirements } from '@/api'
import { errorMessage } from '@/api/http'
import { useUiStore } from '@/stores/ui'
import { useAuthStore } from '@/stores/auth'

const ui = useUiStore()
const auth = useAuthStore()

const items = ref<Array<{ channel: Channel; subscribed: boolean }>>([])
const loading = ref(true)
const q = ref('')

const showCreate = ref(false)
const req = ref<ChannelRequirements | null>(null)
const reqLoading = ref(false)
const form = ref({ name: '', slug: '', description: '', visibility: 'public' })
const creating = ref(false)

const pct = () => {
  if (!req.value) return 0
  const need = Math.max(1, req.value.required_followers)
  return Math.min(100, Math.round((req.value.followers / need) * 100))
}
const remain = () => Math.max(0, (req.value?.required_followers || 0) - (req.value?.followers || 0))

/** 打开发起频道弹窗：先问后端门槛，够格才让填表。 */
async function openCreate() {
  if (!auth.isAuthed) return ui.toast('登录后才能创建频道', 'info')
  showCreate.value = true
  if (req.value) return
  reqLoading.value = true
  try {
    req.value = await channelApi.requirements()
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    reqLoading.value = false
  }
}

async function create() {
  if (!form.value.name.trim() || !form.value.slug.trim() || creating.value) return
  creating.value = true
  try {
    const ch = await channelApi.create({ ...form.value, name: form.value.name.trim(), slug: form.value.slug.trim() })
    ui.toast('频道已创建', 'success')
    showCreate.value = false
    form.value = { name: '', slug: '', description: '', visibility: 'public' }
    await load()
    if (ch?.slug) window.location.assign(`/c/${ch.slug}`)
  } catch (e) {
    const msg = errorMessage(e)
    ui.toast(msg, 'error')
    if (msg.includes('粉丝')) {
      req.value = null
      await openCreate()
    }
  } finally {
    creating.value = false
  }
}

async function load() {
  loading.value = true
  try {
    const res = await channelApi.list({ page: 1, page_size: 36, q: q.value.trim() || undefined })
    items.value = res.items
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    loading.value = false
  }
}

async function toggle(item: { channel: Channel; subscribed: boolean }) {
  if (!auth.isAuthed) return ui.toast('登录后可以订阅频道', 'info')
  try {
    if (item.subscribed) {
      await channelApi.unsubscribe(item.channel.id)
      item.subscribed = false
      item.channel.subscriber_count = Math.max(0, (item.channel.subscriber_count || 1) - 1)
    } else {
      await channelApi.subscribe(item.channel.id)
      item.subscribed = true
      item.channel.subscriber_count = (item.channel.subscriber_count || 0) + 1
    }
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  }
}

onMounted(load)
</script>

<template>
  <div class="page">
    <div class="row row--between" style="margin-bottom: 14px; flex-wrap: wrap; gap: 10px">
      <div>
        <h1 style="margin-bottom: 2px">频道</h1>
        <p class="faint" style="margin: 0; font-size: 13px">订阅创作者，只看你想看的内容</p>
      </div>
      <div class="row" style="gap: 8px">
        <button class="btn btn--primary" @click="openCreate">+ 创建频道</button>
      </div>
      <form class="row" @submit.prevent="load">
        <input v-model="q" class="input" placeholder="搜索频道" style="width: 200px" />
        <button class="btn">搜索</button>
      </form>
    </div>

    <el-dialog v-model="showCreate" title="创建频道" width="480px">
      <div v-if="reqLoading" class="faint">正在确认开通条件…</div>
      <template v-else-if="req">
        <div v-if="!req.allowed" class="gate">
          <p class="gate__title">频道需要 {{ req.required_followers.toLocaleString() }} 粉丝才能开通</p>
          <div class="gate__bar"><i :style="{ width: pct() + '%' }" /></div>
          <p class="faint" style="font-size: 12.5px; margin: 6px 0 0">
            你当前 {{ req.followers.toLocaleString() }} 粉丝，还差 {{ remain().toLocaleString() }}。
            {{ req.reason || '多发内容、多互动，粉丝会慢慢涨上来。' }}
          </p>
          <router-link to="/compose" class="btn btn--sm" style="margin-top: 10px">去发内容涨粉</router-link>
        </div>
        <template v-else>
          <p v-if="req.staff" class="faint" style="font-size: 12px; margin-top: 0">你是站内成员，已跳过粉丝门槛。</p>
          <label class="field"><span>频道名</span><input v-model="form.name" maxlength="40" placeholder="例如：自托管观察" /></label>
          <label class="field">
            <span>短链 slug</span>
            <input v-model="form.slug" maxlength="40" placeholder="selfhost-watch" />
          </label>
          <label class="field"><span>简介</span><textarea v-model="form.description" rows="3" maxlength="200" placeholder="一句话说明这个频道讲什么" /></label>
          <label class="field">
            <span>可见性</span>
            <select v-model="form.visibility">
              <option value="public">公开</option>
              <option value="private">私密</option>
              <option value="paid">付费</option>
            </select>
          </label>
        </template>
      </template>
      <template #footer>
        <button class="btn btn--sm" @click="showCreate = false">关闭</button>
        <button v-if="req?.allowed" class="btn btn--primary btn--sm" :disabled="creating" @click="create">
          {{ creating ? '创建中…' : '创建频道' }}
        </button>
      </template>
    </el-dialog>

    <div v-if="loading" class="card card--pad faint">加载中…</div>
    <EmptyState v-else-if="!items.length" title="还没有频道" hint="够 10 万粉丝就可以自己开一个" />
    <div v-else class="grid grid--3">
      <article v-for="item in items" :key="item.channel.id" class="card card--pad ch">
        <router-link :to="`/c/${item.channel.slug}`" class="ch__head">
          <UserAvatar :src="item.channel.avatar_url" :name="item.channel.name" :size="44" square />
          <div class="grow" style="min-width: 0">
            <strong class="ch__name">{{ item.channel.name }}</strong>
            <span class="faint" style="font-size: 12px">{{ item.channel.subscriber_count || 0 }} 订阅</span>
          </div>
        </router-link>
        <p class="ch__desc">{{ item.channel.description || '这个频道还没有简介。' }}</p>
        <div class="row row--between">
          <span v-if="item.channel.visibility === 'paid'" class="pill pill--accent">付费</span>
          <span v-else class="pill">公开</span>
          <button class="btn btn--sm" :class="{ 'btn--primary': !item.subscribed }" @click="toggle(item)">
            {{ item.subscribed ? '已订阅' : '订阅' }}
          </button>
        </div>
      </article>
    </div>
  </div>
</template>

<style scoped>
.gate { padding: 4px 0 2px; }
.gate__title { margin: 0 0 10px; font-size: 14px; }
.gate__bar { height: 8px; border-radius: 999px; background: var(--bg-soft); overflow: hidden; }
.gate__bar i { display: block; height: 100%; background: linear-gradient(90deg, #6ee7b7, #60a5fa); }
.field { display: flex; flex-direction: column; gap: 6px; margin-bottom: 12px; font-size: 13px; }
.field input, .field textarea, .field select { padding: 9px 11px; border-radius: 10px; border: 1px solid var(--line); background: var(--bg-soft); color: var(--text); font: inherit; }

.ch { display: flex; flex-direction: column; gap: 10px; }
.ch__head { display: flex; align-items: center; gap: 10px; }
.ch__name { display: block; font-size: 15px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.ch__desc { font-size: 13px; color: var(--text-soft); margin: 0; display: -webkit-box; -webkit-line-clamp: 2; line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
</style>
