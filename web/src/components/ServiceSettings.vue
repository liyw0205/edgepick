<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { RefreshCw } from '@lucide/vue'
import { api } from '../api'
import { notify, reportError } from '../feedback'

defineProps<{ dataDir: string }>()
type ServiceState = { supported: boolean; installed: boolean; enabled: boolean; active: boolean; scope: string; reason?: string }
const state = ref<ServiceState>()
const busy = ref(false)
async function refresh() {
  busy.value = true
  try { state.value = await api<ServiceState>('service/autostart') }
  catch (e) { reportError(e) }
  finally { busy.value = false }
}
async function toggle(event: Event) {
  const input = event.target as HTMLInputElement
  const enabled = input.checked
  input.checked = state.value?.enabled ?? false
  busy.value = true
  try {
    state.value = await api<ServiceState>('service/autostart', 'PUT', { enabled })
    const label = state.value.scope === 'user' ? '登录自启' : '开机自启'
    notify(`${label}${state.value.enabled ? '已开启' : '已关闭'}`)
  } catch (e) { reportError(e) }
  finally { busy.value = false }
}
onMounted(refresh)
</script>

<template>
  <section v-if="state?.scope" class="section" aria-labelledby="service-settings-title">
    <div class="section-title"><h2 id="service-settings-title">系统服务</h2><button class="icon-button" type="button" title="刷新服务状态" :disabled="busy" @click="refresh"><RefreshCw :size="18"/></button></div>
    <dl class="details"><div><dt>数据目录</dt><dd class="mono">{{dataDir}}</dd></div><div><dt>systemd</dt><dd>{{state.scope==='system'?'系统服务':'用户服务'}} · {{state.installed?'已安装':'未安装'}}</dd></div><div v-if="state.installed"><dt>托管状态</dt><dd>{{state.active?'运行中':'未运行'}}</dd></div></dl>
    <label class="switch-label"><input type="checkbox" role="switch" :checked="state.enabled" :disabled="busy||!state.supported" @change="toggle"/>{{state.scope==='user'?'登录自启':'开机自启'}}</label>
    <p v-if="state.reason" class="error" role="status">{{state.reason}}</p>
  </section>
</template>
