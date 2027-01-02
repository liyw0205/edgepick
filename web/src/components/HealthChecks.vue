<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { Activity, RefreshCw, Square } from '@lucide/vue'
import { api } from '../api'
import { reportError } from '../feedback'
import ProbeDiagnostics from './ProbeDiagnostics.vue'

const props = defineProps<{ config: any }>()
if (!props.config.health) props.config.health = { enabled: false, intervalMinutes: 30, maxEndpoints: 10, timeoutSeconds: 30 }
for (const [key, value] of Object.entries({ intervalMinutes: 30, maxEndpoints: 10, timeoutSeconds: 30 })) if (!props.config.health[key]) props.config.health[key] = value
const items = ref<Record<string, any>>({}), busy = ref(false)
const running = computed(() => Object.values(items.value).some(item => item.state === 'running'))
const labels: Record<string, string> = { running: '检查中', succeeded: 'Trace 检查全部通过', degraded: 'Trace 可用率偏低', failed: '检查失败', cancelled: '已取消', timed_out: '已达时间预算', interrupted: '已中断' }
let timer: ReturnType<typeof setTimeout> | undefined, controller: AbortController | undefined, disposed = false
async function refresh() {
  controller?.abort(); clearTimeout(timer); const request = new AbortController(); controller = request
  try { const value = await api('health', 'GET', undefined, request.signal); if (!disposed && !request.signal.aborted) items.value = value.items }
  catch (e) { if (!disposed && !request.signal.aborted) reportError(e) }
  finally { if (!disposed && !request.signal.aborted && running.value) timer = setTimeout(refresh, 1000) }
}
async function start(profileId: string) { busy.value = true; try { await api('health', 'POST', { profileId, configRevision: props.config.revision }); await refresh() } catch(e) { reportError(e) } finally { busy.value = false } }
async function cancel() { busy.value = true; try { await api('health', 'DELETE'); await refresh() } catch(e) { reportError(e) } finally { busy.value = false } }
onMounted(refresh)
onBeforeUnmount(() => { disposed = true; controller?.abort(); clearTimeout(timer) })
</script>

<template>
  <section class="section" aria-labelledby="health-title">
    <div class="section-title"><h2 id="health-title">端点健康</h2><button class="icon-button" type="button" title="刷新健康摘要" :disabled="busy" @click="refresh"><RefreshCw :size="18"/></button></div>
    <label class="switch-label"><input v-model="config.health.enabled" type="checkbox" role="switch"/>启用周期健康检查</label>
    <div class="form-grid advanced">
      <label>检查间隔（分钟）<input v-model.number="config.health.intervalMinutes" type="number" min="5" max="10080"/></label>
      <label>每次最多检查端点<input v-model.number="config.health.maxEndpoints" type="number" min="1" max="50"/></label>
      <label>检查时间预算（秒）<input v-model.number="config.health.timeoutSeconds" type="number" min="1" max="120"/></label>
    </div>
    <div v-for="profile in ['official','relay']" :key="profile" class="job-row">
      <div><strong>{{profile==='official'?'官方':'中转'}}</strong><small>{{items[profile]?labels[items[profile].state]||items[profile].state:'尚无检查记录'}}</small></div>
      <button type="button" :disabled="busy||running" @click="start(profile)"><Activity :size="18"/>检查{{profile==='official'?'官方':'中转'}}端点</button>
      <template v-if="items[profile]">
        <p>Trace 可用率 {{items[profile].availabilityPercent??0}}%（{{items[profile].passed}} / {{items[profile].total}}） · 失败 {{items[profile].failed}} · 未完成 {{items[profile].unfinished}}<template v-if="items[profile].overallOffline"> · 当前全部离线</template></p>
        <p class="muted">能力：{{items[profile].capability==='published_node_trace_probe'?'当前已发布节点':'优选结果端点'}} · 只测 Trace/端点连接；WS {{items[profile].wsVerified?'已验证':'未验证'}}；实际代理流量 {{items[profile].proxyTrafficMeasured?'已测量':'未测量'}}</p>
        <p class="muted">{{new Date(items[profile].startedAt).toLocaleString()}} · {{items[profile].lastSuccessAt?'最近达到可用率阈值 '+new Date(items[profile].lastSuccessAt).toLocaleString():'尚未达到可用率阈值'}}</p>
        <p v-if="items[profile].alert" class="error">{{items[profile].alert}}</p>
        <p v-if="items[profile].error" class="error">{{items[profile].error}}</p>
        <ProbeDiagnostics v-if="items[profile].diagnostics" :diagnostics="items[profile].diagnostics"/>
      </template>
    </div>
    <button v-if="running" type="button" :disabled="busy" @click="cancel"><Square :size="18"/>取消健康检查</button>
  </section>
</template>
