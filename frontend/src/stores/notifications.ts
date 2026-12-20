import { defineStore } from 'pinia'
import { ref } from 'vue'
import { notificationApi, type NotificationItem } from '@/api'

export const useNotificationStore = defineStore('notifications', () => {
  const unread = ref(0)
  const items = ref<NotificationItem[]>([])

  async function refreshCount() {
    try {
      unread.value = (await notificationApi.count()).count
    } catch {
      unread.value = 0
    }
  }

  async function load() {
    const res = await notificationApi.list({ page: 1, page_size: 30 })
    items.value = res.items
    unread.value = res.unread
  }

  async function markRead(ids: number[] = [], all = false) {
    await notificationApi.read(ids, all)
    if (all) {
      items.value = items.value.map((i) => ({ ...i, read_at: i.read_at || new Date().toISOString() }))
      unread.value = 0
    } else {
      items.value = items.value.map((i) => (ids.includes(i.id) ? { ...i, read_at: i.read_at || new Date().toISOString() } : i))
      unread.value = Math.max(0, unread.value - ids.length)
    }
  }

  return { unread, items, refreshCount, load, markRead }
})
