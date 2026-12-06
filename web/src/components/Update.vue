<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { Download, FileText, Globe, RefreshCw, Search, Zap } from '@lucide/vue'
import { api } from '../api'
import { notify, reportError } from '../feedback'
import EditorDialog from './EditorDialog.vue'

const props=defineProps<{config:any;currentVersion:string;currentInstanceId:string}>()
const emit=defineEmits<{updated:[config:any]}>()
const sourceStorageKey='edgepick-download-source'
function rememberedSource(){try{return localStorage.getItem(sourceStorageKey)||'direct'}catch{return 'direct'}}
const info=ref<any>(null),state=ref<any>({}),busy=ref(false),reconnecting=ref(false),connectionLost=ref(false),tag=ref('')
const reconnectError=ref(''),reconnectSeconds=ref(10),reconnectTimedOut=ref(false)
const sources=ref<any[]>([]),sourceDialog=ref(false),downloadSource=ref(rememberedSource()),tests=ref<Record<string,any>>({}),testing=ref(false)
const releases=ref<any[]|null>(null),notes=ref<any>(null)
const saved=computed(()=>({channel:'auto',...props.config.update}))
const active=computed(()=>['downloading','verifying','restarting','rollback'].includes(state.value.phase))
const channels:Record<string,string>={auto:'跟随当前版本',stable:'稳定版',prerelease:'包含候选版'}
const phases:Record<string,string>={downloading:'下载中',verifying:'校验中',restarting:'正在重启服务',rollback:'正在恢复旧版本',succeeded:'更新成功',failed:'更新失败',rolled_back:'已恢复旧版本',interrupted:'更新中断'}
const testedCount=computed(()=>Object.values(tests.value).filter(t=>!t.pending).length)
const downloaded=computed(()=>Math.max(0,Number(state.value.downloadedBytes)||0))
const total=computed(()=>Math.max(0,Number(state.value.totalBytes)||0))
const downloadPercent=computed(()=>total.value>0?Math.min(100,Math.floor(downloaded.value/total.value*100)):undefined)
let timer:ReturnType<typeof setTimeout>|undefined
let restartTimer:ReturnType<typeof setTimeout>|undefined
let pollController:AbortController|undefined
const sourceControllers=new Set<AbortController>()
let stopped=false,reloading=false,generation=0,reconnectDeadline=0
let watchedUpdate:{id:string;instanceId:string;version:string}|undefined
watch(downloadSource,value=>{if(sources.value.some(s=>s.id===value))try{localStorage.setItem(sourceStorageKey,value)}catch{}})
function schedulePoll(delay:number){clearTimeout(timer);timer=setTimeout(poll,delay)}
function restartPolling(){generation++;pollController?.abort();schedulePoll(0)}
function startReconnect(){
  if(reconnectDeadline||reconnectTimedOut.value)return
  reconnecting.value=true;reconnectError.value='';reconnectSeconds.value=10
  reconnectDeadline=Date.now()+10000
  restartTimer=setTimeout(()=>{
    reconnecting.value=false;reconnectTimedOut.value=true
    reconnectError.value='重连超时（10 秒），未确认新版本启动成功。请检查服务状态后重试。'
    pollController?.abort();clearTimeout(timer);reportError(reconnectError.value)
  },10000)
}
function stopReconnect(){clearTimeout(restartTimer);reconnectDeadline=0;reconnecting.value=false}
function observeState(next:any){
  state.value=next
  if(active.value&&next.id&&watchedUpdate?.id!==next.id){
    stopReconnect();reconnectError.value=''
    watchedUpdate={id:next.id,instanceId:props.currentInstanceId,version:props.currentVersion}
  }
  if(!watchedUpdate||watchedUpdate.id!==next.id)return
  if(['restarting','rollback','succeeded'].includes(next.phase))startReconnect()
  if(['failed','rolled_back','interrupted'].includes(next.phase)){
    stopReconnect();reconnectError.value=phases[next.phase]+(next.error?`：${next.error}`:'')
    watchedUpdate=undefined;reportError(reconnectError.value)
  }
}
function retryConnection(){
  reconnectTimedOut.value=false;reconnectDeadline=0
  startReconnect();restartPolling()
}
async function poll(){
  const currentGeneration=generation,controller=new AbortController()
  pollController=controller
  const timeout=setTimeout(()=>controller.abort(),Math.min(2000,reconnectDeadline?Math.max(1,reconnectDeadline-Date.now()):2000))
  const valid=()=>!stopped&&!reconnectTimedOut.value&&currentGeneration===generation
  try{
    const next=await api('update/state','GET',undefined,controller.signal)
    if(!valid())return
    connectionLost.value=false;observeState(next)
    // A ready old process or a rolled-back process must not count as update success.
    if(reconnecting.value&&next.phase==='succeeded'&&next.id===watchedUpdate?.id){
      const running=await api('status','GET',undefined,controller.signal)
      if(valid()&&running.version===next.version&&running.instanceId&&(running.instanceId!==watchedUpdate?.instanceId||watchedUpdate?.version===next.version)){
        reloading=true;stopReconnect();window.location.reload()
      }
    }
  }catch{
    if(valid()){
      connectionLost.value=true
      if(watchedUpdate&&['verifying','restarting','rollback'].includes(state.value.phase))startReconnect()
    }
  }finally{
    clearTimeout(timeout)
    if(pollController===controller)pollController=undefined
    if(valid()&&!reloading){
      if(reconnectDeadline)reconnectSeconds.value=Math.max(0,Math.ceil((reconnectDeadline-Date.now())/1000))
      schedulePoll(reconnecting.value?500:active.value||connectionLost.value?1000:5000)
    }
  }
}
async function action(fn:()=>Promise<void>){if(busy.value)return;busy.value=true;try{await fn()}catch(e){reportError(e)}finally{busy.value=false}}
async function check(){await action(async()=>{
  info.value=null
  info.value=await api(`update?version=${encodeURIComponent(tag.value)}`)
  observeState(info.value.state);restartPolling()
  notify(info.value.available?`发现新版本 ${info.value.latest}`:'版本检查完成')
})}
async function install(){
  if(!info.value?.installable||!confirm(`安装 ${info.value.latest} 并重启服务？`))return
  await action(async()=>{
    const next=await api('update/install','POST',{version:info.value.latest,configRevision:props.config.revision,source:downloadSource.value})
    stopReconnect();reconnectTimedOut.value=false;reconnectError.value=''
    observeState(next);info.value=null;sourceDialog.value=false;restartPolling()
  })
}
function openSources(){sourceDialog.value=true}
async function saveChannel(event:Event){const channel=(event.target as HTMLSelectElement).value;await action(async()=>{
  const result=await api('config','PATCH',{revision:props.config.revision,update:{channel}})
  emit('updated',result.config);info.value=null;notify('更新通道已保存')
})}
async function testSources(){
  if(testing.value)return
  testing.value=true;tests.value={}
  const options=sources.value
  for(const option of options)tests.value[option.id]={pending:true}
  let index=0
  await Promise.all(Array.from({length:Math.min(3,options.length)},async()=>{
    while(index<options.length&&!stopped){
      const option=options[index++]
      const controller=new AbortController(),timeout=setTimeout(()=>controller.abort(),10000)
      sourceControllers.add(controller)
      try{tests.value[option.id]=await api('update/sources/test','POST',{source:option.id},controller.signal)}
      catch(e){tests.value[option.id]={ok:false,timedOut:controller.signal.aborted,latencyMs:10000,error:controller.signal.aborted?'':e instanceof Error?e.message:String(e)}}
      finally{clearTimeout(timeout);sourceControllers.delete(controller)}
    }
  }))
  testing.value=false
  if(!stopped)notify(`测速完成，${Object.values(tests.value).filter(t=>t.ok).length}/${options.length} 个下载源可用`)
}
function testLabel(id:string){const test=tests.value[id];return !test?'未测速':test.pending?'测速中':test.timedOut?'超时（10000 ms）':test.ok?`${test.latencyMs} ms`:'不可用'}
async function showReleases(){await action(async()=>{releases.value=(await api('update/releases')).items})}
function selectRelease(release:any){tag.value=release.tag_name;releases.value=null;check()}
function date(value:string){return value&&value!=='0001-01-01T00:00:00Z'?new Date(value).toLocaleString():'未知时间'}
function bytes(value:number){return value<1024?`${value} B`:value<1048576?`${(value/1024).toFixed(1)} KiB`:`${(value/1048576).toFixed(2)} MiB`}
onMounted(()=>{poll();api('update/sources').then(result=>{
  if(stopped)return
  sources.value=result.items
  if(!sources.value.some(s=>s.id===downloadSource.value))downloadSource.value='direct'
}).catch(e=>{if(!stopped)reportError(e)})})
onUnmounted(()=>{stopped=true;generation++;clearTimeout(timer);stopReconnect();pollController?.abort();for(const controller of sourceControllers)controller.abort()})
</script>
<template>
  <p v-if="reconnecting" class="notice reconnect-message" role="status">正在重新连接服务，剩余 {{reconnectSeconds}} 秒</p>
  <p v-else-if="connectionLost&&!reconnectError" class="notice" role="status">连接中断，正在重试</p>
  <div v-if="reconnectError" class="reconnect-message"><p class="error">{{reconnectError}}</p><button v-if="reconnectTimedOut" @click="retryConnection"><RefreshCw :size="17"/>重试连接</button></div>
  <section class="section">
    <div class="section-title"><h2>版本检查</h2><button :disabled="busy||active" @click="showReleases"><Search :size="17"/>版本列表</button></div>
    <dl class="details"><div><dt>当前版本</dt><dd class="mono">{{info?.current||currentVersion}}</dd></div><div v-if="info"><dt>运行平台</dt><dd class="mono">{{info.target}}</dd></div><div v-if="info"><dt>发布版本</dt><dd class="mono">{{info.latest}}</dd></div><div v-if="info"><dt>发布时间</dt><dd>{{date(info.publishedAt)}}</dd></div></dl>
    <label>更新通道<select :value="saved.channel" :disabled="busy||active" @change="saveChannel"><option v-for="(label,key) in channels" :key="key" :value="key">{{label}}</option></select></label>
    <form class="row inline-form" @submit.prevent="check"><label>指定版本<input v-model="tag" placeholder="留空使用更新通道" maxlength="64" :disabled="busy||active"/></label><button :disabled="busy||active"><RefreshCw :size="17"/>{{busy?'检查中':'检查更新'}}</button></form>
    <div class="row tools"><button :disabled="busy||active" @click="openSources"><Globe :size="17"/>下载源</button><button v-if="info" :disabled="busy" @click="notes={tag_name:info.latest,body:info.notes,published_at:info.publishedAt}"><FileText :size="17"/>更新日志</button></div>
    <template v-if="info"><p v-if="!info.available" class="notice">当前版本已是最新，或所选版本较旧</p><p v-else-if="!info.installable" class="error">此版本没有当前平台的完整发行包</p><div v-else class="form-actions"><button class="primary" :disabled="busy||active" @click="openSources"><Download :size="17"/>安装 {{info.latest}}</button></div></template>
  </section>
  <section v-if="state.phase" class="section"><h2>更新状态</h2>
    <div v-if="state.phase==='downloading'||downloaded>0" class="update-download">
      <div class="download-heading"><span>发行包下载</span><strong class="numeric">{{downloadPercent===undefined?'总大小未知':downloadPercent+'%'}}</strong></div>
      <progress :value="downloadPercent" :max="100" aria-label="发行包下载进度"/>
      <small class="muted numeric">{{bytes(downloaded)}} / {{total>0?bytes(total):'未知大小'}}</small>
    </div>
    <dl class="details" aria-live="polite"><div><dt>状态</dt><dd>{{phases[state.phase]||state.phase}}</dd></div><div><dt>版本</dt><dd>{{state.version||'尚未确定'}}</dd></div><div><dt>开始时间</dt><dd>{{date(state.startedAt)}}</dd></div><div v-if="state.finishedAt"><dt>结束时间</dt><dd>{{date(state.finishedAt)}}</dd></div></dl><p v-if="state.error" class="error" role="alert">{{state.error}}</p>
  </section>
  <EditorDialog v-if="sourceDialog" title="下载源" wide :busy="busy||testing" @close="sourceDialog=false">
    <form @submit.prevent="install"><fieldset :disabled="busy||testing">
      <div class="section-title source-test-heading"><h3>下载源</h3><div class="row"><span v-if="testing" class="muted">{{testedCount}} / {{Object.keys(tests).length}}</span><button type="button" :disabled="busy||testing" @click="testSources"><Zap :size="17"/>{{testing?'测速中':'批量测速'}}</button></div></div>
      <div class="update-sources"><label v-for="source in sources" :key="source.id" class="update-source" :class="{chosen:downloadSource===source.id}">
        <input v-model="downloadSource" type="radio" name="update-source" :value="source.id"/>
        <span><strong>{{source.name}}</strong><small v-if="tests[source.id]?.error&&!tests[source.id].timedOut" class="danger">{{tests[source.id].error}}</small></span>
        <span :class="['source-latency',{danger:tests[source.id]?.ok===false}]">{{testLabel(source.id)}}</span>
      </label></div>
      <div v-if="info?.installable" class="form-actions"><button class="primary" :disabled="busy||active"><Download :size="17"/>下载并安装 {{info.latest}}</button></div>
    </fieldset></form>
  </EditorDialog>
  <EditorDialog v-if="releases" title="版本列表" wide @close="releases=null">
    <article v-for="release in releases" :key="release.tag_name" class="release-row"><div><strong class="mono">{{release.tag_name}}</strong><span class="release-channel">{{release.prerelease?'候选版':'稳定版'}}</span><small>{{date(release.published_at)}}</small></div><div class="row tools"><button @click="notes=release"><FileText :size="17"/>更新日志</button><button @click="selectRelease(release)"><Search :size="17"/>选择版本</button></div></article>
    <p v-if="!releases.length" class="empty">此通道暂无发行版本</p>
  </EditorDialog>
  <EditorDialog v-if="notes" :title="notes.tag_name+' 更新日志'" wide @close="notes=null"><p class="muted">{{date(notes.published_at)}}</p><pre class="release-notes">{{notes.body||'此版本没有更新日志'}}</pre></EditorDialog>
</template>
