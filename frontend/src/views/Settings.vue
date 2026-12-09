<script setup lang="ts">
import { ref } from 'vue'
import { getIdentity, setIdentity } from '../api/client'

const uid = ref(getIdentity())
const saved = ref(false)

function save() {
  setIdentity(uid.value.trim())
  saved.value = true
  setTimeout(() => (saved.value = false), 2000)
}
</script>

<template>
  <h1 class="page-title">设置</h1>
  <div class="card">
    <div class="field">
      <label>开发态身份（X-Auth-User-Id）</label>
      <input v-model="uid" placeholder="生产经 zeus 网关注入，本地调试用" />
    </div>
    <p class="muted">生产环境身份由网关注入，此设置仅在本地直连时生效。</p>
    <button class="primary" @click="save">保存</button>
    <span v-if="saved" class="muted"> 已保存</span>
  </div>
</template>
