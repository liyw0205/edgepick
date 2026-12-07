<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { HardDrive, RefreshCw, Trash2 } from '@lucide/vue'
import { api } from '../api'
import { notify, reportError } from '../feedback'
import EditorDialog from './EditorDialog.vue'
import RetentionPolicy from './RetentionPolicy.vue'

type HistoryItem = { id: string; kind: 'result' | 'subscription' | 'update'; label: string; profileId?: string; createdAt: string; bytes: number }
const items = ref<HistoryItem[]>([])
const selected = ref<string[]>([])
const filter = ref('all')
const busy = ref(false), loaded = ref(false), confirmOpen = ref(false)
const scanError = ref('')
const visible = computed(() => items.value.filter(item => filter.value === 'all' || item.kind === filter.value))
const selectedItems = computed(() => items.value.filter(item => selected.value.includes(item.id)))
const selectedBytes = computed(() => selectedItems.value.reduce((total, item) => total + item.bytes, 0))
const allVisibleSelected = computed(() => visible.value.length > 0 && visible.value.every(item => selected.value.includes(item.id)))
const size = (bytes: number) => bytes < 1024 ? `${bytes} B` : bytes < 1024 * 1024 ? `${(bytes / 1024).toFixed(1)} KiB` : `${(bytes / 1024 / 1024).toFixed(2)} MiB`
const kinds: Record<string, string> = { result: '优选快照', subscription: '订阅发布', update: '更新临时文件' }

async function act(fn: () => Promise<void>) {
  if (busy.value) return
  busy.value = true
  try { await fn() } catch (error) { reportError(error) } finally { busy.value = false }
}
async function load() {
  scanError.value = ''
  try {
    const result = await api<{ items: HistoryItem[] }>('storage/history')
    items.value = result.items
    selected.value = selected.value.filter(id => items.value.some(item => item.id === id))
  } catch (error) {
    items.value = []
    selected.value = []
    scanError.value = error instanceof Error ? error.message : String(error)
    throw error
  } finally {
    loaded.value = true
  }
}
function toggleAll() {
  const ids = visible.value.map(item => item.id)
  selected.value = allVisibleSelected.value ? selected.value.filter(id => !ids.includes(id)) : [...new Set([...selected.value, ...ids])]
}
async function removeSelected() {
  await act(async () => {
    let removed = 0
    const reclaimed = selectedBytes.value
    try {
      for (const item of selectedItems.value) {
        await api(`storage/history/${encodeURIComponent(item.id)}`, 'DELETE')
        removed++
      }
    } catch (error) {
      confirmOpen.value = false
      selected.value = []
      await load()
      throw new Error(`${removed ? `已删除 ${removed} 项；` : ''}${error instanceof Error ? error.message : String(error)}`)
    }
    confirmOpen.value = false
    selected.value = []
    await load()
    notify(`已清理 ${removed} 项历史数据，共 ${size(reclaimed)}`)
  })
}
onMounted(() => act(load))
</script>

<template>
  <RetentionPolicy @cleaned="act(load)"/>
  <section class="section storage-section">
    <div class="section-title">
      <div><h2>历史数据</h2><small class="muted">{{items.length}} 项 · {{size(items.reduce((total,item)=>total+item.bytes,0))}}</small></div>
      <div class="row storage-tools">
        <label class="storage-filter">类别<select v-model="filter"><option value="all">全部</option><option value="result">优选快照</option><option value="subscription">订阅发布</option><option value="update">更新临时文件</option></select></label>
        <button class="icon-button" title="重新扫描" :disabled="busy" @click="act(load)"><RefreshCw :size="18"/></button>
        <button class="danger" :disabled="busy || !selected.length" @click="confirmOpen=true"><Trash2 :size="17"/>删除所选 {{selected.length||''}}</button>
      </div>
    </div>
    <p class="notice storage-note"><HardDrive :size="17"/>当前官方/中转结果、当前订阅发布、正在运行的任务或更新，以及配置备份会保留。</p>
    <p v-if="scanError" class="error" role="alert">{{scanError}}</p>
    <div v-if="visible.length" class="storage-list-head">
      <label class="check"><input type="checkbox" :checked="allVisibleSelected" @change="toggleAll"/>选择当前列表</label>
      <span class="muted">{{selected.length}} 项已选</span>
    </div>
    <p v-if="!loaded" class="empty">正在扫描历史数据</p>
    <p v-else-if="scanError" class="empty">历史数据未能完整扫描</p>
    <p v-else-if="!items.length" class="empty">没有可清理的历史数据</p>
    <p v-else-if="!visible.length" class="empty">此类别没有可清理项目</p>
    <ul v-else class="storage-list" aria-label="可清理的历史数据">
      <li v-for="item in visible" :key="item.id" class="storage-row">
        <label class="check storage-select"><input v-model="selected" type="checkbox" :value="item.id" :aria-label="`选择 ${item.label}`"/></label>
        <div class="storage-info"><strong>{{item.label}}</strong><small>{{kinds[item.kind]}} · {{new Date(item.createdAt).toLocaleString()}} · {{size(item.bytes)}}</small></div>
      </li>
    </ul>
  </section>
  <EditorDialog v-if="confirmOpen" title="删除历史数据" :busy="busy" @close="confirmOpen=false">
    <p>将删除 {{selectedItems.length}} 项，共 {{size(selectedBytes)}}。此操作无法撤销。</p>
    <ul class="storage-confirm-list"><li v-for="item in selectedItems" :key="item.id">{{item.label}} · {{size(item.bytes)}}</li></ul>
    <p class="muted">删除前后端会重新核对项目；已成为当前数据的项目会拒绝删除。</p>
    <div class="form-actions row">
      <button :disabled="busy" @click="confirmOpen=false">取消</button>
      <button class="danger" :disabled="busy || !selectedItems.length" @click="removeSelected"><Trash2 :size="17"/>确认删除</button>
    </div>
  </EditorDialog>
</template>
