let csrf = ''
export function setCSRF(value: string) { csrf = value }

export class APIError extends Error {
  constructor(message: string, public readonly details: any) { super(message) }
}

async function request(path: string, method: string, body?: BodyInit, signal?: AbortSignal, json = true) {
  const response = await fetch(`/api/${path}`, {
    method,
    signal,
    credentials: 'same-origin',
    headers: { ...(json ? { 'Content-Type': 'application/json' } : {}), ...(csrf ? { 'X-CSRF-Token': csrf } : {}) },
    body,
  })
  if (!response.ok) {
    if (response.status === 401 && !path.startsWith('auth/')) window.dispatchEvent(new Event('edgepick-unauthorized'))
    const result = await response.json().catch(() => ({}))
    throw new APIError(result.error?.message || `HTTP ${response.status}`, result)
  }
  return response
}

export async function api<T = any>(path: string, method = 'GET', body?: unknown, signal?: AbortSignal): Promise<T> {
  return (await request(path, method, body === undefined ? undefined : JSON.stringify(body), signal)).json()
}

export async function upload<T = any>(path: string, file: File): Promise<T> {
  const data = new FormData()
  data.append('file', file)
  return (await request(path, 'POST', data, undefined, false)).json()
}

export async function download(path: string): Promise<Blob> {
  return (await request(path, 'GET', undefined, undefined, false)).blob()
}
