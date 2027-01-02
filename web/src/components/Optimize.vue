<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ChevronDown, Globe, MapPinned, Play, Save, SlidersHorizontal, Square } from '@lucide/vue'
import { api } from '../api'
import { notify, reportError } from '../feedback'
import { jobState } from '../jobState'
import { fillDownloadDefaults } from '../downloadSettings'
import PublicationResult from './PublicationResult.vue'
import DownloadSettings from './DownloadSettings.vue'
import EditorDialog from './EditorDialog.vue'
import WorkflowRoute from './WorkflowRoute.vue'

const props=defineProps<{config:any,jobs:any[]}>()
const emit=defineEmits<{updated:[config:any]}>()
const busy=ref(false)
const profile=ref(props.config.optimization.activeProfile)
const current=computed(()=>props.config.profiles[profile.value])
const regions=ref<string[]>([])
const regionDialog=ref(false), regionMode=ref<'include'|'exclude'>('exclude'), regionQuery=ref(''), regionDraft=ref<string[]>([])
watch(()=>props.config.optimization,value=>{value.download=fillDownloadDefaults(value.download??{})},{immediate:true})
watch(current, value=>{value.includeRegions??=[];value.excludeRegions??=[];value.maxLatencyMs??=0},{immediate:true})
async function ensureRegions(){if(regions.value.length)return;try{regions.value=(await api('regions')).items}catch(e){reportError(e)}}
const filteredRegions=computed(()=>regions.value.filter(name=>name.toLowerCase().includes(regionQuery.value.trim().toLowerCase())))
function openRegionDialog(mode:'include'|'exclude'){regionMode.value=mode;regionQuery.value='';regionDraft.value=[...(mode==='include'?current.value.includeRegions:current.value.excludeRegions)];regionDialog.value=true;void ensureRegions()}
function applyRegions(){current.value[regionMode.value==='include'?'includeRegions':'excludeRegions']=[...regionDraft.value];regionDialog.value=false}
function selectAllRegions(){regionDraft.value=[...filteredRegions.value]}
function clearRegionDraft(){regionDraft.value=[]}
const running=computed(()=>props.jobs.find(j=>j.state==='running'))
const routeJob=computed(()=>running.value||props.jobs[0])
const httpsPorts=[443,2053,2083,2087,2096,8443],httpPorts=[80,8080,8880,2052,2082,2086,2095]
const custom=ref(''),customScheme=ref('https')
const publish=ref(false)
const targetSummary = computed(() => {
  const target = current.value
  const family = target.family === 'dual' ? '双栈' : target.family.toUpperCase()
  const ports = [...target.httpsPorts, ...target.httpPorts]
  return ports.length > 3 ? `${family} · ${ports.length} 个端口` : `${family} · ${ports.join(' / ') || '未选择端口'}`
})
function revealInvalid(event:Event) {
  const target = event.target as HTMLInputElement
  for (let detail = target.closest('details'); detail; detail = detail.parentElement?.closest('details') ?? null) detail.open = true
}
async function save(){const payload=JSON.parse(JSON.stringify(props.config));delete payload.uuidConfigured;payload.optimization.activeProfile=profile.value;const result=await api('config','PATCH',payload);emit('updated',result.config);return result.config}
async function execute(start:boolean){busy.value=true;try{const config=await save();if(start){await api('jobs','POST',{profileId:profile.value,configRevision:config.revision,publishSubscriptions:publish.value});notify('优选任务已启动')}else{notify('优选配置已保存')}}catch(e){reportError(e)}finally{busy.value=false}}
async function cancel(){try{await api(`jobs/${running.value.id}/cancel`,'POST');notify('已请求取消任务')}catch(e){reportError(e)}}
function addPort(){const port=Number(custom.value);if(!Number.isInteger(port)||port<1||port>65535){reportError('端口应为 1 至 65535 的整数');return}const key=customScheme.value==='https'?'httpsPorts':'httpPorts';if(!current.value[key].includes(port))current.value[key].push(port);custom.value=''}
</script>
<template>
  <form @submit.prevent="execute(true)" @invalid.capture="revealInvalid" class="section optimize-form">
    <div class="section-title"><div><span class="overline">OPTIMIZATION PROFILE</span><h2>优选配置</h2></div><div class="segmented" aria-label="优选模式"><button type="button" :disabled="busy || !!running" v-for="[id,label] in [['official','官方优选'],['relay','中转优选']]" :key="id" :class="{selected:profile===id}" :aria-pressed="profile===id" @click="profile=id">{{label}}</button></div></div>
    <WorkflowRoute :job="routeJob"/>
    <fieldset :disabled="busy||!!running">
      <details class="config-fold">
        <summary><Globe :size="18"/><strong>连接目标</strong><small>{{targetSummary}}</small><ChevronDown class="chevron" :size="16"/></summary>
        <div class="fold-body"><label class="narrow">地址族<select v-model="current.family"><option value="ipv4">IPv4</option><option value="ipv6">IPv6</option><option value="dual">IPv4 + IPv6</option></select></label>
        <div class="port-options"><h3>HTTPS</h3><div class="checks"><label v-for="port in [...new Set([...httpsPorts,...current.httpsPorts])]" :key="port" class="check"><input v-model="current.httpsPorts" type="checkbox" :value="port"/>{{port}}</label></div><h3>HTTP</h3><div class="checks"><label v-for="port in [...new Set([...httpPorts,...current.httpPorts])]" :key="port" class="check"><input v-model="current.httpPorts" type="checkbox" :value="port"/>{{port}}</label></div></div>
         <div class="row custom-port"><label>自定义端口<input v-model="custom" type="number" min="1" max="65535"/></label><label>协议<select v-model="customScheme"><option>https</option><option>http</option></select></label><button type="button" @click="addPort">添加</button></div>
         <label class="narrow">来源候选上限<input v-model.number="config.optimization.sourceCandidateLimit" type="number" min="1" max="1000000" step="1" required/><small>每个来源按 IP 和端口计数，超过上限时随机抽取（默认 5000，可自行改小或改大）。合并来源后，仍按“每地址族候选上限”再筛一次。</small></label>
         <label v-if="profile==='relay'" class="check"><input v-model="current.respectDeclaredPorts" type="checkbox"/>仅测试来源声明的端口</label>
      </div>
      </details>
      <details class="config-fold">
        <summary><SlidersHorizontal :size="18"/><strong>延迟测试</strong><small><span>并发 {{config.optimization.workers}}</span> · <span>保留 {{config.optimization.topN}}</span> · <span>{{config.optimization.perRegionLimit===0?'地区不限':'每地区 '+config.optimization.perRegionLimit}}</span></small><ChevronDown class="chevron" :size="16"/></summary>
        <div class="fold-body"><div class="form-grid"><label>手动网络档案<select v-model="config.optimization.networkId"><option value="">不隔离网络历史</option><option v-for="network in config.networks||[]" :key="network.id" :value="network.id">{{network.name}}</option></select></label><p class="muted">所选档案会隔离历史候选；更换档案后请重新运行优选。EdgePick 不自动检测当前网络，也不会读取 SSID。</p><label>并发数<input v-model.number="config.optimization.workers" type="number" min="1" max="512" required/></label><label>每端点样本数<input v-model.number="config.optimization.samples" type="number" min="1" max="10" required/></label><label>保留 IP 数<input v-model.number="config.optimization.topN" type="number" min="1" max="1000" required/></label><label>每地区保留数（0 不限）<input v-model.number="config.optimization.perRegionLimit" type="number" min="0" max="1000" step="1" required/></label><label>排序指标<select v-model="config.optimization.sortMetric"><option value="tcpMeanMs">平均 TCP 延迟</option><option value="ttfbMeanMs">平均首字节耗时</option><option value="totalMeanMs">平均请求总耗时</option></select></label></div>
        <details class="advanced"><summary>高级参数</summary><div class="form-grid"><label>连接超时 (ms)<input v-model.number="config.optimization.connectTimeoutMs" type="number" min="100" max="60000" required/></label><label>单次探测超时 (ms)<input v-model.number="config.optimization.probeTimeoutMs" type="number" min="100" max="120000" required/></label><label>允许失败率 (%)<input v-model.number="config.optimization.maxLossPercent" type="number" min="0" max="99" required/></label><label>每地址族候选上限<input v-model.number="config.optimization.candidateLimitPerFamily" type="number" min="1" max="65536" required/></label><label>来源缓存最大年龄（小时，0 不限）<input v-model.number="config.optimization.sourceCacheMaxAgeHours" type="number" min="0" max="87600" step="1" required/></label></div></details>
        </div>
      </details>
      <details class="config-fold" @toggle="ensureRegions">
        <summary><Globe :size="18"/><strong>地区与延迟筛选</strong><small>{{current.includeRegions.length?current.includeRegions.length+' 个指定地区':'全部地区'}}</small><ChevronDown class="chevron" :size="16"/></summary>
        <div class="fold-body form-grid">
          <button type="button" class="region-filter-card" @click="openRegionDialog('include')"><span class="region-icon include"><MapPinned :size="19"/></span><span class="region-copy"><strong>包含地区</strong><small>{{current.includeRegions.length?'已选 '+current.includeRegions.length+' 个':'不限制地区'}}</small></span><span class="region-count">{{current.includeRegions.length||'—'}}</span><span class="region-arrow">编辑</span></button>
          <button type="button" class="region-filter-card" @click="openRegionDialog('exclude')"><span class="region-icon exclude"><MapPinned :size="19"/></span><span class="region-copy"><strong>排除地区</strong><small>{{current.excludeRegions.length?'已排除 '+current.excludeRegions.length+' 个':'暂不排除'}}</small></span><span class="region-count">{{current.excludeRegions.length||'—'}}</span><span class="region-arrow">编辑</span></button>
          <label>所选指标延迟上限（ms，0 不限）<input v-model.number="current.maxLatencyMs" type="number" min="0" max="120000" step="any" required/></label>
          <button type="button" @click="current.includeRegions=[];current.excludeRegions=[];current.maxLatencyMs=0">清除质量筛选</button>
        </div>
      </details>
      <DownloadSettings :value="config.optimization.download"/>
      <label class="check"><input v-model="publish" type="checkbox"/>优选完成后发布订阅</label><label class="check"><input v-model="config.optimization.verifyWsBeforePublish" type="checkbox"/>发布前校验 HOST WebSocket（默认关闭）</label>
      <p v-if="config.optimization.verifyWsBeforePublish" class="muted">自动发布每次都重新校验。手动生成可复用成功结果 10 分钟、失败结果 1 分钟；网络变化后请用“重新校验并发布”。</p>
      <div class="form-actions row"><button type="button" @click="execute(false)"><Save :size="17"/>保存配置</button><button class="primary" type="submit"><Play :size="17"/>开始优选</button></div>
    </fieldset>
  </form>
  <EditorDialog v-if="regionDialog" :title="(regionMode==='include'?'包含':'排除')+'地区'" wide @close="regionDialog=false">
    <p class="muted">按区域批量选择，优选源的同名地区会共用一个筛选项。</p>
    <div class="region-dialog-tools"><input v-model="regionQuery" placeholder="搜索地区" aria-label="搜索地区"/><div class="row tools"><button type="button" class="soft-action" @click="selectAllRegions">全选当前结果</button><button type="button" class="soft-action" @click="clearRegionDraft">清空选择</button></div></div>
    <div class="region-picker" role="group" :aria-label="regionMode==='include'?'包含地区':'排除地区'"><label v-for="name in filteredRegions" :key="name" class="check"><input v-model="regionDraft" type="checkbox" :value="name"/> {{name}}</label></div>
    <div class="form-actions row"><button type="button" @click="regionDialog=false">取消</button><button type="button" class="primary" @click="applyRegions">应用选择（{{regionDraft.length}}）</button></div>
  </EditorDialog>
  <section class="section">
    <div class="section-title"><h2>优选任务</h2><button v-if="running" class="danger" @click="cancel"><Square :size="16"/>取消任务</button></div>
    <p v-if="jobs.length===0" class="empty">暂无优选任务</p>
    <article v-for="job in jobs.slice(0,10)" :key="job.id" class="job-row">
      <div><strong>{{job.profileId==='official'?'官方':'中转'}} · {{jobState(job.state)}}</strong><small>{{new Date(job.startedAt).toLocaleString()}}</small></div>
      <div v-if="job.stage==='download'&&job.download"><span>下载 · {{job.download.items?.length||0}} / {{job.download.selected}}</span><small>通过 {{job.download.passed}} · 失败 {{job.download.failed}}</small></div>
      <div v-else-if="job.stage==='download'"><span>下载 · {{job.downloadResumeUntil?'检查点已保存':'准备中'}}</span><small>延迟通过 {{job.progress.passed}}</small></div>
      <div v-else><span>{{job.stage}} · {{job.progress.done}} / {{job.progress.total}}</span><small>通过 {{job.progress.passed}} · 失败 {{job.progress.failed}}</small></div>
      <p v-if="job.error" class="log-error">{{job.error}}</p>
      <PublicationResult :job="job" @updated="emit('updated',$event)"/>
      <p v-for="warning in job.warnings" :key="warning" class="muted">{{warning}}</p>
      <progress v-if="job.state==='running'&&job.stage==='download'&&job.download?.selected" :value="job.download.items?.length||0" :max="job.download.selected" aria-label="下载测速进度"></progress>
      <progress v-else-if="job.state==='running'&&job.stage!=='download'&&job.progress.total" :value="job.progress.done" :max="job.progress.total" aria-label="延迟测试进度"></progress>
    </article>
  </section>
</template>
