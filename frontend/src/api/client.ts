// 统一 API client：包络解包 + 错误码中文映射 + 开发态身份头。
export interface Envelope<T> {
  data: T
  error: { code: string; message: string } | null
  request_id: string
}

const ERROR_MESSAGES: Record<string, string> = {
  invalid_argument: '请求参数不合法',
  unauthenticated: '未认证：本地请在设置页配置身份头，生产经网关访问',
  permission_denied: '无权限',
  not_found: '资源不存在',
  conflict: '冲突',
  internal: '服务内部错误',
  rate_limited: '请求过于频繁，请稍后重试',
  channel_not_found: '通道不存在',
  channel_name_conflict: '通道名称已存在',
  channel_type_unknown: '未知通道类型',
  channel_config_invalid: '通道配置不合法',
  credential_decrypt_failed: '凭证解密失败',
  template_not_found: '模板不存在',
  template_name_conflict: '模板名称已存在',
  template_render_failed: '模板渲染失败',
  send_job_not_found: '发送任务不存在',
  channel_disabled: '通道已停用',
  idempotency_conflict: '幂等键冲突',
}

export class ApiError extends Error {
  code: string
  requestId: string
  constructor(code: string, message: string, requestId: string) {
    super(message || ERROR_MESSAGES[code] || code)
    this.code = code
    this.requestId = requestId
  }
}

const IDENTITY_KEY = 'octopus.v2.uid'

export function getIdentity(): string {
  return localStorage.getItem(IDENTITY_KEY) || ''
}

export function setIdentity(uid: string) {
  localStorage.setItem(IDENTITY_KEY, uid)
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const headers: Record<string, string> = { 'Content-Type': 'application/json' }
  const uid = getIdentity()
  if (uid) headers['X-Auth-User-Id'] = uid
  const resp = await fetch(path, {
    method,
    headers,
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  const env = (await resp.json()) as Envelope<T>
  if (env.error) {
    throw new ApiError(env.error.code, env.error.message, env.request_id)
  }
  return env.data
}

// upload multipart 附件（不设 Content-Type，交给浏览器带 boundary）
export async function upload<T>(path: string, file: File): Promise<T> {
  const fd = new FormData()
  fd.append('file', file)
  const headers: Record<string, string> = {}
  const uid = getIdentity()
  if (uid) headers['X-Auth-User-Id'] = uid
  const resp = await fetch(path, { method: 'POST', headers, body: fd })
  const env = (await resp.json()) as Envelope<T>
  if (env.error) {
    throw new ApiError(env.error.code, env.error.message, env.request_id)
  }
  return env.data
}

export const api = {
  get: <T>(path: string) => request<T>('GET', path),
  post: <T>(path: string, body?: unknown) => request<T>('POST', path, body),
  patch: <T>(path: string, body?: unknown) => request<T>('PATCH', path, body),
  delete: <T>(path: string) => request<T>('DELETE', path),
}

export function qs(params?: Record<string, unknown>): string {
  const parts: string[] = []
  for (const [k, v] of Object.entries(params || {})) {
    if (v !== undefined && v !== null && v !== '') parts.push(`${k}=${encodeURIComponent(String(v))}`)
  }
  return parts.length ? '?' + parts.join('&') : ''
}
