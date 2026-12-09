<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { botsApi } from '../api/resources'
import type { Manifest } from '../api/resources'
import { showError } from '../error'

const rows = ref<Manifest[]>([])

onMounted(async () => {
  try { rows.value = await botsApi.list() } catch (e) { showError(e) }
})
</script>

<template>
  <h1 class="page-title">Bot 插件（WASM）</h1>
  <div class="card" v-for="m in rows" :key="m.name">
    <h2 style="margin:0">{{ m.display_name }} <span class="badge">{{ m.name }}</span> <span class="badge">v{{ m.version }}</span></h2>
    <p class="muted">{{ m.description }} · abi {{ m.api_version }}/abi{{ m.abi_version }} · network: {{ m.capabilities.network.join(', ') }}</p>
    <table>
      <thead><tr><th>配置字段</th><th>类型</th><th>必填</th><th>加密</th><th>说明</th></tr></thead>
      <tbody>
        <tr v-for="f in m.config" :key="f.key">
          <td>{{ f.key }}（{{ f.label }}）</td>
          <td><span class="badge">{{ f.type }}</span><span v-if="f.options" class="muted"> {{ f.options.join('/') }}</span></td>
          <td>{{ f.required ? '是' : '否' }}</td>
          <td>{{ m.secret_fields.includes(f.key) ? '🔐' : '' }}</td>
          <td class="muted">{{ typeof f.default !== 'undefined' ? '默认 ' + f.default : '' }}</td>
        </tr>
      </tbody>
    </table>
  </div>
</template>
