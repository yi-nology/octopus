<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { templatesApi } from '../api/resources'
import type { Template } from '../api/resources'
import { showError } from '../error'

const rows = ref<Template[]>([])
const total = ref(0)
const page = ref(1)
const showForm = ref(false)
const editing = ref<Template | null>(null)
const form = reactive({ name: '', description: '', content: '', variables: '' })

async function load() {
  try {
    const res = await templatesApi.list({ page: page.value, page_size: 20 })
    rows.value = res.items
    total.value = res.pagination.total
  } catch (e) { showError(e) }
}

function openCreate() {
  editing.value = null
  Object.assign(form, { name: '', description: '', content: '', variables: '' })
  showForm.value = true
}

function openEdit(t: Template) {
  editing.value = t
  Object.assign(form, {
    name: t.name, description: t.description, content: t.content,
    variables: t.variables.join(','),
  })
  showForm.value = true
}

async function save() {
  const body = {
    name: form.name, description: form.description, content: form.content,
    variables: form.variables.split(/[,,]/).map((s) => s.trim()).filter(Boolean),
  }
  try {
    if (editing.value) await templatesApi.update(editing.value.id, body)
    else await templatesApi.create(body)
    showForm.value = false
    await load()
  } catch (e) { showError(e) }
}

async function archive(t: Template) {
  if (!confirm(`归档模板 ${t.name}？`)) return
  try { await templatesApi.archive(t.id); await load() } catch (e) { showError(e) }
}

onMounted(load)
</script>

<template>
  <h1 class="page-title">消息模板</h1>
  <div class="card">
    <button class="primary" @click="openCreate">新建模板</button>
    <table style="margin-top:12px">
      <thead><tr><th>名称</th><th>变量</th><th>版本</th><th>状态</th><th></th></tr></thead>
      <tbody>
        <tr v-for="t in rows" :key="t.id">
          <td>{{ t.name }}</td>
          <td class="muted">{{ t.variables.join(', ') }}</td>
          <td>v{{ t.version }}</td>
          <td><span class="badge" :class="t.status === 'enabled' ? 'ok' : 'warn'">{{ t.status }}</span></td>
          <td>
            <button @click="openEdit(t)">编辑</button>
            <button class="danger" @click="archive(t)">归档</button>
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
    <h2 style="margin-top:0">{{ editing ? '编辑模板' : '新建模板' }}</h2>
    <div class="field"><label>名称</label><input v-model="form.name" /></div>
    <div class="field"><label>描述</label><input v-model="form.description" /></div>
    <div class="field"><label>内容（Go Template 语法：点号引用变量，如 .title / .version）</label><textarea v-model="form.content" rows="6" /></div>
    <div class="field"><label>变量（逗号分隔）</label><input v-model="form.variables" placeholder="title,version" /></div>
    <button class="primary" @click="save">保存</button>
    <button @click="showForm = false">取消</button>
  </div>
</template>
