<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { Download, FileText, Globe, RefreshCw, Search, Zap } from '@lucide/vue'
import { api } from '../api'
import { notify, reportError } from '../feedback'
import type { ReleaseCheck } from '../releaseCheck'
import { date, phases, updateActive, type UpdateState } from '../updateState'
import { pollRestart } from '../restartPolling'
import EditorDialog from './EditorDialog.vue'

const props = defineProps<{config:any; currentVersion:string; currentInstanceId:string; checks:ReleaseCheck}>()
const emit = defineEmits<{updated:[config:any]}>()
const info = props.checks.info, checkError = props.checks.error
const tag = computed({get:()=>props.checks.selection.value,set:value=>props.checks.select(value)})
const checking = computed(()=>props.checks.checking.value !== undefined)
const state = ref<UpdateState>({}), busy = ref(false), stateReady = ref(false), connectionError = ref('')
const reconnecting = ref(false), reconnectError = ref(''), reconnectTimedOut = ref(false)
const sources = ref<any[]>([]), sourceDialog = ref(false), tests = ref<Record<string,any>>({}), testing = ref(false)
const releases = ref<any[]|null>(null), notes = ref<any>(null)
const sourceStorageKey = 'edgepick-download-source'
function rememberedSource(){try{return localStorage.getItem(sourceStorageKey)||'direct'}catch{return 'direct'}}
const downloadSource = ref(rememberedSource())
const active = computed(()=>updateActive(state.value))
const canInstall = computed(()=>stateReady.value && !connectionError.value && !reconnectTimedOut.value && !active.value && !reconnecting.value && !checking.value && props.checks.verified.value && info.value?.installable && info.value.current===props.currentVersion)
const saved = computed(()=>({channel:'auto',...props.config.update}))
const channels:Record<string,string> = {auto:'跟随当前版本',stable:'稳定版',prerelease:'包含候选版'}
const testedCount = computed(()=>Object.values(tests.value).filter(t=>!t.pending).length)
const downloaded = computed(()=>Math.max(0,Number(state.value.downloadedBytes)||0))
const total = computed(()=>Math.max(0,Number(state.value.totalBytes)||0))
const downloadPercent = computed(()=>total.value>0?Math.min(100,Math.floor(downloaded.value/total.value*100)):undefined)
let timer:ReturnType<typeof setTimeout>|undefined, stopped=false, epoch=0
let pollController:AbortController|undefined, pollRequest:Promise<void>|undefined, stopRestart:(()=>void)|undefined
let watched:{id:string;version:string;instanceId:string;previousVersion:string}|undefined
const controllers = new Set<AbortController>()
const testControllers = new Set<AbortController>()
let testEpoch=0
watch(downloadSource,value=>{if(sources.value.some(s=>s.id===value))try{localStorage.setItem(sourceStorageKey,value)}catch{}})
watch([tag,()=>saved.value.channel],()=>{cancelTests();tests.value={};sourceDialog.value=false;releases.value=null;check(false)})
watch(()=>props.currentVersion,()=>props.checks.invalidate())
function cancelTests(){testEpoch++;for(const c of testControllers)c.abort();testControllers.clear();testing.value=false}
function stopPoll(){epoch++;clearTimeout(timer);pollController?.abort()}
function observe(next:UpdateState){
  state.value=next;stateReady.value=true;connectionError.value=''
  if(updateActive(next)){
    props.checks.invalidate()
    if(!watched && next.id && next.version)watched={id:next.id,version:next.version,instanceId:props.currentInstanceId,previousVersion:props.currentVersion}
  }
  if(!watched||next.id!==watched.id)return
  if(['failed','rolled_back','interrupted'].includes(next.phase||'')&&!next.recoveryPending){
    reportError((phases[next.phase!]||'更新未完成')+(next.error?'：'+next.error:''));watched=undefined
  }else if(['restarting','rollback','succeeded'].includes(next.phase||''))beginRestart()
}
function beginRestart(){
  if(!watched||reconnecting.value||reconnectTimedOut.value)return
  stopPoll();stopRestart?.();reconnecting.value=true;reconnectError.value=''
  const expected={...watched}
  stopRestart=pollRestart({
    probe:async signal=>{
      const next=await api<UpdateState>('update/state','GET',undefined,signal)
      if(stopped||signal.aborted||next.id!==expected.id)return {state:'waiting'}
      state.value=next
      if(['failed','rolled_back','interrupted'].includes(next.phase||''))return {state:'failed',message:(next.recoveryPending?'恢复尚未完成':phases[next.phase!])+(next.error?'：'+next.error:'')}
      if(next.phase!=='succeeded'||next.version!==expected.version||next.recoveryPending)return {state:'waiting'}
      const running=await api('status','GET',undefined,signal)
      const response=await fetch('/readyz',{credentials:'same-origin',cache:'no-store',signal})
      const ready=response.ok&&await response.json()
      if(stopped||signal.aborted||!ready?.ready||running.version!==expected.version||!running.instanceId||running.instanceId===expected.instanceId&&expected.previousVersion!==expected.version)return {state:'waiting'}
      return {state:'ready'}
    },
    onReady:()=>{reconnecting.value=false;props.checks.invalidate();notify('更新成功');location.reload()},
    onTimeout:()=>{reconnecting.value=false;reconnectTimedOut.value=true;reconnectError.value='重连超时（10 秒），未确认新版本启动成功。请检查服务状态后重试。';reportError(reconnectError.value)},
    onFailed:message=>{reconnecting.value=false;watched=undefined;props.checks.invalidate();reportError(message);schedulePoll(5000)},
  })
}
function retryConnection(){reconnectTimedOut.value=false;reconnectError.value='';beginRestart()}
function schedulePoll(delay:number){clearTimeout(timer);if(!stopped&&!reconnecting.value&&!reconnectTimedOut.value)timer=setTimeout(()=>void poll(),delay)}
function poll():Promise<void>{
  if(pollRequest)return pollRequest
  if(stopped||busy.value||reconnecting.value||reconnectTimedOut.value||document.hidden)return Promise.resolve()
  const generation=epoch,controller=new AbortController();pollController=controller
  const timeout=setTimeout(()=>controller.abort(),2000)
  const request=(async()=>{
    try{const next=await api<UpdateState>('update/state','GET',undefined,controller.signal);if(!stopped&&generation===epoch&&!controller.signal.aborted)observe(next)}
    catch{if(!stopped&&generation===epoch){connectionError.value='连接中断，正在重试';stateReady.value=false;props.checks.invalidate();if(watched&&['verifying','restarting','rollback'].includes(state.value.phase||''))beginRestart()}}
    finally{clearTimeout(timeout);if(pollController===controller)pollController=undefined}
  })().finally(()=>{if(pollRequest===request)pollRequest=undefined;schedulePoll(active.value||connectionError.value?1000:5000)})
  pollRequest=request;return request
}
async function request(path:string,method='GET',body?:unknown){const c=new AbortController();controllers.add(c);const timeout=setTimeout(()=>c.abort(),10000);try{return await api(path,method,body,c.signal)}finally{clearTimeout(timeout);controllers.delete(c)}}
async function action(fn:()=>Promise<void>){if(busy.value)return;busy.value=true;try{await fn()}catch(e){if(!stopped)reportError(e)}finally{busy.value=false;schedulePoll(0)}}
async function check(manual=true){
  if(active.value||reconnecting.value||busy.value)return
  await props.checks.refresh(manual)
  if(stopped)return
  if(manual){if(checkError.value)reportError(checkError.value);else notify(info.value?.available?`发现新版本 ${info.value.latest}`:'版本检查完成')}
}
async function install(){
  if(!canInstall.value||busy.value)return
  const expected=info.value!.latest,selection=tag.value,source=downloadSource.value
  if(!confirm(`安装 ${expected} 并重启服务？`))return
  await action(async()=>{
    stopPoll();await pollRequest
    // Cached candidates never authorize replacement; revalidate at the point of install.
    await props.checks.refresh(true)
    if(stopped||document.hidden)return
    if(!props.checks.isVerified()||!info.value?.installable||info.value.latest!==expected||tag.value!==selection||info.value.current!==props.currentVersion){reportError(checkError.value||'更新信息已变化，请重新检查并确认版本');return}
    const next=await request('update/install','POST',{version:expected,configRevision:props.config.revision,source})
    if(stopped)return
    stopRestart?.();reconnectTimedOut.value=false;reconnectError.value='';watched=undefined
    props.checks.invalidate();sourceDialog.value=false;observe(next);notify('更新已启动')
  })
}
async function saveSetting(key:string,event:Event){const raw=(event.target as HTMLSelectElement).value;await action(async()=>{
  const result=await request('config','PATCH',{revision:props.config.revision,update:{[key]:key==='channel'?raw:Number(raw)}})
  if(stopped)return
  emit('updated',result.config);props.checks.invalidate();notify(key==='channel'?'更新通道已保存':'自动检测间隔已保存')
})}
async function testSources(ids=sources.value.map(s=>s.id)){
  if(testing.value||busy.value)return
  testing.value=true
  const generation=++testEpoch
  if(!props.checks.isVerified())await check(true)
  if(stopped||generation!==testEpoch)return
  const version=info.value?.latest,target=info.value?.target
  if(!version||!target||!props.checks.isVerified()){testing.value=false;reportError(checkError.value||'请先检查目标版本');return}
  for(const id of ids)tests.value[id]={pending:true}
  const queue=[...ids]
  await Promise.all(Array.from({length:Math.min(3,queue.length)},async()=>{
    while(queue.length&&!stopped&&generation===testEpoch){
      const id=queue.shift()!,controller=new AbortController(),timeout=setTimeout(()=>controller.abort(),10000);testControllers.add(controller)
      try{const result=await api('update/sources/test','POST',{source:id,version},controller.signal);if(!stopped&&generation===testEpoch)tests.value[id]=result.version===version&&result.target===target?result:{ok:false,error:'测速版本或平台不匹配'}}
      catch(e){if(!stopped&&generation===testEpoch)tests.value[id]={ok:false,timedOut:controller.signal.aborted,error:controller.signal.aborted?'':String(e)}}
      finally{clearTimeout(timeout);testControllers.delete(controller)}
    }
  }))
  if(!stopped&&generation===testEpoch){testing.value=false;notify(`测速完成，${ids.filter(id=>tests.value[id]?.ok).length}/${ids.length} 个下载源可用`)}
}
function testLabel(id:string){const t=tests.value[id];return !t?'未测速':t.pending?'测速中':t.timedOut?'超时（10000 ms）':t.ok?`${t.latencyMs} ms`:'不可用'}
async function showReleases(){await action(async()=>{const result=await request('update/releases');if(!stopped)releases.value=result.items})}
function selectRelease(release:any){tag.value=release.tag_name;releases.value=null}
function bytes(value:number){return value<1024?`${value} B`:value<1048576?`${(value/1024).toFixed(1)} KiB`:`${(value/1048576).toFixed(2)} MiB`}
function visible(){if(!document.hidden){schedulePoll(0);void check(false)}else{stopPoll();cancelTests()}}
onMounted(()=>{void poll();void request('update/sources').then(result=>{if(stopped)return;sources.value=result.items;if(!sources.value.some(s=>s.id===downloadSource.value))downloadSource.value='direct'}).catch(e=>{if(!stopped)reportError(e)});void check(false);document.addEventListener('visibilitychange',visible)})
onUnmounted(()=>{stopped=true;stopPoll();stopRestart?.();cancelTests();for(const c of controllers)c.abort();controllers.clear();document.removeEventListener('visibilitychange',visible)})
</script>
<template>
  <p v-if="reconnecting" class="notice reconnect-message" role="status">正在重新连接服务，最多等待 10 秒</p>
  <p v-else-if="connectionError&&!reconnectError" class="notice" role="status">{{connectionError}}</p>
  <div v-if="reconnectError" class="reconnect-message"><p class="error">{{reconnectError}}</p><button v-if="reconnectTimedOut" @click="retryConnection"><RefreshCw :size="17"/>重试连接</button></div>
  <section class="section">
    <div class="section-title"><h2>版本检查</h2><button :disabled="busy||active||checking" @click="showReleases"><Search :size="17"/>版本列表</button></div>
    <dl class="details"><div><dt>当前版本</dt><dd class="mono">{{currentVersion}}</dd></div><div v-if="info"><dt>运行平台</dt><dd class="mono">{{info.target}}</dd></div><div><dt>版本选择</dt><dd>{{tag||'更新通道最新版本'}}</dd></div><div v-if="info"><dt>发布版本</dt><dd class="mono">{{info.latest}}</dd></div><div v-if="info"><dt>安装包</dt><dd class="mono">{{info.assetName||`edgepick-${info.target}.zip`}}</dd></div><div v-if="info"><dt>最近检测</dt><dd>{{date(info.checkedAt)}} <small v-if="!checks.verified.value" class="muted">上次结果，安装前需复核</small></dd></div></dl>
    <div class="form-grid"><label>更新通道<select :value="saved.channel" :disabled="busy||active" @change="saveSetting('channel',$event)"><option v-for="(label,key) in channels" :key="key" :value="key">{{label}}</option></select></label><label>自动检测间隔<select :value="saved.checkIntervalHours||24" :disabled="busy||active" @change="saveSetting('checkIntervalHours',$event)"><option v-for="hours in [1,6,12,24,48,168]" :key="hours" :value="hours">{{hours}} 小时</option></select></label></div>
    <div class="row tools"><button :disabled="busy||active||checking" @click="check()"><RefreshCw :size="17"/>{{checking?'检查中':'检查更新'}}</button><button :disabled="busy||active" @click="sourceDialog=true"><Globe :size="17"/>下载源</button><button v-if="info" @click="notes={tag_name:info.latest,body:info.notes,published_at:info.publishedAt}"><FileText :size="17"/>更新日志</button></div>
    <p v-if="checkError" class="notice" role="status">{{info?'暂时无法检测更新，保留上次结果。':'暂时无法检测更新。'}}{{checkError}}</p>
    <template v-if="info"><p v-if="!info.available" class="notice">{{checks.verified.value?'当前版本已是最新，或所选版本较旧':'上次检测未发现新版本'}}</p><p v-else-if="checks.verified.value&&!info.installable&&!active" class="notice">此版本没有当前平台的完整发行包</p><div v-else class="form-actions"><button class="primary" :disabled="busy||!canInstall" @click="sourceDialog=true"><Download :size="17"/>安装 {{info.latest}}</button></div></template>
  </section>
  <section v-if="active" class="section"><h2>更新状态</h2>
    <p v-if="state.recoveryPending" class="error" role="alert">恢复尚未完成，请检查服务状态。{{state.error}}</p>
    <div v-if="state.phase==='downloading'||downloaded>0" class="update-download"><div class="download-heading"><span>发行包下载</span><strong class="numeric">{{downloadPercent===undefined?'总大小未知':downloadPercent+'%'}}</strong></div><progress :value="downloadPercent" :max="100" aria-label="发行包下载进度"/><small class="muted numeric">{{bytes(downloaded)}} / {{total>0?bytes(total):'未知大小'}}</small></div>
    <dl class="details" aria-live="polite"><div><dt>状态</dt><dd>{{phases[state.phase!]||state.phase}}</dd></div><div><dt>版本</dt><dd>{{state.version||'尚未确定'}}</dd></div><div><dt>开始时间</dt><dd>{{date(state.startedAt)}}</dd></div></dl>
  </section>
  <EditorDialog v-if="sourceDialog" title="下载源" wide :busy="busy" @close="sourceDialog=false;cancelTests()">
    <form @submit.prevent="install"><fieldset :disabled="busy">
      <div class="section-title source-test-heading"><h3>{{info?.latest||'下载源'}}</h3><div class="row"><span v-if="testing" class="muted">{{testedCount}} / {{Object.keys(tests).length}}</span><button type="button" :disabled="busy||testing||checking||active" @click="testSources()"><Zap :size="17"/>{{testing?'测速中':'批量测速'}}</button></div></div>
      <div class="update-sources"><div v-for="source in sources" :key="source.id" class="update-source" :class="{chosen:downloadSource===source.id}"><label class="source-choice"><input v-model="downloadSource" type="radio" name="update-source" :value="source.id"/><span><strong>{{source.name}}</strong><small v-if="tests[source.id]?.error&&!tests[source.id].timedOut" class="danger">{{tests[source.id].error}}</small></span></label><span :class="['source-latency',{danger:tests[source.id]?.ok===false}]">{{testLabel(source.id)}}</span><button class="icon-button" type="button" :title="'测速 '+source.name" :disabled="busy||testing||checking||active" @click="testSources([source.id])"><Zap :size="17"/></button></div></div>
      <div v-if="info?.available" class="form-actions"><button class="primary" :disabled="busy||testing||!canInstall"><Download :size="17"/>下载并安装 {{info.latest}}</button></div>
    </fieldset></form>
  </EditorDialog>
  <EditorDialog v-if="releases" title="版本列表" wide @close="releases=null">
    <button @click="tag='';releases=null;check(false)"><Search :size="17"/>更新通道最新版本</button>
    <article v-for="release in releases" :key="release.tag_name" class="release-row"><div><strong class="mono">{{release.tag_name}}</strong><span class="release-channel">{{release.prerelease?'候选版':'稳定版'}}</span><small>{{date(release.published_at)}}</small></div><div class="row tools"><button @click="notes=release"><FileText :size="17"/>更新日志</button><button @click="selectRelease(release)"><Search :size="17"/>选择版本</button></div></article>
    <p v-if="!releases.length" class="empty">此通道暂无发行版本</p>
  </EditorDialog>
  <EditorDialog v-if="notes" :title="notes.tag_name+' 更新日志'" wide @close="notes=null"><p class="muted">{{date(notes.published_at)}}</p><pre class="release-notes">{{notes.body||'此版本没有更新日志'}}</pre></EditorDialog>
</template>
