<script setup lang="ts">
import { computed } from 'vue'
import { Check, CircleAlert, Dot } from '@lucide/vue'

const props=defineProps<{job?:any}>()
const stages=[
  {id:'sources',label:'来源',match:['fetch']},
  {id:'probe',label:'探测',match:['probe']},
  {id:'filter',label:'筛选',match:['download','complete']},
  {id:'publish',label:'发布',match:['publish','subscriptions']},
]
const activeIndex=computed(()=>{
  const stage=props.job?.stage||''
  if(stage==='done')return stages.length
  return Math.max(0,stages.findIndex(item=>item.match.includes(stage)))
})
const stageItems=computed(()=>stages.map((item,index)=>{
  const state=props.job
  let status:'idle'|'done'|'active'|'failed'='idle'
  if(state){
    if(state.state==='succeeded')status='done'
    else if(['failed','partial','cancelled'].includes(state.state)&&index===Math.min(activeIndex.value,stages.length-1))status='failed'
    else if(index<activeIndex.value)status='done'
    else if(index===activeIndex.value)status='active'
  }
  return {...item,status}
}))
const summary=computed(()=>{
  if(!props.job)return '等待开始'
  if(props.job.state==='running')return props.job.stage==='download'?'正在完成测速与筛选':props.job.stage==='subscriptions'?'正在生成订阅':'优化任务进行中'
  if(props.job.state==='succeeded')return '本次流程已完成'
  if(props.job.state==='cancelled')return '任务已取消'
  if(props.job.state==='partial')return '部分完成'
  if(props.job.state==='failed')return '流程中断'
  return '等待开始'
})
</script>

<template>
  <section class="workflow-route" aria-label="优化流程阶段">
    <div class="workflow-route__heading">
      <span class="workflow-route__title">流程进度</span>
      <span class="workflow-route__summary" :class="{'is-error':job&&['failed','partial','cancelled'].includes(job.state)}">{{summary}}</span>
    </div>
    <ol class="workflow-route__stops">
      <li v-for="(stage,index) in stageItems" :key="stage.id" :class="['workflow-stop',`is-${stage.status}`,{'is-last':index===stageItems.length-1}]">
        <span class="workflow-stop__mark" aria-hidden="true">
          <Check v-if="stage.status==='done'" :size="14" stroke-width="2.5"/>
          <CircleAlert v-else-if="stage.status==='failed'" :size="14"/>
          <Dot v-else-if="stage.status==='active'" :size="18"/>
          <span v-else>{{index+1}}</span>
        </span>
        <span class="workflow-stop__label">{{stage.label}}</span>
      </li>
    </ol>
  </section>
</template>
