<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { systemApi } from '@/api'
import { errorMessage } from '@/api/http'
import { useUiStore } from '@/stores/ui'

const ui = useUiStore()
const router = useRouter()

const status = ref<Record<string, any>>({ installed: false, steps: [], checks: {} })
const freshKey = ref('')
const loading = ref(true)
const submitting = ref(false)
const step = ref(0)
const error = ref('')

const form = reactive({
  site_name: 'OpenForum',
  site_url: location.origin,
  locale: 'zh-CN',
  edition: 'standard',
  modules: [] as string[],
  admin_username: '',
  admin_email: '',
  admin_password: '',
  mail_host: '',
  mail_port: 587,
  mail_user: '',
  mail_password: '',
  mail_from: '',
  demo_data: true,
})

const editions = [
  { key: 'lite', label: 'Lite', desc: '1核1G，最小论坛' },
  { key: 'standard', label: 'Standard', desc: '2核2G，论坛 + 分组 + 通知' },
  { key: 'pro', label: 'Pro', desc: '4核8G，+ 视频 + 认证 + 会员' },
  { key: 'full', label: 'Full', desc: '8核16G，全部模块' },
]

const moduleOptions = [
  ['forum', '论坛'], ['comments', '评论'], ['groups', '群组与私信'], ['channels', '频道'],
  ['video', '视频'], ['ai_moderation', 'AI 审核'], ['recommendation', '推荐'], ['search', '搜索'],
  ['certification', '认证'], ['notifications', '通知'], ['points', '积分'], ['membership', '会员'],
  ['marketplace', '市场'], ['pwa', 'PWA'],
]

function toggleModule(m: string) {
  const i = form.modules.indexOf(m)
  if (i >= 0) form.modules.splice(i, 1)
  else form.modules.push(m)
}

function pickEdition(key: string) {
  form.edition = key
}

const basicsOk = () => form.site_name.trim() && form.site_url.trim()
const adminOk = () => form.admin_username.trim().length >= 3 && /.+@.+\..+/.test(form.admin_email) && form.admin_password.length >= 10

function next() {
  error.value = ''
  if (step.value === 1 && !basicsOk()) return (error.value = '请填写站点名称与访问地址')
  if (step.value === 2 && !adminOk()) return (error.value = '管理员用户名至少 3 位，邮箱需合法，密码至少 10 位')
  step.value = Math.min(step.value + 1, 3)
}

async function submit() {
  submitting.value = true
  error.value = ''
  try {
    const res: any = await systemApi.install({ ...form })
    freshKey.value = res?.admin_key || ''
    status.value.installed = true
    if (freshKey.value) {
      ui.toast('安装完成，请先保存服务器密钥', 'success')
    } else {
      ui.toast('安装完成，正在进入站点', 'success')
      window.setTimeout(() => router.replace('/login'), 800)
    }
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    submitting.value = false
  }
}

onMounted(async () => {
  try {
    status.value = await systemApi.installStatus()
  } catch {
    status.value = { installed: false, steps: [], checks: {} }
  } finally {
    loading.value = false
  }
})
</script>

<template>
  <div class="install">
    <header class="install__head">
      <router-link to="/" class="brand"><span class="brand__mark">OF</span> OpenForum 安装向导</router-link>
      <span class="pill">{{ status.version || '1.0.0' }}</span>
    </header>

    <main class="install__main card">
      <div v-if="loading" class="faint">检查环境…</div>

      <div v-else-if="status.installed" class="done">
        <div class="done__mark">✓</div>
        <h1>站点已经安装完成</h1>
        <p class="muted">安装锁文件已写入，向导已关闭。如需重装，请删除数据目录下的 <code>.installed</code>。</p>
        <div v-if="freshKey" class="key-box">
          <strong>服务器密钥（只显示这一次）</strong>
          <p class="faint">忘了密码、邮件也发不出去时，用它当密码登录管理后台，用户名填你的管理员账号。也可以在后台「管理后台密钥」里重新生成。</p>
          <code>{{ freshKey }}</code>
        </div>
        <router-link to="/login" class="btn btn--primary">前往登录</router-link>
      </div>

      <template v-else>
        <ol class="steps">
          <li v-for="(s, i) in status.steps" :key="s.key" :class="{ on: i === step, done: i < step }">
            <span class="steps__no">{{ i < step ? '✓' : i + 1 }}</span>
            <span>{{ s.title }}</span>
          </li>
        </ol>

        <section v-if="step === 0" class="pane">
          <h2>环境检查</h2>
          <p class="muted">搭建前先确认服务器满足最低要求。</p>
          <ul class="checks">
            <li v-for="(v, k) in status.checks" :key="k">
              <span>{{ k }}</span>
              <span :class="v === true || (typeof v === 'number' && v > 0) ? 'ok' : 'warn'">{{ v }}</span>
            </li>
          </ul>
          <div class="row" style="justify-content: flex-end">
            <button class="btn btn--primary" @click="step = 1">下一步</button>
          </div>
        </section>

        <section v-else-if="step === 1" class="pane">
          <h2>站点信息</h2>
          <div class="field"><label>站点名称</label><input v-model="form.site_name" class="input" /></div>
          <div class="field"><label>站点地址</label><input v-model="form.site_url" class="input" placeholder="https://forum.example.com" /></div>
          <div class="field"><label>默认语言</label>
            <select v-model="form.locale" class="input">
              <option value="zh-CN">简体中文</option>
              <option value="en-US">English</option>
            </select>
          </div>
          <label class="row" style="gap: 8px; font-size: 13.5px; color: var(--text-soft)">
            <input v-model="form.demo_data" type="checkbox" /> 写入演示分类、徽章与示例帖子
          </label>
          <div class="row" style="justify-content: space-between; margin-top: 18px">
            <button class="btn btn--ghost" @click="step = 0">上一步</button>
            <button class="btn btn--primary" @click="next">下一步</button>
          </div>
        </section>

        <section v-else-if="step === 2" class="pane">
          <h2>管理员账号</h2>
          <div class="field"><label>用户名</label><input v-model="form.admin_username" class="input" autocomplete="username" /></div>
          <div class="field"><label>邮箱</label><input v-model="form.admin_email" type="email" class="input" autocomplete="email" /></div>
          <div class="field"><label>密码</label><input v-model="form.admin_password" type="password" class="input" autocomplete="new-password" />
            <span class="faint" style="font-size: 12px">至少 10 位，建议包含大小写、数字和符号</span>
          </div>
          <div class="row" style="justify-content: space-between; margin-top: 18px">
            <button class="btn btn--ghost" @click="step = 1">上一步</button>
            <button class="btn btn--primary" @click="next">下一步</button>
          </div>
        </section>

        <section v-else class="pane">
          <h2>版本与模块</h2>
          <div class="grid grid--2" style="margin-bottom: 16px">
            <button v-for="e in editions" :key="e.key" class="edition" :class="{ on: form.edition === e.key }" @click="pickEdition(e.key)">
              <strong>{{ e.label }}</strong>
              <span class="faint">{{ e.desc }}</span>
            </button>
          </div>
          <p class="faint" style="font-size: 12.5px">可选模块（留空则按版本默认开启）：</p>
          <div class="row wrap" style="gap: 6px">
            <button v-for="[key, label] in moduleOptions" :key="key" class="chip" :class="{ on: form.modules.includes(key) }" @click="toggleModule(key)">
              {{ label }}
            </button>
          </div>
          <div class="divider" />
          <h3 style="font-size: 15px">邮件（可选）</h3>
          <div class="grid grid--2">
            <div class="field"><label>SMTP 主机</label><input v-model="form.mail_host" class="input" placeholder="smtp.example.com" /></div>
            <div class="field"><label>端口</label><input v-model.number="form.mail_port" type="number" class="input" /></div>
            <div class="field"><label>用户名</label><input v-model="form.mail_user" class="input" /></div>
            <div class="field"><label>密码</label><input v-model="form.mail_password" type="password" class="input" /></div>
          </div>
          <div class="field"><label>发件人</label><input v-model="form.mail_from" class="input" placeholder="OpenForum <no-reply@example.com>" /></div>
          <p v-if="error" class="err">{{ error }}</p>
          <div class="row" style="justify-content: space-between; margin-top: 18px">
            <button class="btn btn--ghost" @click="step = 2">上一步</button>
            <button class="btn btn--primary" :disabled="submitting" @click="submit">{{ submitting ? '安装中…' : '开始安装' }}</button>
          </div>
        </section>
      </template>
    </main>
  </div>
</template>

<style scoped>
.install {
  min-height: 100vh; padding: 22px 16px 40px;
  background:
    radial-gradient(800px 400px at 15% -10%, rgba(110, 231, 183, 0.1), transparent 60%),
    radial-gradient(700px 380px at 90% 0%, rgba(125, 211, 252, 0.08), transparent 55%),
    var(--bg);
}
.install__head { max-width: 780px; margin: 0 auto 14px; display: flex; align-items: center; justify-content: space-between; }
.brand { display: inline-flex; align-items: center; gap: 9px; font-weight: 700; font-size: 15px; }
.brand__mark { width: 28px; height: 28px; border-radius: 9px; display: grid; place-items: center; font-size: 11px; color: var(--accent-ink); background: linear-gradient(140deg, var(--accent), var(--accent-2)); }
.install__main { max-width: 780px; margin: 0 auto; padding: 24px; }
.steps { list-style: none; display: flex; gap: 6px; padding: 0; margin: 0 0 22px; flex-wrap: wrap; }
.steps li { display: flex; align-items: center; gap: 6px; font-size: 12.5px; color: var(--text-faint); padding: 6px 10px; border-radius: 999px; background: var(--bg-soft); }
.steps li.on { background: rgba(110, 231, 183, 0.12); color: var(--accent); }
.steps li.done { color: var(--text-soft); }
.steps__no { width: 18px; height: 18px; border-radius: 50%; display: grid; place-items: center; font-size: 10.5px; background: var(--bg-elev); }
.pane h2 { font-size: 20px; margin-bottom: 4px; }
.checks { list-style: none; padding: 0; margin: 14px 0; display: flex; flex-direction: column; gap: 8px; font-size: 13.5px; }
.checks li { display: flex; justify-content: space-between; padding: 9px 12px; border-radius: 9px; background: var(--bg-soft); }
.checks .ok { color: var(--accent); }
.checks .warn { color: var(--warn); }
.edition { text-align: left; display: flex; flex-direction: column; gap: 2px; padding: 12px; border-radius: 12px; border: 1px solid var(--line); background: var(--bg-soft); color: var(--text); cursor: pointer; font-size: 13px; }
.edition.on { border-color: var(--accent); background: rgba(110, 231, 183, 0.08); }
.chip { border: 1px solid var(--line); background: var(--bg-soft); color: var(--text-soft); padding: 5px 12px; border-radius: 999px; font-size: 12.5px; cursor: pointer; }
.chip.on { border-color: var(--accent); color: var(--accent); background: rgba(110, 231, 183, 0.1); }
.err { color: var(--danger); font-size: 13px; margin: 10px 0 0; }
.done { text-align: center; padding: 28px 0; display: flex; flex-direction: column; align-items: center; gap: 10px; }
.done__mark { width: 54px; height: 54px; border-radius: 50%; display: grid; place-items: center; font-size: 24px; color: var(--accent-ink); background: var(--accent); }
code { background: var(--bg-soft); padding: 1px 5px; border-radius: 5px; font-size: 12.5px; }

.key-box {
  margin: 14px 0 18px;
  padding: 12px 14px;
  border: 1px solid var(--line);
  border-radius: 10px;
  background: var(--bg-soft);
  text-align: left;
}
.key-box code {
  display: block;
  margin-top: 6px;
  font-size: 14px;
  letter-spacing: 0.5px;
}
</style>
