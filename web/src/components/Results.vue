<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { Copy, Download, RefreshCw } from '@lucide/vue'
import { api } from '../api'
import { copyText } from '../clipboard'
import { notify, reportError } from '../feedback'
import EditorDialog from './EditorDialog.vue'
const manualCopy = ref('')
const props=defineProps<{profile:string,jobRevision:string}>()
const query=new URLSearchParams(location.search)
const profile=ref(query.get('profile')||props.profile),family=ref(query.get('family')||''),run=ref(query.get('run')||''),data=ref<any>({items:[],history:[],total:0}),busy=ref(false),offset=ref(Number(query.get('offset'))||0)
watch([profile,family,run,offset],()=>{const url=new URL(location.href);for(const [key,value] of Object.entries({profile:profile.value,family:family.value,run:run.value,offset:String(offset.value)})){if(value)url.searchParams.set(key,value);else url.searchParams.delete(key)}history.replaceState(null,'',url)})
async function load(){busy.value=true;try{data.value=await api(`results?profile=${profile.value}&family=${family.value}&run=${encodeURIComponent(run.value)}&offset=${offset.value}`)}catch(e){reportError(e)}finally{busy.value=false}}
async function copy(text:string){if(await copyText(text))notify('已复制端点');else manualCopy.value=text}
function endpoint(row:any){return `${row.ip.includes(':')?'['+row.ip+']':row.ip}:${row.port}`}
watch([profile,family,run],()=>{offset.value=0;load()});watch(()=>props.jobRevision,load);watch(offset,load);onMounted(load)
</script>
<template>
  <div class="filterbar"><label>模式<select v-model="profile"><option value="official">官方优选</option><option value="relay">中转优选</option></select></label><label>地址族<select v-model="family"><option value="">全部</option><option value="ipv4">IPv4</option><option value="ipv6">IPv6</option></select></label><label>结果版本<select v-model="run"><option value="">最近成功</option><option v-for="id in data.history" :key="id" :value="id">{{id}}</option></select></label><button class="icon-button" title="刷新结果" :disabled="busy" @click="load"><RefreshCw :size="18"/></button></div>
  <section class="section" aria-label="结果列表">
  <div class="section-title result-meta"><span>有效端点 {{data.total}}</span><div class="row"><a v-for="format in ['txt','csv','json']" :key="format" :href="`/api/results/export?profile=${profile}&format=${format}&run=${encodeURIComponent(run)}`" class="download" :aria-label="`导出 ${format}`"><Download :size="16"/>{{format.toUpperCase()}}</a></div></div>
  <div v-if="data.items.length" class="table-scroll"><table><thead><tr><th>IP / 端口</th><th>地区</th><th>协议</th><th>gstatic 204</th><th>TCP 延迟</th><th>成功率</th><th>验证</th><th></th></tr></thead><tbody><template v-for="row in data.items" :key="`${row.ip}-${row.port}-${row.scheme}`"><tr><td class="mono ip-cell">{{endpoint(row)}}</td><td>{{row.region||'未知地区'}}</td><td>{{row.scheme.toUpperCase()}}</td><td class="numeric">{{row.proxyMeanMs?row.proxyMeanMs.toFixed(2)+' ms':'--'}}</td><td class="numeric">{{row.tcpMeanMs.toFixed(2)}} ms</td><td>{{(100-row.lossPercent).toFixed(0)}}%</td><td>{{row.proxyMeanMs?'VLESS + WS + Trace':row.wsVerified?'WS + Trace':'Trace'}}</td><td><button class="icon-button" title="复制端点" @click="copy(endpoint(row))"><Copy :size="16"/></button></td></tr></template></tbody></table></div>
  <div v-else class="empty"><p>{{busy?'正在读取结果':'尚无符合条件的结果'}}</p></div>
  <div v-if="data.total>50" class="pagination"><button :disabled="offset===0" @click="offset=Math.max(0,offset-50)">上一页</button><span>{{offset+1}}–{{Math.min(data.total,offset+50)}} / {{data.total}}</span><button :disabled="offset+50>=data.total" @click="offset+=50">下一页</button></div>
  <p v-for="warning in data.snapshot?.warnings||[]" :key="warning" class="muted">{{warning}}</p>
  </section>
  <EditorDialog v-if="manualCopy" title="复制端点" @close="manualCopy=''">
    <label>IP / 端口<input class="mono" :value="manualCopy" readonly @focus="($event.target as HTMLInputElement).select()"/></label>
  </EditorDialog>
</template>
