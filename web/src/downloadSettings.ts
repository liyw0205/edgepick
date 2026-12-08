export const downloadDefaults = { enabled:false, url:'', builtinSizeMB:10, maxCandidates:20, workers:1, timeoutMs:3000, maxMiB:16, totalMiB:256, totalTimeoutSeconds:60, minMiBps:0 }
export function fillDownloadDefaults(value:any) {
  for(const [key,fallback] of Object.entries(downloadDefaults)) {
    if(value[key]==null || (typeof fallback==='number' && value[key]===0)) value[key]=fallback
  }
  return value
}
