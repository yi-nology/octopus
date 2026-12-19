<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { botsApi } from '../api/resources'
import type { Manifest } from '../api/resources'
import { showError } from '../error'

const rows = ref<Manifest[]>([])

// secret_fields/network 可能为 null/undefined（Go nil slice 序列化形态），全部走可选链
function capsLabel(m: Manifest): string {
  const caps: string[] = []
  if (m.capabilities?.send) caps.push('发送')
  if (m.capabilities?.receive) caps.push('收消息')
  if (m.capabilities?.card) caps.push('卡片')
  if (m.capabilities?.media) caps.push('媒体')
  return caps.join(' / ') || '-'
}

function networkLabel(m: Manifest): string {
  return m.capabilities?.network?.join(', ') || '-'
}

function isSecret(m: Manifest, key: string): boolean {
  return m.secret_fields?.includes(key) ?? false
}

onMounted(async () => {
  try { rows.value = await botsApi.list() } catch (e) { showError(e) }
})
</script>

<template>
  <h1 class="page-title">Bot 插件（WASM）</h1>
  <div class="card" v-for="m in rows" :key="m.name">
    <h2 style="margin:0">{{ m.display_name }} <span class="badge">{{ m.name }}</span> <span class="badge">v{{ m.version }}</span></h2>
    <p class="muted">{{ m.description }} · abi {{ m.api_version }}/abi{{ m.abi_version }} · 能力: {{ capsLabel(m) }} · network: {{ networkLabel(m) }}</p>
    <table>
      <thead><tr><th>配置字段</th><th>类型</th><th>必填</th><th>加密</th><th>说明</th></tr></thead>
      <tbody>
        <tr v-for="f in m.config" :key="f.key">
          <td>{{ f.key }}（{{ f.label }}）</td>
          <td><span class="badge">{{ f.type }}</span><span v-if="f.options" class="muted"> {{ f.options.join('/') }}</span></td>
          <td>{{ f.required ? '是' : '否' }}</td>
          <td>{{ isSecret(m, f.key) ? '🔐' : '' }}</td>
          <td class="muted">{{ typeof f.default !== 'undefined' ? '默认 ' + f.default : '' }}</td>
        </tr>
      </tbody>
    </table>
  </div>
</template>
