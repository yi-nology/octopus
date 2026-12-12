<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { sendsApi, channelsApi, templatesApi, mediaApi } from '../api/resources'
import type { SendJob, SendAttempt, Channel, Template, MediaAsset } from '../api/resources'
import { showError } from '../error'

const rows = ref<SendJob[]>([])
const total = ref(0)
const page = ref(1)
const status = ref('')
const detail = ref<(SendJob & { attempts: SendAttempt[] }) | null>(null)
const channels = ref<Channel[]>([])
const templates = ref<Template[]>([])
const showQuick = ref(false)
const showSend = ref(false)
const quick = reactive({ channel_id: '', content: '', media_id: '' })
const full = reactive({ channel_id: '', template_id: '', variables: '{}', media_id: '' })

async function load() {
  try {
    const params: Record<string, unknown> = { page: page.value, page_size: 20 }
    if (status.value) params.status = status.value
    const res = await sendsApi.list(params)
    rows.value = res.items
    total.value = res.pagination.total
  } catch (e) { showError(e) }
}

async function openDetail(job: SendJob) {
  try { detail.value = await sendsApi.get(job.id) } catch (e) { showError(e) }
}

const mediaList = ref<MediaAsset[]>([])

async function loadMedia() {
  try { mediaList.value = (await mediaApi.list({ page_size: 50 })).items } catch { /* 附件列表失败不阻断发送 */ }
}

async function uploadMedia(e: Event) {
  const input = e.target as HTMLInputElement
  const file = input.files?.[0]
  if (!file) return
  try {
    const asset = await mediaApi.upload(file)
    quick.media_id = asset.id
    await loadMedia()
    input.value = ''
  } catch (err) { showError(err) }
}

async function quickSend() {
  try {
    await sendsApi.quick(quick)
    showQuick.value = false
    await load()
  } catch (e) { showError(e) }
}

async function fullSend() {
  let vars: Record<string, unknown> = {}
  try { vars = JSON.parse(full.variables || '{}') } catch { /* 保持空 */ }
  try {
    await sendsApi.send({ channel_id: full.channel_id, template_id: full.template_id, variables: vars, media_id: full.media_id || undefined })
    showSend.value = false
    await load()
  } catch (e) { showError(e) }
}

async function loadRefs() {
  try {
    channels.value = (await channelsApi.list({ page_size: 200 })).items
    templates.value = (await templatesApi.list({ page_size: 200 })).items
  } catch (e) { showError(e) }
}

onMounted(() => { load(); loadRefs(); loadMedia() })
</script>

<template>
  <h1 class="page-title">发送</h1>
  <div class="card">
    <button class="primary" @click="showQuick = true">快捷发送</button>
    <button @click="showSend = true">模板发送</button>
    <select v-model="status" style="margin-left:8px" @change="page = 1; load()">
      <option value="">全部状态</option>
      <option value="pending">pending</option>
      <option value="processing">processing</option>
      <option value="succeeded">succeeded</option>
      <option value="failed">failed</option>
    </select>
    <table style="margin-top:12px">
      <thead><tr><th>ID</th><th>状态</th><th>尝试</th><th>错误码</th><th>创建时间</th><th></th></tr></thead>
      <tbody>
        <tr v-for="j in rows" :key="j.id">
          <td><code>{{ j.id.slice(0, 12) }}…</code></td>
          <td><span class="badge" :class="j.status === 'succeeded' ? 'ok' : j.status === 'failed' ? 'bad' : 'warn'">{{ j.status }}</span></td>
          <td>{{ j.attempt_count }}</td>
          <td>{{ j.last_error_code || '-' }}</td>
          <td class="muted">{{ new Date(j.created_at).toLocaleString() }}</td>
          <td><button @click="openDetail(j)">详情</button></td>
        </tr>
      </tbody>
    </table>
    <div class="pager">
      <button :disabled="page <= 1" @click="page--; load()">上一页</button>
      <span class="muted">第 {{ page }} 页 / 共 {{ total }} 条</span>
      <button :disabled="page * 20 >= total" @click="page++; load()">下一页</button>
    </div>
  </div>

  <div v-if="showQuick" class="card">
    <h2 style="margin-top:0">快捷发送</h2>
    <div class="field"><label>通道</label>
      <select v-model="quick.channel_id"><option v-for="c in channels" :key="c.id" :value="c.id">{{ c.name }}</option></select>
    </div>
    <div class="field"><label>内容</label><textarea v-model="quick.content" /></div>
    <div class="field"><label>附件（可选，≤5MiB）</label>
      <input type="file" @change="uploadMedia" />
      <select v-model="quick.media_id" style="margin-top:6px">
        <option value="">无附件</option>
        <option v-for="m in mediaList" :key="m.id" :value="m.id">{{ m.filename }}（{{ Math.round(m.size / 1024) }}KB）</option>
      </select>
    </div>
    <button class="primary" @click="quickSend">发送（202 入队）</button>
    <button @click="showQuick = false">取消</button>
  </div>

  <div v-if="showSend" class="card">
    <h2 style="margin-top:0">模板发送</h2>
    <div class="field"><label>通道</label>
      <select v-model="full.channel_id"><option v-for="c in channels" :key="c.id" :value="c.id">{{ c.name }}</option></select>
    </div>
    <div class="field"><label>模板</label>
      <select v-model="full.template_id"><option v-for="t in templates" :key="t.id" :value="t.id">{{ t.name }}</option></select>
    </div>
    <div class="field"><label>变量（JSON）</label><textarea v-model="full.variables" /></div>
    <div class="field"><label>附件（可选）</label>
      <select v-model="full.media_id">
        <option value="">无附件</option>
        <option v-for="m in mediaList" :key="m.id" :value="m.id">{{ m.filename }}</option>
      </select>
    </div>
    <button class="primary" @click="fullSend">发送（202 入队）</button>
    <button @click="showSend = false">取消</button>
  </div>

  <div v-if="detail" class="card">
    <h2 style="margin-top:0">任务详情 {{ detail.id }}</h2>
    <p>状态 <span class="badge">{{ detail.status }}</span> · 尝试 {{ detail.attempt_count }} 次</p>
    <table>
      <thead><tr><th>#</th><th>结果</th><th>HTTP</th><th>耗时</th><th>错误</th><th>响应</th></tr></thead>
      <tbody>
        <tr v-for="a in detail.attempts" :key="a.attempt_no">
          <td>{{ a.attempt_no }}</td>
          <td><span class="badge" :class="a.status === 'success' ? 'ok' : 'bad'">{{ a.status }}</span></td>
          <td>{{ a.http_status ?? '-' }}</td>
          <td>{{ a.duration_ms }}ms</td>
          <td>{{ a.error_code || '-' }}</td>
          <td class="muted">{{ (a.response_excerpt || '').slice(0, 80) }}</td>
        </tr>
      </tbody>
    </table>
    <button @click="detail = null">关闭</button>
  </div>
</template>
