// Adapted from CFPanel's MIT-licensed panelReleaseCheck.ts; see licenses/CFPanel-MIT.txt.
import { computed, ref } from 'vue'
import type { UpdateState } from './updateState'
import { updateActive } from './updateState'

export type ReleaseInfo = { current: string; latest: string; target: string; available: boolean; installable: boolean; notes: string; publishedAt?: string; checkedAt: string; channel: string; assetName?: string; state: UpdateState }
type Scope = { instanceId: string; version: string; channel: string; intervalHours: number }
type Entry = { info: ReleaseInfo; verified: boolean; receivedAt: number }
const cacheKey = 'edgepick-release-check-v1'
export function createReleaseCheck(options: {
  request: (version: string, signal: AbortSignal) => Promise<{ info: ReleaseInfo; status: { instanceId: string; version: string } }>
  onStatus?: (status: any) => void
}) {
  const selection = ref(''), entries = ref<Record<string, Entry>>({}), checking = ref<string>(), errors = ref<Record<string, string>>({})
  const info = computed(() => entries.value[selection.value]?.info)
  const latest = computed(() => entries.value['']?.info)
  const error = computed(() => errors.value[selection.value] || '')
  const tick = ref(Date.now())
  const verified = computed(() => !!entries.value[selection.value]?.verified && tick.value - entries.value[selection.value]!.receivedAt < 300000)
  let scope: Scope | undefined, identity = '', enabled = false, epoch = 0
  let pending: Promise<void> | undefined, controller: AbortController | undefined
  const retry = new Map<string, { at: number; failures: number }>()
  const resolvedChannel = (s: Scope) => s.channel === 'auto' ? (s.version.includes('-') ? 'prerelease' : 'stable') : s.channel
  function persist() {
    if (!scope?.instanceId) return
    const keys = [...new Set(['', selection.value, ...Object.keys(entries.value).reverse()])].filter(k => entries.value[k]).slice(0, 10)
    try { localStorage.setItem(cacheKey, JSON.stringify({ identity, selection: selection.value, entries: keys.map(k => [k, { ...entries.value[k]!.info, state: {}, installable: false }]) })) } catch { /* Storage is optional. */ }
  }
  function restore() {
    try {
      const saved = JSON.parse(localStorage.getItem(cacheKey) || 'null')
      if (saved?.identity !== identity || !Array.isArray(saved.entries)) return
      const restored: Record<string, Entry> = {}
      for (const pair of saved.entries.slice(0, 10)) {
        if (!Array.isArray(pair)) continue
        const [version, value] = pair
        if (typeof version !== 'string' || !value || value.current !== scope?.version || value.channel !== resolvedChannel(scope!) || typeof value.target !== 'string' ||
          typeof value.latest !== 'string' || typeof value.available !== 'boolean' || typeof value.notes !== 'string' ||
          !Number.isFinite(Date.parse(value.checkedAt)) || Date.parse(value.checkedAt) > Date.now() + 60000 || (version && value.latest !== version)) continue
        restored[version] = { info: { ...value, installable: false, state: {} }, verified: false, receivedAt: 0 }
      }
      entries.value = restored
      if (typeof saved.selection === 'string' && saved.selection.length <= 64) selection.value = saved.selection
    } catch { /* Ignore invalid or foreign cache. */ }
  }
  function invalidate() { for (const entry of Object.values(entries.value)) entry.verified = false }
  function cancel() { epoch++; controller?.abort(); controller = undefined; pending = undefined; checking.value = undefined; invalidate() }
  function configure(next?: Scope) {
    const key = next ? JSON.stringify([location.origin, next.instanceId, next.version, next.channel]) : ''
    scope = next
    if (key === identity) return
    cancel(); identity = key; entries.value = {}; errors.value = {}; selection.value = ''; retry.clear(); restore()
  }
  function setEnabled(value: boolean) { if (enabled === value) return; enabled = value; if (!value) cancel() }
  function select(version: string) { selection.value = version; persist() }
  function isVerified() { tick.value = Date.now(); return enabled && verified.value && checking.value === undefined }
  function refresh(force = false, version = selection.value): Promise<void> {
    tick.value = Date.now()
    if (!enabled || !scope) return Promise.resolve()
    const generation = epoch
    if (pending) {
      if (checking.value === version) return pending
      return pending.then(() => { if (enabled && generation === epoch) return refresh(force, version) })
    }
    const entry = entries.value[version], retryState = retry.get(version)
    const interval = Math.max(1, Math.min(168, scope.intervalHours || 24)) * 3600000
    if (!force && (retryState ? Date.now() < retryState.at : entry && Date.now() - entry.receivedAt < interval)) return Promise.resolve()
    const expected = { ...scope }, abort = new AbortController()
    controller = abort; checking.value = version; errors.value[version] = ''
    if (entry) entry.verified = false
    const timeout = setTimeout(() => abort.abort(), 10000)
    const request = (async () => {
      try {
        const result = await options.request(version, abort.signal)
        if (generation !== epoch || abort.signal.aborted) return
        options.onStatus?.(result.status)
        if (result.status.version !== expected.version || result.status.instanceId !== expected.instanceId || result.info.current !== expected.version ||
          result.info.channel !== resolvedChannel(expected) || version && result.info.latest !== version || !result.info.target || !Number.isFinite(Date.parse(result.info.checkedAt)) ||
          Math.abs(Date.now() - Date.parse(result.info.checkedAt)) > 300000) throw new Error('运行版本或更新信息已变化，请重新检查')
        entries.value[version] = { info: result.info, verified: !updateActive(result.info.state || {}), receivedAt: Date.now() }
        retry.delete(version); persist()
      } catch (reason) {
        if (generation !== epoch) return
        errors.value[version] = abort.signal.aborted ? '检测超时，稍后重试' : reason instanceof Error ? reason.message : String(reason)
        const failures = (retry.get(version)?.failures || 0) + 1
        retry.set(version, { at: Date.now() + Math.min(300000, 30000 * 2 ** Math.min(failures - 1, 4)), failures })
      } finally {
        clearTimeout(timeout)
        if (controller === abort) { pending = undefined; controller = undefined; checking.value = undefined }
      }
    })()
    pending = request
    return request
  }
  return { selection, info, latest, error, verified, checking, configure, setEnabled, select, invalidate, isVerified, refresh, cancel }
}
export type ReleaseCheck = ReturnType<typeof createReleaseCheck>
