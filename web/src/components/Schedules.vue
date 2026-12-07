<script setup lang="ts">
import { onMounted, onUnmounted, ref, watch } from 'vue'
import { CalendarClock, Pencil, Play, Plus, Save, Trash2 } from '@lucide/vue'
import { api } from '../api'
import { notify, reportError } from '../feedback'
import EditorDialog from './EditorDialog.vue'
import { scheduleState } from '../jobState'
const items=ref<any[]>([]),busy=ref(false),draft=ref<any>(null),times=ref<string[]>([]),editing=ref(false)
const loadError=ref('')
let timer:ReturnType<typeof setTimeout>|undefined,controller:AbortController|undefined,stopped=false
const localZone=Intl.DateTimeFormat().resolvedOptions().timeZone||'UTC'
async function load(){
  if(stopped||document.hidden)return
  clearTimeout(timer);controller?.abort()
  const c=new AbortController();controller=c;const timeout=setTimeout(()=>c.abort(),10000)
  try{const result=await api('schedules','GET',undefined,c.signal);if(!stopped&&controller===c){items.value=result.items;loadError.value=''}}
  catch(e){if(!stopped&&controller===c)loadError.value='计划状态读取失败：'+(e instanceof Error?e.message:String(e))}
  finally{clearTimeout(timeout);if(controller===c){controller=undefined;if(!stopped)timer=setTimeout(load,5000)}}
}
function visible(){if(!document.hidden)void load();else{clearTimeout(timer);controller?.abort()}}
async function act(fn:()=>Promise<void>){if(busy.value)return;busy.value=true;try{await fn()}catch(e){reportError(e)}finally{busy.value=false}}
function add(){editing.value=false;times.value=[];draft.value={id:'schedule-'+crypto.getRandomValues(new Uint32Array(1))[0].toString(16),name:'定时优选',enabled:true,profileId:'official',publishSubscriptions:false,kind:'interval',intervalMinutes:360,time:'04:00',cron:'0 */6 * * *',timezone:localZone}}
function edit(item:any){editing.value=true;times.value=[];draft.value=JSON.parse(JSON.stringify(item))}
async function save(){await act(async()=>{await api(editing.value?`schedules/${draft.value.id}`:'schedules',editing.value?'PATCH':'POST',draft.value);draft.value=null;await load();notify('计划已保存')})}
async function toggle(item:any){await act(async()=>{await api(`schedules/${item.id}`,'PATCH',{...item,enabled:!item.enabled});await load();notify(item.enabled?'计划已暂停':'计划已启用')})}
async function remove(item:any){if(!confirm(`删除计划「${item.name}」？`))return;await act(async()=>{await api(`schedules/${item.id}`,'DELETE');await load();notify('计划已删除')})}
async function preview(){await act(async()=>{times.value=(await api('schedules/preview','POST',draft.value)).times})}
async function run(item:any){await act(async()=>{try{await api(`schedules/${item.id}/run`,'POST');notify('优选任务已启动')}finally{await load()}})}
watch(() => [draft.value?.timezone, draft.value?.kind, draft.value?.cron, draft.value?.intervalMinutes, draft.value?.time], () => { times.value = [] }, { flush:'sync' })
onMounted(()=>{void load();document.addEventListener('visibilitychange',visible)})
onUnmounted(()=>{stopped=true;clearTimeout(timer);controller?.abort();document.removeEventListener('visibilitychange',visible)})
</script>
<template>
  <section class="section">
    <div class="section-title"><h2>计划任务</h2><button class="primary" :disabled="busy" @click="add"><Plus :size="17"/>添加计划</button></div>
    <p v-if="loadError" class="error" role="alert">{{loadError}}</p>
    <p v-if="!items.length" class="empty">暂无计划任务</p>
    <article v-for="item in items" :key="item.id" class="schedule-row">
      <div><h3>{{item.name}}</h3><small>{{item.profileId==='official'?'官方优选':'中转优选'}} · {{item.kind==='interval'?`每 ${item.intervalMinutes} 分钟`:item.kind==='daily'?item.time:item.cron}} · {{item.timezone}}</small>
        <p class="muted">下次：{{item.enabled?new Date(item.nextAt).toLocaleString():'已暂停'}}</p>
        <p v-if="item.lastAt" class="muted">最近：{{new Date(item.lastAt).toLocaleString()}} · {{item.lastManual?'手动运行':'计划触发'}} · {{scheduleState(item)}}</p>
        <p v-if="item.lastExecution?.error||item.lastError" class="log-error">{{item.lastExecution?.error||item.lastError}}</p>
      </div>
      <div class="row"><label class="switch-label"><input type="checkbox" role="switch" :checked="item.enabled" :disabled="busy" :aria-label="`启用 ${item.name}`" @change="toggle(item)"/>{{item.enabled?'已启用':'已暂停'}}</label><button class="icon-button" title="运行一次" :disabled="busy" @click="run(item)"><Play :size="17"/></button><button class="icon-button" title="编辑计划" :disabled="busy" @click="edit(item)"><Pencil :size="17"/></button><button class="icon-button danger" title="删除计划" :disabled="busy" @click="remove(item)"><Trash2 :size="17"/></button></div>
    </article>
  </section>
  <EditorDialog v-if="draft" :title="editing?'编辑计划':'新增计划'" :busy="busy" @close="draft=null">
    <form @submit.prevent="save"><fieldset :disabled="busy"><div class="form-grid"><label>名称<input v-model="draft.name" required maxlength="128"/></label><label>模式<select v-model="draft.profileId"><option value="official">官方优选</option><option value="relay">中转优选</option></select></label><label>触发方式<select v-model="draft.kind" @change="times=[]"><option value="interval">间隔</option><option value="daily">每天</option><option value="cron">Cron</option></select></label><label v-if="draft.kind==='interval'">间隔分钟<input v-model.number="draft.intervalMinutes" type="number" min="1" max="525600" required/></label><label v-if="draft.kind==='daily'">时间<input v-model="draft.time" type="time" required/></label><label v-if="draft.kind==='cron'">五段 Cron<input v-model="draft.cron" required placeholder="0 */6 * * *"/></label><label>IANA 时区<input v-model="draft.timezone" required list="timezones"/><datalist id="timezones"><option>Asia/Shanghai</option><option>UTC</option><option>America/New_York</option><option>Europe/London</option></datalist></label></div><label class="check"><input v-model="draft.publishSubscriptions" type="checkbox"/>优选完成后发布订阅</label><label class="check"><input v-model="draft.enabled" type="checkbox"/>启用</label><div class="form-actions row"><button type="button" :disabled="busy" @click="preview"><CalendarClock :size="17"/>预览执行时间</button><button class="primary" :disabled="busy"><Save :size="17"/>保存计划</button></div><ol v-if="times.length" class="time-preview"><li v-for="time in times" :key="time">{{new Date(time).toLocaleString('zh-CN',{timeZone:draft.timezone})}} · {{draft.timezone}}</li></ol></fieldset></form>
  </EditorDialog>
</template>
