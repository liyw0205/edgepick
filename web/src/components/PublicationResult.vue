<script setup lang="ts">
import { jobState } from '../jobState'
import SourceReports from './SourceReports.vue'
import ProbeDiagnostics from './ProbeDiagnostics.vue'
import DownloadReport from './DownloadReport.vue'
import ResumeDownload from './ResumeDownload.vue'
defineProps<{job:any}>()
const emit=defineEmits<{updated:[config:any]}>()
</script>
<template>
  <div v-if="job.resultsSaved || job.publishSubscriptions">
    <p v-if="job.resultsSaved">IP 已保存 · {{job.resultCount}} 条</p>
    <template v-if="job.publishSubscriptions">
      <p>订阅发布：{{jobState(job.publication?.state)}}</p>
      <ul v-if="job.publication?.items?.length">
        <li v-for="item in job.publication.items" :key="item.subscriptionId">{{item.name}} · {{jobState(item.state)}}<p v-if="item.error" class="log-error">{{item.error}}</p><template v-if="item.report"><p>候选 {{item.report.candidates}} · 筛除 {{item.report.filtered}} · WS 通过 {{item.report.wsPassed}} / {{item.report.wsAttempted}}<template v-if="item.report.wsCached"> · 缓存命中 {{item.report.wsCached}}</template> · 节点 {{item.report.nodes}}</p><ProbeDiagnostics :diagnostics="item.report.diagnostics"/></template></li>
      </ul>
    </template>
  </div>
  <SourceReports :reports="job.sourceReports"/>
  <ProbeDiagnostics :diagnostics="job.progress?.diagnostics" :counts="job.counts"/>
  <DownloadReport :report="job.download"/>
  <p v-if="job.resumedFromJobId" class="muted">下载续测 · {{job.resumedFromJobId}}</p>
  <ResumeDownload :job="job" @updated="emit('updated',$event)"/>
</template>
