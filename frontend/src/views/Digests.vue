<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { digestsApi, channelsApi, templatesApi } from '../api/resources'
import type { DigestConfig, Channel, Template } from '../api/resources'
import { showError } from '../error'

const rows = ref<DigestConfig[]>([])
const total = ref(0)
const page = ref(1)
const channels = ref<Channel[]>([])
const templates = ref<Template[]>([])
const showForm = ref(false)
const editing = ref<DigestConfig | null>(null)
const form = reactive({ name: '', channel_id: '', template_id: '', window_hours: 24, enabled: true })

async function load() {
  try {
    const res = await digestsApi.list({ page: page.value, page_size: 20 })
    rows.value = res.items
    total.value = res.pagination.total
  } catch (e) { showError(e) }
}

function openCreate() {
  editing.value = null
  Object.assign(form, { name: '', channel_id: '', template_id: '', window_hours: 24, enabled: true })
  showForm.value = true
}

function openEdit(d: DigestConfig) {
  editing.value = d
  Object.assign(form, {
    name: d.name, channel_id: d.channel_id, template_id: d.template_id || '',
    window_hours: d.window_hours, enabled: d.enabled,
  })
  showForm.value = true
}

async function save() {
  try {
    if (editing.value) await digestsApi.update(editing.value.id, form)
    else await digestsApi.create(form)
    showForm.value = false
    await load()
  } catch (e) { showError(e) }
}

async function del(d: DigestConfig) {
  if (!confirm(`删除 digest 配置 ${d.name}？`)) return
  try { await digestsApi.delete(d.id); await load() } catch (e) { showError(e) }
}

async function loadRefs() {
  try {
    channels.value = (await channelsApi.list({ page_size: 200 })).items
    templates.value = (await templatesApi.list({ page_size: 200 })).items
  } catch (e) { showError(e) }
}

onMounted(() => { load(); loadRefs() })
</script>

<template>
  <h1 class="page-title">Digest 摘要任务</h1>
  <div class="card">
    <button class="primary" @click="openCreate">新建配置</button>
    <table style="margin-top:12px">
      <thead><tr><th>名称</th><th>窗口</th><th>启用</th><th>上次执行</th><th></th></tr></thead>
      <tbody>
        <tr v-for="d in rows" :key="d.id">
          <td>{{ d.name }}</td>
          <td>{{ d.window_hours }}h</td>
          <td><span class="badge" :class="d.enabled ? 'ok' : ''">{{ d.enabled ? '是' : '否' }}</span></td>
          <td class="muted">{{ d.last_digest_at ? new Date(d.last_digest_at).toLocaleString() : '未执行' }}</td>
          <td>
            <button @click="openEdit(d)">编辑</button>
            <button class="danger" @click="del(d)">删除</button>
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
    <h2 style="margin-top:0">{{ editing ? '编辑配置' : '新建配置' }}</h2>
    <div class="field"><label>名称</label><input v-model="form.name" /></div>
    <div class="field"><label>摘要发送通道</label>
      <select v-model="form.channel_id"><option value="" disabled>选择通道</option>
        <option v-for="c in channels" :key="c.id" :value="c.id">{{ c.name }}</option></select>
    </div>
    <div class="field"><label>摘要模板（可选，默认内置文案）</label>
      <select v-model="form.template_id"><option value="">内置默认</option>
        <option v-for="t in templates" :key="t.id" :value="t.id">{{ t.name }}</option></select>
    </div>
    <div class="field"><label>聚合窗口（小时）</label><input v-model.number="form.window_hours" type="number" /></div>
    <div class="field"><label><input type="checkbox" v-model="form.enabled" /> 启用</label></div>
    <button class="primary" @click="save">保存</button>
    <button @click="showForm = false">取消</button>
  </div>
</template>
