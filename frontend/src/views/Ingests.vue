<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { ingestsApi, channelsApi } from '../api/resources'
import type { Ingest, Channel } from '../api/resources'
import { showError } from '../error'

const rows = ref<Ingest[]>([])
const total = ref(0)
const page = ref(1)
const channels = ref<Channel[]>([])
const showForm = ref(false)
const form = reactive({ name: '', source: 'prometheus', targets: [] as string[], rules: '[]' })
const newToken = ref('')

async function load() {
  try {
    const res = await ingestsApi.list({ page: page.value, page_size: 20 })
    rows.value = res.items
    total.value = res.pagination.total
  } catch (e) { showError(e) }
}

async function create() {
  let rules: unknown
  try { rules = JSON.parse(form.rules || '[]') } catch { rules = [] }
  try {
    const res = await ingestsApi.create({ name: form.name, source: form.source, config: { targets: form.targets, rules } })
    newToken.value = res.token
    showForm.value = false
    await load()
  } catch (e) { showError(e) }
}

async function rotate(ing: Ingest) {
  try {
    const res = await ingestsApi.rotateToken(ing.id)
    newToken.value = res.token
    await load()
  } catch (e) { showError(e) }
}

async function archive(ing: Ingest) {
  if (!confirm(`归档接入端点 ${ing.name}？`)) return
  try { await ingestsApi.archive(ing.id); await load() } catch (e) { showError(e) }
}

function copy(text: string) {
  navigator.clipboard.writeText(location.origin + text)
  window.dispatchEvent(new CustomEvent('octopus-error', { detail: '接入地址已复制' }))
}

async function loadChannels() {
  try { channels.value = (await channelsApi.list({ page_size: 200 })).items } catch (e) { showError(e) }
}

onMounted(() => { load(); loadChannels() })
</script>

<template>
  <h1 class="page-title">接入端点</h1>
  <div class="card" v-if="newToken">
    <strong>新 token（仅此一次展示）：</strong>
    <code>{{ newToken }}</code>
    <button style="margin-left:8px" @click="copy('/api/v1/ingest/' + newToken)">复制完整接入地址</button>
  </div>
  <div class="card">
    <button class="primary" @click="showForm = true">新建接入端点</button>
    <table style="margin-top:12px">
      <thead><tr><th>名称</th><th>来源</th><th>状态</th><th>接入地址</th><th></th></tr></thead>
      <tbody>
        <tr v-for="i in rows" :key="i.id">
          <td>{{ i.name }}</td>
          <td><span class="badge">{{ i.source }}</span></td>
          <td><span class="badge" :class="i.status === 'enabled' ? 'ok' : 'warn'">{{ i.status }}</span></td>
          <td><code>{{ i.endpoint }}</code> <button @click="copy(i.endpoint)">复制</button></td>
          <td>
            <button @click="rotate(i)">轮换 token</button>
            <button class="danger" @click="archive(i)">归档</button>
          </td>
        </tr>
      </tbody>
    </table>
    <div class="pager">
      <button :disabled="page <= 1" @click="page--; load()">上一页</button>
      <span class="muted">第 {{ page }} 页 / 共 {{ total }} 条</span>
      <button :disabled="page * 20 >= total" @click="page++; load()">下一页</button>
    </div>
  </div>

  <div v-if="showForm" class="card">
    <h2 style="margin-top:0">新建接入端点</h2>
    <div class="field"><label>名称</label><input v-model="form.name" /></div>
    <div class="field"><label>来源</label>
      <select v-model="form.source">
        <option value="prometheus">prometheus（Alertmanager/Grafana）</option>
        <option value="zeus">zeus 任务告警</option>
        <option value="agent">智能体</option>
        <option value="generic">通用事件（JSON/文本，任意脚本可推）</option>
      </select>
      <p v-if="form.source === 'generic'" class="muted" style="margin:4px 0 0;font-size:12px">
        方言直推（同一 token）：<code>PUT/POST /api/v1/ingest-ntfy/&lt;token&gt;</code>（ntfy 客户端 base-url+topic）、
        <code>POST /api/v1/ingest-slack/&lt;token&gt;</code>（Slack Incoming Webhook 替换）
      </p>
    </div>
    <div class="field"><label>默认目标通道（多选）</label>
      <select multiple v-model="form.targets" style="min-height:80px">
        <option v-for="c in channels" :key="c.id" :value="c.id">{{ c.name }}（{{ c.type }}）</option>
      </select>
    </div>
    <div class="field"><label>路由规则（JSON 数组，可选）</label>
      <textarea v-model="form.rules" placeholder='[{"name":"crit","match":{"severity":["critical"]},"actions":[{"channels":["01J..."]}]}]' />
    </div>
    <button class="primary" @click="create">创建</button>
    <button @click="showForm = false">取消</button>
  </div>
</template>
