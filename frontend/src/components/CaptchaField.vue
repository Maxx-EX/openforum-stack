<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { captchaApi, type CaptchaChallenge } from '@/api'
import { errorMessage } from '@/api/http'

/**
 * OpenForum's own human-verification widget. Two server-drawn challenges:
 *  - glyph: retype the word baked into the glass tile.
 *  - orbit: drag the needle until it lines up with the notch in the ring.
 * Every ticket is single-use, so the parent calls refresh() after it is spent.
 */
const props = withDefaults(defineProps<{ kind?: 'glyph' | 'orbit'; autoLoad?: boolean }>(), {
  kind: 'glyph',
  autoLoad: true,
})
const emit = defineEmits<{ (e: 'update:ticket', v: string): void; (e: 'solved', v: string): void }>()

const challenge = ref<CaptchaChallenge | null>(null)
const answer = ref('')
const angle = ref(0)
const loading = ref(false)
const solving = ref(false)
const message = ref('')
const ticket = ref('')

const isOrbit = computed(() => props.kind === 'orbit')
const needleStyle = computed(() => ({ transform: `rotate(${angle.value}deg)` }))

async function refresh() {
  loading.value = true
  message.value = ''
  answer.value = ''
  angle.value = 0
  ticket.value = ''
  emit('update:ticket', '')
  try {
    challenge.value = await captchaApi.new(props.kind)
  } catch (e) {
    message.value = errorMessage(e)
    challenge.value = null
  } finally {
    loading.value = false
  }
}

async function solve() {
  if (!challenge.value || solving.value) return
  const value = isOrbit.value ? String(Math.round(angle.value) % 360) : answer.value.trim()
  if (!value) {
    message.value = isOrbit.value ? '请先对准缺口' : '请先填写图中字符'
    return
  }
  solving.value = true
  message.value = ''
  try {
    const res = await captchaApi.solve(challenge.value.challenge_id, value)
    ticket.value = res.ticket
    message.value = '验证通过'
    emit('update:ticket', res.ticket)
    emit('solved', res.ticket)
  } catch (e) {
    message.value = errorMessage(e)
    await refresh()
  } finally {
    solving.value = false
  }
}

defineExpose({ refresh, clear })

function clear() {
  ticket.value = ''
  emit('update:ticket', '')
}

watch(() => props.kind, refresh)

onMounted(() => {
  if (props.autoLoad) refresh()
})
</script>

<template>
  <div class="cap">
    <div :class="{ 'cap__orbit-wrap': isOrbit }">
      <div v-if="isOrbit" class="cap__dial">
        <img v-if="challenge" :src="challenge.image" alt="验证码圆盘" />
        <span v-else class="faint">加载中…</span>
        <div class="cap__needle" :style="needleStyle" />
        <button type="button" class="cap__pivot" title="刷新" :disabled="loading" @click="refresh">⟳</button>
      </div>
      <template v-else>
        <div class="cap__img" @click="refresh" title="点击刷新">
          <img v-if="challenge" :src="challenge.image" alt="验证码" />
          <span v-else class="faint">加载中…</span>
        </div>
      </template>
    </div>

    <p v-if="challenge?.prompt && !ticket" class="faint cap__prompt">{{ challenge.prompt }}</p>

    <input
      v-if="isOrbit"
      v-model.number="angle"
      type="range"
      min="0"
      max="359"
      step="1"
      class="cap__range"
      :disabled="Boolean(ticket)"
    />
    <input
      v-else
      v-model="answer"
      class="input cap__input"
      maxlength="6"
      autocomplete="off"
      placeholder="输入图中字符"
      @keyup.enter.prevent="solve"
    />

    <div class="cap__row">
      <button type="button" class="btn btn--sm" :class="{ 'btn--primary': !ticket }" :disabled="solving || Boolean(ticket)" @click="solve">
        {{ ticket ? '已验证' : solving ? '校验中…' : '完成验证' }}
      </button>
      <span v-if="message" class="cap__msg" :class="{ 'is-ok': Boolean(ticket) }">{{ message }}</span>
    </div>
  </div>
</template>

<style scoped>
.cap { display: flex; flex-direction: column; gap: 8px; }
.cap__row { display: flex; align-items: center; gap: 8px; }
.cap__img {
  height: 68px; width: 200px; display: grid; place-items: center;
  border-radius: 14px; overflow: hidden; background: var(--bg-soft); cursor: pointer;
}
.cap__img img { height: 100%; width: 100%; object-fit: cover; display: block; }
.cap__dial { position: relative; width: 168px; height: 168px; }
.cap__dial img { width: 100%; height: 100%; border-radius: 50%; display: block; }
.cap__needle {
  position: absolute; left: 50%; top: 4%; width: 2px; height: 46%;
  transform-origin: 50% 100%; background: linear-gradient(180deg, var(--accent), rgba(110, 231, 183, 0.15));
  box-shadow: 0 0 8px rgba(110, 231, 183, 0.6); border-radius: 2px; pointer-events: none;
}
.cap__pivot {
  position: absolute; left: 50%; top: 50%; transform: translate(-50%, -50%);
  width: 26px; height: 26px; border-radius: 50%; border: 1px solid var(--line);
  background: rgba(10, 14, 20, 0.6); color: var(--text-dim); cursor: pointer; font-size: 12px;
}
.cap__range { width: 200px; accent-color: var(--accent); }
.cap__input { width: 200px; letter-spacing: 4px; text-transform: uppercase; }
.cap__prompt { margin: 0; font-size: 11.5px; }
.cap__msg { font-size: 12px; color: var(--danger); }
.cap__msg.is-ok { color: var(--accent); }
</style>
