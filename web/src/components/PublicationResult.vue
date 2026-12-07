<script setup lang="ts">
import { jobState } from '../jobState'
defineProps<{job:any}>()
</script>
<template>
  <div v-if="job.resultsSaved || job.publishSubscriptions">
    <p v-if="job.resultsSaved">IP 已保存 · {{job.resultCount}} 条</p>
    <template v-if="job.publishSubscriptions">
      <p>订阅发布：{{jobState(job.publication?.state)}}</p>
      <ul v-if="job.publication?.items?.length">
        <li v-for="item in job.publication.items" :key="item.subscriptionId">{{item.name}} · {{jobState(item.state)}}<p v-if="item.error" class="log-error">{{item.error}}</p></li>
      </ul>
    </template>
  </div>
</template>
