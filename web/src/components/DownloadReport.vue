<script setup lang="ts">
import { failureName } from '../diagnostics'
import ReportDialog from './ReportDialog.vue'
defineProps<{report?:any}>()
const states:Record<string,string>={running:'进行中',passed:'通过',failed:'失败',not_tested:'未测试',cancelled:'已取消',budget_exhausted:'预算耗尽'}
const stops:Record<string,string>={source_unavailable:'测速源预检失败',no_endpoint_passed:'无端点通过下载测试',rate_limited:'上游限流',byte_budget:'任务流量上限',time_budget:'任务时间上限',candidate_limit:'候选数量上限',cancelled:'已取消',complete:'响应结束',byte_limit:'端点流量上限',time_limit:'端点采样时间'}
</script>
<template>
  <p v-if="report?.stage&&report.stage!=='done'" role="status" class="muted">{{report.stage==='preflight'?'下载源检查':'下载测速'}} · 已完成 {{report.items?.length||0}} / {{report.selected}} · {{(report.bytes/1048576).toFixed(3)}} MiB · {{(report.elapsedMs/1000).toFixed(1)}} s<span v-if="report.active?.length"> · 当前 {{report.active.join('，')}}</span></p>
  <ReportDialog v-if="report" title="下载测试记录">
    <p v-if="report.builtin" class="muted">内置 Cloudflare · {{report.fileSizeMB}} MB</p>
    <dl class="details"><div><dt>测速源直连预检</dt><dd>{{states[report.preflight.state]||report.preflight.state}}<span v-if="report.preflight.category"> · {{failureName(report.preflight.category)}}</span><span v-if="report.preflight.httpStatus"> · HTTP {{report.preflight.httpStatus}}</span><span v-if="report.preflight.state==='failed'&&report.items?.length"> · 已继续按候选地址测试</span></dd></div><div><dt>通过 / 失败 / 取消</dt><dd>{{report.passed}} / {{report.failed}} / {{report.cancelled}}</dd></div><div><dt>未完成 / 全部候选</dt><dd>{{report.notTested}} / {{report.eligible}}</dd></div><div><dt>正文读取 / 阶段耗时</dt><dd>{{(report.bytes/1048576).toFixed(3)}} MiB / {{(report.elapsedMs/1000).toFixed(2)}} s</dd></div><div v-if="report.stopReason"><dt>停止原因</dt><dd>{{stops[report.stopReason]||report.stopReason}}</dd></div></dl>
    <div v-if="report.items?.length" class="table-scroll"><table><thead><tr><th>端点</th><th>状态</th><th>下载吞吐</th><th>实收正文</th><th>采样时间</th><th>原因</th></tr></thead><tbody><tr v-for="item in report.items" :key="item.endpoint"><td class="mono ip-cell">{{item.endpoint}}</td><td>{{states[item.state]||item.state}}</td><td>{{item.state==='passed'?item.mibps.toFixed(3)+' MiB/s':'未合格'}}</td><td>{{item.bytes}} B</td><td>{{item.elapsedMs.toFixed(1)}} ms</td><td>{{item.category?failureName(item.category):stops[item.stopReason]||''}}<span v-if="item.httpStatus"> · HTTP {{item.httpStatus}}</span><span v-if="item.fallbackHttpStatus"> · 原文件 HTTP {{item.fallbackHttpStatus}}，回退 {{item.fileSizeMB}} MB</span></td></tr></tbody></table></div>
  </ReportDialog>
</template>
