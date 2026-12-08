<script setup lang="ts">
import { computed, onUnmounted, ref } from 'vue'
import { Play, RefreshCw, RotateCcw, ShieldCheck, Square } from '@lucide/vue'
import { api } from '../api'
import { reportError } from '../feedback'
import EditorDialog from './EditorDialog.vue'
const props=defineProps<{profile:string;run:string;endpoints:string[]}>()
const open=ref(false),busy=ref(false),items=ref<any[]>([]),taskID=ref('')
const tasks=computed(()=>items.value.filter(t=>t.profileId===props.profile&&t.runId===props.run))
const task=computed(()=>tasks.value.find(t=>t.id===taskID.value)||tasks.value[0])
const active=computed(()=>items.value.some(t=>t.state==='running'))
const states:Record<string,string>={running:'进行中',pending:'待检测',passed:'已检测',unknown:'评分未知',failed:'失败',partial:'部分完成',succeeded:'已完成',cancelled:'已取消',interrupted:'已中断'}
const reasons:Record<string,string>={ipv6_score_unavailable:'IPv6 暂无评分',score_unavailable:'提供方未返回评分',proxy_request_failed:'代理请求失败',provider_invalid_response:'提供方响应无效',provider_rate_limited:'提供方限流'}
let controller:AbortController|undefined
async function load(){
  controller?.abort();const current=new AbortController();controller=current
  try{const data=await api('exit-risk','GET',undefined,current.signal);items.value=data.items||[]}
  catch(e){if(!current.signal.aborted)reportError(e)}finally{if(controller===current)controller=undefined}
}
async function show(){open.value=true;await load()}
async function start(resume=false){
  busy.value=true
  try{const config=await api('config');const created=await api('exit-risk','POST',{profileId:props.profile,runId:props.run,configRevision:config.revision,...(resume?{resumeId:task.value.id}:{endpoints:props.endpoints})});taskID.value=created.id;await load()}
  catch(e){reportError(e)}finally{busy.value=false}
}
async function cancel(){busy.value=true;try{await api('exit-risk','DELETE');await load()}catch(e){reportError(e)}finally{busy.value=false}}
function close(){open.value=false;controller?.abort()}
function time(value?:string){return value?new Date(value).toLocaleString():'未知'}
function flag(value?:boolean){return value===undefined||value===null?'未知':value?'是':'否'}
const timer=setInterval(()=>{if(open.value&&active.value&&!busy.value)load()},1500)
onUnmounted(()=>{clearInterval(timer);controller?.abort()})
</script>
<template>
  <button type="button" class="report-trigger" :disabled="!run" @click="show"><ShieldCheck :size="17"/>出口风险检测</button>
  <EditorDialog v-if="open" title="出口风险检测" wide @close="close">
    <div class="risk-filterbar"><label>检测任务<select v-model="taskID"><option value="">最近任务</option><option v-for="item in tasks" :key="item.id" :value="item.id">{{time(item.startedAt)}} · {{states[item.state]||item.state}}</option></select></label><button class="icon-button" title="刷新检测任务" :disabled="busy" @click="load"><RefreshCw :size="18"/></button></div>
    <div class="row risk-actions"><button class="primary" :disabled="busy||active||!endpoints.length||endpoints.length>20" @click="start()"><Play :size="17"/>检测选中端点（{{endpoints.length}} / 20）</button><button v-if="task&&task.state!=='running'&&task.state!=='succeeded'" :disabled="busy||active" @click="start(true)"><RotateCcw :size="17"/>续测未完成项</button><button v-if="active" :disabled="busy" @click="cancel"><Square :size="17"/>取消检测</button></div>
    <template v-if="task">
      <p class="muted">{{task.provider}} · {{states[task.state]||task.state}} · {{task.items.filter((i:any)=>i.state==='passed'||i.state==='unknown').length}} / {{task.items.length}}</p>
      <p v-if="task.error" class="danger">{{reasons[task.error]||task.error}}</p>
      <div class="table-scroll"><table><thead><tr><th>入口端点</th><th>状态</th><th>实际出口 IP</th><th>风险评分</th><th>住宅</th><th>广播</th><th>检测时间</th><th>评分时间</th><th>原因</th></tr></thead><tbody><tr v-for="item in task.items" :key="item.endpoint"><td class="mono ip-cell">{{item.endpoint}}</td><td>{{states[item.state]||item.state}}</td><td class="mono ip-cell">{{item.info?.ip||'未知'}}</td><td>{{item.info?.fraudScore??'未知'}}</td><td>{{flag(item.info?.isResidential)}}</td><td>{{flag(item.info?.isBroadcast)}}</td><td>{{time(item.checkedAt)}}</td><td>{{time(item.scoreAt)}}<span v-if="item.cached"> · 缓存</span></td><td>{{reasons[item.error||item.info?.unknownReason]||item.error||item.info?.unknownReason||''}}</td></tr></tbody></table></div>
    </template>
    <p v-else class="muted">暂无检测记录</p>
  </EditorDialog>
</template>
