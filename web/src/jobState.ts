export const jobStates: Record<string, string> = {
  queued: '等待中', running: '执行中', succeeded: '已完成', partial: '部分完成',
  failed: '失败', cancelled: '已取消', interrupted: '已中断', expired: '记录已过期',
  pending: '等待发布', not_run: '未执行', skipped: '忙碌跳过', unknown: '结果未知',
}
export function jobState(state?: string) { return jobStates[state || 'unknown'] || state }
export function scheduleState(item: any) {
  if (item.lastExecution) return jobState(item.lastExecution.state)
  if (item.lastJob) return jobState('expired')
  if (item.lastTrigger === 'skipped' || item.lastError?.startsWith('skipped:')) return jobState('skipped')
  if (item.lastError) return '触发失败'
  return item.lastAt ? jobState('unknown') : '尚未执行'
}
