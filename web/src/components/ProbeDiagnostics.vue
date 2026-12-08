<script setup lang="ts">
import { failureName } from '../diagnostics'
import ReportDialog from './ReportDialog.vue'
defineProps<{ diagnostics?: any; counts?: any }>()
</script>
<template>
  <ReportDialog v-if="diagnostics || counts" title="探测统计">
    <dl class="details" v-if="counts">
      <div><dt>来源成功 / 失败 / 缓存</dt><dd>{{counts.sourcesSucceeded}} / {{counts.sourcesFailed}} / {{counts.sourcesCached}}</dd></div>
      <div><dt>解析 / 实际探测候选</dt><dd>{{counts.parsedCandidates}} / {{counts.candidates}}</dd></div>
      <div><dt>端点通过 / 失败 / 取消</dt><dd>{{counts.probePassed}} / {{counts.probeFailed}} / {{counts.probeCancelled}}</dd></div>
      <div v-if="counts.qualityFiltered"><dt>地区与延迟过滤</dt><dd>{{counts.qualityFiltered}}</dd></div>
      <div><dt>全部过滤 / 保留</dt><dd>{{counts.filtered}} / {{counts.retained}}</dd></div>
    </dl>
    <template v-if="diagnostics">
      <p>请求样本：{{diagnostics.attempts}} 次</p>
      <ul><li v-for="(count, category) in diagnostics.failures" :key="category">{{failureName(String(category))}}：{{count}} 次</li></ul>
      <dl class="details"><div v-for="(source, id) in diagnostics.sources" :key="id"><dt>{{id}}</dt><dd>端点通过 {{source.passed}} · 失败 {{source.failed}} · 取消 {{source.cancelled}} · 请求 {{source.attempts}} 次<span v-for="(count, category) in source.failures" :key="category"> · {{failureName(String(category))}} {{count}} 次</span></dd></div></dl>
      <ul v-if="diagnostics.examples?.length" aria-label="失败端点示例"><li v-for="(sample, index) in diagnostics.examples" :key="index"><span class="mono">{{sample.endpoint}}</span> · {{failureName(sample.category)}}</li></ul>
    </template>
  </ReportDialog>
</template>
