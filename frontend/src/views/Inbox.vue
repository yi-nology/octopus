<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { inboxApi } from '../api/resources'
import type { InboxItem } from '../api/resources'
import { showError } from '../error'

const rows = ref<InboxItem[]>([])
const unread = ref(0)
const total = ref(0)
const page = ref(1)
const unreadOnly = ref(false)
const source = ref('')

async function load() {
  try {
    const params: Record<string, unknown> = { page: page.value, page_size: 20 }
    if (unreadOnly.value) params.unread_only = true
    if (source.value) params.source = source.value
    const res = await inboxApi.list(params)
    rows.value = res.items
    total.value = res.pagination.total
    unread.value = res.unread_count
  } catch (e) { showError(e) }
}

async function readOne(item: InboxItem) {
  try { await inboxApi.read({ ids: [item.id] }); await load() } catch (e) { showError(e) }
}

async function readAll() {
  try { await inboxApi.read({ all: true }); await load() } catch (e) { showError(e) }
}

onMounted(load)
</script>

<template>
  <h1 class="page-title">收件箱 <span class="badge warn">未读 {{ unread }}</span></h1>
  <div class="card">
    <label style="margin-right:12px"><input type="checkbox" v-model="unreadOnly" @change="page=1;load()" /> 仅未读</label>
    <select v-model="source" @change="page=1;load()">
      <option value="">全部来源</option>
      <option value="prometheus">prometheus</option>
      <option value="zeus">zeus</option>
      <option value="agent">agent</option>
    </select>
    <button style="margin-left:8px" @click="readAll">全部已读</button>
    <table style="margin-top:12px">
      <thead><tr><th>状态</th><th>来源</th><th>级别</th><th>标题</th><th>内容</th><th>时间</th><th></th></tr></thead>
      <tbody>
        <tr v-for="i in rows" :key="i.id" :style="i.read_at ? '' : 'font-weight:600'">
          <td><span class="badge" :class="i.read_at ? '' : 'warn'">{{ i.read_at ? '已读' : '未读' }}</span></td>
          <td><span class="badge">{{ i.source }}</span></td>
          <td>{{ i.priority }}</td>
          <td>{{ i.title }}</td>
          <td class="muted">{{ i.content.slice(0, 60) }}</td>
          <td class="muted">{{ new Date(i.created_at).toLocaleString() }}</td>
          <td><button v-if="!i.read_at" @click="readOne(i)">已读</button></td>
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
