<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { webhooksApi } from '../api/resources'
import type { OutboundWebhook } from '../api/resources'
import { showError } from '../error'

const rows = ref<OutboundWebhook[]>([])
const total = ref(0)
const page = ref(1)
const showForm = ref(false)
const createdSecret = ref('')
const testResult = ref('')
const form = reactive({ url: '', on_success: true, on_failure: true, allow_loopback: false })

function copySecret() {
  window.navigator.clipboard?.writeText(createdSecret.value)
}

async function load() {
  try {
    const res = await webhooksApi.list({ page: page.value, page_size: 20 })
    rows.value = res.items
    total.value = res.pagination.total
  } catch (e) { showError(e) }
}

function openCreate() {
  createdSecret.value = ''
  Object.assign(form, { url: '', on_success: true, on_failure: true, allow_loopback: false })
  showForm.value = true
}

async function save() {
  try {
    const res = await webhooksApi.create({ ...form })
    createdSecret.value = res.secret
    showForm.value = false
    await load()
  } catch (e) { showError(e) }
}

async function toggle(w: OutboundWebhook) {
  try {
    await webhooksApi.update(w.id, { ...w, enabled: !w.enabled })
    await load()
  } catch (e) { showError(e) }
}

async function del(w: OutboundWebhook) {
  if (!confirm(`删除回调 ${w.url}？`)) return
  try { await webhooksApi.delete(w.id); await load() } catch (e) { showError(e) }
}

async function test(w: OutboundWebhook) {
  try {
    const res = await webhooksApi.test(w.id)
    testResult.value = res.ok ? `✓ ${w.url} → HTTP ${res.upstream_status}` : `✗ ${w.url} → HTTP ${res.upstream_status}`
  } catch (e) { showError(e) }
}

async function rotateSecret(w: OutboundWebhook) {
  if (!confirm(`轮换 ${w.url} 的签名密钥？旧密钥将立即失效。`)) return
  try {
    const res = await webhooksApi.rotateSecret(w.id)
    createdSecret.value = res.secret
    await load()
  } catch (e) { showError(e) }
}

onMounted(load)
</script>

<template>
  <h1 class="page-title">回调 Webhook</h1>
  <p class="muted" style="margin-bottom:12px">
    投递终态（succeeded / failed）反向 POST 到你的地址：签名头
    <code>X-Octopus-Signature: sha256=HMAC-SHA256(body, secret)</code>、
    <code>X-Octopus-Event</code>、<code>X-Octopus-Delivery</code>；失败自动重试（5xx/网络，最多 3 次），4xx 不重试。
  </p>

  <div class="card" v-if="createdSecret">
    <strong>签名密钥（仅显示一次，请妥善保存）：</strong>
    <code>{{ createdSecret }}</code>
    <button style="margin-left:8px" @click="copySecret">复制</button>
  </div>

  <div class="card">
    <div style="display:flex;justify-content:space-between;align-items:center">
      <strong>订阅列表（{{ total }}）</strong>
      <button @click="openCreate">新建回调</button>
    </div>
    <table>
      <thead><tr><th>URL</th><th>事件</th><th>内网回环</th><th>状态</th><th>操作</th></tr></thead>
      <tbody>
        <tr v-for="w in rows" :key="w.id">
          <td style="word-break:break-all">{{ w.url }}</td>
          <td>
            <span class="badge" v-if="w.on_success">succeeded</span>
            <span class="badge" v-if="w.on_failure">failed</span>
          </td>
          <td>{{ w.allow_loopback ? '允许' : '拒绝' }}</td>
          <td>
            <span class="badge" :style="w.enabled ? '' : 'opacity:.4'">{{ w.enabled ? '启用' : '停用' }}</span>
            <span class="muted" v-if="!w.has_secret">（无密钥）</span>
          </td>
          <td style="white-space:nowrap">
            <button @click="test(w)">测试</button>
            <button @click="rotateSecret(w)">轮换密钥</button>
            <button @click="toggle(w)">{{ w.enabled ? '停用' : '启用' }}</button>
            <button @click="del(w)">删除</button>
          </td>
        </tr>
        <tr v-if="!rows.length"><td colspan="5" class="muted">暂无回调订阅</td></tr>
      </tbody>
    </table>
    <p class="muted" v-if="testResult" style="margin-top:8px">{{ testResult }}</p>
  </div>

  <div class="card" v-if="showForm">
    <h3 style="margin-bottom:8px">新建回调</h3>
    <div class="field"><label>目标 URL（http/https）</label><input v-model="form.url" placeholder="https://ci.example.com/octopus-callback" /></div>
    <div class="field">
      <label><input type="checkbox" v-model="form.on_success" /> send.succeeded</label>
      <label style="margin-left:16px"><input type="checkbox" v-model="form.on_failure" /> send.failed</label>
    </div>
    <div class="field">
      <label><input type="checkbox" v-model="form.allow_loopback" /> 允许回环/内网地址（本机 n8n 等，生产慎开）</label>
    </div>
    <button @click="save">创建</button>
    <button style="margin-left:8px" @click="showForm = false">取消</button>
  </div>
</template>
