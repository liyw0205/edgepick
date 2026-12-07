<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { Eye, Save, Trash2 } from '@lucide/vue'
import { api } from '../api'
import { notify, reportError } from '../feedback'
import EditorDialog from './EditorDialog.vue'

const emit = defineEmits<{ cleaned: [] }>()
const policy = reactive({ enabled: false, keepRuns: 10, keepPublications: 10, minAgeDays: 30, updateAgeDays: 7, sourceAgeDays: 30 })
const revision = ref(0), busy = ref(false), confirmation = ref(false), preview = ref<any>(), last = ref<any>(), dirty = ref(false)
async function act(fn: () => Promise<void>) { if (busy.value) return; busy.value = true; try { await fn() } catch(e) { reportError(e) } finally { busy.value = false } }
async function scan() { const value = await api('storage/retention'); preview.value = value.preview; last.value = value.lastRun }
async function load() { const config = await api('config'); revision.value = config.revision; for (const key of Object.keys(policy) as (keyof typeof policy)[]) { const value = config.retention?.[key]; if (key === 'enabled') policy.enabled = !!value; else if (value) policy[key] = value } await scan() }
async function save() { await act(async () => { const result = await api('config', 'PATCH', { revision: revision.value, retention: { ...policy } }); revision.value = result.config.revision; dirty.value = false; await scan(); notify('自动保留策略已保存') }) }
async function clean() { await act(async () => { const result = await api('storage/retention', 'POST', { configRevision: revision.value, token: preview.value.token }); last.value = result; confirmation.value = false; await scan(); emit('cleaned'); notify(`已清理 ${result.removed} 项`) }) }
onMounted(() => act(load))
</script>

<template>
  <section class="section" aria-labelledby="retention-title">
    <div class="section-title"><h2 id="retention-title">自动保留</h2><label class="switch-label"><input v-model="policy.enabled" type="checkbox" role="switch" @change="dirty=true"/>启用自动清理</label></div>
    <div class="form-grid" @input="dirty=true; preview=undefined">
      <label>每个配置保留历史快照<input v-model.number="policy.keepRuns" type="number" min="1" max="10000"/></label>
      <label>每个订阅保留历史发布<input v-model.number="policy.keepPublications" type="number" min="1" max="10000"/></label>
      <label>超额历史最小年龄（天）<input v-model.number="policy.minAgeDays" type="number" min="1" max="3650"/></label>
      <label>更新临时文件最小年龄（天）<input v-model.number="policy.updateAgeDays" type="number" min="1" max="3650"/></label>
      <label>旧来源文件最小年龄（天）<input v-model.number="policy.sourceAgeDays" type="number" min="1" max="3650"/></label>
    </div>
    <p v-if="last?.checkedAt && !last.checkedAt.startsWith('0001')" class="muted">上次清理 {{new Date(last.checkedAt).toLocaleString()}} · {{last.removed}} 项 · {{(last.bytes/1048576).toFixed(2)}} MiB</p>
    <p v-if="last?.error" class="error">{{last.error}}</p>
    <div class="form-actions row listener-actions">
      <button type="button" :disabled="busy || dirty" @click="act(scan)"><Eye :size="18"/>预览清理</button>
      <button type="button" :disabled="busy || !revision" @click="save"><Save :size="18"/>保存保留策略</button>
    </div>
    <div v-if="preview && !dirty">
      <p>{{preview.items.length}} 项可清理 · {{(preview.bytes/1048576).toFixed(2)}} MiB</p>
      <ul class="storage-confirm-list"><li v-for="item in preview.items" :key="item.id">{{item.kind==='source_cache'?'旧来源缓存':item.kind==='source_report'?'旧来源报告':item.label}} · {{new Date(item.createdAt).toLocaleString()}}</li></ul>
      <button class="danger" type="button" :disabled="busy || !preview.items.length" @click="confirmation=true"><Trash2 :size="18"/>清理预览项目</button>
    </div>
  </section>
  <EditorDialog v-if="confirmation" title="执行保留策略" :busy="busy" @close="confirmation=false">
    <p>将删除 {{preview.items.length}} 项历史数据，共 {{(preview.bytes/1048576).toFixed(2)}} MiB。此操作无法撤销。</p>
    <div class="form-actions row"><button type="button" :disabled="busy" @click="confirmation=false">取消</button><button class="danger" type="button" :disabled="busy" @click="clean"><Trash2 :size="18"/>确认清理</button></div>
  </EditorDialog>
</template>
