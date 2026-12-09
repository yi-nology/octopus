<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { botsApi, channelsApi, ticketsApi, inboxApi } from '../api/resources'

const bots = ref(0)
const channels = ref(0)
const firing = ref(0)
const unread = ref(0)

onMounted(async () => {
  try {
    bots.value = (await botsApi.list()).length
    channels.value = (await channelsApi.list({ page: 1, page_size: 1 })).pagination.total
    firing.value = (await ticketsApi.list({ status: 'firing', page: 1, page_size: 1 })).pagination.total
    unread.value = (await inboxApi.unreadCount()).count
  } catch (e) {
    window.dispatchEvent(new CustomEvent('octopus-error', { detail: String(e) }))
  }
})
</script>

<template>
  <h1 class="page-title">概览</h1>
  <div class="grid">
    <div class="stat"><div class="num">{{ bots }}</div><div class="muted">已加载 Bot 插件</div></div>
    <div class="stat"><div class="num">{{ channels }}</div><div class="muted">投递通道</div></div>
    <div class="stat"><div class="num">{{ firing }}</div><div class="muted">待处理告警工单</div></div>
    <div class="stat"><div class="num">{{ unread }}</div><div class="muted">收件箱未读</div></div>
  </div>
</template>
