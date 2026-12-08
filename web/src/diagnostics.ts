export const failureNames: Record<string, string> = {
  connect: '连接失败', connect_timeout: '连接超时', tls: 'TLS 或证书错误', tls_timeout: 'TLS 超时',
  request_timeout: '请求超时', http_status: 'HTTP 状态异常', trace_response: 'Trace 响应异常',
  trace_parse: 'Trace 内容无效', ws: 'WebSocket 升级失败', cancelled: '已取消', unknown: '其他错误',
  network: '网络错误', request: '请求无效', source_response: '来源响应无效', source_parse: '来源解析失败',
  storage: '保存失败', cache_expired: '缓存已过期', cache_invalid: '缓存无效', no_match: '没有匹配的候选',
  html_response: '返回网页而非测速文件',
  rate_limited:'上游限流',compressed_response:'响应启用了压缩',response_body:'正文读取失败',empty_response:'响应正文为空',below_minimum:'吞吐量低于门槛',
}
export function failureName(value: string) { return failureNames[value] || value }
export const sourceStates: Record<string, string> = {
  fetched: '已抓取', not_modified: '上游内容未变', local_content: '本地内容', cache_fallback: '使用缓存',
  cache_invalid_response: '响应无效，使用缓存', no_matching_candidates: '没有匹配的候选',
  invalid_response: '响应无效', invalid_cache: '缓存无效', cache_write_failed: '缓存保存失败', report_write_failed: '检查记录保存失败', failed: '检查失败', cancelled: '已取消',
}
export const sourceTime = (value?: string) => value ? new Date(value).toLocaleString() : '未记录'
export function sourceAge(value?: number) {
  if (value == null) return '未记录'
  if (value < 60) return `${value} 秒`
  if (value < 3600) return `${Math.floor(value / 60)} 分钟`
  return `${Math.floor(value / 3600)} 小时`
}
