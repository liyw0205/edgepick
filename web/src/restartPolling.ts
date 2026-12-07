// Adapted from CFPanel (MIT); see licenses/CFPanel-MIT.txt.
export function pollRestart(options: {
  probe: (signal: AbortSignal) => Promise<{ state: 'waiting' | 'ready' | 'failed'; message?: string }>
  onReady: () => void; onTimeout: () => void; onFailed: (message: string) => void
}) {
  let stopped = false
  let retry: ReturnType<typeof setTimeout> | undefined, attempt: ReturnType<typeof setTimeout> | undefined
  let controller: AbortController | undefined
  const expiry = setTimeout(() => { stop(); options.onTimeout() }, 10000)
  function stop() { stopped = true; clearTimeout(expiry); clearTimeout(retry); clearTimeout(attempt); controller?.abort() }
  async function probe() {
    const abort = new AbortController(); controller = abort
    attempt = setTimeout(() => abort.abort(), 1500)
    try {
      const result = await options.probe(abort.signal)
      if (stopped) return
      if (!abort.signal.aborted && result.state === 'ready') { stop(); options.onReady(); return }
      if (!abort.signal.aborted && result.state === 'failed') { stop(); options.onFailed(result.message || '更新未完成'); return }
    } catch { /* Connections may fail while the service restarts. */ }
    finally { clearTimeout(attempt) }
    if (!stopped) retry = setTimeout(probe, 500)
  }
  void probe()
  return stop
}
