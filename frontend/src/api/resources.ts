// 各资源 API 封装（与后端契约一一对应）。
import { api, qs, upload } from './client'

export interface Page<T> {
  items: T[]
  pagination: { page: number; page_size: number; total: number }
}

export interface Manifest {
  version: string
  api_version: string
  abi_version: number
  name: string
  display_name: string
  description: string
  capabilities: { send: boolean; receive?: boolean; card?: boolean; stream?: boolean; media?: boolean; network: string[] }
  config: { key: string; label: string; type: string; required: boolean; options?: string[]; default?: unknown }[]
  secret_fields: string[]
}

export interface Channel {
  id: string
  name: string
  type: string
  status: string
  config: Record<string, unknown>
  created_at: string
  updated_at: string
}

export const botsApi = {
  list: () => api.get<Manifest[]>('/api/v1/bots'),
}

export const channelsApi = {
  list: (params?: Record<string, unknown>) => api.get<Page<Channel>>('/api/v1/channels' + qs(params)),
  create: (body: { name: string; type: string; config: Record<string, unknown> }) =>
    api.post<Channel>('/api/v1/channels', body),
  get: (id: string) => api.get<Channel>(`/api/v1/channels/${id}`),
  update: (id: string, body: { name: string; config: Record<string, unknown> }) =>
    api.patch<Channel>(`/api/v1/channels/${id}`, body),
  archive: (id: string) => api.delete<void>(`/api/v1/channels/${id}`),
  test: (id: string) => api.post<{ valid: boolean }>(`/api/v1/channels/${id}/test`),
}

export interface Template {
  id: string
  owner_id?: string
  name: string
  description: string
  content: string
  variables: string[]
  status: string
  visibility?: string
  version: number
  created_at: string
  updated_at: string
}

export const templatesApi = {
  list: (params?: Record<string, unknown>) => api.get<Page<Template>>('/api/v1/templates' + qs(params)),
  market: (params?: Record<string, unknown>) =>
    api.get<Page<Template>>('/api/v1/templates' + qs({ scope: 'market', ...params })),
  create: (body: Partial<Template>) => api.post<Template>('/api/v1/templates', body),
  update: (id: string, body: Partial<Template>) => api.patch<Template>(`/api/v1/templates/${id}`, body),
  archive: (id: string) => api.delete<void>(`/api/v1/templates/${id}`),
  export: (id: string) => api.get<{ template: Template }>(`/api/v1/templates/${id}/export`),
  importFromMarket: (templateId: string) =>
    api.post<Template>('/api/v1/templates/import', { template_id: templateId }),
  preview: (body: { content: string; values?: Record<string, unknown> }) =>
    api.post<{ rendered: string }>('/api/v1/templates/preview', body),
}

export interface SendJob {
  id: string
  status: string
  attempt_count: number
  last_error_code?: string
  created_at: string
}

export interface SendAttempt {
  attempt_no: number
  status: string
  http_status?: number
  duration_ms: number
  error_code?: string
  response_excerpt?: string
}

export interface MediaAsset {
  id: string
  filename: string
  content_type: string
  size: number
  created_at: string
}

export const mediaApi = {
  list: (params?: Record<string, unknown>) => api.get<Page<MediaAsset>>('/api/v1/media' + qs(params)),
  upload: (file: File) => upload<MediaAsset>('/api/v1/media', file),
  remove: (id: string) => api.delete<void>(`/api/v1/media/${id}`),
}

export const sendsApi = {
  quick: (body: { channel_id: string; content: string; media_id?: string }) =>
    api.post<SendJob>('/api/v1/sends/quick', body),
  send: (body: { channel_id: string; template_id: string; variables: Record<string, unknown>; media_id?: string }) =>
    api.post<SendJob>('/api/v1/sends', body),
  list: (params?: Record<string, unknown>) => api.get<Page<SendJob>>('/api/v1/sends' + qs(params)),
  get: (id: string) => api.get<SendJob & { attempts: SendAttempt[] }>(`/api/v1/sends/${id}`),
}

export interface Ingest {
  id: string
  name: string
  source: string
  status: string
  endpoint: string
  config?: { targets: string[]; rules: unknown[] }
  created_at: string
}

export const ingestsApi = {
  list: (params?: Record<string, unknown>) => api.get<Page<Ingest>>('/api/v1/ingests' + qs(params)),
  create: (body: { name: string; source: string; config: Record<string, unknown> }) =>
    api.post<{ ingest: Ingest; token: string }>('/api/v1/ingests', body),
  get: (id: string) => api.get<Ingest>(`/api/v1/ingests/${id}`),
  update: (id: string, body: { name: string; config: Record<string, unknown> }) =>
    api.patch<Ingest>(`/api/v1/ingests/${id}`, body as Record<string, unknown>),
  archive: (id: string) => api.delete<void>(`/api/v1/ingests/${id}`),
  rotateToken: (id: string) => api.post<{ token: string }>(`/api/v1/ingests/${id}/rotate-token`),
}

export interface Ticket {
  id: string
  fingerprint: string
  source: string
  status: string
  severity: string
  title: string
  last_message: string
  suppressed_count: number
  escalated_count: number
  last_notified_at: string
}

export const ticketsApi = {
  list: (params?: Record<string, unknown>) => api.get<Page<Ticket>>('/api/v1/tickets' + qs(params)),
  resolve: (id: string) => api.post<void>(`/api/v1/tickets/${id}/resolve`),
}

export interface AgentSession {
  id: string
  session_id: string
  agent: string
  state: string
  priority: string
  last_event: string
  last_message: string
  acked_by?: string
  ack_reason?: string
  last_event_at: string
}

export const sessionsApi = {
  list: (params?: Record<string, unknown>) => api.get<Page<AgentSession>>('/api/v1/agent/sessions' + qs(params)),
  confirm: (id: string, body: { action: string; reason?: string }) =>
    api.post<{ reply: string }>(`/api/v1/agent/sessions/${id}/confirm`, body),
}

export interface InboxItem {
  id: string
  source: string
  priority: string
  title: string
  content: string
  read_at?: string
  created_at: string
}

export const inboxApi = {
  list: (params?: Record<string, unknown>) =>
    api.get<Page<InboxItem> & { unread_count: number }>('/api/v1/inbox' + qs(params)),
  read: (body: { ids?: string[]; all?: boolean }) => api.post<{ read: number }>('/api/v1/inbox/read', body),
  unreadCount: () => api.get<{ count: number }>('/api/v1/inbox/unread_count'),
}

export interface Subscriber {
  uid: string
  channels: string[]
  sources: string[]
  quiet_start_min: number
  quiet_end_min: number
  enabled: boolean
}

export const subscribersApi = {
  list: (params?: Record<string, unknown>) => api.get<Page<Subscriber>>('/api/v1/subscribers' + qs(params)),
  upsert: (body: Partial<Subscriber>) => api.post<Subscriber>('/api/v1/subscribers', body),
  update: (uid: string, body: Partial<Subscriber>) => api.patch<Subscriber>(`/api/v1/subscribers/${uid}`, body),
  delete: (uid: string) => api.delete<void>(`/api/v1/subscribers/${uid}`),
}

export interface ApiKey {
  id: string
  name: string
  key_prefix: string
  rate_limit_per_min: number
  enabled: boolean
  last_used_at?: string
  created_at: string
}

export const apikeysApi = {
  list: (params?: Record<string, unknown>) => api.get<Page<ApiKey>>('/api/v1/apikeys' + qs(params)),
  create: (body: { name: string; rate_limit_per_min: number }) =>
    api.post<{ key: ApiKey; secret: string }>('/api/v1/apikeys', body),
  update: (id: string, body: Partial<ApiKey>) => api.patch<ApiKey>(`/api/v1/apikeys/${id}`, body),
  delete: (id: string) => api.delete<void>(`/api/v1/apikeys/${id}`),
}

export interface OutboundWebhook {
  id: string
  url: string
  on_success: boolean
  on_failure: boolean
  allow_loopback: boolean
  enabled: boolean
  has_secret: boolean
  created_at: string
  updated_at: string
}

export const webhooksApi = {
  list: (params?: Record<string, unknown>) => api.get<Page<OutboundWebhook>>('/api/v1/webhooks' + qs(params)),
  create: (body: { url: string; on_success: boolean; on_failure: boolean; allow_loopback?: boolean; secret?: string }) =>
    api.post<{ webhook: OutboundWebhook; secret: string }>('/api/v1/webhooks', body),
  update: (id: string, body: Partial<OutboundWebhook>) => api.patch<OutboundWebhook>(`/api/v1/webhooks/${id}`, body),
  delete: (id: string) => api.delete<void>(`/api/v1/webhooks/${id}`),
  test: (id: string) => api.post<{ upstream_status: number; ok: boolean }>(`/api/v1/webhooks/${id}/test`, {}),
  rotateSecret: (id: string) => api.post<{ secret: string }>(`/api/v1/webhooks/${id}/rotate-secret`, {}),
}

export interface DigestConfig {
  id: string
  name: string
  channel_id: string
  template_id?: string
  window_hours: number
  enabled: boolean
  last_digest_at?: string
}

export const digestsApi = {
  list: (params?: Record<string, unknown>) => api.get<Page<DigestConfig>>('/api/v1/digests' + qs(params)),
  create: (body: Partial<DigestConfig>) => api.post<DigestConfig>('/api/v1/digests', body),
  update: (id: string, body: Partial<DigestConfig>) => api.patch<DigestConfig>(`/api/v1/digests/${id}`, body),
  delete: (id: string) => api.delete<void>(`/api/v1/digests/${id}`),
}
