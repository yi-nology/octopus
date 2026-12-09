<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { apikeysApi } from '../api/resources'
import type { ApiKey } from '../api/resources'
import { showError } from '../error'

const rows = ref<ApiKey[]>([])
const total = ref(0)
const page = ref(1)
const showForm = ref(false)
const name = ref('')
const rate = ref(0)
const newSecret = ref('')

async function load() {
  try {
    const res = await apikeysApi.list({ page: page.value, page_size: 20 })
    rows.value = res.items
    total.value = res.pagination.total
  } catch (e) { showError(e) }
}

async function create() {
  try {
    const res = await apikeysApi.create({ name: name.value, rate_limit_per_min: rate.value })
    newSecret.value = res.secret
    showForm.value = false
    name.value = ''
    await load()
  } catch (e) { showError(e) }
}

async function toggle(k: ApiKey) {
  try { await apikeysApi.update(k.id, { enabled: !k.enabled }); await load() } catch (e) { showError(e) }
}

async function del(k: ApiKey) {
  if (!confirm(`删除 API Key ${k.name}？`)) return
  try { await apikeysApi.delete(k.id); await load() } catch (e) { showError(e) }
}

function copy(text: string) {
  navigator.clipboard.writeText(text)
  window.dispatchEvent(new CustomEvent('octopus-error', { detail: '已复制' }))
}

onMounted(load)
</script>

<template>
  <h1 class="page-title">API 密钥</h1>
  <div class="card" v-if="newSecret">
    <strong>密钥明文（仅此一次展示，请立即保存）：</strong>
    <code>{{ newSecret }}</code>
    <button style="margin-left:8px" @click="copy(newSecret)">复制</button>
  </div>
  <div class="card">
    <button class="primary" @click="showForm = true">新建密钥</button>
    <table style="margin-top:12px">
      <thead><tr><th>名称</th><th>前缀</th><th>配额</th><th>状态</th><th>最近使用</th><th></th></tr></thead>
      <tbody>
        <tr v-for="k in rows" :key="k.id">
          <td>{{ k.name }}</td>
          <td><code>{{ k.key_prefix }}…</code></td>
          <td>{{ k.rate_limit_per_min }}/min</td>
          <td><span class="badge" :class="k.enabled ? 'ok' : 'bad'">{{ k.enabled ? '启用' : '停用' }}</span></td>
          <td class="muted">{{ k.last_used_at ? new Date(k.last_used_at).toLocaleString() : '从未' }}</td>
          <td>
            <button @click="toggle(k)">{{ k.enabled ? '停用' : '启用' }}</button>
            <button class="danger" @click="del(k)">删除</button>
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
    <h2 style="margin-top:0">新建密钥</h2>
    <div class="field"><label>名称</label><input v-model="name" /></div>
    <div class="field"><label>限流配额（次/分钟，0 = 默认 60）</label><input v-model.number="rate" type="number" /></div>
    <button class="primary" @click="create">创建</button>
    <button @click="showForm = false">取消</button>
  </div>
</template>
