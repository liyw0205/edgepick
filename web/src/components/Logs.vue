<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { FileText, RefreshCw, Search } from '@lucide/vue'
import { api } from '../api'
import { date, phases, type UpdateState } from '../updateState'
import EditorDialog from './EditorDialog.vue'
import { jobState, scheduleState } from '../jobState'
import PublicationResult from './PublicationResult.vue'
import SourceReports from './SourceReports.vue'
const props=defineProps<{jobs:any[]}>()
const emit=defineEmits<{updated:[config:any]}>()
// Default shows all three categories merged by time; each toggle narrows the list.
const cats=ref({update:true,jobs:true,schedules:true}),query=ref(''),updates=ref<UpdateState[]>([]),schedules=ref<any[]>([]),error=ref(''),loading=ref(false),detail=ref<any>(null)
let timer:ReturnType<typeof setTimeout>|undefined,controller:AbortController|undefined,stopped=false
const labels:Record<string,string>={update:'程序更新',jobs:'优选任务',schedules:'定时任务'}
const items=computed(()=>{
  const rows:any[] =[]
  if(cats.value.update)rows.push(...updates.value.map(item=>({kind:'update',id:item.id,time:item.startedAt||item.changedAt,title:[item.previousVersion,item.version].filter(Boolean).join(' → ')||'程序更新',state:phases[item.phase||'']||item.phase,error:item.error,result:item})))
  if(cats.value.jobs)rows.push(...props.jobs.map(item=>({kind:'jobs',id:item.id,time:item.startedAt,title:item.profileId==='official'?'官方优选':'中转优选',state:jobState(item.state),error:item.error,result:item})))
  if(cats.value.schedules)rows.push(...schedules.value.filter(item=>item.lastAt).map(item=>({kind:'schedules',id:item.id+(item.lastAt||''),time:item.lastAt,title:item.name+(item.lastManual?' · 手动运行':''),state:scheduleState(item),error:item.lastExecution?.error||item.lastError,result:item})))
  const q=query.value.toLowerCase().trim()
  return rows
    .filter(item=>[item.title,item.id,item.state,item.error].join(' ').toLowerCase().includes(q))
    .sort((a,b)=>new Date(b.time||0).getTime()-new Date(a.time||0).getTime())
})
watch(items,rows=>{if(detail.value){const latest=rows.find(item=>item.id===detail.value.id&&item.kind===detail.value.kind);if(latest)detail.value=latest}})
async function load(){
  if(loading.value||stopped||document.hidden)return
  loading.value=true;const c=new AbortController();controller=c;const timeout=setTimeout(()=>c.abort(),10000)
  try{const u=await api('update/history','GET',undefined,c.signal);const s=await api('schedules','GET',undefined,c.signal);if(!stopped&&!c.signal.aborted){updates.value=u.items;schedules.value=s.items;error.value=''}}
  catch(e){if(!stopped)error.value='日志读取失败：'+(e instanceof Error?e.message:String(e))}
  finally{clearTimeout(timeout);loading.value=false;controller=undefined;clearTimeout(timer);if(!stopped)timer=setTimeout(load,5000)}
}
function visible(){if(!document.hidden)void load();else{clearTimeout(timer);controller?.abort()}}
onMounted(()=>{void load();document.addEventListener('visibilitychange',visible)})
onUnmounted(()=>{stopped=true;clearTimeout(timer);controller?.abort();document.removeEventListener('visibilitychange',visible)})
</script>
<template>
  <section class="section"><div class="section-title"><h2>操作记录</h2><button :disabled="loading" @click="load"><RefreshCw :size="17"/>刷新日志</button></div>
    <p v-if="error" class="error" role="alert">{{error}}</p>
    <div class="form-grid">
      <fieldset class="log-cats"><legend>显示类别</legend><div class="checks">
        <label class="check"><input v-model="cats.update" type="checkbox"/>程序更新</label>
        <label class="check"><input v-model="cats.jobs" type="checkbox"/>优选任务</label>
        <label class="check"><input v-model="cats.schedules" type="checkbox"/>定时任务</label>
      </div></fieldset>
      <label>搜索日志<span class="input-action"><input v-model="query" placeholder="版本、错误或任务 ID"/><Search :size="17"/></span></label>
    </div>
    <p v-if="!items.length" class="empty">暂无匹配的记录</p>
    <article v-for="item in items" :key="item.kind+':'+item.id" class="log-row"><div><strong>{{labels[item.kind]}} · {{item.title}}</strong><small>{{date(item.time)}} · {{item.state}}</small><p v-if="item.error" class="log-error">{{item.error}}</p></div><button @click="detail=item"><FileText :size="17"/>查看结果</button></article>
  </section>
  <EditorDialog v-if="detail" title="日志详情" wide @close="detail=null"><dl class="details"><div><dt>类别</dt><dd>{{labels[detail.kind]}}</dd></div><div><dt>时间</dt><dd>{{date(detail.time)}}</dd></div><div><dt>版本 / 任务</dt><dd>{{detail.title}}</dd></div><div><dt>状态</dt><dd>{{detail.state}}</dd></div></dl><p v-if="detail.error" class="log-error">{{detail.error}}</p><template v-if="detail.kind==='jobs'"><p v-for="warning in detail.result.warnings||[]" :key="warning" class="log-error">{{warning}}</p><SourceReports :reports="detail.result.sourceReports"/><PublicationResult :job="detail.result" @updated="emit('updated',$event)"/></template><PublicationResult v-else-if="detail.kind==='schedules'" :job="detail.result.lastExecution||detail.result" @updated="emit('updated',$event)"/><pre v-if="detail.kind!=='jobs'" class="release-notes">{{JSON.stringify(detail.result,null,2)}}</pre></EditorDialog>
</template>
