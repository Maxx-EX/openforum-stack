<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { api, errorMessage } from '@/api/http'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'

/**
 * 认证中心。目录由后端 `GET /certification/types` 下发（27 种），
 * 这里只负责分组展示、按 requires 动态渲染表单、以及提交后的进度追踪。
 */

interface CertType {
  code: string
  name: string
  category: string
  icon: string
  summary: string
  requires: string[]
  materials: string[]
  valid_months: number
  realname: boolean
  orgs_only: boolean
}

interface Catalog {
  types: CertType[]
  categories: Array<{ code: string; name: string; note: string; count: number }>
  count: number
  realname_provider: string
  enabled: boolean
  approved_total: number
}

interface MyRequest {
  request: {
    id: number
    type: string
    status: string
    review_note?: string
    expires_at?: string
    created_at: string
    id_masked?: string
    real_name_masked?: string
  }
  materials: Array<{ id: number; kind: string; mime: string; size: number }>
  type_name: string
  type_icon: string
  steps: Array<{ key: string; label: string; done: boolean }>
  realname: { name?: string; id?: string; method?: string; matched?: boolean; message?: string }
}

const router = useRouter()
const auth = useAuthStore()
const ui = useUiStore()

const catalog = ref<Catalog | null>(null)
const mine = ref<MyRequest[]>([])
const loading = ref(true)
const active = ref('personal')
const submitting = ref(false)
const selected = ref<CertType | null>(null)
const error = ref('')
const uploading = ref<number | null>(null)

const form = reactive({
  real_name: '',
  id_number: '',
  org_name: '',
  contact: '',
  license_no: '',
  link: '',
  domain: '',
  note: '',
  consent: false,
})

const providerNote = computed(() => {
  switch (catalog.value?.realname_provider) {
    case 'http':
      return '本站已接入第三方实名网关：提交后由网关返回核验结论，本站只保存加密后的证件号与撮合结果。'
    case 'manual':
      return '本站采用人工实名审核：提交后由管理员核对材料，不会自动通过。'
    default:
      return '本站使用离线校验（证件号校验位 + 出生日期 + 地区码），不向任何第三方发送身份证信息。'
  }
})

const grouped = computed(() => {
  const out: Array<{ code: string; name: string; note: string; types: CertType[] }> = []
  for (const c of catalog.value?.categories ?? []) {
    out.push({ ...c, types: (catalog.value?.types ?? []).filter((t) => t.category === c.code) })
  }
  return out
})

const currentTypes = computed(() => grouped.value.find((g) => g.code === active.value)?.types ?? [])
const hasActive = (code: string) =>
  mine.value.some((m) => m.request.type === code && (m.request.status === 'pending' || m.request.status === 'approved'))

const requireLabel: Record<string, string> = {
  real_name: '真实姓名',
  id_number: '身份证号',
  org_name: '机构全称',
  license: '证照编号',
  contact: '联系方式',
  link: '主页/作品链接',
  domain: '官方域名',
  material: '证明材料',
  consent: '实名授权',
}

function needs(field: string) {
  return selected.value?.requires.includes(field) ?? false
}

async function load() {
  loading.value = true
  try {
    catalog.value = await api.get<Catalog>('/certification/types')
    if (auth.isAuthed) {
      mine.value = await api.get<MyRequest[]>('/certification')
    }
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loading.value = false
  }
}

function open(t: CertType) {
  if (!auth.isAuthed) {
    router.push({ name: 'login', query: { next: '/verify' } })
    return
  }
  selected.value = t
  error.value = ''
  Object.assign(form, { real_name: '', id_number: '', org_name: '', contact: '', license_no: '', link: '', domain: '', note: '', consent: false })
}

async function submit() {
  if (!selected.value || submitting.value) return
  submitting.value = true
  error.value = ''
  try {
    const extra: Record<string, string> = {}
    if (form.license_no) extra.license_no = form.license_no
    if (form.link) extra.link = form.link
    if (form.domain) extra.domain = form.domain
    if (form.note) extra.note = form.note
    await api.post('/certification', {
      type: selected.value.code,
      real_name: form.real_name,
      id_number: form.id_number.toUpperCase(),
      org_name: form.org_name,
      contact: form.contact,
      consent: form.consent,
      extra,
    })
    ui.toast('已提交，正在审核', 'success')
    selected.value = null
    await load()
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    submitting.value = false
  }
}

async function uploadMaterial(item: MyRequest, event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  if (!file) return
  uploading.value = item.request.id
  try {
    const fd = new FormData()
    fd.append('file', file)
    fd.append('kind', item.request.type.startsWith('enterprise') || item.request.type === 'vendor' ? 'license' : 'proof')
    await api.upload(`/certification/${item.request.id}/materials`, fd)
    ui.toast('材料已上传', 'success')
    await load()
  } catch (e) {
    ui.toast(errorMessage(e), 'error')
  } finally {
    uploading.value = null
    input.value = ''
  }
}

const statusLabel: Record<string, string> = {
  pending: '审核中',
  approved: '已通过',
  rejected: '未通过',
  expired: '已过期',
}

onMounted(load)
</script>

<template>
  <div class="verify">
    <header class="verify__head">
      <div>
        <h1>认证中心</h1>
        <p class="muted">
          共 {{ catalog?.count ?? 0 }} 种认证，覆盖个人、职业资质、机构与平台角色；通过后在主页显示对应标识。
        </p>
      </div>
      <span v-if="catalog" class="pill">已认证 {{ catalog.approved_total }} 人</span>
    </header>

    <p class="verify__note">{{ providerNote }}</p>
    <p v-if="error && !selected" class="err">{{ error }}</p>

    <nav class="verify__tabs">
      <button
        v-for="g in grouped"
        :key="g.code"
        class="verify__tab"
        :class="{ 'is-on': active === g.code }"
        @click="active = g.code"
      >
        {{ g.name }} <span class="faint">{{ g.types.length }}</span>
      </button>
    </nav>

    <section class="verify__grid">
      <article v-for="t in currentTypes" :key="t.code" class="card card--pad verify__card">
        <div class="verify__badge">{{ t.icon }}</div>
        <div class="verify__body">
          <div class="verify__title">
            <h3>{{ t.name }}</h3>
            <span v-if="t.realname" class="pill pill--soft">需实名</span>
            <span v-if="hasActive(t.code)" class="pill pill--ok">已申请</span>
          </div>
          <p class="muted">{{ t.summary }}</p>
          <div class="verify__meta">
            <span v-for="r in t.requires" :key="r" class="chip">{{ requireLabel[r] || r }}</span>
            <span v-if="t.valid_months" class="chip">有效期 {{ t.valid_months }} 个月</span>
            <span v-else class="chip">长期有效</span>
          </div>
        </div>
        <button class="btn btn--sm" :disabled="hasActive(t.code)" @click="open(t)">
          {{ hasActive(t.code) ? '已提交' : '申请' }}
        </button>
      </article>
    </section>

    <section v-if="auth.isAuthed" class="verify__mine">
      <h2>我的认证</h2>
      <p v-if="!mine.length" class="muted">还没有申请记录。</p>
      <article v-for="m in mine" :key="m.request.id" class="card card--pad verify__row">
        <div class="verify__rowhead">
          <strong>{{ m.type_name }}</strong>
          <span class="pill" :class="m.request.status === 'approved' ? 'pill--ok' : ''">
            {{ statusLabel[m.request.status] || m.request.status }}
          </span>
        </div>
        <div class="verify__steps">
          <span v-for="s in m.steps" :key="s.key" class="verify__step" :class="{ 'is-done': s.done }">
            {{ s.label }}
          </span>
        </div>
        <p class="faint" style="font-size: 12px">
          <template v-if="m.realname.name">
            实名：{{ m.realname.name }} · 证件：{{ m.realname.id }} · 渠道：{{ m.realname.method }}
            <template v-if="m.realname.message"> · {{ m.realname.message }}</template>
          </template>
          <template v-else>无需实名，等待材料审核。</template>
        </p>
        <p v-if="m.request.review_note" class="faint" style="font-size: 12px">审核意见：{{ m.request.review_note }}</p>
        <div v-if="m.request.status === 'pending'" class="verify__rowfoot">
          <label class="btn btn--sm btn--ghost">
            {{ uploading === m.request.id ? '上传中…' : '补充材料' }}
            <input type="file" accept="image/jpeg,image/png,image/webp,application/pdf" hidden @change="uploadMaterial(m, $event)" />
          </label>
          <span class="faint" style="font-size: 12px">已上传 {{ m.materials.length }} 份</span>
        </div>
      </article>
    </section>

    <div v-if="selected" class="verify__mask" @click.self="selected = null">
      <div class="card card--pad verify__form">
        <h2>{{ selected.name }}</h2>
        <p class="muted" style="font-size: 13px">{{ selected.summary }}</p>

        <div class="field" v-if="needs('real_name')">
          <label>真实姓名</label>
          <input v-model="form.real_name" class="input" placeholder="与证件一致" />
        </div>
        <div class="field" v-if="needs('id_number')">
          <label>身份证号</label>
          <input v-model="form.id_number" class="input" maxlength="18" placeholder="18 位，加密存储" />
        </div>
        <div class="field" v-if="needs('org_name')">
          <label>机构全称</label>
          <input v-model="form.org_name" class="input" placeholder="营业执照上的名称" />
        </div>
        <div class="field" v-if="needs('license')">
          <label>证照编号</label>
          <input v-model="form.license_no" class="input" placeholder="统一社会信用代码 / 执业证号" />
        </div>
        <div class="field" v-if="needs('contact')">
          <label>联系方式</label>
          <input v-model="form.contact" class="input" placeholder="手机号或工作邮箱" />
        </div>
        <div class="field" v-if="needs('link')">
          <label>主页或作品链接</label>
          <input v-model="form.link" class="input" placeholder="https://" />
        </div>
        <div class="field" v-if="needs('domain')">
          <label>官方域名</label>
          <input v-model="form.domain" class="input" placeholder="example.gov.cn" />
        </div>
        <div class="field">
          <label>补充说明（可选）</label>
          <input v-model="form.note" class="input" placeholder="审核人员会看到" />
        </div>
        <label class="verify__consent">
          <input v-model="form.consent" type="checkbox" />
          我同意按《实名认证协议》核验身份信息，并知晓证件号将以加密形式存储。
        </label>
        <p v-if="error" class="err">{{ error }}</p>
        <div class="verify__formfoot">
          <button class="btn btn--ghost" @click="selected = null">取消</button>
          <button class="btn btn--primary" :disabled="submitting" @click="submit">
            {{ submitting ? '提交中…' : '提交申请' }}
          </button>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.verify { display: flex; flex-direction: column; gap: 18px; }
.verify__head { display: flex; justify-content: space-between; align-items: flex-start; gap: 12px; }
.verify__head h1 { margin: 0 0 6px; font-size: 22px; }
.verify__note {
  margin: 0; padding: 10px 14px; border-radius: 12px; font-size: 13px;
  background: rgba(120, 140, 255, 0.08); color: var(--fg-muted);
}
.verify__tabs { display: flex; gap: 8px; flex-wrap: wrap; }
.verify__tab {
  border: 1px solid var(--line); background: transparent; color: var(--fg-muted);
  padding: 7px 14px; border-radius: 999px; cursor: pointer; font-size: 13px;
}
.verify__tab.is-on { background: var(--accent-soft); color: var(--fg); border-color: transparent; }
.verify__grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(280px, 1fr)); gap: 12px; }
.verify__card { display: flex; gap: 12px; align-items: flex-start; }
.verify__badge {
  width: 42px; height: 42px; flex: 0 0 42px; border-radius: 12px; display: grid; place-items: center;
  font-size: 12px; background: var(--accent-soft); color: var(--fg);
}
.verify__body { flex: 1; min-width: 0; }
.verify__title { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; }
.verify__title h3 { margin: 0; font-size: 15px; }
.verify__body p { margin: 4px 0 8px; font-size: 13px; }
.verify__meta { display: flex; gap: 6px; flex-wrap: wrap; }
.chip { font-size: 11px; padding: 2px 8px; border-radius: 999px; border: 1px solid var(--line); color: var(--fg-muted); }
.pill--soft { background: var(--accent-soft); }

.verify__mine h2 { font-size: 16px; margin: 6px 0 10px; }
.verify__row { margin-bottom: 10px; }
.verify__rowhead { display: flex; justify-content: space-between; align-items: center; gap: 8px; }
.verify__steps { display: flex; gap: 6px; flex-wrap: wrap; margin: 10px 0 8px; }
.verify__step { font-size: 11px; padding: 3px 10px; border-radius: 999px; border: 1px dashed var(--line); color: var(--fg-muted); }
.verify__step.is-done { border-style: solid; background: var(--accent-soft); color: var(--fg); }
.verify__rowfoot { display: flex; align-items: center; gap: 10px; margin-top: 8px; }
.verify__mask {
  position: fixed; inset: 0; z-index: 60; background: rgba(6, 8, 18, 0.62);
  display: grid; place-items: center; padding: 20px; backdrop-filter: blur(6px);
}
.verify__form { width: min(560px, 100%); max-height: 86vh; overflow: auto; }
.verify__form h2 { margin: 0 0 6px; font-size: 18px; }
.verify__consent { display: flex; gap: 8px; font-size: 12px; color: var(--fg-muted); margin: 8px 0 4px; }
.verify__formfoot { display: flex; justify-content: flex-end; gap: 10px; margin-top: 12px; }
</style>
