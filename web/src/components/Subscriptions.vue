<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { ArrowUpRight, Copy, Download, ExternalLink, KeyRound, Laptop, Link, List, Plus, Pencil, QrCode, Save, Smartphone, Trash2 } from '@lucide/vue'
import { api, APIError } from '../api'
import { copyText } from '../clipboard'
import { notify, reportError } from '../feedback'
import EditorDialog from './EditorDialog.vue'
import LinkDialog from './LinkDialog.vue'
import { metricName as latencyMetricName, metrics } from '../metrics'
import ProbeDiagnostics from './ProbeDiagnostics.vue'

defineProps<{verifyWs?:boolean;targets?:any[];networks?:any[]}>()
const defaultTemplate = '{name}#{region}#{source}#{ip}#{latency}'
const bandwidthMetric = 'downloadMiBps'
function metricName(metric?:string){return metric===bandwidthMetric?'下载带宽（从高到低）':latencyMetricName(metric)}
type NodeInfo={name:string;address:string;port:number;source:string;region:string;latencyMs:number|null;sortMetric?:string;sortValueMs:number|null;downloadMiBps?:number;tls:boolean;host:string;path:string;serverName:string}
function speed(node:NodeInfo){return node.downloadMiBps==null?'未测速':node.downloadMiBps.toFixed(2)+' MiB/s'}
function sortValue(node:NodeInfo){return node.sortMetric===bandwidthMetric?speed(node):node.sortValueMs==null?'未记录':node.sortValueMs.toFixed(2)+' ms'}
const publication=ref<any>(null)
const publicationVersions=ref<any[]>([])
const generationReport=ref<any>(null)
const items=ref<any[]>([]), clients=ref<any[]>([]), selected=ref('official'), busy=ref(false), generationActive=ref(false)
const links=ref<Record<string,string>>({}), dialog=ref(''), linksOpen=ref(false)
const draft=ref<any>(null), creating=ref(false), nodeData=ref<{items:NodeInfo[];revision:string}|null>(null), nodeIndex=ref(0), search=ref('')
const formats=[['sub','自动识别 /sub'],['v2ray','V2Ray Base64'],['clash','Mihomo YAML'],['singbox','sing-box JSON'],['vless','VLESS URI']]
const fields=[['name','订阅名'],['region','地区'],['source','来源'],['ip','IP'],['latency','TCP 延迟（兼容）'],['tcp','TCP 延迟'],['ttfb','首字节耗时'],['total','请求总耗时'],['download','下载带宽'],['port','端口'],['index','序号']]
const current=computed(()=>items.value.find(s=>s.id===selected.value))
const filteredNodes=computed(()=>nodeData.value?.items.filter((n:any)=>[n.name,n.address,n.region,n.source].join(' ').toLowerCase().includes(search.value.toLowerCase()))||[])
const selectedNode=computed(()=>filteredNodes.value[nodeIndex.value])
const preview=computed(()=>{
  const values:Record<string,string>={source:draft.value?.profileIds[0]||'official',name:draft.value?.name||'订阅名',region:'中国香港',ip:'192.0.2.1',latency:'12.34ms',tcp:'12.34ms',ttfb:'42.51ms',total:'45.67ms',download:'8.50MiB/s',port:'443',index:'1'}
  return (draft.value?.nameTemplate||defaultTemplate).replace(/\{([^{}]+)\}/g,(_:string,k:string)=>values[k]??`{${k}}`)
})
async function load(){const [s,c]=await Promise.all([api('subscriptions'),api('clients')]);items.value=s.items;clients.value=c.items}
async function loadPublications(){if(!selected.value){publicationVersions.value=[];return}const result=await api(`subscriptions/${selected.value}/publications`);publicationVersions.value=result.items}
async function act(fn:()=>Promise<void>){if(busy.value)return;busy.value=true;try{await fn()}catch(e){reportError(e)}finally{busy.value=false}}
function openEditor(isNew:boolean){
  creating.value=isNew
  draft.value=isNew
     ? {id:'sub-'+crypto.getRandomValues(new Uint32Array(1))[0].toString(16),name:'',profileIds:['official','relay'],family:'dual',scheme:'all',nodeLimit:50,minimumNodes:0,maxResultAgeHours:0,nameTemplate:defaultTemplate,sortMetric:'inherit',qualityPolicy:'',targetId:'',networkId:'',includeRegions:[],ports:[],minDownloadMiBps:0,maxLatencyMs:0,maxLossPercent:null,minCoveragePercent:0,maxDropPercent:0}
    : {minimumNodes:0,maxResultAgeHours:0,...JSON.parse(JSON.stringify(current.value)),sortMetric:current.value.sortMetric||'inherit',nameTemplate:current.value.nameTemplate||defaultTemplate}
  draft.value.includeRegionsText=(draft.value.includeRegions||[]).join(', ')
  draft.value.portsText=(draft.value.ports||[]).join(', ')
  draft.value.maxLossText=draft.value.maxLossPercent==null?'':String(draft.value.maxLossPercent)
}
function createVariant(){
  const source=current.value
  openEditor(true)
  Object.assign(draft.value,{
     profileIds:[...source.profileIds],family:source.family,scheme:source.scheme,
     targetId:source.targetId||'',networkId:source.networkId||'',
    nodeLimit:source.nodeLimit,minimumNodes:source.minimumNodes||0,maxResultAgeHours:source.maxResultAgeHours||0,
    nameTemplate:source.nameTemplate||defaultTemplate,
    sortMetric:source.sortMetric===bandwidthMetric?'tcpMeanMs':bandwidthMetric,
  })
}
function insertField(event:Event){const select=event.target as HTMLSelectElement;if(select.value)draft.value.nameTemplate+='{'+select.value+'}';select.value=''}
async function save(){await act(async()=>{
  const id=draft.value.id,isNew=creating.value
  const payload=JSON.parse(JSON.stringify(draft.value))
  const regions=String(payload.includeRegionsText||'').split(',').map((value:string)=>value.trim()).filter(Boolean)
  const portText=String(payload.portsText||'').trim()
  const ports=portText?portText.split(',').map((value:string)=>Number(value.trim())):[]
  if(ports.some((port:number)=>!Number.isInteger(port)||port<1||port>65535)){reportError('端口请用逗号分隔，并填写 1 至 65535 的整数');return}
  const lossText=String(payload.maxLossText||'').trim()
  const maxLoss=lossText===''?null:Number(lossText)
  if(maxLoss!==null&&(!Number.isFinite(maxLoss)||maxLoss<0||maxLoss>100)){reportError('最大失败率应为 0 至 100%');return}
  payload.includeRegions=[...new Set(regions)];payload.ports=[...new Set(ports)];payload.maxLossPercent=maxLoss
  delete payload.includeRegionsText;delete payload.portsText;delete payload.maxLossText
  await api(isNew?'subscriptions':`subscriptions/${id}`,isNew?'POST':'PATCH',payload)
  draft.value=null
  if(isNew){selected.value=id;links.value={}}
  await load();notify(isNew?'订阅已创建':'订阅配置已保存')
})}
async function generateCurrent(forceVerify=false,confirmDrop=false,preview:any=null){
  generationReport.value=null
  generationActive.value=true
  const id=selected.value
  const pending=api(`subscriptions/${id}/generate`,'POST',{forceVerify,confirmDrop,preview}).then((value:any)=>({value}),error=>({error}))
  try {
    let result:any
    while(true){
      const progress=await api(`subscriptions/${id}/progress`)
      if(progress.report)generationReport.value=progress.report
      const completed=await Promise.race([pending,new Promise<null>(resolve=>setTimeout(()=>resolve(null),400))])
      if(completed){if('error'in completed)throw completed.error;result=completed.value;break}
    }
    generationReport.value=result.generationReport
    return result
  }
  catch(error) { if(error instanceof APIError)generationReport.value=error.details.report; throw error }
  finally {generationActive.value=false}
}
async function cancelGeneration(){if(!generationActive.value)return;try{await api(`subscriptions/${selected.value}/cancel`,'POST');notify('已请求取消订阅生成')}catch(e){reportError(e)}}
async function prepareAndGenerate(forceVerify=false){
  const preview=await api(`subscriptions/${selected.value}/preview`,'POST',{})
  let confirmed=false
  if(preview.confirmationRequired){
    const pending=preview.wsVerificationPending?`；另有 ${preview.wsVerificationPending} 个节点还需实时 WS 校验`:''
    const previousCount=preview.nodes.length+preview.removals.length-preview.additions.length
    if(!confirm(`预计节点由 ${previousCount} 降至 ${preview.nodes.length}（下降 ${preview.dropPercent.toFixed(1)}%），新增 ${preview.additions.length}、移除 ${preview.removals.length}${pending}。确认继续？`))return null
    confirmed=true
  }
  return generateCurrent(forceVerify,confirmed,preview)
}
async function generate(){await act(async()=>{const result=await prepareAndGenerate();if(!result)return;await load();notify('已发布新版本订阅')})}
async function forceGenerate(){await act(async()=>{const result=await prepareAndGenerate(true);if(!result)return;await load();notify('已重新校验并发布订阅')})}
async function reveal(){await act(async()=>{
  let generated=false
  if(!current.value.currentRevision){const result=await prepareAndGenerate();if(!result)return;generated=true;await load()}
  links.value=(await api(`subscriptions/${selected.value}/links`,'POST',{baseUrl:location.origin})).links
  linksOpen.value=true
  if(generated)notify(`已生成 ${current.value.nodeCount} 个节点并获取链接`)
})}
async function showNodes(){await act(async()=>{const result=await api(`subscriptions/${selected.value}/nodes`);nodeIndex.value=0;search.value='';nodeData.value=result})}
async function rotate(){if(!confirm('轮换后旧订阅链接立即失效，继续？'))return;await act(async()=>{await api(`subscriptions/${selected.value}/rotate-key`,'POST');links.value={};await load();notify('订阅密钥已轮换')})}
async function remove(){if(['official','relay'].includes(selected.value)||!confirm('删除后该订阅密钥立即失效，继续？'))return;await act(async()=>{await api(`subscriptions/${selected.value}`,'DELETE');links.value={};await load();selected.value=items.value[0]?.id||'';notify('订阅已删除')})}
async function pinPublication(revision:string,pinned:boolean){await act(async()=>{await api(`subscriptions/${selected.value}/publications/${revision}/pin`,'POST',{pinned});await loadPublications();notify(pinned?'版本已锁定':'版本已解除锁定')})}
async function rollbackPublication(revision:string){if(!confirm('将此历史版本恢复为当前订阅吗？订阅链接和密钥不变。'))return;await act(async()=>{await api(`subscriptions/${selected.value}/publications/${revision}/rollback`,'POST',{});await load();await loadPublications();notify('已恢复历史版本')})}
async function deletePublication(revision:string){if(!confirm('删除此历史发布版本？当前版本和已锁定版本不能删除。'))return;await act(async()=>{await api(`subscriptions/${selected.value}/publications/${revision}`,'DELETE');await loadPublications();notify('历史版本已删除')})}
async function copy(value:string){if(await copyText(value))notify('订阅链接已复制');else{dialog.value=value;await nextTick();reportError('浏览器未允许复制，链接已选中')}}
function importURL(client:any){const link=links.value[client.format];if(!link||!client.scheme)return '';return client.scheme.replace('{url}',encodeURIComponent(link)).replace('{name}',encodeURIComponent(current.value.name))}
onMounted(()=>act(async()=>{await load();await loadPublications()}))
watch(selected,()=>{generationReport.value=null;void loadPublications().catch(reportError)})
watch(()=>[selected.value,current.value?.currentRevision],async(_,__,onCleanup)=>{
  const controller=new AbortController();onCleanup(()=>controller.abort())
  const id=selected.value,revision=current.value?.currentRevision
  publication.value=null
  if(!revision)return
  try{const info=await api(`subscriptions/${id}/publication`,'GET',undefined,controller.signal);if(!controller.signal.aborted&&selected.value===id&&current.value?.currentRevision===revision)publication.value=info}catch(e){if(!controller.signal.aborted)reportError(e)}
})
</script>
<template>
  <div class="filterbar"><label>订阅<select v-model="selected" :disabled="busy" @change="links={}"><option v-for="item in items" :key="item.id" :value="item.id">{{item.name}}</option></select></label><button :disabled="busy" @click="openEditor(true)"><Plus :size="17"/>新建订阅</button></div>
  <template v-if="current">
    <section class="section">
      <div class="section-title"><h2>节点来源</h2><div class="row tools"><button :disabled="busy" @click="createVariant"><Copy :size="17"/>同来源另建</button><button :disabled="busy" @click="openEditor(false)"><Pencil :size="17"/>编辑配置</button></div></div>
      <p class="config-summary">{{current.profileIds.map((id:string)=>id==='official'?'官方结果':'中转结果').join(' + ')}} · {{current.family==='dual'?'双栈':current.family.toUpperCase()}} · {{current.scheme==='all'?'HTTP + HTTPS':current.scheme.toUpperCase()}} · 最多 {{current.nodeLimit}} 个节点 · 最少 {{current.minimumNodes||'不限'}} · 结果年龄 {{current.maxResultAgeHours?current.maxResultAgeHours+' 小时':'不限'}}</p>
      <dl class="details"><div><dt>节点名格式</dt><dd class="mono">{{current.nameTemplate||defaultTemplate}}</dd></div><div><dt>排序规则</dt><dd>{{metricName(current.sortMetric||'inherit')}}</dd></div></dl>
    </section>
    <section class="section">
      <div class="section-title"><h2>已发布版本</h2><div class="row tools"><button :disabled="busy" @click="showNodes"><List :size="17"/>订阅节点</button><button v-if="generationActive" class="danger" @click="cancelGeneration">取消生成</button><button v-if="verifyWs" :disabled="busy" title="忽略 WS 缓存，按排名重新握手并发布订阅" @click="forceGenerate">重新校验并发布</button><button class="primary" :disabled="busy" @click="generate"><Download :size="17"/>{{busy?'处理中':'从已保存 IP 生成'}}</button></div></div>
      <p v-if="verifyWs" class="muted">普通生成会复用近期 WS 结果（成功 10 分钟、失败 1 分钟），可能无法反映最新网络状态。</p>
      <dl class="details"><div><dt>节点数</dt><dd>{{current.nodeCount}}</dd></div><div><dt>生成时间</dt><dd>{{current.generatedAt?new Date(current.generatedAt).toLocaleString():'尚未生成'}}</dd></div><div><dt>Revision</dt><dd class="mono">{{current.currentRevision||'—'}}</dd></div></dl>
      <template v-if="publication?.id"><p class="muted">发布排序：{{metricName(publication.sortMetric)}} · 订阅配置版本：{{publication.subscriptionRevision||'未知'}} · 最低节点 {{publication.minimumNodes||'不限'}} · 结果年龄 {{publication.maxResultAgeHours?publication.maxResultAgeHours+' 小时':'不限'}}</p><ul v-if="publication.sources?.length"><li v-for="source in publication.sources" :key="source.profileId">{{source.profileId==='official'?'官方':'中转'}} · {{source.runId}} · {{metricName(source.sortMetric)}}</li></ul></template>
      <details v-if="publication?.diagnostics" class="diagnostics" aria-label="已发布版本检查"><summary>已发布版本检查</summary><p>候选 {{publication.diagnostics.candidates}} · 初筛 {{publication.diagnostics.filtered}} · 质量筛除 {{publication.diagnostics.qualityFiltered||0}} · 节点 {{publication.diagnostics.nodes}}</p><p>测速覆盖 {{publication.diagnostics.coveragePercent?.toFixed(1)||'0.0'}}%（{{publication.diagnostics.downloadMeasured||0}} / {{publication.diagnostics.candidates}}） · WS 通过 {{publication.diagnostics.wsPassed}} / {{publication.diagnostics.wsAttempted}} · 实际握手 {{publication.diagnostics.wsHandshakes||0}} · 耗时 {{publication.diagnostics.wsElapsedMs?.toFixed(0)||0}} ms<template v-if="publication.diagnostics.wsCached"> · 缓存命中 {{publication.diagnostics.wsCached}}</template></p><ProbeDiagnostics :diagnostics="publication.diagnostics.diagnostics"/></details>
      <details class="diagnostics" aria-label="历史发布版本"><summary>历史发布版本（{{publicationVersions.length}}）</summary><ul><li v-for="version in publicationVersions" :key="version.id" class="publication-version"><span class="mono">{{version.id}}</span><span>{{version.nodeCount}} 个节点 · {{new Date(version.createdAt).toLocaleString()}}</span><span v-if="version.current">当前</span><span v-else-if="version.pinned">已锁定</span><div class="row"><button v-if="!version.current" :disabled="busy" @click="pinPublication(version.id,!version.pinned)">{{version.pinned?'解除锁定':'锁定'}}</button><button v-if="!version.current" :disabled="busy" @click="rollbackPublication(version.id)">恢复</button><button v-if="!version.current&&!version.pinned" :disabled="busy" @click="deletePublication(version.id)">删除</button></div></li></ul></details>
    </section>
    <section class="section">
      <div class="section-title"><h2>订阅地址</h2><div class="row"><button class="quiet danger" :disabled="busy" @click="rotate"><KeyRound :size="17"/>轮换密钥</button><button v-if="!['official','relay'].includes(selected)" class="icon-button danger" title="删除订阅" :disabled="busy" @click="remove"><Trash2 :size="17"/></button></div></div>
      <button :disabled="busy" @click="reveal"><Link :size="17"/>{{busy?'处理中':current.currentRevision?'获取链接':'生成并获取链接'}}</button>
    </section>
  </template>
  <section v-if="generationReport" class="section" aria-label="本次发布检查"><h2>本次发布检查</h2><p>候选 {{generationReport.candidates}} · 初筛 {{generationReport.filtered}} · 质量筛除 {{generationReport.qualityFiltered||0}} · 节点 {{generationReport.nodes}}</p><p>测速覆盖 {{generationReport.coveragePercent?.toFixed(1)||'0.0'}}% · WS 通过 {{generationReport.wsPassed}} / {{generationReport.wsAttempted}} · 实际握手 {{generationReport.wsHandshakes||0}} · 耗时 {{generationReport.wsElapsedMs?.toFixed(0)||0}} ms<template v-if="generationReport.wsCached"> · 缓存命中 {{generationReport.wsCached}}</template></p><ProbeDiagnostics :diagnostics="generationReport.diagnostics"/></section>
  <EditorDialog v-if="draft" :title="creating?'新建订阅':'编辑订阅配置'" :busy="busy" @close="draft=null">
    <form @submit.prevent="save"><fieldset :disabled="busy">
      <div class="form-grid">
        <label>订阅名称<input v-model="draft.name" required maxlength="128"/></label><label>保留节点数<input v-model.number="draft.nodeLimit" type="number" min="1" max="1000" required/></label>
        <label>最低有效节点数（0 不限）<input v-model.number="draft.minimumNodes" type="number" min="0" :max="draft.nodeLimit" required/></label><label>结果最大年龄（小时，0 不限）<input v-model.number="draft.maxResultAgeHours" type="number" min="0" max="87600" required/></label>
         <label>地址族<select v-model="draft.family"><option value="dual">IPv4 + IPv6</option><option>ipv4</option><option>ipv6</option></select></label><label>连接协议<select v-model="draft.scheme"><option value="all">HTTP + HTTPS</option><option>https</option><option>http</option></select></label>
         <label>连接目标<select v-model="draft.targetId"><option value="">沿用全局连接配置</option><option v-for="target in targets||[]" :key="target.id" :value="target.id">{{target.name}}</option></select></label><label>网络档案<select v-model="draft.networkId"><option value="">默认网络档案</option><option v-for="network in networks||[]" :key="network.id" :value="network.id">{{network.name}}</option></select></label>
        <label>排序规则<select v-model="draft.sortMetric"><option value="inherit">继承快照指标</option><option v-for="(label,key) in metrics" :key="key" :value="key">{{label}}{{key==='tcpMeanMs'?'（可兼容旧快照）':''}}</option><option :value="bandwidthMetric">{{metricName(bandwidthMetric)}}</option></select></label>
         <p class="muted">每个订阅独立排序、单独生成链接。{{draft.sortMetric===bandwidthMetric?'优先使用已通过测速的结果，同速按 TCP 延迟升序，未测速的节点排在最后。':draft.sortMetric==='inherit'?'沿用快照指标和下载优先规则。':'按所选耗时从低到高排列，不优先测速节点。'}}</p>
         <label>质量策略<select v-model="draft.qualityPolicy"><option value="">保留原排序与筛选</option><option value="quantity">数量优先</option><option value="balanced">均衡</option><option value="quality">质量优先</option><option value="strict">严格（仅实测通过，实时 WS）</option></select></label>
         <p class="muted">地区、端口和阈值单独作用于此订阅；严格模式要求下载实测通过并逐个重新验证 WebSocket，不使用缓存结果补位。</p>
         <label>包含地区（逗号分隔，留空不限）<input v-model="draft.includeRegionsText" placeholder="中国香港, 日本东京"/></label><label>仅保留端口（逗号分隔，留空不限）<input v-model="draft.portsText" inputmode="numeric" placeholder="443, 8443"/></label>
         <label>最低下载速度（MiB/s，0 不限）<input v-model.number="draft.minDownloadMiBps" type="number" min="0" max="10000" step="any"/></label><label>最大 TCP 延迟（ms，0 不限）<input v-model.number="draft.maxLatencyMs" type="number" min="0" max="120000" step="any"/></label>
          <label>最大失败率（%，留空不限）<input v-model="draft.maxLossText" type="number" min="0" max="100" step="any"/></label><label>最低测速覆盖率（%，0 不限）<input v-model.number="draft.minCoveragePercent" type="number" min="0" max="100"/></label><label>最大允许节点数下降（%，0 不限）<input v-model.number="draft.maxDropPercent" type="number" min="0" max="100"/></label>
        <label class="wide">节点名格式<input v-model="draft.nameTemplate" :placeholder="defaultTemplate" maxlength="512" spellcheck="false"/></label>
        <label>插入字段<select value="" @change="insertField"><option value="">选择字段</option><option v-for="[key,label] in fields" :key="key" :value="key">{{label}} {{'{'+key+'}'}}</option></select></label>
        <label>名称预览<output class="name-preview">{{preview}}</output></label>
      </div>
      <div class="checks"><label class="check"><input v-model="draft.profileIds" type="checkbox" value="official"/>官方结果</label><label class="check"><input v-model="draft.profileIds" type="checkbox" value="relay"/>中转结果</label></div>
      <div class="form-actions"><button class="primary"><Save :size="17"/>{{creating?'创建订阅':'保存配置'}}</button></div>
    </fieldset></form>
  </EditorDialog>
  <EditorDialog v-if="linksOpen" title="订阅地址" wide @close="linksOpen=false">
    <div class="subscription-links"><article v-for="[format,label] in formats" :key="format" class="subscription-link">
      <div class="section-title"><strong>{{label}}</strong><span class="row"><button class="icon-button" :title="`复制 ${label}`" @click="copy(links[format!]!)"><Copy :size="17"/></button><button class="icon-button" :title="`${label} 二维码`" @click="dialog=links[format!]!"><QrCode :size="17"/></button></span></div>
      <input class="mono" :aria-label="label+' 链接'" :value="links[format!]" readonly @focus="($event.target as HTMLInputElement).select()"/>
    </article></div>
    <h3 v-if="clients.length">客户端</h3><div class="client-grid"><article v-for="client in clients" :key="client.id" class="client-item"><Smartphone v-if="client.platforms.includes('Android')||client.platforms.includes('iOS')" :size="24"/><Laptop v-else :size="24"/><div><div class="client-heading"><h3>{{client.name}}</h3><a v-if="client.sourceUrl" class="client-source" :href="client.sourceUrl" :title="`${client.name} 官方项目`" :aria-label="`${client.name} 官方项目`" target="_blank" rel="noopener noreferrer"><ExternalLink :size="17"/></a></div><p class="muted">{{client.platforms.join(' · ')}}</p></div><div class="row"><a v-if="importURL(client)" class="client-import" :href="importURL(client)" @click="notify('已请求打开客户端')"><ArrowUpRight :size="17"/>导入</a><button @click="copy(links[client.format]!)"><Copy :size="17"/>复制链接</button></div></article></div>
  </EditorDialog>
  <EditorDialog v-if="nodeData" title="订阅节点" wide @close="nodeData=null">
    <div class="filterbar dialog-filter"><label>筛选节点<input v-model="search" placeholder="名称、地区或 IP" @input="nodeIndex=0"/></label><span class="muted">{{filteredNodes.length}} 个节点</span></div>
    <div v-if="filteredNodes.length" class="node-browser">
      <div class="node-list" role="list" aria-label="节点列表"><div v-for="(node,index) in filteredNodes" :key="node.name" role="listitem"><button :class="['node-choice',{selected:nodeIndex===index}]" :aria-pressed="nodeIndex===index" @click="nodeIndex=index"><strong>{{node.name}}</strong><span>{{node.region}} · {{node.latencyMs===null?'未记录延迟':node.latencyMs.toFixed(2)+' ms'}}<template v-if="node.downloadMiBps!=null||node.sortMetric===bandwidthMetric"> · {{speed(node)}}</template></span></button></div></div>
      <div v-if="selectedNode" class="node-details"><h3>节点信息</h3><dl class="details">
        <div><dt>节点名</dt><dd>{{selectedNode.name}}</dd></div><div><dt>来源</dt><dd>{{selectedNode.source||'未知来源'}}</dd></div><div><dt>地区</dt><dd>{{selectedNode.region}}</dd></div>
        <div><dt>IP</dt><dd class="mono">{{selectedNode.address}}</dd></div><div><dt>端口</dt><dd>{{selectedNode.port}}</dd></div><div><dt>TCP 延迟</dt><dd>{{selectedNode.latencyMs===null?'未记录':selectedNode.latencyMs.toFixed(2)+' ms'}}</dd></div><div v-if="selectedNode.sortMetric!==bandwidthMetric&&selectedNode.downloadMiBps!=null"><dt>下载带宽</dt><dd>{{speed(selectedNode)}}</dd></div><div><dt>排序指标</dt><dd>{{metricName(selectedNode.sortMetric)}} · {{sortValue(selectedNode)}}</dd></div>
        <div><dt>协议</dt><dd>VLESS / WebSocket / {{selectedNode.tls?'TLS':'HTTP'}}</dd></div><div><dt>HOST</dt><dd>{{selectedNode.host}}</dd></div><div><dt>路径</dt><dd class="mono">{{selectedNode.path}}</dd></div><div v-if="selectedNode.tls"><dt>SNI</dt><dd>{{selectedNode.serverName}}</dd></div>
      </dl></div>
    </div><p v-else class="empty">{{nodeData.items.length?'没有匹配的节点':'尚未生成订阅节点'}}</p>
  </EditorDialog>
  <LinkDialog v-if="dialog" :value="dialog" @close="dialog=''"/>
</template>
<style scoped>
.client-heading{display:flex;align-items:center;gap:8px;min-width:0}
.client-heading h3{min-width:0;overflow-wrap:anywhere}
.client-source{display:inline-flex;align-items:center;justify-content:center;width:44px;height:44px;flex-shrink:0}
.client-import{display:inline-flex;align-items:center;justify-content:center;gap:8px;min-height:44px;max-width:100%;padding:8px 12px;border:1px solid #d9e1df;border-radius:8px;background:#f4f6f3;color:inherit;box-shadow:var(--raised);font-size:14px;font-weight:500;text-decoration:none;overflow-wrap:anywhere}
.client-import:hover{color:var(--accent)}
.client-import:active{box-shadow:var(--inset)}
.client-import svg{flex-shrink:0}
.publication-version{display:flex;align-items:center;flex-wrap:wrap;gap:8px 12px;padding:10px 0;border-bottom:1px solid var(--line)}
.publication-version>.mono{overflow-wrap:anywhere}
.publication-version>.row{margin-left:auto;flex-wrap:wrap}
</style>
