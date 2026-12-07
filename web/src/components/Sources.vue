<script setup lang="ts">
import { onUnmounted, ref, watch } from 'vue'
import { FileUp, Plus, RefreshCw, Save, Trash2 } from '@lucide/vue'
import { api, APIError } from '../api'
import { notify, reportError } from '../feedback'
import EditorDialog from './EditorDialog.vue'
import SourceReports from './SourceReports.vue'
import { sourceStates } from '../diagnostics'

const props = defineProps<{config:any}>(), emit = defineEmits<{updated:[config:any]}>()
const busy = ref(false), creating = ref(false), preview = ref<any>(null)
const reports = ref<Record<string, any>>({})
const savedIdentities = ref<Record<string, string>>({})
const emptyDraft = () => ({name:'', kind:'relay-json', url:'', content:''})
const draft = ref(emptyDraft())
const builtins = ['official-v4', 'official-v6', 'builtin-relay']
const identity = (source:any) => JSON.stringify([source.id, source.url || '', source.kind])
const isSaved = (source:any) => savedIdentities.value[source.id] === identity(source)
let reportController:AbortController|undefined
async function loadReports() {
  reportController?.abort()
  const controller = new AbortController()
  reportController = controller
  try {
    const result = await api('sources', 'GET', undefined, controller.signal)
    if (controller.signal.aborted) return
    savedIdentities.value = Object.fromEntries(result.items.map((source:any) => [source.id, identity(source)]))
    reports.value = result.reports || {}
  } catch(error) { if (!controller.signal.aborted) reportError(error) }
}
watch(() => props.config, () => { reports.value = {}; savedIdentities.value = {}; void loadReports() }, {immediate:true})
onUnmounted(() => reportController?.abort())

function openEditor() {
  draft.value = emptyDraft()
  preview.value = null
  creating.value = true
}
watch(() => [draft.value.kind, draft.value.content], () => { preview.value = null })

async function act(fn:()=>Promise<void>) {
  if (busy.value) return
  busy.value = true
  try { await fn() } catch (e) { reportError(e) } finally { busy.value = false }
}
function configPayload() {
  const payload = JSON.parse(JSON.stringify(props.config))
  delete payload.uuidConfigured
  return payload
}
async function persist(payload:any) {
  const result = await api('config', 'PATCH', payload)
  emit('updated', result.config)
}
function save() {
  return act(async () => { await persist(configPayload()); notify('来源配置已保存') })
}
function add() {
  return act(async () => {
    const id = 'source-' + crypto.getRandomValues(new Uint32Array(1))[0].toString(16)
    const payload = configPayload()
    payload.sources.push({id, ...draft.value, enabled:true})
    payload.profiles.relay.sourceIds.push(id)
    await persist(payload)
    creating.value = false
    notify('已添加中转来源')
  })
}
function remove(id:string) {
  return act(async () => {
    const payload = configPayload()
    payload.sources = payload.sources.filter((source:any) => source.id !== id)
    for (const profile of Object.values(payload.profiles) as any[]) {
      profile.sourceIds = profile.sourceIds.filter((sourceId:string) => sourceId !== id)
    }
    await persist(payload)
    notify('来源已删除')
  })
}
function check() {
  return act(async () => {
    preview.value = await api('sources/preview', 'POST', {kind:draft.value.kind, content:draft.value.content, profileId:'relay'})
  })
}
function refreshSource(id:string) {
  return act(async () => {
    reportController?.abort()
    try {
      const result = await api(`sources/${encodeURIComponent(id)}/refresh`, 'POST')
      reports.value = {...reports.value, [id]: result.report}
      notify(`来源检查完成：${result.candidateCount} 个候选${result.warning ? '；' + result.warning : ''}`)
    } catch (error) {
      if (error instanceof APIError && error.details.report) reports.value = {...reports.value, [id]: error.details.report}
      throw error
    }
  })
}
function upload(event:Event) {
  const file = (event.target as HTMLInputElement).files?.[0]
  if (!file) return
  return act(async () => {
    if (file.size > 16 * 1024 * 1024) throw new Error('文件超过 16 MiB')
    draft.value.content = await file.text()
    draft.value.url = ''
  })
}
</script>

<template>
  <section class="section">
    <div class="section-title">
      <h2>已配置来源</h2>
      <div class="row tools">
        <button :disabled="busy" @click="save"><Save :size="17"/>保存</button>
        <button class="primary" :disabled="busy" @click="openEditor"><Plus :size="17"/>添加来源</button>
      </div>
    </div>
    <article v-for="source in config.sources" :key="source.id" class="source-row">
      <label class="check"><input v-model="source.enabled" type="checkbox" :disabled="busy"/>{{source.name}}</label>
      <span class="muted">{{source.kind}}</span>
      <p v-if="builtins.includes(source.id)" class="mono">{{source.url}}</p>
      <label v-else class="source-url">来源 URL<input v-model="source.url" type="url" :disabled="busy" placeholder="留空表示使用内置文本"/></label>
      <div v-if="isSaved(source) && reports[source.id]" class="source-report" aria-live="polite">
        <strong>{{sourceStates[reports[source.id].status] || reports[source.id].status}} · {{reports[source.id].candidateCount}} 个候选</strong>
        <SourceReports :reports="[reports[source.id]]"/>
      </div>
      <span class="row source-tools">
        <button class="icon-button" :title="`刷新 ${source.name}`" :disabled="busy || !isSaved(source)" @click="refreshSource(source.id)"><RefreshCw :size="17"/></button>
        <button v-if="!builtins.includes(source.id)" class="icon-button danger" title="删除来源" :disabled="busy" @click="remove(source.id)"><Trash2 :size="17"/></button>
      </span>
    </article>
  </section>
  <EditorDialog v-if="creating" title="添加中转来源" :busy="busy" @close="creating=false">
    <form @submit.prevent="add"><fieldset :disabled="busy">
      <div class="form-grid">
        <label>名称<input v-model="draft.name" required maxlength="128"/></label>
        <label>格式<select v-model="draft.kind"><option value="relay-json">中转 JSON</option><option value="text">IP 文本</option><option value="csv">CSV</option></select></label>
        <label class="wide">URL<input v-model="draft.url" type="url" placeholder="https://example.com/ips.json"/></label>
        <label class="wide">文本内容<textarea v-model="draft.content" rows="5" spellcheck="false"></textarea></label>
      </div>
      <div class="row source-actions">
        <label class="upload"><FileUp :size="17"/>选择文件<input type="file" accept=".json,.txt,.csv" @change="upload"/></label>
        <button type="button" :disabled="!draft.content" @click="check">解析预览</button>
      </div>
      <p v-if="preview" class="notice">匹配 {{preview.total}} 个端点，忽略 {{preview.preview.diagnostics.length}} 行</p>
      <div class="form-actions"><button class="primary"><Plus :size="18"/>添加来源</button></div>
    </fieldset></form>
  </EditorDialog>
</template>
