<script setup lang="ts">
import { onBeforeUnmount, ref, watch } from 'vue'
import { useEditor, EditorContent } from '@tiptap/vue-3'
import StarterKit from '@tiptap/starter-kit'
import Link from '@tiptap/extension-link'
import Placeholder from '@tiptap/extension-placeholder'
import Image from '@tiptap/extension-image'
import { api, errorMessage } from '@/api/http'
import { useUiStore } from '@/stores/ui'

const props = withDefaults(defineProps<{ modelValue: string; placeholder?: string; minHeight?: number }>(), {
  placeholder: '写点什么…',
  minHeight: 240,
})
const emit = defineEmits<{ (e: 'update:modelValue', html: string): void }>()

const ui = useUiStore()
const uploading = ref(false)
const fileInput = ref<HTMLInputElement | null>(null)
const editor = useEditor({
  content: props.modelValue,
  extensions: [
    StarterKit.configure({ heading: { levels: [2, 3] } }),
    Link.configure({ openOnClick: false, autolink: true, HTMLAttributes: { rel: 'noopener nofollow', target: '_blank' } }),
    Image.configure({ inline: false, allowBase64: false }),
    Placeholder.configure({ placeholder: props.placeholder }),
  ],
  editorProps: {
    attributes: { class: 'prose editor__surface' },
  },
  onUpdate: ({ editor: ed }) => emit('update:modelValue', ed.getHTML()),
})

watch(
  () => props.modelValue,
  (v) => {
    if (editor.value && v !== editor.value.getHTML()) editor.value.commands.setContent(v || '', false)
  },
)

async function pickImage(e: Event) {
  const file = (e.target as HTMLInputElement).files?.[0]
  if (!file || !editor.value) return
  uploading.value = true
  try {
    const form = new FormData()
    form.append('file', file, file.name)
    form.append('kind', 'image')
    form.append('filename', file.name)
    const res = await api.upload<{ url: string }>('/media', form)
    editor.value.chain().focus().setImage({ src: res.url, alt: file.name }).run()
  } catch (err) {
    ui.toast(errorMessage(err), 'error')
  } finally {
    uploading.value = false
    if (fileInput.value) fileInput.value.value = ''
  }
}

function setLink() {
  if (!editor.value) return
  const prev = editor.value.getAttributes('link').href as string | undefined
  const url = window.prompt('链接地址', prev || 'https://')
  if (url === null) return
  if (!url) return editor.value.chain().focus().unsetLink().run()
  editor.value.chain().focus().extendMarkRange('link').setLink({ href: url }).run()
}

onBeforeUnmount(() => editor.value?.destroy())
defineExpose({ clear: () => editor.value?.commands.clearContent(true) })
</script>

<template>
  <div class="editor card" :style="{ '--min-h': `${minHeight}px` }">
    <div v-if="editor" class="toolbar">
      <button :class="{ on: editor.isActive('bold') }" title="加粗" @click="editor.chain().focus().toggleBold().run()"><b>B</b></button>
      <button :class="{ on: editor.isActive('italic') }" title="斜体" @click="editor.chain().focus().toggleItalic().run()"><i>I</i></button>
      <button :class="{ on: editor.isActive('strike') }" title="删除线" @click="editor.chain().focus().toggleStrike().run()"><s>S</s></button>
      <span class="sep" />
      <button :class="{ on: editor.isActive('heading', { level: 2 }) }" title="标题" @click="editor.chain().focus().toggleHeading({ level: 2 }).run()">H2</button>
      <button :class="{ on: editor.isActive('bulletList') }" title="列表" @click="editor.chain().focus().toggleBulletList().run()">•</button>
      <button :class="{ on: editor.isActive('orderedList') }" title="有序列表" @click="editor.chain().focus().toggleOrderedList().run()">1.</button>
      <button :class="{ on: editor.isActive('blockquote') }" title="引用" @click="editor.chain().focus().toggleBlockquote().run()">“”</button>
      <button :class="{ on: editor.isActive('codeBlock') }" title="代码块" @click="editor.chain().focus().toggleCodeBlock().run()">{ }</button>
      <span class="sep" />
      <button :class="{ on: editor.isActive('link') }" title="链接" @click="setLink">🔗</button>
      <button title="图片" :disabled="uploading" @click="fileInput?.click()">{{ uploading ? '…' : '🖼' }}</button>
      <button title="撤销" @click="editor.chain().focus().undo().run()">↶</button>
      <button title="重做" @click="editor.chain().focus().redo().run()">↷</button>
    </div>
    <EditorContent :editor="editor" />
    <input ref="fileInput" type="file" accept="image/*" hidden @change="pickImage" />
  </div>
</template>

<style scoped>
.editor { overflow: hidden; }
.toolbar {
  display: flex; align-items: center; gap: 2px; padding: 7px 8px; flex-wrap: wrap;
  border-bottom: 1px solid var(--line); background: var(--bg-soft);
}
.toolbar button {
  min-width: 30px; height: 28px; padding: 0 8px; border: 0; border-radius: 7px;
  background: transparent; color: var(--text-soft); font-size: 13px; cursor: pointer;
}
.toolbar button:hover { background: var(--bg-elev); color: var(--text); }
.toolbar button.on { background: rgba(110, 231, 183, 0.14); color: var(--accent); }
.toolbar button[disabled] { opacity: 0.5; }
.sep { width: 1px; height: 18px; background: var(--line); margin: 0 4px; }
</style>

<style>
.editor__surface {
  min-height: var(--min-h);
  padding: 16px 18px;
  outline: none;
  font-size: 15px;
}
.editor__surface p.is-editor-empty:first-child::before {
  content: attr(data-placeholder);
  color: var(--text-faint);
  float: left;
  height: 0;
  pointer-events: none;
}
.editor__surface img { border-radius: 10px; margin: 10px 0; }
.editor__surface:focus-visible { outline: none; }
</style>
