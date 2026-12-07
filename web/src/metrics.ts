export const metrics: Record<string, string> = { tcpMeanMs: 'TCP 延迟', ttfbMeanMs: '首字节耗时', totalMeanMs: '请求总耗时' }
export function metricName(metric?: string) { return metric === 'inherit' ? '继承快照指标' : metrics[metric || ''] || '未知' }
