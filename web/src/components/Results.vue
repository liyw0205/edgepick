<script setup lang="ts">
import { onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { Copy, Download, Filter, RefreshCw, RotateCcw } from '@lucide/vue'
import { api } from '../api'
import { copyText } from '../clipboard'
import { notify, reportError } from '../feedback'
import EditorDialog from './EditorDialog.vue'
import { metricName } from '../metrics'
const manualCopy = ref('')
const props=defineProps<{profile:string,jobRevision:string}>()
const query=new URLSearchParams(location.search)
const profile=ref(query.get('profile')||props.profile),family=ref(query.get('family')||''),scheme=ref(query.get('scheme')||''),port=ref(query.get('port')||''),run=ref(query.get('run')||''),data=ref<any>({items:[],history:[],total:0}),busy=ref(false),offset=ref(Number(query.get('offset'))||0)
const filterDialog=ref(false),filterDraft=reactive<{scheme:string;port:string|number}>({scheme:'',port:''})
let controller:AbortController|undefined
function filters(){return {profile:profile.value,family:family.value,scheme:scheme.value,port:port.value,run:run.value}}
function queryParams(){const params=new URLSearchParams();for(const [key,value] of Object.entries(filters()))if(value)params.set(key,value);return params}
function exportURL(format:string){const params=queryParams();params.set('format',format);return `/api/results/export?${params}`}
watch([profile,family,scheme,port,run,offset],()=>{const url=new URL(location.href);for(const [key,value] of Object.entries({...filters(),offset:String(offset.value)})){if(value)url.searchParams.set(key,value);else url.searchParams.delete(key)}history.replaceState(null,'',url)})
async function load(){
  controller?.abort();const current=new AbortController();controller=current;busy.value=true
  const params=queryParams();params.set('offset',String(offset.value))
  try{const result=await api(`results?${params}`,'GET',undefined,current.signal);if(controller===current)data.value=result}
  catch(e){if(!current.signal.aborted)reportError(e)}
  finally{if(controller===current){busy.value=false;controller=undefined}}
}
function openFilters(){filterDraft.scheme=scheme.value;filterDraft.port=port.value;filterDialog.value=true}
function applyFilters(){
  const value=String(filterDraft.port).trim()
  if(value&&(!Number.isInteger(Number(value))||Number(value)<1||Number(value)>65535)){reportError('端口应为 1 至 65535 的整数');return}
  scheme.value=filterDraft.scheme;port.value=value?String(Number(value)):'';filterDialog.value=false
}
async function copy(text:string){if(await copyText(text))notify('已复制端点');else manualCopy.value=text}
function endpoint(row:any){return `${row.ip.includes(':')?'['+row.ip+']':row.ip}:${row.port}`}
watch([profile,family,scheme,port,run],()=>{if(offset.value===0)load();else offset.value=0});watch(()=>props.jobRevision,load);watch(offset,load);onMounted(load)
onUnmounted(()=>{controller?.abort();controller=undefined})
</script>
<template>
  <div class="filterbar"><label>模式<select v-model="profile"><option value="official">官方优选</option><option value="relay">中转优选</option></select></label><label>地址族<select v-model="family"><option value="">全部</option><option value="ipv4">IPv4</option><option value="ipv6">IPv6</option></select></label><label>结果版本<select v-model="run"><option value="">最近成功</option><option v-for="id in data.history" :key="id" :value="id">{{id}}</option></select></label><button :class="['icon-button',{selected:scheme||port}]" :title="scheme||port?'协议与端口筛选（已筛选）':'协议与端口筛选'" @click="openFilters"><Filter :size="18"/></button><button class="icon-button" title="刷新结果" :disabled="busy" @click="load"><RefreshCw :size="18"/></button></div>
  <section class="section" aria-label="结果列表">
  <div class="section-title result-meta"><span>有效端点 {{data.total}}<small v-if="scheme||port" class="muted"> · {{scheme.toUpperCase()}} {{port?':'+port:''}}</small></span><div class="row"><a v-for="format in ['txt','csv','json']" :key="format" :href="exportURL(format)" class="download" :aria-label="`导出 ${format}`"><Download :size="16"/>{{format.toUpperCase()}}</a></div></div>
  <p v-if="data.snapshot" class="muted">排序：{{metricName(data.snapshot.sortMetric)}} · 采样完成：{{new Date(data.snapshot.finishedAt).toLocaleString()}}</p>
  <details v-if="data.snapshot?.parameters"><summary>当次测试参数</summary><dl class="details"><div><dt>采样次数</dt><dd>{{data.snapshot.parameters.optimization.samples}}</dd></div><div><dt>请求失败率上限</dt><dd>{{data.snapshot.parameters.optimization.maxLossPercent}}%</dd></div><div><dt>保留数量</dt><dd>{{data.snapshot.parameters.optimization.topN}}</dd></div><div><dt>每地区上限</dt><dd>{{data.snapshot.parameters.optimization.perRegionLimit||'不限'}}</dd></div><div><dt>连接 / 探测超时</dt><dd>{{data.snapshot.parameters.optimization.connectTimeoutMs}} / {{data.snapshot.parameters.optimization.probeTimeoutMs}} ms</dd></div></dl></details>
  <div v-if="data.items.length" class="table-scroll"><table><thead><tr><th>IP / 端口</th><th>地区</th><th>协议</th><th>TCP 延迟</th><th>首字节耗时</th><th>请求总耗时</th><th>请求成功率</th><th>验证</th><th></th></tr></thead><tbody><template v-for="row in data.items" :key="`${row.ip}-${row.port}-${row.scheme}`"><tr><td class="mono ip-cell">{{endpoint(row)}}</td><td>{{row.region||'未知地区'}}</td><td>{{row.scheme.toUpperCase()}}</td><td class="numeric">{{row.tcpMeanMs.toFixed(2)}} ms</td><td class="numeric">{{row.ttfbMeanMs?.toFixed(2)??'未知'}} ms</td><td class="numeric">{{row.totalMeanMs?.toFixed(2)??'未知'}} ms</td><td>{{(100-row.lossPercent).toFixed(0)}}%</td><td>{{row.wsVerified?'WS + Trace':'Trace'}}</td><td><button class="icon-button" title="复制端点" @click="copy(endpoint(row))"><Copy :size="16"/></button></td></tr></template></tbody></table></div>
  <div v-else class="empty"><p>{{busy?'正在读取结果':'尚无符合条件的结果'}}</p></div>
  <div v-if="data.total>50" class="pagination"><button :disabled="offset===0" @click="offset=Math.max(0,offset-50)">上一页</button><span>{{offset+1}}–{{Math.min(data.total,offset+50)}} / {{data.total}}</span><button :disabled="offset+50>=data.total" @click="offset+=50">下一页</button></div>
  <p v-for="warning in data.snapshot?.warnings||[]" :key="warning" class="muted">{{warning}}</p>
  </section>
  <EditorDialog v-if="filterDialog" title="协议与端口筛选" @close="filterDialog=false">
    <form class="form-stack" @submit.prevent="applyFilters">
      <label>协议<select v-model="filterDraft.scheme"><option value="">全部</option><option value="https">HTTPS</option><option value="http">HTTP</option></select></label>
      <label>端口<input v-model="filterDraft.port" type="number" min="1" max="65535" step="1" placeholder="全部"/></label>
      <div class="dialog-actions"><button type="button" @click="filterDraft.scheme='';filterDraft.port=''"><RotateCcw :size="17"/>重置筛选</button><button class="primary" type="submit"><Filter :size="17"/>应用筛选</button></div>
    </form>
  </EditorDialog>
  <EditorDialog v-if="manualCopy" title="复制端点" @close="manualCopy=''">
    <label>IP / 端口<input class="mono" :value="manualCopy" readonly @focus="($event.target as HTMLInputElement).select()"/></label>
  </EditorDialog>
</template>
