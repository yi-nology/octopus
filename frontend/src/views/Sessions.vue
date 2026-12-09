<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { sessionsApi } from '../api/resources'
import type { AgentSession } from '../api/resources'
import { showError } from '../error'

const rows = ref<AgentSession[]>([])
const total = ref(0)
const page = ref(1)
const state = ref('')

const denyTarget = ref<AgentSession | null>(null)
const denyReason = ref('')

async function load() {
  try {
    const params: Record<string, unknown> = { page: page.value, page_size: 20 }
    if (state.value) params.state = state.value
    const res = await sessionsApi.list(params)
    rows.value = res.items
    total.value = res.pagination.total
  } catch (e) { showError(e) }
}

async function confirm(s: AgentSession, action: string, reason?: string) {
  try {
    const res = await sessionsApi.confirm(s.id, { action, reason })
    window.dispatchEvent(new CustomEvent('octopus-error', { detail: res.reply }))
    denyTarget.value = null
    denyReason.value = ''
    await load()
  } catch (e) { showError(e) }
}

onMounted(load)
</script>

<template>
  <h1 class="page-title">Agent 会话</h1>
  <div class="card">
    <select v-model="state" @change="page=1;load()">
      <option value="">全部状态</option>
      <option value="waiting_permission">waiting_permission</option>
      <option value="waiting_input">waiting_input</option>
      <option value="running">running</option>
      <option value="done">done</option>
      <option value="error">error</option>
    </select>
    <table style="margin-top:12px">
      <thead><tr><th>状态</th><th>优先级</th><th>Agent</th><th>事件</th><th>消息</th><th>确认人</th><th>时间</th><th></th></tr></thead>
      <tbody>
        <tr v-for="s in rows" :key="s.id">
          <td><span class="badge" :class="s.state.startsWith('waiting') ? 'warn' : s.state === 'error' ? 'bad' : ''">{{ s.state }}</span></td>
          <td>{{ s.priority }}</td>
          <td><span class="badge">{{ s.agent }}</span></td>
          <td>{{ s.last_event }}</td>
          <td class="muted">{{ s.last_message.slice(0, 50) }}</td>
          <td>{{ s.acked_by || '-' }} <span v-if="s.ack_reason" class="muted">（{{ s.ack_reason }}）</span></td>
          <td class="muted">{{ new Date(s.last_event_at).toLocaleString() }}</td>
          <td v-if="s.state.startsWith('waiting')">
            <button class="primary" @click="confirm(s, 'approve')">放行</button>
            <button class="danger" @click="denyTarget = s">拒绝</button>
            <button @click="confirm(s, 'done')">结束</button>
          </td>
          <td v-else></td>
        </tr>
      </tbody>
    </table>
    <div class="pager">
      <button :disabled="page <= 1" @click="page--; load()">上一页</button>
      <span class="muted">第 {{ page }} 页 / 共 {{ total }} 条</span>
      <button :disabled="page * 20 >= total" @click="page++; load()">下一页</button>
    </div>
  </div>

  <div v-if="denyTarget" class="card">
    <h2 style="margin-top:0">拒绝会话 {{ denyTarget.id }}</h2>
    <div class="field"><label>原因</label><input v-model="denyReason" /></div>
    <button class="danger" @click="confirm(denyTarget, 'deny', denyReason)">确认拒绝</button>
    <button @click="denyTarget = null">取消</button>
  </div>
</template>
