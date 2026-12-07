<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { ExternalLink, RefreshCw, RotateCw } from '@lucide/vue'
import { api } from '../api'
import { reportError } from '../feedback'

const props = defineProps<{ revision: number }>()
const emit = defineEmits<{ reconnected: [] }>()
type Restart = { id: string; phase: string; previousInstanceId: string; instanceId?: string; configRevision: number; previous: { bind: string; port: number }; target: { bind: string; port: number }; error?: string; recoveryPending?: boolean }
type Status = { state: Restart; configRevision: number; instanceId: string; bind: string; port: number; required: boolean; reconnectUrl: string }
const status = ref<Status>(), attempt = ref<Restart>(), reconnectUrl = ref(''), busy = ref(false), unconfirmed = ref(false), message = ref(''), failure = ref('')
let epoch = 0, timer: ReturnType<typeof setTimeout> | undefined, controller: AbortController | undefined
const pending = computed(() => unconfirmed.value || ['prepared', 'restarting', 'rollback'].includes(attempt.value?.phase || '') || !!attempt.value?.recoveryPending)
const link = computed(() => { try { const value = new URL(reconnectUrl.value); return ['http:', 'https:'].includes(value.protocol) && !value.username && !value.password ? value.href : '' } catch { return '' } })
function stop() { epoch++; clearTimeout(timer); controller?.abort(); busy.value = false }
function confirm(value: Status, expected: Restart, refreshParent = true) {
  const state = value.state
  if (state.id !== expected.id) return false
  attempt.value = state
  if (state.phase === 'succeeded' || state.phase === 'rolled_back') {
    const listener = state.phase === 'succeeded' ? state.target : state.previous
    if (!state.instanceId || state.instanceId !== value.instanceId || state.instanceId === state.previousInstanceId || value.bind !== listener.bind || value.port !== listener.port || value.required || value.configRevision !== state.configRevision + (state.phase === 'rolled_back' ? 1 : 0)) return false
    unconfirmed.value = false
    status.value = value
    message.value = state.phase === 'succeeded' ? '新监听已生效' : '已恢复原监听'
    failure.value = state.error || ''
    if (refreshParent) emit('reconnected')
    return true
  }
  if (['failed', 'interrupted'].includes(state.phase)) { unconfirmed.value = false; message.value = ''; failure.value = state.error || '重启未完成'; return true }
  return false
}
function poll(expected: Restart) {
  stop()
  const current = epoch, deadline = Date.now() + 75000
  busy.value = true; unconfirmed.value = true; failure.value = ''
  message.value = '等待服务重连'
  const tick = async () => {
    if (current !== epoch) return
    if (Date.now() >= deadline) { busy.value = false; message.value = '尚未确认服务恢复'; return }
    const request = new AbortController()
    controller = request
    const timeout = setTimeout(() => request.abort(), 2000)
    try {
      const value = await api<Status>('service/restart', 'GET', undefined, request.signal)
      if (current !== epoch) return
      if (confirm(value, expected)) { busy.value = false; return }
    } catch { /* A disconnect is expected while replacing the listener. */ }
    finally { clearTimeout(timeout) }
    if (current === epoch) timer = setTimeout(tick, 750)
  }
  void tick()
}
async function refresh() {
  stop()
  const current = epoch
  controller = new AbortController()
  try {
    const value = await api<Status>('service/restart', 'GET', undefined, controller.signal)
    if (current !== epoch) return
    status.value = value; reconnectUrl.value = value.reconnectUrl; attempt.value = value.state; unconfirmed.value = false
    const terminal = ['succeeded', 'rolled_back'].includes(value.state.phase)
    const completedRevision = value.state.configRevision + (value.state.phase === 'rolled_back' ? 1 : 0)
    if (terminal && value.configRevision > completedRevision) {
      attempt.value = undefined; message.value = ''; failure.value = ''
      return
    }
    if (value.state.id && !confirm(value, value.state, false) && (pending.value || ['succeeded', 'rolled_back'].includes(value.state.phase))) poll(value.state)
  } catch (e) { if (current === epoch) failure.value = e instanceof Error ? e.message : String(e) }
}
async function apply() {
  if (busy.value || !status.value?.required) return
  stop()
  const current = epoch
  const request = new AbortController()
  controller = request
  busy.value = true; failure.value = ''; message.value = ''
  try {
    const value = await api<{ state: Restart; reconnectUrl: string }>('service/restart', 'POST', { configRevision: status.value.configRevision }, request.signal)
    if (current !== epoch) return
    attempt.value = value.state; reconnectUrl.value = value.reconnectUrl
    poll(value.state)
  } catch (e) { if (current === epoch) { busy.value = false; reportError(e) } }
}
watch(() => props.revision, refresh)
onMounted(refresh)
onBeforeUnmount(stop)
</script>

<template>
  <section class="section" aria-labelledby="listener-restart-title">
    <div class="section-title"><h2 id="listener-restart-title">应用监听配置</h2><button class="icon-button" type="button" title="刷新监听状态" :disabled="busy" @click="refresh"><RefreshCw :size="18"/></button></div>
    <dl v-if="status" class="details"><div><dt>当前监听</dt><dd class="mono">{{status.bind}}:{{status.port}}</dd></div><div><dt>配置状态</dt><dd>{{status.required?'待重启':'已应用'}}</dd></div></dl>
    <p v-if="message" class="notice" aria-live="polite">{{message}}</p>
    <p v-if="failure" class="error">{{failure}}</p>
    <div class="row listener-actions">
      <button v-if="status?.required && !pending" type="button" :disabled="busy" @click="apply"><RotateCw :size="18"/>重启并应用</button>
      <button v-if="attempt?.id && !busy && pending" type="button" @click="poll(attempt)"><RefreshCw :size="18"/>重新检查</button>
      <a v-if="link && attempt?.id" class="download" :href="link"><ExternalLink :size="18"/>打开管理地址</a>
    </div>
  </section>
</template>
