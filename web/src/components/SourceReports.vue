<script setup lang="ts">
import { failureName, sourceStates, sourceTime, sourceAge } from '../diagnostics'
import ReportDialog from './ReportDialog.vue'
defineProps<{ reports?: any[] }>()
</script>
<template>
  <ReportDialog v-if="reports?.length" title="来源检查记录">
    <dl v-for="report in reports" :key="report.sourceId" class="details">
      <div><dt>来源</dt><dd>{{report.sourceName || report.sourceId}}</dd></div>
      <div><dt>检查状态</dt><dd>{{sourceStates[report.status] || report.status}} · {{report.family?.toUpperCase()}} · {{report.cacheUsed ? '使用缓存' : '未使用缓存'}}</dd></div>
      <div><dt>候选 / 无效条目</dt><dd>{{report.candidateCount}} / {{report.invalidEntryCount}}</dd></div>
      <div><dt>检查时间</dt><dd>{{sourceTime(report.checkedAt)}}</dd></div>
      <div><dt>内容抓取时间</dt><dd>{{sourceTime(report.fetchedAt)}}</dd></div>
      <div><dt>内容验证时间</dt><dd>{{sourceTime(report.validatedAt)}}</dd></div>
      <div><dt>检查时缓存年龄</dt><dd>{{sourceAge(report.cacheAgeSeconds)}}</dd></div>
      <div><dt>上游声明时间</dt><dd>{{sourceTime(report.declaredAt)}}</dd></div>
      <div v-if="report.failureCategory"><dt>检查问题</dt><dd class="danger">{{failureName(report.failureCategory)}}<span v-if="report.message"> · {{report.message}}</span></dd></div>
    </dl>
  </ReportDialog>
</template>
