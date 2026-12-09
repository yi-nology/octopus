<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { subscribersApi, channelsApi } from '../api/resources'
import type { Subscriber, Channel } from '../api/resources'
import { showError } from '../error'

const mine = ref<Subscriber | null>(null)
const channels = ref<Channel[]>([])
const form = reactive({
  channels: [] as string[],
  sources: [] as string[],
  quiet_start: '',
  quiet_end: '',
  enabled: true,
})

function toMin(t: string): number {
  if (!t) return 0
  const [h, m] = t.split(':').map(Number)
  return h * 60 + m
}

function toTime(min: number): string {
  if (!min) return ''
  return `${String(Math.floor(min / 60)).padStart(2, '0')}:${String(min % 60).padStart(2, '0')}`
}

async function load() {
  try {
    const res = await subscribersApi.list({})
    if (res.items.length > 0) {
      mine.value = res.items[0]
      Object.assign(form, {
        channels: mine.value.channels,
        sources: mine.value.sources,
        quiet_start: toTime(mine.value.quiet_start_min),
        quiet_end: toTime(mine.value.quiet_end_min),
        enabled: mine.value.enabled,
      })
    }
    channels.value = (await channelsApi.list({ page_size: 200 })).items
  } catch (e) { showError(e) }
}

async function save() {
  try {
    const body = {
      channels: form.channels,
      sources: form.sources,
      quiet_start_min: toMin(form.quiet_start),
      quiet_end_min: toMin(form.quiet_end),
      enabled: form.enabled,
    }
    if (mine.value) await subscribersApi.update(mine.value.uid, body)
    else await subscribersApi.upsert(body)
    await load()
    window.dispatchEvent(new CustomEvent('octopus-error', { detail: '订阅偏好已保存' }))
  } catch (e) { showError(e) }
}

onMounted(load)
</script>

<template>
  <h1 class="page-title">订阅偏好</h1>
  <div class="card">
    <div class="field"><label>偏好通道（多选）</label>
      <select multiple v-model="form.channels" style="min-height:100px">
        <option v-for="c in channels" :key="c.id" :value="c.id">{{ c.name }}（{{ c.type }}）</option>
      </select>
    </div>
    <div class="field"><label>订阅来源（逗号分隔，空 = 全部）</label>
      <input v-model="form.sources" placeholder="prometheus,agent" @change="form.sources = ($event.target as HTMLInputElement).value.split(',').map(s => s.trim()).filter(Boolean)" />
    </div>
    <div class="field"><label>免打扰开始（HH:mm，空 = 未启用）</label><input v-model="form.quiet_start" placeholder="22:00" /></div>
    <div class="field"><label>免打扰结束（HH:mm）</label><input v-model="form.quiet_end" placeholder="08:00" /></div>
    <div class="field"><label><input type="checkbox" v-model="form.enabled" /> 启用</label></div>
    <button class="primary" @click="save">保存</button>
    <p class="muted">urgent 级别无视免打扰窗口。</p>
  </div>
</template>
