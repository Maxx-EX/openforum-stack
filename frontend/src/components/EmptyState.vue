<script setup lang="ts">
defineProps<{ title?: string; hint?: string }>()
</script>

<template>
  <div class="empty">
    <div class="empty__glyph">◌</div>
    <p class="empty__title">{{ title || '这里还什么都没有' }}</p>
    <p v-if="hint" class="faint">{{ hint }}</p>
    <slot />
  </div>
</template>

<style scoped>
.empty { display: grid; place-items: center; gap: 4px; padding: 46px 18px; text-align: center; }
.empty__glyph { font-size: 34px; color: var(--text-faint); }
.empty__title { margin: 0; font-weight: 600; }
</style>
