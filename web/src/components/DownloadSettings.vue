<script setup lang="ts">
import { ChevronDown, Download } from '@lucide/vue'
defineProps<{value:any,expanded?:boolean}>()
</script>
<template>
  <details class="config-fold" :open="expanded"><summary><Download :size="18"/><strong>下载测试</strong><small>{{value.enabled?'已启用':'已关闭'}}</small><ChevronDown class="chevron" :size="16"/></summary>
    <div class="fold-body">
      <label class="check"><input v-model="value.enabled" type="checkbox" role="switch"/>启用下载测试</label>
      <fieldset :disabled="!value.enabled" class="form-grid">
        <label class="wide">测速文件 URL<input v-model="value.url" type="url" placeholder="留空使用内置 Cloudflare 测速源"/></label>
        <label>内置文件大小<select v-model.number="value.builtinSizeMB" :disabled="!!value.url?.trim()"><option v-for="size in [1,5,10,20,50,100]" :key="size" :value="size">{{size}} MB</option></select></label>
        <label>最多测试端点<input v-model.number="value.maxCandidates" type="number" min="1" max="2000" step="1" required/></label>
        <label>下载并发数<input v-model.number="value.workers" type="number" min="1" max="32" step="1" required/></label>
        <label>每端点采样上限（ms）<input v-model.number="value.timeoutMs" type="number" min="100" max="10000" step="1" required/></label>
        <label>每端点正文上限（MiB）<input v-model.number="value.maxMiB" type="number" min="1" max="64" step="1" required/></label>
        <label>任务正文总预算（MiB）<input v-model.number="value.totalMiB" type="number" min="1" max="1024" step="1" required/></label>
        <label>下载阶段总时限（秒）<input v-model.number="value.totalTimeoutSeconds" type="number" min="1" max="300" step="1" required/></label>
        <label>最低吞吐量（MiB/s）<input v-model.number="value.minMiBps" type="number" min="0" max="10000" step="any" required/></label>
      </fieldset>
    </div>
  </details>
</template>
