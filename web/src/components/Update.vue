<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { Download, RefreshCw } from '@lucide/vue'
import { api } from '../api'
const props = defineProps<{ config: any; currentVersion: string }>()
const info = ref<any>(null), state = ref<any>({}), error = ref(''), busy = ref(false), reconnecting = ref(false), tag = ref('')
const active = computed(() => ['downloading', 'verifying', 'restarting', 'rollback'].includes(state.value.phase))
const phases: Record<string, string> = { downloading: '下载中', verifying: '校验中', restarting: '正在重启服务', rollback: '正在恢复旧版本', succeeded: '更新成功', failed: '更新失败', rolled_back: '已恢复旧版本', interrupted: '更新中断' }
let timer: ReturnType<typeof setTimeout> | undefined
let stopped = false
async function poll() {
  try { state.value = await api('update/state'); reconnecting.value = false } catch { reconnecting.value = true }
  if (!stopped) timer = setTimeout(poll, active.value || reconnecting.value ? 1500 : 5000)
}
async function check() {
  busy.value = true; error.value = ''
  try { info.value = await api(`update?version=${encodeURIComponent(tag.value)}`); state.value = info.value.state }
  catch (e) { error.value = String(e) } finally { busy.value = false }
}
async function install() {
  if (!info.value?.installable || !confirm(`安装 ${info.value.latest} 并重启服务？`)) return
  busy.value = true; error.value = ''
  try { state.value = await api('update/install', 'POST', { version: info.value.latest, configRevision: props.config.revision }); info.value = null }
  catch (e) { error.value = String(e) } finally { busy.value = false }
}
onMounted(poll)
onUnmounted(() => { stopped = true; clearTimeout(timer) })
</script>
<template>
  <p v-if="error" class="error" role="alert">{{ error }}</p>
  <p v-if="reconnecting" class="notice" role="status">正在重新连接服务</p>
  <section class="section">
    <h2>版本检查</h2>
    <dl class="details"><div><dt>当前版本</dt><dd class="mono">{{ info?.current || currentVersion }}</dd></div><div v-if="info"><dt>运行平台</dt><dd class="mono">{{ info.target }}</dd></div><div v-if="info"><dt>发布版本</dt><dd class="mono">{{ info.latest }}</dd></div></dl>
    <form class="row inline-form" @submit.prevent="check"><label>指定版本<input v-model="tag" placeholder="留空检查稳定版" maxlength="64" :disabled="busy || active"/></label><button :disabled="busy || active"><RefreshCw :size="17"/>检查更新</button></form>
    <template v-if="info"><p v-if="!info.available" class="notice">当前已是最新版本</p><p v-else-if="!info.installable" class="error">此版本没有当前平台的完整发行包</p><button v-else class="primary" :disabled="busy || active" @click="install"><Download :size="17"/>安装 {{ info.latest }}</button><pre v-if="info.notes" class="release-notes">{{ info.notes }}</pre></template>
  </section>
  <section v-if="state.phase" class="section"><h2>更新状态</h2><dl class="details" aria-live="polite"><div><dt>状态</dt><dd>{{ phases[state.phase] || state.phase }}</dd></div><div><dt>版本</dt><dd>{{ state.version || '尚未确定' }}</dd></div><div><dt>开始时间</dt><dd>{{ new Date(state.startedAt).toLocaleString() }}</dd></div><div v-if="state.finishedAt"><dt>结束时间</dt><dd>{{ new Date(state.finishedAt).toLocaleString() }}</dd></div></dl><p v-if="state.error" class="error" role="alert">{{ state.error }}</p></section>
</template>
