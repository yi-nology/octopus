<script setup lang="ts">
import { ref } from 'vue'

const toast = ref('')
let timer: ReturnType<typeof setTimeout> | undefined
window.addEventListener('octopus-error', (e) => {
  toast.value = (e as CustomEvent).detail as string
  clearTimeout(timer)
  timer = setTimeout(() => (toast.value = ''), 4000)
})
</script>

<template>
  <div class="layout">
    <nav class="sidebar">
      <div class="logo">octopus-v2</div>
      <router-link to="/">概览</router-link>
      <router-link to="/channels">通道</router-link>
      <router-link to="/ingests">接入端点</router-link>
      <router-link to="/templates">模板</router-link>
      <router-link to="/sends">发送</router-link>
      <router-link to="/tickets">告警工单</router-link>
      <router-link to="/sessions">Agent 会话</router-link>
      <router-link to="/inbox">收件箱</router-link>
      <router-link to="/subscribers">订阅偏好</router-link>
      <router-link to="/apikeys">API 密钥</router-link>
      <router-link to="/digests">Digest</router-link>
      <router-link to="/webhooks">回调 Webhook</router-link>
      <router-link to="/bots">Bot 插件</router-link>
      <router-link to="/settings">设置</router-link>
    </nav>
    <main class="main">
      <router-view />
    </main>
    <div v-if="toast" class="toast">{{ toast }}</div>
  </div>
</template>
