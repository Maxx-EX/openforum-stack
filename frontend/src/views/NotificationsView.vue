<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import type { NotificationItem } from '@/api'
import EmptyState from '@/components/EmptyState.vue'
import { useNotificationStore } from '@/stores/notifications'
import { fromNow } from '@/utils/time'
import { useUiStore } from '@/stores/ui'

const store = useNotificationStore()
const router = useRouter()
const ui = useUiStore()
const loading = ref(true)

const labels: Record<string, string> = {
  reply: '回复了你的帖子',
  comment: '评论',
  like: '赞了你',
  follow: '关注了你',
  mention: '提到了你',
  system: '系统消息',
  moderation: '审核结果',
  points: '积分变动',
  membership: '会员',
  certification: '认证',
}

onMounted(async () => {
  try {
    await store.load()
  } catch (e) {
    ui.toast('加载通知失败', 'error')
  } finally {
    loading.value = false
  }
})

async function readAll() {
  await store.markRead([], true)
  ui.toast('已全部标记为已读', 'success')
}

async function readOne(id: number) {
  await store.markRead([id])
}

// Open the thing the notification is about: its URL first, then a sensible
// fallback derived from target type so older rows still navigate.
async function open(n: NotificationItem) {
  await readOne(n.id)
  if (n.url) return router.push(n.url)
  if (n.target_type === 'post' && n.target_id) return router.push(`/p/${n.target_id}`)
  if (n.target_type === 'user' && n.actor_id) return router.push(`/u/${n.actor_id}`)
}
</script>

<template>
  <div class="page">
    <div class="row row--between" style="margin-bottom: 14px">
      <h1 style="margin: 0">通知</h1>
      <button class="btn btn--sm" :disabled="!store.unread" @click="readAll">全部已读</button>
    </div>

    <div v-if="loading" class="card card--pad faint">加载中…</div>
    <EmptyState v-else-if="!store.items.length" title="暂时没有通知" hint="有人回复、点赞或关注你时会出现在这里" />
    <ul v-else class="card notif">
      <li v-for="n in store.items" :key="n.id" class="notif__item" :class="{ unread: !n.read_at }" @click="open(n)">
        <span class="notif__dot" />
        <div class="grow">
          <div class="row row--between" style="gap: 8px">
            <strong style="font-size: 14px">{{ n.title || labels[n.type] || n.type }}</strong>
            <span class="faint" style="font-size: 12px">{{ fromNow(n.created_at) }}</span>
          </div>
          <p v-if="n.body" class="notif__body">{{ n.body }}</p>
          <span class="faint" style="font-size: 11.5px">{{ labels[n.type] || n.type }}</span>
        </div>
      </li>
    </ul>
  </div>
</template>

<style scoped>
.notif { list-style: none; margin: 0; padding: 6px; }
.notif__item { display: flex; gap: 10px; padding: 12px 14px; border-radius: 12px; cursor: pointer; }
.notif__item:hover { background: var(--bg-soft); }
.notif__dot { width: 7px; height: 7px; border-radius: 50%; margin-top: 8px; background: transparent; flex: none; }
.notif__item.unread .notif__dot { background: var(--accent); }
.notif__body { margin: 4px 0 2px; font-size: 13.5px; color: var(--text-soft); }
.notif__item.unread strong { color: var(--text); }
</style>
