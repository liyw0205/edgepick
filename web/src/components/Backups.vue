<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { Archive, Download, FileUp, RefreshCw, RotateCcw, Trash2, Upload } from '@lucide/vue'
import { api, download, upload } from '../api'
import { notify, reportError } from '../feedback'
import EditorDialog from './EditorDialog.vue'

type Backup = { id: string; name: string; createdAt: string; size: number; version: string; subscriptionCount: number; scheduleCount: number }
const props = defineProps<{ config: any }>()
const emit = defineEmits<{ restored: [] }>()
const items = ref<Backup[]>([])
const limit = ref(5), maxUploadBytes = ref(8 * 1024 * 1024)
const busy = ref(false), loaded = ref(false), uploadOpen = ref(false)
const file = ref<File | null>(null)
const pending = ref<{ kind: 'restore' | 'delete'; item: Backup; revision: number } | null>(null)
const full = computed(() => items.value.length >= limit.value)
const size = (bytes: number) => bytes < 1024 ? `${bytes} B` : bytes < 1024 * 1024 ? `${(bytes / 1024).toFixed(1)} KiB` : `${(bytes / 1024 / 1024).toFixed(1)} MiB`

async function act(fn: () => Promise<void>) {
  if (busy.value) return
  busy.value = true
  try { await fn() } catch (e) { reportError(e) } finally { busy.value = false }
}
async function load() {
  const result = await api('backups')
  items.value = result.items
  limit.value = result.limit
  maxUploadBytes.value = result.maxUploadBytes
  loaded.value = true
}
async function saveFile(item: Backup) {
  const blob = await download(`backups/${item.id}/download`)
  const url = URL.createObjectURL(blob)
  const anchor = document.createElement('a')
  anchor.href = url
  anchor.download = item.name
  document.body.append(anchor)
  anchor.click()
  anchor.remove()
  setTimeout(() => URL.revokeObjectURL(url), 60_000)
}
async function create() {
  await act(async () => {
    const item = await api<Backup>('backups', 'POST')
    await load()
    await saveFile(item)
    notify('备份已保存，压缩包下载已发起')
  })
}
function chooseFile(event: Event) { file.value = (event.target as HTMLInputElement).files?.[0] ?? null }
async function uploadFile(restore: boolean) {
  await act(async () => {
    if (!file.value) throw new Error('请选择备份压缩包')
    if (file.value.size > maxUploadBytes.value) throw new Error('备份压缩包超过 8 MiB 上限')
    if (!file.value.name.toLowerCase().endsWith('.zip')) throw new Error('请选择 ZIP 压缩包')
    const item = await upload<Backup>('backups/upload', file.value)
    uploadOpen.value = false
    file.value = null
    await load()
    if (restore) pending.value = { kind: 'restore', item, revision: props.config.revision }
    else notify('备份压缩包已上传')
  })
}
function confirmAction(kind: 'restore' | 'delete', item: Backup) { pending.value = { kind, item, revision: props.config.revision } }
async function confirm() {
  await act(async () => {
    const current = pending.value!
    if (current.kind === 'delete') {
      await api(`backups/${current.item.id}`, 'DELETE')
      pending.value = null
      await load()
      notify('备份已删除')
    } else {
      const result = await api(`backups/${current.item.id}/restore`, 'POST', { configRevision: current.revision })
      pending.value = null
      emit('restored')
      notify(result.restartRequired ? '配置已恢复。请重新生成订阅；监听地址需重启生效。' : '配置已恢复，请从已保存 IP 重新生成订阅。')
    }
  })
}
onMounted(() => act(load))
</script>

<template>
  <section class="section">
    <div class="section-title">
      <div class="backup-heading"><h2>配置备份</h2><span class="backup-capacity">{{ items.length }} / {{ limit }}</span></div>
      <div class="row backup-tools">
        <button class="icon-button" title="刷新备份列表" :disabled="busy" @click="act(load)"><RefreshCw :size="18"/></button>
        <button :disabled="busy || !loaded || full" @click="file=null;uploadOpen=true"><Upload :size="17"/>上传压缩包</button>
        <button class="primary" :disabled="busy || !loaded || full" @click="create"><Archive :size="17"/>创建并下载</button>
      </div>
    </div>
    <p v-if="full" class="notice">已保存 {{limit}} 个备份，请先删除旧备份。</p>
    <p v-if="!loaded" class="empty">{{busy?'正在加载备份':'备份列表加载失败'}}</p>
    <p v-else-if="!items.length" class="empty">暂无配置备份</p>
    <ul v-else class="backup-list" aria-label="备份列表">
      <li v-for="item in items" :key="item.id" class="backup-row">
        <div class="backup-info">
          <strong class="mono">{{item.name}}</strong>
          <small>{{new Date(item.createdAt).toLocaleString()}} · {{size(item.size)}} · {{item.version}}</small>
          <span>{{item.subscriptionCount}} 个订阅 · {{item.scheduleCount}} 个计划</span>
        </div>
        <div class="row backup-actions">
          <button class="icon-button" :title="`下载 ${item.name}`" :disabled="busy" @click="act(()=>saveFile(item))"><Download :size="18"/></button>
          <button :disabled="busy" @click="confirmAction('restore',item)"><RotateCcw :size="17"/>恢复</button>
          <button class="icon-button danger" :title="`删除 ${item.name}`" :disabled="busy" @click="confirmAction('delete',item)"><Trash2 :size="18"/></button>
        </div>
      </li>
    </ul>
  </section>
  <EditorDialog v-if="uploadOpen" title="上传配置备份" :busy="busy" @close="uploadOpen=false;file=null">
    <form @submit.prevent="uploadFile(false)"><fieldset :disabled="busy">
      <label>备份压缩包<input type="file" accept=".zip,application/zip,application/x-zip-compressed" required @change="chooseFile"/></label>
      <p v-if="file" class="muted">{{file.name}} · {{size(file.size)}}</p>
      <div class="form-actions row backup-tools">
        <button type="submit" :disabled="!file || busy"><Upload :size="17"/>仅上传</button>
        <button class="primary" type="button" :disabled="!file || busy" @click="uploadFile(true)"><FileUp :size="17"/>上传并恢复</button>
      </div>
    </fieldset></form>
  </EditorDialog>
  <EditorDialog v-if="pending" :title="pending.kind==='restore'?'恢复配置备份':'删除配置备份'" :busy="busy" @close="pending=null">
    <p class="mono">{{pending.item.name}}</p>
    <template v-if="pending.kind==='restore'">
      <p>主配置、订阅设置与定时计划将被替换。管理 Token、自启设置和已保存 IP 不变。</p>
      <p class="error">恢复后需重新生成订阅；备份中的订阅密钥将替换当前密钥。</p>
    </template>
    <p v-else>删除后无法撤销。</p>
    <div class="form-actions row">
      <button :disabled="busy" @click="pending=null">取消</button>
      <button :class="pending.kind==='restore'?'primary':'danger'" :disabled="busy" @click="confirm">
        <RotateCcw v-if="pending.kind==='restore'" :size="17"/><Trash2 v-else :size="17"/>
        {{busy?'正在处理':pending.kind==='restore'?'确认恢复':'确认删除'}}
      </button>
    </div>
  </EditorDialog>
</template>
