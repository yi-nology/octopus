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

const showPreview = ref(false)
const previewValues = ref('')
const previewRendered = ref('')
const previewError = ref('')

async function preview() {
  previewRendered.value = ''
  previewError.value = ''
  let values: Record<string, unknown> = {}
  if (previewValues.value.trim()) {
    try { values = JSON.parse(previewValues.value) } catch {
      previewError.value = '变量必须是合法 JSON，如 {"title":"告警"}'
      return
    }
  }
  try {
    const res = await templatesApi.preview({ content: form.content, values })
    previewRendered.value = res.rendered
  } catch (e) {
    // 渲染错误（缺变量/语法）走 400 包络，直接展示后端信息
    previewError.value = (e as any)?.message || String(e)
  }
}

async function exportTemplate(t: Template) {
  try {
    const res = await templatesApi.export(t.id)
    const blob = new Blob([JSON.stringify(res.template, null, 2)], { type: 'application/json' })
    const a = document.createElement('a')
    a.href = URL.createObjectURL(blob)
    a.download = `${t.name || t.id}.json`
    a.click()
    URL.revokeObjectURL(a.href)
  } catch (e) { showError(e) }
}

async function importTemplate(e: Event) {
  const input = e.target as HTMLInputElement
  const file = input.files?.[0]
  if (!file) return
  try {
    const parsed = JSON.parse(await file.text())
    await templatesApi.create({
      name: parsed.name || file.name.replace(/\.json$/, ''),
      description: parsed.description || '',
      content: parsed.content || '',
      variables: Array.isArray(parsed.variables) ? parsed.variables : [],
    })
    await load()
    input.value = ''
  } catch (err) { showError(err) }
}

async function archive(t: Template) {
  if (!confirm(`归档模板 ${t.name}？`)) return
  try { await templatesApi.archive(t.id); await load() } catch (e) { showError(e) }
}

async function toggleVisibility(t: Template) {
  const next = t.visibility === 'public' ? 'private' : 'public'
  try {
    await templatesApi.update(t.id, { visibility: next })
    await load()
  } catch (e) { showError(e) }
}

// ---- 模板市场 ----
const marketRows = ref<Template[]>([])
const marketTotal = ref(0)
const marketPage = ref(1)
const showMarket = ref(false)

async function loadMarket() {
  try {
    const res = await templatesApi.market({ page: marketPage.value, page_size: 10 })
    marketRows.value = res.items
    marketTotal.value = res.pagination.total
  } catch (e) { showError(e) }
}

async function openMarket() {
  showMarket.value = !showMarket.value
  if (showMarket.value) await loadMarket()
}

async function importFromMarket(t: Template) {
  try {
    await templatesApi.importFromMarket(t.id)
    await load()
    alert(`已导入「${t.name}」到我的模板`)
  } catch (e) { showError(e) }
}

onMounted(load)
</script>

<template>
  <h1 class="page-title">消息模板</h1>
  <div class="card">
    <button class="primary" @click="openCreate">新建模板</button>
    <label class="button" style="margin-left:8px">导入模板 JSON<input type="file" accept="application/json" style="display:none" @change="importTemplate" /></label>
    <table style="margin-top:12px">
      <thead><tr><th>名称</th><th>变量</th><th>版本</th><th>状态</th><th>可见性</th><th></th></tr></thead>
      <tbody>
        <tr v-for="t in rows" :key="t.id">
          <td>{{ t.name }}</td>
          <td class="muted">{{ t.variables.join(', ') }}</td>
          <td>v{{ t.version }}</td>
          <td><span class="badge" :class="t.status === 'enabled' ? 'ok' : 'warn'">{{ t.status }}</span></td>
          <td>
            <span class="badge" :class="t.visibility === 'public' ? 'ok' : ''">
              {{ t.visibility === 'public' ? '市场' : '私有' }}
            </span>
          </td>
          <td>
            <button @click="openEdit(t)">编辑</button>
            <button @click="exportTemplate(t)">导出</button>
            <button @click="toggleVisibility(t)">{{ t.visibility === 'public' ? '取消发布' : '发布' }}</button>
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

  <div class="card">
    <button class="primary" @click="openMarket">{{ showMarket ? '收起模板市场' : '浏览模板市场' }}</button>
    <span class="muted" style="margin-left:8px">发布为「市场」的模板全员可见，导入即复制到自己名下</span>
    <template v-if="showMarket">
      <table style="margin-top:12px">
        <thead><tr><th>名称</th><th>描述</th><th>发布者</th><th>变量</th><th></th></tr></thead>
        <tbody>
          <tr v-for="t in marketRows" :key="t.id">
            <td>{{ t.name }}</td>
            <td class="muted">{{ t.description || '—' }}</td>
            <td class="muted">{{ t.owner_id || '—' }}</td>
            <td class="muted">{{ t.variables.join(', ') }}</td>
            <td>
              <button @click="importFromMarket(t)">导入</button>
              <button @click="openEdit(t)">查看</button>
            </td>
          </tr>
          <tr v-if="!marketRows.length">
            <td colspan="5" class="muted">暂无已发布的公共模板</td>
          </tr>
        </tbody>
      </table>
      <div class="pager">
        <button :disabled="marketPage <= 1" @click="marketPage--; loadMarket()">上一页</button>
        <span class="muted">第 {{ marketPage }} 页 / 共 {{ marketTotal }} 条</span>
        <button :disabled="marketPage * 10 >= marketTotal" @click="marketPage++; loadMarket()">下一页</button>
      </div>
    </template>
  </div>

  <div v-if="showForm" class="card">
    <h2 style="margin-top:0">{{ editing ? '编辑模板' : '新建模板' }}</h2>
    <div class="field"><label>名称</label><input v-model="form.name" /></div>
    <div class="field"><label>描述</label><input v-model="form.description" /></div>
    <div class="field"><label>内容（Go Template 语法：点号引用变量，如 .title / .version）</label><textarea v-model="form.content" rows="6" /></div>
    <div class="field"><label>变量（逗号分隔）</label><input v-model="form.variables" placeholder="title,version" /></div>
    <button class="primary" @click="save">保存</button>
    <button @click="showPreview = !showPreview">预览</button>
    <button @click="showForm = false">取消</button>

    <div v-if="showPreview" style="margin-top:12px;border-top:1px dashed #33415f;padding-top:12px">
      <div class="field">
        <label>预览变量（JSON，可空）</label>
        <input v-model="previewValues" placeholder='{"title":"告警","version":"1.2.0"}' />
      </div>
      <button @click="preview">渲染预览</button>
      <p class="muted" style="margin:8px 0 4px">输出（不落库、不投递）：</p>
      <pre v-if="previewRendered" style="white-space:pre-wrap;background:#0d1428;padding:10px;border-radius:8px">{{ previewRendered }}</pre>
      <p v-if="previewError" style="color:#f87171">✗ {{ previewError }}</p>
    </div>
  </div>
</template>
