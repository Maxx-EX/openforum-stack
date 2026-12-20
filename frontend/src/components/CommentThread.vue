<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import UserAvatar from './UserAvatar.vue'
import EmptyState from './EmptyState.vue'
import { contentApi, type Comment } from '@/api'
import { errorMessage } from '@/api/http'
import { fromNow } from '@/utils/time'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'

const props = defineProps<{ postId: number; locked?: boolean }>()
const router = useRouter()
const auth = useAuthStore()
const ui = useUiStore()

const items = ref<Comment[]>([])
const loading = ref(true)
const sending = ref(false)
const draft = ref('')
const sort = ref<'hot' | 'new'>('hot')
const replyTo = ref<Comment | null>(null)
const replyDraft = ref('')

async function load() {
  loading.value = true
  try {
    const res = await contentApi.comments(props.postId, { sort: sort.value, page: 1, page_size: 40 })
    items.value = res.items
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    loading.value = false
  }
}

async function submit() {
  const text = draft.value.trim()
  if (!text) return
  if (!auth.isAuthed) return router.push({ name: 'login', query: { next: router.currentRoute.value.fullPath } })
  sending.value = true
  try {
    const created = await contentApi.comment(props.postId, text)
    if (created.status === 'pending') ui.toast('评论已提交，等待审核', 'info')
    else items.value.unshift(created)
    draft.value = ''
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    sending.value = false
  }
}

async function submitReply(parent: Comment) {
  const text = replyDraft.value.trim()
  if (!text) return
  sending.value = true
  try {
    const created = await contentApi.comment(props.postId, text, parent.id)
    if (parent.replies) parent.replies.push(created)
    else parent.replies = [created]
    replyDraft.value = ''
    replyTo.value = null
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    sending.value = false
  }
}

async function toggleLike(c: Comment) {
  if (!auth.isAuthed) return router.push({ name: 'login' })
  const res = await contentApi.likeComment(c.id).catch((e) => ui.toast(errorMessage(e), 'error'))
  if (res) {
    c.liked = res.liked
    c.like_count = res.like_count
  }
}

async function remove(c: Comment, parent?: Comment) {
  try {
    await contentApi.deleteComment(c.id)
    if (parent?.replies) parent.replies = parent.replies.filter((r) => r.id !== c.id)
    else items.value = items.value.filter((i) => i.id !== c.id)
    ui.toast('已删除', 'success')
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  }
}

const canComment = computed(() => !props.locked)

onMounted(load)
defineExpose({ reload: load })
</script>

<template>
  <section id="comments" class="comments card card--pad">
    <header class="row row--between">
      <h3 style="margin: 0">评论</h3>
      <div class="seg">
        <button :class="{ on: sort === 'hot' }" @click="sort = 'hot'; load()">热门</button>
        <button :class="{ on: sort === 'new' }" @click="sort = 'new'; load()">最新</button>
      </div>
    </header>

    <div v-if="canComment" class="composer">
      <textarea v-model="draft" class="textarea" rows="3" placeholder="友善发言，理性讨论…" @keydown.ctrl.enter="submit" />
      <div class="row row--between">
        <span class="faint" style="font-size: 12px">Ctrl / ⌘ + Enter 发送</span>
        <button class="btn btn--primary" :disabled="sending || !draft.trim()" @click="submit">
          {{ sending ? '发送中…' : '发表评论' }}
        </button>
      </div>
    </div>

    <div v-if="loading" class="faint" style="padding: 20px 0">加载中…</div>
    <EmptyState v-else-if="!items.length" title="还没有评论" hint="来做第一个说话的人" />

    <ul v-else class="list">
      <li v-for="c in items" :key="c.id" class="comment">
        <UserAvatar :src="c.author_avatar" :name="c.author_name" :size="36" />
        <div class="grow">
          <div class="row" style="gap: 8px">
            <strong style="font-size: 13.5px">{{ c.author_name || `用户 #${c.author_id}` }}</strong>
            <span class="faint" style="font-size: 12px">{{ fromNow(c.created_at) }}</span>
            <span v-if="c.pinned" class="pill pill--accent">置顶</span>
          </div>
          <p class="comment__body">{{ c.content }}</p>
          <div class="row" style="gap: 4px">
            <button class="mini" :class="{ on: c.liked }" @click="toggleLike(c)">赞 {{ c.like_count || '' }}</button>
            <button v-if="auth.isAuthed" class="mini" @click="replyTo = replyTo?.id === c.id ? null : c">回复</button>
            <button v-if="c.can_delete" class="mini mini--danger" @click="remove(c)">删除</button>
          </div>

          <div v-if="replyTo?.id === c.id" class="row" style="margin-top: 8px">
            <input v-model="replyDraft" class="input" placeholder="回复这条评论…" @keydown.enter="submitReply(c)" />
            <button class="btn btn--primary" :disabled="sending" @click="submitReply(c)">发送</button>
          </div>

          <ul v-if="c.replies?.length" class="replies">
            <li v-for="r in c.replies" :key="r.id" class="comment comment--reply">
              <UserAvatar :src="r.author_avatar" :name="r.author_name" :size="28" />
              <div class="grow">
                <div class="row" style="gap: 8px">
                  <strong style="font-size: 13px">{{ r.author_name }}</strong>
                  <span class="faint" style="font-size: 11.5px">{{ fromNow(r.created_at) }}</span>
                </div>
                <p class="comment__body">{{ r.content }}</p>
                <button v-if="r.can_delete" class="mini mini--danger" @click="remove(r, c)">删除</button>
              </div>
            </li>
          </ul>
        </div>
      </li>
    </ul>
  </section>
</template>

<style scoped>
.comments { margin-top: 16px; }
.seg { display: inline-flex; padding: 3px; border-radius: 999px; background: var(--bg-soft); }
.seg button { border: 0; background: transparent; color: var(--text-soft); padding: 5px 12px; border-radius: 999px; font-size: 12.5px; cursor: pointer; }
.seg button.on { background: var(--bg-elev); color: var(--text); }
.composer { margin: 14px 0 8px; display: flex; flex-direction: column; gap: 8px; }
.list { list-style: none; margin: 12px 0 0; padding: 0; display: flex; flex-direction: column; gap: 16px; }
.comment { display: flex; gap: 11px; }
.comment__body { margin: 5px 0 6px; font-size: 14px; white-space: pre-wrap; word-break: break-word; }
.mini {
  border: 0; background: transparent; color: var(--text-faint); font-size: 12px; padding: 4px 8px;
  border-radius: 7px; cursor: pointer;
}
.mini:hover { background: var(--bg-soft); color: var(--text); }
.mini.on { color: var(--accent); }
.mini--danger:hover { color: var(--danger); }
.replies { list-style: none; margin: 10px 0 0; padding: 10px 0 0 0; border-top: 1px dashed var(--line); display: flex; flex-direction: column; gap: 12px; }
.comment--reply .comment__body { font-size: 13.5px; color: var(--text-soft); }
</style>
