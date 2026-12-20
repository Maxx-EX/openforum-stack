<template>
  <div class="sk">
    <div v-for="i in count" :key="i" class="sk__row">
      <div class="sk__avatar" />
      <div class="sk__lines">
        <div class="sk__line" style="width: 40%" />
        <div class="sk__line" style="width: 88%" />
        <div class="sk__line" style="width: 64%" />
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
withDefaults(defineProps<{ count?: number }>(), { count: 3 })
</script>

<style scoped>
.sk { display: flex; flex-direction: column; gap: 14px; }
.sk__row { display: flex; gap: 12px; padding: 16px; }
.sk__avatar { width: 40px; height: 40px; border-radius: 50%; background: var(--bg-soft); }
.sk__lines { flex: 1; display: flex; flex-direction: column; gap: 9px; }
.sk__line { height: 11px; border-radius: 6px; background: var(--bg-soft); animation: shimmer 1.4s ease-in-out infinite; }
@keyframes shimmer { 50% { opacity: 0.5; } }
</style>
