<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { ticketsApi } from '../api/resources'
import type { Ticket } from '../api/resources'
import { showError } from '../error'

const rows = ref<Ticket[]>([])
const total = ref(0)
const page = ref(1)
const status = ref('firing')

async function load() {
  try {
    const params: Record<string, unknown> = { page: page.value, page_size: 20 }
    if (status.value) params.status = status.value
    const res = await ticketsApi.list(params)
    rows.value = res.items
    total.value = res.pagination.total
  } catch (e) { showError(e) }
}

async function resolve(t: Ticket) {
  try { await ticketsApi.resolve(t.id); await load() } catch (e) { showError(e) }
}

onMounted(load)
</script>

<template>
  <h1 class="page-title">告警工单</h1>
  <div class="card">
    <select v-model="status" @change="page=1;load()">
      <option value="firing">firing</option>
      <option value="resolved">resolved</option>
      <option value="">全部</option>
    </select>
    <table style="margin-top:12px">
      <thead><tr><th>状态</th><th>来源</th><th>级别</th><th>标题</th><th>抑制</th><th>升级</th><th>最近通知</th><th></th></tr></thead>
      <tbody>
        <tr v-for="t in rows" :key="t.id">
          <td><span class="badge" :class="t.status === 'firing' ? 'bad' : 'ok'">{{ t.status }}</span></td>
          <td><span class="badge">{{ t.source }}</span></td>
          <td>{{ t.severity }}</td>
          <td>{{ t.title }}</td>
          <td>{{ t.suppressed_count }}</td>
          <td>{{ t.escalated_count }}</td>
          <td class="muted">{{ new Date(t.last_notified_at).toLocaleString() }}</td>
          <td><button v-if="t.status === 'firing'" class="danger" @click="resolve(t)">手动关单</button></td>
        </tr>
      </tbody>
    </table>
    <div class="pager">
      <button :disabled="page <= 1" @click="page--; load()">上一页</button>
      <span class="muted">第 {{ page }} 页 / 共 {{ total }} 条</span>
      <button :disabled="page * 20 >= total" @click="page++; load()">下一页</button>
    </div>
  </div>
</template>
