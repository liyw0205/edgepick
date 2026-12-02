<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { ArrowUpRight, Copy, Download, KeyRound, Laptop, Link, Plus, Pencil, QrCode, Save, Smartphone, Trash2 } from '@lucide/vue'
import { api } from '../api'
import { notify, reportError } from '../feedback'
import EditorDialog from './EditorDialog.vue'
import LinkDialog from './LinkDialog.vue'
const items=ref<any[]>([]),clients=ref<any[]>([]),selected=ref('official'),busy=ref(false),links=ref<Record<string,string>>({}),dialog=ref('')
const draft = ref<any>(null), creating = ref(false)
const current=()=>items.value.find(s=>s.id===selected.value)
async function load(){const [s,c]=await Promise.all([api('subscriptions'),api('clients')]);items.value=s.items;clients.value=c.items}
async function act(fn:()=>Promise<void>){if(busy.value)return;busy.value=true;try{await fn()}catch(e){reportError(e)}finally{busy.value=false}}
function openEditor(isNew:boolean) {
  creating.value = isNew
  draft.value = isNew
    ? {id:'sub-' + crypto.getRandomValues(new Uint32Array(1))[0].toString(16), name:'', profileIds:['official','relay'], family:'dual', scheme:'all', nodeLimit:50}
    : JSON.parse(JSON.stringify(current()))
}
async function save() {
  await act(async () => {
    const id = draft.value.id
    const isNew = creating.value
    await api(isNew ? 'subscriptions' : `subscriptions/${id}`, isNew ? 'POST' : 'PATCH', draft.value)
    draft.value = null
    if (isNew) { selected.value = id; links.value = {} }
    await load()
    notify(isNew ? '订阅已创建' : '订阅配置已保存')
  })
}
async function generate(){await act(async()=>{await api(`subscriptions/${selected.value}/generate`,'POST');await load();notify('已发布新版本订阅')})}
async function reveal() {
  await act(async () => {
    let generated = false
    if (!current().currentRevision) {
      await api(`subscriptions/${selected.value}/generate`, 'POST')
      generated = true
      await load()
    }
    links.value = (await api(`subscriptions/${selected.value}/links`, 'POST', {baseUrl:location.origin})).links
    if (generated) notify(`已生成 ${current().nodeCount} 个节点并获取链接`)
  })
}
async function rotate(){if(!confirm('轮换后旧订阅链接立即失效，继续？'))return;await act(async()=>{await api(`subscriptions/${selected.value}/rotate-key`,'POST');links.value={};await load();notify('订阅密钥已轮换')})}
async function remove(){if(['official','relay'].includes(selected.value)||!confirm('删除后该订阅密钥立即失效，继续？'))return;await act(async()=>{await api(`subscriptions/${selected.value}`,'DELETE');links.value={};await load();selected.value=items.value[0]?.id||'';notify('订阅已删除')})}
async function copy(value:string){try{await navigator.clipboard.writeText(value);notify('订阅链接已复制')}catch{dialog.value=value}}
function importClient(client:any){const link=links.value[client.format];if(!link)return;location.href=client.scheme.replace('{url}',encodeURIComponent(link)).replace('{name}',encodeURIComponent(current().name));notify('已请求打开客户端')}
onMounted(()=>act(load))
</script>
<template>
  <div class="filterbar"><label>订阅<select v-model="selected" :disabled="busy" @change="links={}"><option v-for="item in items" :key="item.id" :value="item.id">{{item.name}}</option></select></label><button :disabled="busy" @click="openEditor(true)"><Plus :size="17"/>新建订阅</button></div>
  <template v-if="current()">
    <section class="section">
      <div class="section-title"><h2>节点来源</h2><button :disabled="busy" @click="openEditor(false)"><Pencil :size="17"/>编辑配置</button></div>
      <p class="config-summary">{{current().profileIds.map((id:string)=>id==='official'?'官方结果':'中转结果').join(' + ')}} · {{current().family==='dual'?'双栈':current().family.toUpperCase()}} · {{current().scheme==='all'?'HTTP + HTTPS':current().scheme.toUpperCase()}} · 最多 {{current().nodeLimit}} 个节点</p>
    </section>
    <section class="section"><div class="section-title"><h2>已发布版本</h2><button class="primary" :disabled="busy" @click="generate"><Download :size="17"/>{{busy?'处理中':'从已保存 IP 生成'}}</button></div><dl class="details"><div><dt>节点数</dt><dd>{{current().nodeCount}}</dd></div><div><dt>生成时间</dt><dd>{{current().generatedAt?new Date(current().generatedAt).toLocaleString():'尚未生成'}}</dd></div><div><dt>Revision</dt><dd class="mono">{{current().currentRevision||'—'}}</dd></div></dl></section>
    <section class="section"><div class="section-title"><h2>订阅地址</h2><div class="row"><button class="quiet danger" :disabled="busy" @click="rotate"><KeyRound :size="17"/>轮换密钥</button><button v-if="!['official','relay'].includes(selected)" class="icon-button danger" title="删除订阅" :disabled="busy" @click="remove"><Trash2 :size="17"/></button></div></div><button :disabled="busy" @click="reveal"><Link :size="17"/>{{busy?'处理中':current().currentRevision?'获取链接':'生成并获取链接'}}</button>
      <div v-if="links.sub" class="subscription-links"><article v-for="[format,label] in [['sub','自动识别 /sub'],['v2ray','V2Ray Base64'],['clash','Mihomo YAML'],['singbox','sing-box JSON'],['vless','VLESS URI']]" :key="format" class="link-row"><strong>{{label}}</strong><span class="row"><button class="icon-button" :title="`复制 ${label}`" @click="copy(links[format]!)"><Copy :size="17"/></button><button class="icon-button" :title="`${label} 二维码`" @click="dialog=links[format]!"><QrCode :size="17"/></button></span></article></div>
    </section>
    <section v-if="links.sub" class="section"><h2>客户端</h2><div class="client-grid"><article v-for="client in clients" :key="client.id" class="client-item"><Smartphone v-if="client.platforms.includes('Android')||client.platforms.includes('iOS')" :size="24"/><Laptop v-else :size="24"/><div><h3>{{client.name}}</h3><p class="muted">{{client.platforms.join(' · ')}}</p></div><div class="row"><button v-if="client.scheme" :disabled="busy" @click="importClient(client)"><ArrowUpRight :size="17"/>导入</button><button @click="copy(links[client.format]!)"><Copy :size="17"/>复制链接</button></div></article></div></section>
  </template>
  <EditorDialog v-if="draft" :title="creating?'新建订阅':'编辑订阅配置'" :busy="busy" @close="draft=null">
    <form @submit.prevent="save"><fieldset :disabled="busy">
      <div class="form-grid"><label>订阅名称<input v-model="draft.name" required maxlength="128"/></label><label>保留节点数<input v-model.number="draft.nodeLimit" type="number" min="1" max="1000" required/></label><label>地址族<select v-model="draft.family"><option value="dual">IPv4 + IPv6</option><option>ipv4</option><option>ipv6</option></select></label><label>连接协议<select v-model="draft.scheme"><option value="all">HTTP + HTTPS</option><option>https</option><option>http</option></select></label></div><div class="checks"><label class="check"><input v-model="draft.profileIds" type="checkbox" value="official"/>官方结果</label><label class="check"><input v-model="draft.profileIds" type="checkbox" value="relay"/>中转结果</label></div>
      <div class="form-actions"><button class="primary"><Save :size="17"/>{{creating?'创建订阅':'保存配置'}}</button></div>
    </fieldset></form>
  </EditorDialog>
  <LinkDialog v-if="dialog" :value="dialog" @close="dialog=''"/>
</template>
