<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { channelsApi, botsApi } from '../api/resources'
import type { Channel, Manifest } from '../api/resources'
import { showError } from '../error'

const rows = ref<Channel[]>([])
const total = ref(0)
const page = ref(1)
const manifests = ref<Manifest[]>([])
const showForm = ref(false)
const editing = ref<Channel | null>(null)

const form = reactive<{ name: string; type: string; config: Record<string, unknown> }>({
  name: '', type: '', config: {},
})

async function load() {
  try {
    const res = await channelsApi.list({ page: page.value, page_size: 20 })
    rows.value = res.items
    total.value = res.pagination.total
  } catch (e) { showError(e) }
}

async function loadManifests() {
  try { manifests.value = await botsApi.list() } catch (e) { showError(e) }
}

function manifest(): Manifest | undefined {
  return manifests.value.find((m) => m.name === form.type)
}

function openCreate() {
  editing.value = null
  form.name = ''
  form.type = manifests.value[0]?.name || ''
  form.config = {}
  showForm.value = true
}

function openEdit(ch: Channel) {
  editing.value = ch
  form.name = ch.name
  form.type = ch.type
  form.config = { ...ch.config }
  showForm.value = true
}

async function save() {
  try {
    if (editing.value) {
      await channelsApi.update(editing.value.id, { name: form.name, config: form.config })
    } else {
      await channelsApi.create({ name: form.name, type: form.type, config: form.config })
    }
    showForm.value = false
    await load()
  } catch (e) { showError(e) }
}

async function archive(ch: Channel) {
  if (!confirm(`归档通道 ${ch.name}？`)) return
  try { await channelsApi.archive(ch.id); await load() } catch (e) { showError(e) }
}

async function test(ch: Channel) {
  try {
    await channelsApi.test(ch.id)
    window.dispatchEvent(new CustomEvent('octopus-error', { detail: `通道 ${ch.name} 配置校验通过` }))
  } catch (e) { showError(e) }
}

onMounted(() => { load(); loadManifests() })
</script>

<template>
  <h1 class="page-title">通道管理</h1>
  <div class="card">
    <button class="primary" @click="openCreate">新建通道</button>
    <table style="margin-top:12px">
      <thead><tr><th>名称</th><th>类型</th><th>状态</th><th>配置</th><th></th></tr></thead>
      <tbody>
        <tr v-for="ch in rows" :key="ch.id">
          <td>{{ ch.name }}</td>
          <td><span class="badge">{{ ch.type }}</span></td>
          <td><span class="badge" :class="ch.status === 'enabled' ? 'ok' : 'warn'">{{ ch.status }}</span></td>
          <td class="muted">{{ Object.keys(ch.config).join(', ') }}</td>
          <td>
            <button @click="test(ch)">校验</button>
            <button @click="openEdit(ch)">编辑</button>
            <button class="danger" @click="archive(ch)">归档</button>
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
    <h2 style="margin-top:0">{{ editing ? '编辑通道' : '新建通道' }}</h2>
    <div class="field">
      <label>名称</label>
      <input v-model="form.name" />
    </div>
    <div class="field" v-if="!editing">
      <label>类型（由 WASM bot manifest 提供）</label>
      <select v-model="form.type">
        <option v-for="m in manifests" :key="m.name" :value="m.name">{{ m.display_name }}（{{ m.name }}）</option>
      </select>
    </div>
    <div class="field" v-for="f in manifest()?.config || []" :key="f.key">
      <label>{{ f.label || f.key }}<span v-if="f.required" class="badge warn">必填</span>
        <span class="muted">（{{ f.type }}<span v-if="manifest()?.secret_fields.includes(f.key)">，加密存储</span>）</span></label>
      <select v-if="f.type === 'select'" v-model="(form.config[f.key] as string)">
        <option v-for="o in f.options || []" :key="o" :value="o">{{ o }}</option>
      </select>
      <textarea v-else-if="f.type === 'json'" v-model="(form.config[f.key] as string)"
        placeholder='{"Header":"value"}'></textarea>
      <input v-else :type="f.type === 'password' ? 'password' : 'text'" v-model="(form.config[f.key] as string)" />
    </div>
    <button class="primary" @click="save">保存</button>
    <button @click="showForm = false">取消</button>
  </div>
</template>
