import { ApiError } from './api/client'

export function showError(err: unknown) {
  const msg = err instanceof ApiError ? err.message : String(err)
  window.dispatchEvent(new CustomEvent('octopus-error', { detail: msg }))
}

export function errMsg(err: unknown): string {
  return err instanceof ApiError ? err.message : String(err)
}
