import { expect, test } from '@playwright/test'
import { spawn, type ChildProcess } from 'node:child_process'
import { createInterface } from 'node:readline'
import { fileURLToPath } from 'node:url'
import { mkdtemp, rm } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { join } from 'node:path'

const initialConfig = () => ({
  revision:7, server:{bind:'127.0.0.1',port:19199}, edgetunnel:{},
  optimization:{activeProfile:'official',workers:64,samples:3,topN:100,perRegionLimit:10,connectTimeoutMs:2000,probeTimeoutMs:5000,sortMetric:'tcpMeanMs',download:{enabled:true,url:'',builtinSizeMB:10,maxCandidates:20,workers:1,timeoutMs:3000,maxMiB:16,totalMiB:256,totalTimeoutSeconds:60,minMiBps:0}},
  profiles:{official:{family:'ipv4',httpPorts:[],httpsPorts:[443,8443]},relay:{family:'ipv4',httpPorts:[],httpsPorts:[443]}},
})

for(const width of [320,390,1440]) {
  test(`download resume controls and live progress at ${width}px`,async({page},testInfo)=>{
    await page.setViewportSize({width,height:800})
    let config=initialConfig(),posted:any,conflict=true
    const job:any={id:'20261208T010203-123456abcdef',profileId:'official',state:'failed',stage:'done',startedAt:'2026-12-08T01:02:03Z',progress:{done:8192,total:8192,passed:20,failed:8172},warnings:['Cloudflare IPv4: source unavailable; using validated cache'],downloadResumeUntil:new Date(Date.now()+3600000).toISOString(),download:{stage:'done',builtin:true,fileSizeMB:10,eligible:20,selected:20,passed:0,failed:20,cancelled:0,notTested:0,bytes:0,elapsedMs:3000,stopReason:'no_endpoint_passed',preflight:{state:'passed'},items:[{endpoint:'https://192.0.2.1:443',state:'failed',category:'http_status',httpStatus:503,bytes:0,elapsedMs:10,mibps:0}]}}
    await page.route('**/api/**',route=>{
      const path=new URL(route.request().url()).pathname.slice(5),method=route.request().method()
      const json=(body:unknown,status=200)=>route.fulfill({status,json:body})
      if(path==='auth/state')return json({setupRequired:false})
      if(path==='auth/session')return json({csrf:'fixture'})
      if(path==='status')return json({instanceId:'fixture',version:'test',port:19199})
      if(path==='config'){
        if(method==='PATCH'){const body=route.request().postDataJSON();config={...config,revision:config.revision+1,optimization:{...config.optimization,download:body.optimization.download}};return json({config})}
        return json(config)
      }
      if(path==='jobs'){
        if(method==='POST') {posted=route.request().postDataJSON();return conflict?json({error:{message:'another optimization is running'}},409):json({id:'new-download'},202)}
        return json({items:[job]})
      }
      if(path==='events')return route.fulfill({contentType:'text/event-stream',body:': fixture\n\n'})
      return json({items:[]})
    })
    await page.goto('/optimize')
    await page.getByRole('button',{name:'从下载阶段继续'}).click()
    const dialog=page.getByRole('dialog',{name:'重试下载测速',exact:true})
    await expect(dialog).toContainText('沿用原任务')
    await expect(dialog.getByLabel('内置文件大小')).toHaveValue('10')
    expect(await dialog.getByLabel('内置文件大小').locator('option').allTextContents()).toEqual(['1 MB','5 MB','10 MB','20 MB','50 MB','100 MB'])
    await dialog.getByLabel('内置文件大小').selectOption('5')
    await dialog.getByLabel('最多测试端点').fill('8')
    await dialog.getByRole('button',{name:'开始下载重试'}).click()
    await expect(dialog.getByRole('alert')).toContainText('another optimization')
    expect(posted).toMatchObject({profileId:'official',configRevision:8,resumeDownloadJobId:job.id,publishSubscriptions:false})
    expect(posted.retest).toBeUndefined()
    expect(config.optimization.download).toMatchObject({url:'',builtinSizeMB:5,maxCandidates:8})
    expect(await dialog.evaluate(el=>el.scrollWidth>el.clientWidth)).toBe(false)
    await page.screenshot({path:testInfo.outputPath(`resume-${width}.png`),fullPage:true})
    conflict=false
    await dialog.getByRole('button',{name:'开始下载重试'}).click()
    await expect(dialog).toHaveCount(0)
    expect(posted.configRevision).toBe(9)
    job.state='running';job.stage='download'
    job.download={...job.download,stage:'candidates',selected:8,failed:0,items:[],bytes:32768,elapsedMs:1250,active:['https://[2001:db8:1234:5678:abcd:ef12:3456:789a]:8443']}
    await page.getByTitle('刷新',{exact:true}).click()
    const progress=page.getByRole('progressbar',{name:'下载测速进度'})
    await expect(progress).toHaveAttribute('value','0')
    await expect(progress).toHaveAttribute('max','8')
    await expect(page.getByRole('status').filter({hasText:'下载测速'})).toContainText('0 / 8')
    await expect(page.getByRole('button',{name:'从下载阶段继续'})).toHaveCount(0)
    expect(await page.evaluate(()=>document.documentElement.scrollWidth>document.documentElement.clientWidth)).toBe(false)
    await page.screenshot({path:testInfo.outputPath(`download-live-${width}.png`),fullPage:true})
  })
}

test('real backend: failed download survives process restart and resumes without probing',async({page},testInfo)=>{
  test.setTimeout(60000)
  await page.setViewportSize({width:390,height:844})
  const dir=await mkdtemp(join(tmpdir(),'edgepick-download-resume-'))
  let child:ChildProcess|undefined
  const start=()=>new Promise<string>((resolve,reject)=>{
    child=spawn(fileURLToPath(new URL('../../build/e2e-server',import.meta.url)),['--data-dir',dir])
    let errors=''
    child.stderr!.on('data',data=>errors+=data.toString())
    const timer=setTimeout(()=>reject(new Error(`fixture timeout: ${errors}`)),15000)
    child.once('exit',code=>{clearTimeout(timer);reject(new Error(`fixture exited ${code}: ${errors}`))})
    createInterface({input:child.stdout!}).once('line',line=>{clearTimeout(timer);resolve(JSON.parse(line).url)})
  })
  const stop=async(signal:NodeJS.Signals)=>{
    const current=child;child=undefined
    if(current&&current.exitCode==null)await new Promise<void>(resolve=>{current.once('exit',()=>resolve());current.kill(signal)})
  }
  try {
    let url=await start()
    await page.goto(url+'/optimize')
    await page.getByLabel('Token',{exact:true}).fill('fixture8')
    await page.getByLabel('确认 Token').fill('fixture8')
    await page.getByRole('button',{name:'保存并进入'}).click()
    await expect(page.locator('.page-heading h1')).toHaveText('优选任务')
    let csrf=(await(await page.request.get(url+'/api/auth/session')).json()).csrf
    const config=await(await page.request.get(url+'/api/config')).json()
    const patch=await page.request.patch(url+'/api/config',{headers:{'X-CSRF-Token':csrf},data:{revision:config.revision,optimization:{download:{enabled:true,url:'https://example.com/__down?mode=slow&token=fixture-secret',timeoutMs:10000,totalTimeoutSeconds:30,maxCandidates:1}}}})
    expect(patch.status(),await patch.text()).toBe(200)
    const saved=await patch.json()
    const started=await(await page.request.post(url+'/api/jobs',{headers:{'X-CSRF-Token':csrf},data:{profileId:'official',configRevision:saved.config.revision}})).json()
    await expect.poll(async()=>{const jobs=await(await page.request.get(url+'/api/jobs')).json();return jobs.items[0].stage}).toBe('download')
    await expect.poll(async()=>{const counters=await(await page.request.get(url+'/__fixture/counters')).json();return counters.downloads}).toBeGreaterThan(1)
    await stop('SIGKILL')
    url=await start()
    await page.goto(url+'/optimize')
    await expect.poll(async()=>await page.getByRole('button',{name:'登录',exact:true}).isVisible() || await page.locator('.page-heading h1').isVisible()).toBe(true)
    if(await page.getByRole('button',{name:'登录',exact:true}).isVisible()) {
      await page.getByLabel('Token',{exact:true}).fill('fixture8')
      await page.getByRole('button',{name:'登录',exact:true}).click()
    }
    await expect(page.locator('.page-heading h1')).toHaveText('优选任务')
    const latest=page.locator('.job-row').first()
    await expect(latest).toContainText('已中断')
    await expect(latest).toContainText('下载 · 检查点已保存')
    expect((await(await page.request.get(url+'/api/jobs')).json()).items[0].stage).toBe('download')
    await latest.getByRole('button',{name:'从下载阶段继续'}).click()
    const dialog=page.getByRole('dialog',{name:'重试下载测速',exact:true})
    await dialog.getByLabel('测速文件 URL').fill('https://example.com/__down')
    await dialog.getByRole('button',{name:'开始下载重试'}).click()
    await expect(dialog).toHaveCount(0)
    await expect.poll(async()=>{const jobs=await(await page.request.get(url+'/api/jobs')).json();return jobs.items[0].state}).toBe('succeeded')
    const results=await(await page.request.get(url+'/api/results?profile=official')).json()
    expect(results.snapshot.resumedFromJobId).toBe(started.id)
    expect(results.snapshot.download).toMatchObject({selected:1,passed:1,bytes:32768})
    expect(results.items[0].download).toMatchObject({state:'passed',bytes:32768,httpStatus:200})
    expect(await(await page.request.get(url+'/__fixture/counters')).json()).toMatchObject({sources:0,probes:0,downloads:2})
    await expect(latest).toContainText('下载续测')
    await expect(latest.getByRole('button',{name:'从下载阶段继续'})).toHaveCount(0)
    expect(await page.evaluate(()=>document.documentElement.scrollWidth>document.documentElement.clientWidth)).toBe(false)
    await page.screenshot({path:testInfo.outputPath('real-download-resume.png'),fullPage:true})
    csrf=(await(await page.request.get(url+'/api/auth/session')).json()).csrf
    const current=await(await page.request.get(url+'/api/config')).json()
    const response=await page.request.post(url+'/api/jobs',{headers:{'X-CSRF-Token':csrf},data:{profileId:'official',configRevision:current.revision,resumeDownloadJobId:started.id,retest:{runId:'none',endpoints:[]}}})
    expect(response.status()).toBe(422)
  } finally { await stop('SIGINT');await rm(dir,{recursive:true,force:true}) }
})
