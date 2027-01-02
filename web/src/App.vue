<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { Activity, Archive, ArrowRight, CalendarClock, Database, Eye, EyeOff, FileText, Globe, HardDrive, KeyRound, LayoutDashboard, Link, LogOut, Menu, RefreshCw, Save, Settings, ShieldCheck, X, Zap } from '@lucide/vue'
import { api, setCSRF } from './api'
import { notify, reportError, dismissToast } from './feedback'
import { jobState } from './jobState'
import ToastHost from './components/ToastHost.vue'
import Optimize from './components/Optimize.vue'
import Results from './components/Results.vue'
import Sources from './components/Sources.vue'
import Subscriptions from './components/Subscriptions.vue'
import Schedules from './components/Schedules.vue'
import Update from './components/Update.vue'
import ServiceSettings from './components/ServiceSettings.vue'
import ListenerRestart from './components/ListenerRestart.vue'
import HealthChecks from './components/HealthChecks.vue'
import Backups from './components/Backups.vue'
import Storage from './components/Storage.vue'
import Logs from './components/Logs.vue'
import { createReleaseCheck, type ReleaseInfo } from './releaseCheck'

const state = ref<'loading'|'setup'|'login'|'ready'>('loading')
const page = ref('overview')
const mobileNav = ref(false)
const busy = ref(false)
const showToken = ref(false)
const auth = reactive({ token: '', tokenConfirm: '' })
const newTokenAttrs = { minlength: 8, maxlength: 128, pattern: '[\\s\\S]{8,}', title: '至少 8 个字符，最多 128 字节' }
const tokenChange = reactive({ oldToken: '', newToken: '', newTokenConfirm: '' })
const status = ref<any>({})
const config = ref<any>(null)
const checks = createReleaseCheck({
  request: async (version, signal) => {
    const info = await api<ReleaseInfo>(`update?version=${encodeURIComponent(version)}`, 'GET', undefined, signal)
    const running = await api('status', 'GET', undefined, signal)
    return { info, status: running }
  },
  onStatus: running => { status.value = running },
})
const latestRelease = checks.latest
let checkTimer: ReturnType<typeof setInterval> | undefined
function syncChecks() {
  const ready = state.value === 'ready' && !!status.value.instanceId && !status.value.shellMode
  checks.configure(ready ? { instanceId: status.value.instanceId, version: status.value.version, channel: config.value?.update?.channel || 'auto', intervalHours: config.value?.update?.checkIntervalHours || 24 } : undefined)
  checks.setEnabled(ready && !document.hidden)
  if (ready && !document.hidden) void checks.refresh(false, '')
}
watch([state, () => status.value.instanceId, () => status.value.version, () => config.value?.update?.channel, () => config.value?.update?.checkIntervalHours], syncChecks)
const uuid = ref('')
const clearUUID = ref(false)
const jobs=ref<any[]>([])
const overview=ref<any>({})
let events:EventSource|undefined
const jobRevision=computed(()=>JSON.stringify(jobs.value.map(j=>[j.id,j.state])))
const nav = [ { id:'overview', name:'概览', icon:LayoutDashboard },{id:'optimize',name:'优选任务',icon:Zap},{id:'results',name:'IP 结果',icon:Database},{id:'sources',name:'来源管理',icon:Globe},{id:'subscriptions',name:'订阅管理',icon:Link},{id:'schedules',name:'定时任务',icon:CalendarClock}, { id:'settings', name:'设置', icon:Settings }, { id:'account', name:'管理认证', icon:ShieldCheck } ]
nav.push({id:'update',name:'程序更新',icon:RefreshCw})
nav.push({id:'backups',name:'备份管理',icon:Archive})
nav.push({id:'storage',name:'存储管理',icon:HardDrive})
nav.push({id:'logs',name:'日志',icon:FileText})
const visibleNav = computed(() => status.value.shellMode ? nav.filter(n=>n.id!=='update') : nav)
const title = computed(() => visibleNav.value.find(n=>n.id===page.value)?.name || '概览')
function restorePage(){const path=location.pathname.slice(1);page.value=visibleNav.value.some(item=>item.id===path)?path:'overview'}
watch(visibleNav, items => { if(!items.some(item=>item.id===page.value)) page.value='overview' })
watch(page,value=>{if(state.value==='ready'&&location.pathname!=='/'+value){const url=new URL(location.href);url.pathname='/'+value;history.pushState(null,'',url)}})

async function action(fn:()=>Promise<void>) {
  busy.value=true
  try { await fn() } catch(e) { reportError(e) } finally {busy.value=false}
}
async function refresh() { const [s,c,j]=await Promise.all([api('status'),api('config'),api('jobs')]);status.value=s;config.value=c;jobs.value=j.items }
async function restored(){uuid.value='';clearUUID.value=false;await action(refresh)}
async function refreshOverview(){try{overview.value=await api('overview')}catch(e){reportError(e)}}
watch([state,jobRevision,page],()=>{if(state.value==='ready'&&page.value==='overview')refreshOverview()})
watch(state,value=>{events?.close();if(value==='ready'){events=new EventSource('/api/events');events.addEventListener('snapshot',e=>{jobs.value=JSON.parse((e as MessageEvent).data).jobs})}})
watch(jobs,(next,previous)=>{
  if(state.value!=='ready')return
  for(const job of next){
    const old=previous.find(item=>item.id===job.id)
    if(!old||old.state!=='running'||job.state==='running')continue
    const message=`优选任务${jobState(job.state)}${job.resultsSaved?'，IP 已保存':''}`
    if(job.error)reportError(`${message}：${job.error}`)
    else notify(message)
  }
})
onUnmounted(()=>{events?.close();checks.cancel();clearInterval(checkTimer);document.removeEventListener('visibilitychange',syncChecks);window.removeEventListener('popstate',restorePage)})
async function initialize() {
  try {
    const authState = await api('auth/state')
    if(authState.setupRequired) {state.value='setup';return}
    try { const session=await api('auth/session');setCSRF(session.csrf);await refresh();state.value='ready' }
    catch {state.value='login'}
  } catch(e) {reportError(e);state.value='login'}
}
async function submitAuth() { await action(async()=>{
  const session=await api(state.value==='setup'?'auth/setup':'auth/login','POST',authPayload())
  setCSRF(session.csrf);auth.token='';auth.tokenConfirm='';await refresh();state.value='ready'
}) }
function authPayload() { return state.value==='setup'?{...auth}:{token:auth.token} }
function generateToken() {auth.token=Array.from(crypto.getRandomValues(new Uint8Array(32)),b=>b.toString(16).padStart(2,'0')).join('');auth.tokenConfirm=auth.token;showToken.value=true}
async function saveConfig() {await action(async()=>{
  const payload=JSON.parse(JSON.stringify(config.value));delete payload.uuidConfigured
  if(uuid.value || clearUUID.value) payload.edgetunnel.uuid=uuid.value
  const result=await api('config','PATCH',payload);config.value=result.config;uuid.value='';clearUUID.value=false
  notify(result.restartRequired?'配置已保存，监听地址将在重启后生效。':'配置已保存')
})}
async function logout() {await action(async()=>{await api('auth/logout','POST');setCSRF('');state.value='login';config.value=null})}
async function changeToken() {await action(async()=>{await api('auth/token','PUT',tokenChange);Object.assign(tokenChange,{oldToken:'',newToken:'',newTokenConfirm:''});setCSRF('');state.value='login';notify('Token 已修改，请重新登录')})}
onMounted(()=>{restorePage();window.addEventListener('popstate',restorePage);initialize();window.addEventListener('edgepick-unauthorized',()=>{state.value='login';setCSRF('')});document.addEventListener('visibilitychange',syncChecks);checkTimer=setInterval(syncChecks,15000)})
</script>

<template>
  <ToastHost/>
  <a class="skip" href="#main">跳到内容</a>
  <main v-if="state!=='ready'" id="main" class="auth-page">
    <section class="auth-form" aria-labelledby="auth-title">
      <div class="brand"><span class="brand-mark"><Activity :size="24" /></span><strong>EdgePick</strong></div>
      <template v-if="state==='loading'"><h1>正在连接</h1><div class="skeleton"></div></template>
      <template v-else>
        <div class="eyebrow"><KeyRound :size="16" /> {{state==='setup'?'首次设置':'管理控制台'}}</div>
        <h1 id="auth-title">{{state==='setup'?'设置管理 Token':'登录 EdgePick'}}</h1>
        <form @submit.prevent="submitAuth" class="form-stack">
          <label>Token<span class="input-action"><input v-model="auth.token" :type="showToken?'text':'password'" required v-bind="state==='setup' ? newTokenAttrs : {}" :placeholder="state==='setup' ? '至少 8 个字符' : undefined" :autocomplete="state==='setup'?'new-password':'current-password'" aria-label="Token" /><button class="icon-button" type="button" :title="showToken?'隐藏 Token':'显示 Token'" @click="showToken=!showToken"><EyeOff v-if="showToken" :size="18"/><Eye v-else :size="18"/></button></span></label>
          <label v-if="state==='setup'">确认 Token<input v-model="auth.tokenConfirm" :type="showToken?'text':'password'" required v-bind="newTokenAttrs" autocomplete="new-password" aria-label="确认 Token" /></label>
          <button v-if="state==='setup'" type="button" class="quiet" @click="generateToken"><RefreshCw :size="16"/>生成随机 Token</button>
          <button class="primary" type="submit" :disabled="busy">{{busy?'正在处理':state==='setup'?'保存并进入':'登录'}}<ArrowRight :size="18"/></button>
        </form>
      </template>
    </section>
    <footer>EdgePick <span>Cloudflare IP 管理</span></footer>
  </main>

  <div v-else class="shell">
    <div v-if="mobileNav" class="nav-scrim" @click="mobileNav=false"></div>
    <aside :class="['sidebar',{open:mobileNav}]">
      <div class="brand"><span class="brand-mark"><Activity :size="24"/></span><strong>EdgePick</strong><button class="icon-button mobile-only" title="关闭导航" @click="mobileNav=false"><X :size="20"/></button></div>
      <nav aria-label="主导航"><button v-for="item in visibleNav" :key="item.id" :class="{selected:page===item.id}" :aria-current="page===item.id?'page':undefined" @click="page=item.id;mobileNav=false;dismissToast()"><component :is="item.icon" :size="19"/>{{item.name}}</button></nav>
      <div class="sidebar-bottom"><span class="status-dot"></span>服务运行中<small>{{status.version}}</small><button class="quiet" @click="logout" :disabled="busy"><LogOut :size="17"/>退出登录</button></div>
    </aside>
    <div class="workspace">
      <header class="topbar"><div class="row"><button class="icon-button mobile-only" title="打开导航" @click="mobileNav=true"><Menu :size="22"/></button><span>管理控制台</span></div><div class="row"><span class="port">:{{status.port}}</span><button class="icon-button" title="刷新" :disabled="busy" @click="action(refresh)"><RefreshCw :size="18"/></button></div></header>
      <main id="main" tabindex="-1" class="content">
        <aside v-if="!status.shellMode && latestRelease?.available" class="release-reminder" aria-label="版本更新提醒"><span>发现 EdgePick {{latestRelease.latest}}<small class="muted">最近检测：{{new Date(latestRelease.checkedAt).toLocaleString()}}</small></span><button @click="page='update'"><RefreshCw :size="17"/>查看更新</button></aside>
        <div class="page-heading"><div><p class="eyebrow">EDGEPICK</p><h1>{{title}}</h1></div></div>
        <template v-if="page==='overview'">
          <div class="summary"><div><span>当前模式</span><strong>{{status.activeProfile==='official'?'官方优选':'中转优选'}}</strong></div><div><span>监听端口</span><strong>{{status.port}}</strong></div><div><span>运行版本</span><strong>{{status.version}}</strong></div></div>
          <section class="section"><div class="section-title"><h2>优选结果</h2><button class="primary" @click="page='optimize'"><Zap :size="17"/>优选 IP</button></div><dl class="details"><div><dt>最低 TCP 延迟</dt><dd>{{overview.bestTCPMeanMs===undefined?'尚无结果':overview.bestTCPMeanMs.toFixed(2)+' ms'}}</dd></div><div><dt>有效 IP 数</dt><dd>{{overview.resultCount||0}}</dd></div><div><dt>最近成功</dt><dd>{{overview.finishedAt?new Date(overview.finishedAt).toLocaleString():'尚无结果'}}</dd></div><div><dt>下次计划</dt><dd>{{overview.nextAt?new Date(overview.nextAt).toLocaleString():'暂无计划'}}</dd></div></dl></section>
          <section class="section"><h2>运行配置</h2><dl class="details"><div><dt>HOST</dt><dd>{{config.edgetunnel.host||'未配置'}}</dd></div><div><dt>UUID</dt><dd>{{config.uuidConfigured?'已配置':'未配置'}}</dd></div><div><dt>数据目录</dt><dd class="mono">{{status.dataDir}}</dd></div><div><dt>启动时间</dt><dd>{{new Date(status.startedAt).toLocaleString()}}</dd></div></dl><button class="quiet" @click="page='settings'"><Settings :size="17"/>修改配置</button></section>
          <section class="section"><div class="section-title"><h2>最近任务</h2><button @click="page='logs'"><FileText :size="17"/>查看日志</button></div><p v-if="jobs.length===0" class="empty">尚无优选任务</p><article v-for="job in jobs.slice(0,5)" :key="job.id" class="job-row"><strong>{{job.profileId==='official'?'官方优选':'中转优选'}} · {{jobState(job.state)}}</strong><small>{{new Date(job.startedAt).toLocaleString()}} · 通过 {{job.progress.passed}} / {{job.progress.total}}</small></article></section>
        </template>
        <Optimize v-if="page==='optimize'&&config" :config="config" :jobs="jobs" @updated="config=$event"/>
        <Results v-if="page==='results'&&config" :profile="config.optimization.activeProfile" :job-revision="jobRevision"/>
        <Sources v-if="page==='sources'&&config" :config="config" @updated="config=$event"/>
        <Subscriptions v-if="page==='subscriptions'&&config" :verify-ws="config.optimization.verifyWsBeforePublish" :targets="config.targets||[]" :networks="config.networks||[]"/>
        <Schedules v-if="page==='schedules'"/>
        <Backups v-if="page==='backups'&&config" :config="config" @restored="restored"/>
        <Storage v-if="page==='storage'"/>
        <Update v-if="!status.shellMode&&page==='update'&&config" :config="config" :current-version="status.version" :current-instance-id="status.instanceId" :checks="checks" @updated="config=$event"/>
        <Logs v-if="page==='logs'" :jobs="jobs" @updated="config=$event"/>
        <form v-if="page==='settings'&&config" @submit.prevent="saveConfig">
          <section class="section"><h2>edgetunnel</h2><div class="form-grid"><label>HOST<input v-model="config.edgetunnel.host" placeholder="worker.example.com" spellcheck="false"/></label><label>UUID<span class="input-action"><input v-model="uuid" type="password" :placeholder="config.uuidConfigured?'已配置，留空保留':'尚未配置'" autocomplete="new-password"/><KeyRound :size="18"/></span></label><label>WebSocket 路径<input v-model="config.edgetunnel.wsPath" spellcheck="false"/></label></div><label class="check"><input v-model="clearUUID" type="checkbox"/>清除已保存的 UUID</label>
            <details><summary>高级 TLS 设置</summary><label>服务器名称 (SNI)<input v-model="config.edgetunnel.serverName" :placeholder="config.edgetunnel.host || '默认使用 HOST'" spellcheck="false"/></label></details>
          </section>
          <section v-if="status.shellMode" class="section"><h2>服务监听</h2><p>仅本机可访问。请在应用控制台修改端口并重启服务。</p></section>
          <template v-else>
            <section class="section"><h2>服务监听</h2><p class="muted">默认只允许本机访问。需要局域网或全局访问时再切换为 0.0.0.0。</p><div class="form-grid"><label>监听范围<select v-model="config.server.bind"><option value="127.0.0.1">仅本机（127.0.0.1）</option><option value="0.0.0.0">局域网 / 全局（0.0.0.0）</option></select></label><label>端口<input v-model.number="config.server.port" type="number" min="1" max="65535" required/></label></div></section>
            <ServiceSettings v-if="!status.shellMode" :data-dir="status.dataDir"/>
            <ListenerRestart v-if="!status.shellMode" :revision="config.revision" @reconnected="refresh"/>
          </template>
          <HealthChecks :config="config"/>
          <div class="form-actions"><button class="primary" type="submit" :disabled="busy"><Save :size="18"/>{{busy?'保存中':'保存配置'}}</button></div>
        </form>
        <form v-if="page==='account'" @submit.prevent="changeToken"><section class="section"><h2>修改管理 Token</h2><div class="form-stack narrow"><label>当前 Token<input v-model="tokenChange.oldToken" type="password" required autocomplete="current-password"/></label><label>新 Token<input v-model="tokenChange.newToken" type="password" required v-bind="newTokenAttrs" placeholder="至少 8 个字符" autocomplete="new-password"/></label><label>确认新 Token<input v-model="tokenChange.newTokenConfirm" type="password" required v-bind="newTokenAttrs" autocomplete="new-password"/></label><button class="primary" :disabled="busy"><ShieldCheck :size="18"/>保存并重新登录</button></div></section></form>
      </main>
    </div>
  </div>
</template>
