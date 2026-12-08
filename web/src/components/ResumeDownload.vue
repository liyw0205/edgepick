<script setup lang="ts">
import { computed, ref } from 'vue'
import { RotateCcw } from '@lucide/vue'
import { api } from '../api'
import { notify, reportError } from '../feedback'
import { fillDownloadDefaults } from '../downloadSettings'
import EditorDialog from './EditorDialog.vue'
import DownloadSettings from './DownloadSettings.vue'

const props=defineProps<{job:any}>()
const emit=defineEmits<{updated:[config:any]}>()
const dialog=ref(false),busy=ref(false),loading=ref(false),publish=ref(false)
const download=ref<any>(),revision=ref(0)
const available=computed(()=>props.job.downloadResumeUntil && !props.job.resultsSaved && !['running','queued'].includes(props.job.state) && new Date(props.job.downloadResumeUntil).getTime()>Date.now())
async function open() {
  dialog.value=true;loading.value=true;download.value=undefined;publish.value=false
  try {
    const config=await api('config')
    revision.value=config.revision
    download.value=fillDownloadDefaults({...config.optimization.download,enabled:true})
  } catch(e) { reportError(e) } finally { loading.value=false }
}
async function resume() {
  busy.value=true
  try {
    const saved=await api('config','PATCH',{revision:revision.value,optimization:{download:download.value}})
    revision.value=saved.config.revision
    emit('updated',saved.config)
    await api('jobs','POST',{profileId:props.job.profileId,configRevision:revision.value,resumeDownloadJobId:props.job.id,publishSubscriptions:publish.value})
    dialog.value=false;notify('下载重试已启动')
  } catch(e) { reportError(e) } finally { busy.value=false }
}
</script>
<template>
  <button v-if="available" type="button" :disabled="busy||loading" @click="open"><RotateCcw :size="17"/>从下载阶段继续</button>
  <EditorDialog v-if="dialog" title="重试下载测速" :busy="busy" @close="dialog=false">
    <div v-if="loading" class="skeleton"></div>
    <form v-else-if="download" class="form-stack" @submit.prevent="resume">
      <dl class="details"><div><dt>原任务</dt><dd class="mono">{{job.id}}</dd></div><div><dt>候选与延迟参数</dt><dd>沿用原任务</dd></div><div><dt>预算与下载记录</dt><dd>本次重新计量</dd></div><div><dt>检查点有效期</dt><dd>{{new Date(job.downloadResumeUntil).toLocaleString()}}</dd></div></dl>
      <fieldset :disabled="busy"><DownloadSettings :value="download" expanded/><label class="check"><input v-model="publish" type="checkbox"/>测速成功后发布订阅</label></fieldset>
      <button class="primary" type="submit" :disabled="busy||!download.enabled"><RotateCcw :size="17"/>开始下载重试</button>
    </form>
    <button v-else type="button" @click="open"><RotateCcw :size="17"/>重新读取配置</button>
  </EditorDialog>
</template>
