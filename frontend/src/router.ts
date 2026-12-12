import { createRouter, createWebHistory } from 'vue-router'

const routes = [
  { path: '/', name: 'dashboard', component: () => import('./views/Dashboard.vue') },
  { path: '/channels', name: 'channels', component: () => import('./views/Channels.vue') },
  { path: '/ingests', name: 'ingests', component: () => import('./views/Ingests.vue') },
  { path: '/templates', name: 'templates', component: () => import('./views/Templates.vue') },
  { path: '/sends', name: 'sends', component: () => import('./views/Sends.vue') },
  { path: '/tickets', name: 'tickets', component: () => import('./views/Tickets.vue') },
  { path: '/sessions', name: 'sessions', component: () => import('./views/Sessions.vue') },
  { path: '/inbox', name: 'inbox', component: () => import('./views/Inbox.vue') },
  { path: '/subscribers', name: 'subscribers', component: () => import('./views/Subscribers.vue') },
  { path: '/apikeys', name: 'apikeys', component: () => import('./views/ApiKeys.vue') },
  { path: '/digests', name: 'digests', component: () => import('./views/Digests.vue') },
  { path: '/webhooks', name: 'webhooks', component: () => import('./views/Webhooks.vue') },
  { path: '/bots', name: 'bots', component: () => import('./views/Bots.vue') },
  { path: '/settings', name: 'settings', component: () => import('./views/Settings.vue') },
]

export const router = createRouter({ history: createWebHistory(), routes })
