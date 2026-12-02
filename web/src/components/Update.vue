<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { Download, FileText, Globe, RefreshCw, Save, Search, Zap } from '@lucide/vue'
import { api } from '../api'
import { notify, reportError } from '../feedback'
import EditorDialog from './EditorDialog.vue'

const props=defineProps<{config:any;currentVersion:string}>()
const emit=defineEmits<{updated:[config:any]}>()
const info=ref<any>(null),state=ref<any>({}),busy=ref(false),reconnecting=ref(false),tag=ref('')
const sources=ref<any[]>([]),sourceDraft=ref<any>(null),tests=ref<Record<string,any>>({}),testing=ref(false)
const releases=ref<any[]|null>(null),notes=ref<any>(null)
const saved=computed(()=>({channel:'auto',source:'direct',customPrefix:'',...props.config.update}))
const sourceName=computed(()=>sources.value.find(s=>s.id===saved.value.source)?.name||'GitHub 直连')
const active=computed(()=>['downloading','verifying','restarting','rollback'].includes(state.value.phase))
const channels:Record<string,string>={auto:'跟随当前版本',stable:'稳定版',prerelease:'包含候选版'}
const phases:Record<string,string>={downloading:'下载中',verifying:'校验中',restarting:'正在重启服务',rollback:'正在恢复旧版本',succeeded:'更新成功',failed:'更新失败',rolled_back:'已恢复旧版本',interrupted:'更新中断'}
const testedCount=computed(()=>Object.values(tests.value).filter(t=>!t.pending).length)
let timer:ReturnType<typeof setTimeout>|undefined
let stopped=false
async function poll(){
  try{state.value=await api('update/state');reconnecting.value=false}catch{reconnecting.value=true}
  if(!stopped)timer=setTimeout(poll,active.value||reconnecting.value?1500:5000)
}
async function action(fn:()=>Promise<void>){if(busy.value)return;busy.value=true;try{await fn()}catch(e){reportError(e)}finally{busy.value=false}}
async function check(){await action(async()=>{
  info.value=null
  info.value=await api(`update?version=${encodeURIComponent(tag.value)}`)
  state.value=info.value.state
  notify(info.value.available?`发现新版本 ${info.value.latest}`:'版本检查完成')
})}
async function install(){
  if(!info.value?.installable||!confirm(`安装 ${info.value.latest} 并重启服务？`))return
  await action(async()=>{state.value=await api('update/install','POST',{version:info.value.latest,configRevision:props.config.revision});info.value=null})
}
function openSources(){sourceDraft.value={...saved.value};tests.value={}}
async function saveSources(){await action(async()=>{
  const result=await api('config','PATCH',{revision:props.config.revision,update:sourceDraft.value})
  emit('updated',result.config);sourceDraft.value=null;info.value=null;notify('更新源配置已保存')
})}
async function testSources(){
  if(testing.value)return
  testing.value=true;tests.value={}
  const selection={...sourceDraft.value}
  const options=sources.value.filter(s=>s.id!=='custom'||selection.customPrefix.trim())
  for(const option of options)tests.value[option.id]={pending:true}
  let index=0
  await Promise.all(Array.from({length:Math.min(3,options.length)},async()=>{
    while(index<options.length){
      const option=options[index++]
      try{tests.value[option.id]=await api('update/sources/test','POST',{...selection,source:option.id})}
      catch(e){tests.value[option.id]={ok:false,error:e instanceof Error?e.message:String(e)}}
    }
  }))
  testing.value=false
  notify(`测速完成，${Object.values(tests.value).filter(t=>t.ok).length}/${options.length} 个下载源可用`)
}
function testLabel(id:string){const test=tests.value[id];return !test?'未测速':test.pending?'测速中':test.ok?`${test.latencyMs} ms`:'不可用'}
async function showReleases(){await action(async()=>{releases.value=(await api('update/releases')).items})}
function selectRelease(release:any){tag.value=release.tag_name;releases.value=null;check()}
function date(value:string){return value&&value!=='0001-01-01T00:00:00Z'?new Date(value).toLocaleString():'未知时间'}
onMounted(()=>{poll();api('update/sources').then(result=>sources.value=result.items).catch(reportError)})
onUnmounted(()=>{stopped=true;clearTimeout(timer)})
</script>
<template>
  <p v-if="reconnecting" class="notice" role="status">正在重新连接服务</p>
  <section class="section">
    <div class="section-title"><h2>版本检查</h2><button :disabled="busy||active" @click="showReleases"><Search :size="17"/>版本列表</button></div>
    <dl class="details"><div><dt>当前版本</dt><dd class="mono">{{info?.current||currentVersion}}</dd></div><div><dt>更新通道</dt><dd>{{channels[saved.channel]}}</dd></div><div><dt>下载源</dt><dd>{{sourceName}}</dd></div><div v-if="info"><dt>运行平台</dt><dd class="mono">{{info.target}}</dd></div><div v-if="info"><dt>发布版本</dt><dd class="mono">{{info.latest}}</dd></div><div v-if="info"><dt>发布时间</dt><dd>{{date(info.publishedAt)}}</dd></div></dl>
    <form class="row inline-form" @submit.prevent="check"><label>指定版本<input v-model="tag" placeholder="留空使用更新通道" maxlength="64" :disabled="busy||active"/></label><button :disabled="busy||active"><RefreshCw :size="17"/>{{busy?'检查中':'检查更新'}}</button></form>
    <div class="row tools"><button :disabled="busy||active" @click="openSources"><Globe :size="17"/>加速源设置</button><button v-if="info" :disabled="busy" @click="notes={tag_name:info.latest,body:info.notes,published_at:info.publishedAt}"><FileText :size="17"/>更新日志</button></div>
    <template v-if="info"><p v-if="!info.available" class="notice">当前版本已是最新，或所选版本较旧</p><p v-else-if="!info.installable" class="error">此版本没有当前平台的完整发行包</p><div v-else class="form-actions"><button class="primary" :disabled="busy||active" @click="install"><Download :size="17"/>安装 {{info.latest}}</button></div></template>
  </section>
  <section v-if="state.phase" class="section"><h2>更新状态</h2><dl class="details" aria-live="polite"><div><dt>状态</dt><dd>{{phases[state.phase]||state.phase}}</dd></div><div><dt>版本</dt><dd>{{state.version||'尚未确定'}}</dd></div><div><dt>开始时间</dt><dd>{{date(state.startedAt)}}</dd></div><div v-if="state.finishedAt"><dt>结束时间</dt><dd>{{date(state.finishedAt)}}</dd></div></dl><p v-if="state.error" class="error" role="alert">{{state.error}}</p></section>
  <EditorDialog v-if="sourceDraft" title="加速源设置" wide :busy="busy||testing" @close="sourceDraft=null">
    <form @submit.prevent="saveSources"><fieldset :disabled="busy||testing">
      <div class="form-grid"><label>更新通道<select v-model="sourceDraft.channel"><option v-for="(label,key) in channels" :key="key" :value="key">{{label}}</option></select></label><label>自定义加速源<input v-model="sourceDraft.customPrefix" type="url" placeholder="https://mirror.example/{url}" @input="delete tests.custom"/></label></div>
      <div class="section-title source-test-heading"><h3>下载源</h3><div class="row"><span v-if="testing" class="muted">{{testedCount}} / {{Object.keys(tests).length}}</span><button type="button" :disabled="busy||testing" @click="testSources"><Zap :size="17"/>{{testing?'测速中':'批量测速'}}</button></div></div>
      <div class="update-sources"><label v-for="source in sources" :key="source.id" class="update-source" :class="{chosen:sourceDraft.source===source.id}">
        <input v-model="sourceDraft.source" type="radio" name="update-source" :value="source.id" :disabled="source.id==='custom'&&!sourceDraft.customPrefix.trim()"/>
        <span><strong>{{source.name}}</strong><small v-if="tests[source.id]&&!tests[source.id].pending">版本接口：{{tests[source.id].metadataOK?'可用':'不可用，检测时尝试直连'}}</small><small v-if="tests[source.id]?.error" class="danger">{{tests[source.id].error}}</small></span>
        <span :class="['source-latency',{danger:tests[source.id]?.ok===false}]">{{testLabel(source.id)}}</span>
      </label></div>
      <div class="form-actions"><button class="primary" :disabled="sourceDraft.source==='custom'&&!sourceDraft.customPrefix.trim()"><Save :size="17"/>保存配置</button></div>
    </fieldset></form>
  </EditorDialog>
  <EditorDialog v-if="releases" title="版本列表" wide @close="releases=null">
    <article v-for="release in releases" :key="release.tag_name" class="release-row"><div><strong class="mono">{{release.tag_name}}</strong><span class="release-channel">{{release.prerelease?'候选版':'稳定版'}}</span><small>{{date(release.published_at)}}</small></div><div class="row tools"><button @click="notes=release"><FileText :size="17"/>更新日志</button><button @click="selectRelease(release)"><Search :size="17"/>选择版本</button></div></article>
    <p v-if="!releases.length" class="empty">此通道暂无发行版本</p>
  </EditorDialog>
  <EditorDialog v-if="notes" :title="notes.tag_name+' 更新日志'" wide @close="notes=null"><p class="muted">{{date(notes.published_at)}}</p><pre class="release-notes">{{notes.body||'此版本没有更新日志'}}</pre></EditorDialog>
</template>
