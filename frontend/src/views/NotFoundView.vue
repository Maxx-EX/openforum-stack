<script setup lang="ts">
import { useRouter } from 'vue-router'
const router = useRouter()
</script>

<template>
  <div class="nf">
    <div class="nf__code">404</div>
    <h1>页面走丢了</h1>
    <p class="muted">你访问的地址不存在，或者帖子已被删除。</p>
    <div class="row">
      <button class="btn" @click="router.back()">返回上一页</button>
      <router-link to="/" class="btn btn--primary">回到首页</router-link>
    </div>
  </div>
</template>

<style scoped>
.nf { min-height: 100vh; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 8px; padding: 20px; text-align: center; }
.nf__code { font-size: 68px; font-weight: 800; letter-spacing: -0.04em; background: linear-gradient(140deg, var(--accent), var(--accent-2)); -webkit-background-clip: text; background-clip: text; color: transparent; }
</style>
