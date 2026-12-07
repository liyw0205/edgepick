export type UpdateState = {
  id?: string; phase?: string; version?: string; previousVersion?: string; error?: string
  recoveryPending?: boolean; downloadedBytes?: number; totalBytes?: number
  startedAt?: string; changedAt?: string; finishedAt?: string
}
export const phases: Record<string, string> = { downloading:'下载中', verifying:'校验中', restarting:'正在替换并重启服务', rollback:'正在恢复旧版本', succeeded:'更新成功', failed:'更新失败', rolled_back:'已恢复旧版本', interrupted:'更新中断' }
export function updateActive(state: UpdateState) { return !!state.recoveryPending || ['downloading','verifying','restarting','rollback'].includes(state.phase || '') }
export function date(value?: string) { return value && !value.startsWith('0001-') ? new Date(value).toLocaleString() : '未知时间' }
