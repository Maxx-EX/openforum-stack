<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import RichTextEditor from '@/components/RichTextEditor.vue'
import { contentApi, type Category } from '@/api'
import { api, errorMessage } from '@/api/http'
import { useUiStore } from '@/stores/ui'

const route = useRoute()
const router = useRouter()
const ui = useUiStore()

const title = ref('')
const summary = ref('')
const html = ref('')
const categoryId = ref(0)
const tagInput = ref('')
const tags = ref<string[]>([])
const coverUrl = ref('')
const saving = ref(false)
const categories = ref<Category[]>([])
const editId = computed(() => Number(route.query.edit || 0))
const uploading = ref(false)
const dirty = ref(false)
const AUTO_KEY = 'of:compose:auto'
let autoTimer: number | undefined

const plainText = computed(() =>
  html.value
    .replace(/<[^>]+>/g, ' ')
    .replace(/&nbsp;/g, ' ')
    .replace(/\s+/g, ' ')
    .trim(),
)
const wordCount = computed(() => plainText.value.length)
const canSubmit = computed(() => title.value.trim().length >= 2 && plainText.value.length >= 1)

function addTag() {
  const t = tagInput.value.trim().replace(/^#/, '')
  if (!t) return
  if (!tags.value.includes(t)) tags.value.push(t)
  tagInput.value = ''
}

function removeTag(t: string) {
  tags.value = tags.value.filter((x) => x !== t)
}

async function uploadCover(e: Event) {
  const file = (e.target as HTMLInputElement).files?.[0]
  if (!file) return
  uploading.value = true
  try {
    const form = new FormData()
    form.append('file', file, file.name)
    form.append('kind', 'image')
    form.append('filename', file.name)
    const res = await api.upload<{ url: string }>('/media', form)
    coverUrl.value = res.url
  } catch (err) {
    ui.toast(errorMessage(err), 'error')
  } finally {
    uploading.value = false
  }
}

function autosave() {
  if (!dirty.value || editId.value) return
  autoTimer = window.setTimeout(() => {
    try {
      localStorage.setItem(AUTO_KEY, JSON.stringify({
        title: title.value, summary: summary.value, html: html.value,
        categoryId: categoryId.value, tags: tags.value, coverUrl: coverUrl.value,
        at: Date.now(),
      }))
    } catch {
      /* quota or private mode: autosave is best-effort */
    }
  }, 900)
}

function restoreAutosave() {
  try {
    const raw = localStorage.getItem(AUTO_KEY)
    if (!raw) return
    const v = JSON.parse(raw)
    if (!v || (!v.title && !v.html)) return
    title.value = v.title || ''
    summary.value = v.summary || ''
    html.value = v.html || ''
    categoryId.value = v.categoryId || categoryId.value
    tags.value = v.tags || []
    coverUrl.value = v.coverUrl || ''
    ui.toast('已恢复上次未提交的内容', 'success')
  } catch {
    /* ignore corrupt payloads */
  }
}

function onKeydown(e: KeyboardEvent) {
  if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') {
    e.preventDefault()
    if (canSubmit.value && !saving.value) submit('published')
  }
}

function onBeforeUnload(e: BeforeUnloadEvent) {
  if (!dirty.value || !canSubmit.value) return
  e.preventDefault()
  e.returnValue = ''
}

watch([title, summary, html, tags, coverUrl], () => {
  dirty.value = true
  autosave()
}, { deep: true })

async function submit(status: 'published' | 'draft') {
  if (!canSubmit.value) return
  saving.value = true
  try {
    const payload = {
      title: title.value.trim(),
      summary: summary.value.trim(),
      content_html: html.value,
      content_text: plainText.value,
      category_id: categoryId.value || undefined,
      tags: tags.value,
      cover_url: coverUrl.value,
      status,
    }
    if (editId.value) {
      await contentApi.updatePost(editId.value, payload)
      ui.toast(status === 'draft' ? '草稿已保存' : '已保存并发布', 'success')
    } else {
      await contentApi.createPost(payload)
      ui.toast(status === 'draft' ? '已存为草稿' : '发布成功', 'success')
    }
    dirty.value = false
    try { localStorage.removeItem(AUTO_KEY) } catch { /* ignore */ }
    router.push(status === 'draft' ? '/drafts' : '/')
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    saving.value = false
  }
}

onMounted(async () => {
  window.addEventListener('keydown', onKeydown)
  window.addEventListener('beforeunload', onBeforeUnload)
  if (!editId.value) restoreAutosave()
  try {
    categories.value = await contentApi.categories()
    if (categories.value.length && !categoryId.value) categoryId.value = categories.value[0].id
  } catch {
    /* categories are optional */
  }
  if (editId.value) {
    try {
      const p = await contentApi.post(editId.value)
      title.value = p.title
      summary.value = p.summary || ''
      html.value = p.content_html || ''
      categoryId.value = p.category_id
      tags.value = p.tag_list || []
      coverUrl.value = p.cover_url || ''
    } catch (e) {
      ui.toast(errorMessage(e), 'error')
    }
  }
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onKeydown)
  window.removeEventListener('beforeunload', onBeforeUnload)
  if (autoTimer) window.clearTimeout(autoTimer)
})
</script>

<template>
  <div class="page compose">
    <div class="row row--between compose__head">
      <div>
        <h1 style="margin-bottom: 4px">{{ editId ? '编辑帖子' : '发布新帖' }}</h1>
        <p class="faint" style="font-size: 13px; margin: 0">支持 Markdown 风格快捷键：**粗体**、- 列表、&gt; 引用</p>
      </div>
      <div class="row">
        <button class="btn btn--ghost" :disabled="saving || !canSubmit" @click="submit('draft')">存草稿</button>
        <button class="btn btn--primary" :disabled="saving || !canSubmit" @click="submit('published')">
          {{ saving ? '提交中…' : editId ? '保存修改' : '发布' }}
        </button>
      </div>
    </div>

    <div class="compose__grid">
      <div class="col" style="gap: 14px">
        <div class="card card--pad">
          <input v-model="title" class="title-input" placeholder="标题" maxlength="190" />
          <input v-model="summary" class="summary-input" placeholder="一句话摘要（可选）" maxlength="200" />
        </div>
        <RichTextEditor v-model="html" placeholder="开始写作…" />
        <p class="faint" style="font-size: 12px; text-align: right; margin: 0">{{ wordCount }} 字</p>
      </div>

      <aside class="col" style="gap: 14px">
        <section class="card card--pad">
          <h3 style="font-size: 14px">分类</h3>
          <select v-model="categoryId" class="input">
            <option :value="0">未分类</option>
            <option v-for="c in categories" :key="c.id" :value="c.id">{{ c.name }}</option>
          </select>
        </section>

        <section class="card card--pad">
          <h3 style="font-size: 14px">标签</h3>
          <div class="row">
            <input v-model="tagInput" class="input" placeholder="输入后回车" @keydown.enter.prevent="addTag" />
            <button class="btn btn--sm" @click="addTag">添加</button>
          </div>
          <div v-if="tags.length" class="row wrap" style="margin-top: 10px; gap: 6px">
            <button v-for="t in tags" :key="t" class="chip" @click="removeTag(t)"># {{ t }} ×</button>
          </div>
        </section>

        <section class="card card--pad">
          <h3 style="font-size: 14px">封面</h3>
          <img v-if="coverUrl" :src="coverUrl" class="cover" alt="cover" />
          <label class="btn btn--sm" style="width: 100%; margin-top: 8px">
            {{ uploading ? '上传中…' : coverUrl ? '更换封面' : '上传封面' }}
            <input type="file" accept="image/*" hidden @change="uploadCover" />
          </label>
        </section>
      </aside>
    </div>
  </div>
</template>

<style scoped>
.compose__head { margin-bottom: 16px; flex-wrap: wrap; gap: 12px; }
.compose__grid { display: grid; grid-template-columns: minmax(0, 1fr) 280px; gap: 16px; align-items: start; }
.title-input {
  width: 100%; border: 0; background: transparent; color: var(--text);
  font-size: 22px; font-weight: 650; outline: none; padding: 4px 0; letter-spacing: -0.01em;
}
.summary-input { width: 100%; border: 0; background: transparent; color: var(--text-soft); font-size: 14px; outline: none; padding: 4px 0; }
.chip { border: 1px solid var(--line-strong); background: var(--bg-soft); color: var(--text-soft); border-radius: 999px; padding: 4px 10px; font-size: 12.5px; cursor: pointer; }
.chip:hover { color: var(--danger); }
.cover { width: 100%; border-radius: 10px; margin-bottom: 6px; }
aside h3 { color: var(--text-faint); text-transform: uppercase; letter-spacing: 0.05em; margin-bottom: 10px; }
@media (max-width: 900px) {
  .compose__grid { grid-template-columns: 1fr; }
}
</style>
