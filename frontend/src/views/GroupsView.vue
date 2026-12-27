<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import UserAvatar from '@/components/UserAvatar.vue'
import EmptyState from '@/components/EmptyState.vue'
import { chatApi, contentApi, type Conversation, type PublicUser } from '@/api'
import { errorMessage } from '@/api/http'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'
import { fromNow } from '@/utils/time'

/**
 * 群聊页。私信是一对一，这里是多人房间：
 * 列表、建群、拉人、退群。建群后直接跳进私信页对应的会话。
 */
const auth = useAuthStore()
const ui = useUiStore()
const router = useRouter()

const groups = ref<Conversation[]>([])
const loading = ref(true)
const showCreate = ref(false)
const title = ref('')
const keyword = ref('')
const candidates = ref<PublicUser[]>([])
const picked = ref<PublicUser[]>([])
const busy = ref(false)

const canSubmit = computed(() => title.value.trim().length >= 2 && !busy.value)

async function load() {
  loading.value = true
  try {
    const all = await chatApi.conversations()
    groups.value = all.filter((c) => c.type === 'group')
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    loading.value = false
  }
}

let timer: number | null = null
function search(q: string) {
  keyword.value = q
  if (timer) window.clearTimeout(timer)
  if (!q.trim()) {
    candidates.value = []
    return
  }
  timer = window.setTimeout(async () => {
    try {
      const res = await contentApi.search(q.trim(), 'users')
      const list = (res.users as PublicUser[] | undefined) ?? []
      candidates.value = list.filter((u) => !picked.value.some((p) => p.id === u.id))
    } catch {
      candidates.value = []
    }
  }, 220)
}

function pick(u: PublicUser) {
  if (!picked.value.some((p) => p.id === u.id)) picked.value.push(u)
  candidates.value = candidates.value.filter((x) => x.id !== u.id)
  keyword.value = ''
}

async function create() {
  if (!canSubmit.value) return
  busy.value = true
  try {
    const conv = await chatApi.createGroup(title.value.trim(), picked.value.map((u) => u.id))
    ui.toast('群聊已创建', 'success')
    showCreate.value = false
    title.value = ''
    picked.value = []
    await load()
    router.push({ path: '/messages', query: { c: String(conv.id) } })
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    busy.value = false
  }
}

async function leave(g: Conversation) {
  if (!auth.user) return
  if (!window.confirm(`退出「${g.title}」？退群后聊天记录将不再显示。`)) return
  try {
    await chatApi.removeMember(g.id, auth.user.id)
    ui.toast('已退出群聊', 'success')
    await load()
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  }
}

onMounted(load)
</script>

<template>
  <div class="page">
    <header class="row" style="margin-bottom: 14px">
      <h1 class="page__title grow">群聊</h1>
      <button class="btn btn--primary btn--sm" @click="showCreate = true">+ 建群</button>
    </header>

    <div v-if="loading" class="card card--pad faint">加载中…</div>
    <div v-else-if="groups.length" class="col" style="gap: 10px">
      <div v-for="g in groups" :key="g.id" class="card card--pad group">
        <router-link :to="{ path: '/messages', query: { c: String(g.id) } }" class="group__main">
          <UserAvatar :src="g.avatar_url" :name="g.title" :size="44" square />
          <div class="grow">
            <div class="row" style="gap: 8px">
              <strong>{{ g.title }}</strong>
              <span class="faint" style="font-size: 12px">{{ g.member_count ?? 0 }} 人</span>
            </div>
            <p class="faint group__last">{{ g.last_message?.body || '还没有人说话' }}</p>
          </div>
          <span class="faint group__time">{{ fromNow(g.last_message?.created_at) }}</span>
        </router-link>
        <button class="group__leave" title="退群" @click="leave(g)">退出</button>
      </div>
    </div>
    <EmptyState v-else title="还没有加入任何群聊" hint="建一个群，把同好拉进来一起聊">
      <button class="btn btn--primary" @click="showCreate = true">创建群聊</button>
    </EmptyState>

    <el-dialog v-model="showCreate" title="创建群聊" width="460px">
      <label class="field">
        <span>群名称</span>
        <input v-model="title" maxlength="40" placeholder="例如：OpenForum 自托管交流" />
      </label>
      <label class="field">
        <span>邀请成员</span>
        <input :value="keyword" placeholder="搜索用户名或昵称" @input="search(($event.target as HTMLInputElement).value)" />
      </label>
      <div v-if="candidates.length" class="stack">
        <button v-for="u in candidates" :key="u.id" class="stack__row" @click="pick(u)">
          <UserAvatar :src="u.avatar_url" :name="u.nickname || u.username" :size="28" />
          <span class="grow">{{ u.nickname || u.username }}</span>
          <span class="faint">@{{ u.username }}</span>
        </button>
      </div>
      <div v-if="picked.length" class="chips">
        <span v-for="u in picked" :key="u.id" class="chip">
          {{ u.nickname || u.username }}
          <button @click="picked = picked.filter((x) => x.id !== u.id)">×</button>
        </span>
      </div>
      <template #footer>
        <button class="btn btn--sm" @click="showCreate = false">取消</button>
        <button class="btn btn--primary btn--sm" :disabled="!canSubmit" @click="create">{{ busy ? '创建中…' : '创建' }}</button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.group { display: flex; align-items: center; gap: 8px; }
.group__main { display: flex; align-items: center; gap: 12px; flex: 1; min-width: 0; color: inherit; text-decoration: none; }
.group__last { margin: 4px 0 0; font-size: 12.5px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.group__time { font-size: 11.5px; }
.group__leave { border: 0; background: transparent; color: var(--text-soft); font-size: 12px; cursor: pointer; }
.group__leave:hover { color: #e5484d; }
.stack { display: flex; flex-direction: column; margin: 6px 0 10px; max-height: 200px; overflow: auto; }
.stack__row { display: flex; align-items: center; gap: 10px; padding: 7px 8px; border: 0; background: transparent; color: var(--text); border-radius: 8px; cursor: pointer; text-align: left; }
.stack__row:hover { background: var(--bg-soft); }
.chips { display: flex; flex-wrap: wrap; gap: 6px; }
.chip { display: inline-flex; align-items: center; gap: 6px; padding: 4px 8px; border-radius: 999px; background: var(--bg-soft); font-size: 12.5px; }
.chip button { border: 0; background: transparent; color: var(--text-soft); cursor: pointer; }
.field { display: flex; flex-direction: column; gap: 6px; margin-bottom: 12px; font-size: 13px; }
.field input { padding: 9px 11px; border-radius: 10px; border: 1px solid var(--line); background: var(--bg-soft); color: var(--text); }
</style>
