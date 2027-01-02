<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { Copy, Download, Filter, Play, RefreshCw, RotateCcw } from '@lucide/vue'
import { api } from '../api'
import { copyText } from '../clipboard'
import { notify, reportError } from '../feedback'
import EditorDialog from './EditorDialog.vue'
import { metricName } from '../metrics'
import SourceReports from './SourceReports.vue'
import ProbeDiagnostics from './ProbeDiagnostics.vue'
import DownloadReport from './DownloadReport.vue'
import ExitRisk from './ExitRisk.vue'
const manualCopy = ref('')
const props=defineProps<{profile:string,jobRevision:string}>()
const query=new URLSearchParams(location.search)
const profile=ref(query.get('profile')||props.profile),family=ref(query.get('family')||''),scheme=ref(query.get('scheme')||''),port=ref(query.get('port')||''),run=ref(query.get('run')||''),data=ref<any>({items:[],history:[],total:0}),busy=ref(false),offset=ref(Number(query.get('offset'))||0)
const region=ref(query.get('region')||''),maxLatencyMs=ref(query.get('maxLatencyMs')||''),metric=ref(query.get('metric')||'tcpMeanMs'),regions=ref<string[]>([])
const filterDialog=ref(false),filterDraft=reactive({scheme:'',port:'' as string|number,region:'',maxLatencyMs:'' as string|number,metric:'tcpMeanMs'})
const selected=ref<string[]>([]),selectionRun=ref(''),retestDialog=ref(false),starting=ref(false),publish=ref(false),retestMode=ref('merge')
const retestModeNote=computed(()=>retestMode.value==='only'?'仅测模式会保存独立结果，不改变当前结果；它不会发布订阅。':retestMode.value==='replace'?'替换模式会把当前结果整体换成这批复测结果，未选中的节点将移除。':'合并模式会更新本次选中的节点，并保留当前快照中未选中的节点。')
const allSelected=computed(()=>data.value.items.length>0&&data.value.items.every((row:any)=>selected.value.includes(key(row))))
function key(row:any){return `${row.scheme}://${endpoint(row)}`}
function selectPage(event:Event){selectionRun.value=data.value.snapshot?.runId||'';const keys=data.value.items.map(key);selected.value=(event.target as HTMLInputElement).checked?[...new Set([...selected.value,...keys])]:selected.value.filter(value=>!keys.includes(value))}
async function retest(){
  if(!selectionRun.value||!selected.value.length)return
  starting.value=true
   try{const config=await api('config');await api('jobs','POST',{profileId:profile.value,configRevision:config.revision,publishSubscriptions:publish.value&&retestMode.value!=='only',retest:{runId:selectionRun.value,endpoints:selected.value,retestMode:retestMode.value}});selected.value=[];retestDialog.value=false;notify('选中端点复测已启动')}
  catch(e){reportError(e)}finally{starting.value=false}
}
let controller:AbortController|undefined
function filters(){return {profile:profile.value,family:family.value,scheme:scheme.value,port:port.value,run:run.value,region:region.value,maxLatencyMs:maxLatencyMs.value,metric:metric.value}}
function queryParams(){const params=new URLSearchParams();for(const [key,value] of Object.entries(filters()))if(value)params.set(key,value);return params}
function exportURL(format:string){const params=queryParams();params.set('format',format);return `/api/results/export?${params}`}
watch([profile,family,scheme,port,run,region,maxLatencyMs,metric,offset],()=>{const url=new URL(location.href);for(const [key,value] of Object.entries({...filters(),offset:String(offset.value)})){if(value)url.searchParams.set(key,value);else url.searchParams.delete(key)}history.replaceState(null,'',url)})
async function load(){
  controller?.abort();const current=new AbortController();controller=current;busy.value=true
  const params=queryParams();params.set('offset',String(offset.value))
  try{const result=await api(`results?${params}`,'GET',undefined,current.signal);if(controller===current){if(result.snapshot?.runId!==selectionRun.value)selected.value=[];data.value=result}}
  catch(e){if(!current.signal.aborted)reportError(e)}
  finally{if(controller===current){busy.value=false;controller=undefined}}
}
async function openFilters(){Object.assign(filterDraft,{scheme:scheme.value,port:port.value,region:region.value,maxLatencyMs:maxLatencyMs.value,metric:metric.value});filterDialog.value=true;try{regions.value=(await api('regions')).items}catch(e){reportError(e)}}
function applyFilters(){
  const value=String(filterDraft.port).trim()
  if(value&&(!Number.isInteger(Number(value))||Number(value)<1||Number(value)>65535)){reportError('端口应为 1 至 65535 的整数');return}
  const maximum=String(filterDraft.maxLatencyMs).trim()
  if(maximum&&(!Number.isFinite(Number(maximum))||Number(maximum)<0||Number(maximum)>120000)){reportError('延迟上限应为 0 至 120000 ms');return}
  scheme.value=filterDraft.scheme;port.value=value?String(Number(value)):'';region.value=filterDraft.region;maxLatencyMs.value=maximum;metric.value=filterDraft.metric;filterDialog.value=false
}
async function copy(text:string){if(await copyText(text))notify('已复制端点');else manualCopy.value=text}
function endpoint(row:any){return `${row.ip.includes(':')?'['+row.ip+']':row.ip}:${row.port}`}
watch([profile,family,scheme,port,run,region,maxLatencyMs,metric],()=>{selected.value=[];if(offset.value===0)load();else offset.value=0});watch(()=>props.jobRevision,load);watch(offset,load);onMounted(load)
onUnmounted(()=>{controller?.abort();controller=undefined})
</script>
<template>
  <div class="filterbar"><label>模式<select v-model="profile"><option value="official">官方优选</option><option value="relay">中转优选</option></select></label><label>地址族<select v-model="family"><option value="">全部</option><option value="ipv4">IPv4</option><option value="ipv6">IPv6</option></select></label><label>结果版本<select v-model="run"><option value="">最近成功</option><option v-for="id in data.history" :key="id" :value="id">{{id}}</option></select></label><button :class="['icon-button',{selected:scheme||port}]" :title="scheme||port?'协议与端口筛选（已筛选）':'协议与端口筛选'" @click="openFilters"><Filter :size="18"/></button><button class="icon-button" title="刷新结果" :disabled="busy" @click="load"><RefreshCw :size="18"/></button></div>
  <section class="section" aria-label="结果列表">
  <div class="section-title result-meta"><span>有效端点 {{data.total}}<small v-if="scheme||port" class="muted"> · {{scheme.toUpperCase()}} {{port?':'+port:''}}</small></span><div class="row"><a v-for="format in ['txt','csv','json']" :key="format" :href="exportURL(format)" class="download" :aria-label="`导出 ${format}`"><Download :size="16"/>{{format.toUpperCase()}}</a></div></div>
  <p v-if="data.snapshot" class="muted">排序：{{metricName(data.snapshot.sortMetric)}} · 采样完成：{{new Date(data.snapshot.finishedAt).toLocaleString()}}</p>
  <p v-if="data.snapshot?.originRunId" class="muted">复测来源：{{data.snapshot.originRunId}}</p>
  <div v-if="data.snapshot&&data.items.length" class="row"><button :disabled="busy||starting||!selected.length" @click="retestDialog=true"><Play :size="17"/>复测选中端点（{{selected.length}}）</button></div>
  <details v-if="data.snapshot?.parameters"><summary>当次测试参数</summary><dl class="details"><div><dt>采样次数</dt><dd>{{data.snapshot.parameters.optimization.samples}}</dd></div><div><dt>请求失败率上限</dt><dd>{{data.snapshot.parameters.optimization.maxLossPercent}}%</dd></div><div><dt>保留数量</dt><dd>{{data.snapshot.parameters.optimization.topN}}</dd></div><div><dt>每地区上限</dt><dd>{{data.snapshot.parameters.optimization.perRegionLimit||'不限'}}</dd></div><div><dt>连接 / 探测超时</dt><dd>{{data.snapshot.parameters.optimization.connectTimeoutMs}} / {{data.snapshot.parameters.optimization.probeTimeoutMs}} ms</dd></div></dl></details>
  <SourceReports :reports="data.snapshot?.sourceReports"/>
  <ProbeDiagnostics :diagnostics="data.snapshot?.diagnostics" :counts="data.snapshot?.counts"/>
  <DownloadReport :report="data.snapshot?.download"/>
  <ExitRisk v-if="data.snapshot" :profile="profile" :run="data.snapshot.runId" :endpoints="selected"/>
  <div v-if="data.items.length" class="table-scroll"><table>
    <thead><tr><th v-if="data.snapshot"><input type="checkbox" aria-label="选中本页端点" :checked="allSelected" :disabled="busy||starting" @change="selectPage"/></th><th>IP / 端口</th><th>地区</th><th>协议</th><th>TCP 延迟</th><th>首字节耗时</th><th>请求总耗时</th><th>下载吞吐</th><th>请求成功率</th><th>验证</th><th></th></tr></thead>
    <tbody><tr v-for="row in data.items" :key="key(row)"><td v-if="data.snapshot"><input v-model="selected" type="checkbox" :value="key(row)" :aria-label="`选中 ${key(row)}`" :disabled="busy||starting" @change="selectionRun=data.snapshot.runId"/></td><td class="mono ip-cell" :class="{ipv4:!row.ip.includes(':')}">{{endpoint(row)}}</td><td>{{row.region||'未知地区'}}</td><td>{{row.scheme.toUpperCase()}}</td><td class="numeric">{{row.tcpMeanMs.toFixed(2)}} ms</td><td class="numeric">{{row.ttfbMeanMs?.toFixed(2)??'未知'}} ms</td><td class="numeric">{{row.totalMeanMs?.toFixed(2)??'未知'}} ms</td><td class="numeric">{{row.download?.state==='passed'?row.download.mibps.toFixed(3)+' MiB/s':'未测试'}}</td><td>{{(100-row.lossPercent).toFixed(0)}}%</td><td>{{row.wsVerified?'WS + Trace':'Trace'}}</td><td><button class="icon-button" title="复制端点" @click="copy(endpoint(row))"><Copy :size="16"/></button></td></tr></tbody>
  </table></div>
  <div v-else class="empty"><p>{{busy?'正在读取结果':'尚无符合条件的结果'}}</p></div>
  <div v-if="data.total>50" class="pagination"><button :disabled="offset===0" @click="offset=Math.max(0,offset-50)">上一页</button><span>{{offset+1}}–{{Math.min(data.total,offset+50)}} / {{data.total}}</span><button :disabled="offset+50>=data.total" @click="offset+=50">下一页</button></div>
  <p v-for="warning in data.snapshot?.warnings||[]" :key="warning" class="muted">{{warning}}</p>
  </section>
  <EditorDialog v-if="filterDialog" title="协议与端口筛选" @close="filterDialog=false">
    <form class="form-stack" @submit.prevent="applyFilters">
      <label>协议<select v-model="filterDraft.scheme"><option value="">全部</option><option value="https">HTTPS</option><option value="http">HTTP</option></select></label>
      <label>端口<input v-model="filterDraft.port" type="number" min="1" max="65535" step="1" placeholder="全部"/></label>
      <label>地区<select v-model="filterDraft.region"><option value="">全部</option><option v-for="name in [...new Set([...regions,...(filterDraft.region?[filterDraft.region]:[])])]" :key="name" :value="name">{{name}}</option></select></label>
      <label>延迟指标<select v-model="filterDraft.metric"><option v-for="name in ['tcpMeanMs','ttfbMeanMs','totalMeanMs']" :key="name" :value="name">{{metricName(name)}}</option></select></label>
      <label>延迟上限（ms）<input v-model="filterDraft.maxLatencyMs" type="number" min="0" max="120000" step="any" placeholder="不限"/></label>
      <div class="dialog-actions"><button type="button" @click="filterDraft.scheme='';filterDraft.port='';filterDraft.region='';filterDraft.maxLatencyMs='';filterDraft.metric='tcpMeanMs'"><RotateCcw :size="17"/>重置筛选</button><button class="primary" type="submit"><Filter :size="17"/>应用筛选</button></div>
    </form>
  </EditorDialog>
  <EditorDialog v-if="retestDialog" title="复测选中端点" :busy="starting" @close="!starting&&(retestDialog=false)">
     <form class="form-stack" @submit.prevent="retest"><dl class="details"><div><dt>原结果版本</dt><dd>{{selectionRun}}</dd></div><div><dt>选中端点</dt><dd>{{selected.length}}</dd></div><div><dt>测试配置</dt><dd>当前已保存配置</dd></div></dl><label>复测结果<select v-model="retestMode" :disabled="starting"><option value="merge">合并到当前结果</option><option value="only">仅保存复测结果</option><option value="replace">替换当前结果</option></select></label><p class="muted">{{retestModeNote}}</p><label class="check"><input v-model="publish" type="checkbox" :disabled="starting||retestMode==='only'"/>复测成功后发布订阅</label><button class="primary" :disabled="starting||busy||!selected.length" type="submit"><Play :size="17"/>开始复测</button></form>
  </EditorDialog>
  <EditorDialog v-if="manualCopy" title="复制端点" @close="manualCopy=''">
    <label>IP / 端口<input class="mono" :value="manualCopy" readonly @focus="($event.target as HTMLInputElement).select()"/></label>
  </EditorDialog>
</template>
