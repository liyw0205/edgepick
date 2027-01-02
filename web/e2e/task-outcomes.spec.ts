import { expect, test } from '@playwright/test'

for (const width of [320, 390, 1440]) {
  test(`publication outcomes and schedule polling preserve drafts at ${width}px`, async ({page}, testInfo) => {
    await page.setViewportSize({width,height:850})
    const now='2026-12-07T00:00:00Z'
    const job:any={id:'task',profileId:'official',state:'running',stage:'subscriptions',startedAt:now,progress:{done:2,total:2,passed:2,failed:0},warnings:[],resultsSaved:true,resultCount:2,publishSubscriptions:true,publication:{state:'running',items:[]}}
    job.progress.diagnostics={attempts:6,failures:{tls:1},examples:[{endpoint:'https://[2001:db8:1234:5678:abcd:ef12:3456:789a]:8443',category:'tls'}],sources:{fixture:{passed:2,failed:0,cancelled:0,attempts:6,failures:{tls:1}}}}
    job.counts={sourcesSelected:1,sourcesSucceeded:1,sourcesFailed:0,sourcesCached:1,parsedCandidates:2,candidates:2,probePassed:2,probeFailed:0,probeCancelled:0,filtered:0,retained:2}
    job.sourceReports=[{sourceId:'fixture',sourceName:'来源验证',family:'ipv6',status:'cache_fallback',checkedAt:now,fetchedAt:now,validatedAt:now,cacheUsed:true,cacheAgeSeconds:60,candidateCount:2,invalidEntryCount:0,failureCategory:'network',message:'source request failed; using previously validated cache'}]
    const schedule:any={id:'daily',name:'Daily',profileId:'official',enabled:false,kind:'interval',intervalMinutes:60,timezone:'UTC',revision:1,nextAt:now,lastAt:now,lastJob:job.id,lastTrigger:'started',lastExecution:job}
    let reads=0
    await page.addInitScript(()=>{window.EventSource=class extends EventTarget{constructor(){super();(window as any).fixtureEvents=this}close(){}} as any})
    await page.route('**/api/**',route=>{
      const path=new URL(route.request().url()).pathname.slice(5)
      const json=(data:any)=>route.fulfill({json:data})
      if(path==='auth/state')return json({setupRequired:false})
      if(path==='auth/session')return json({csrf:'fixture'})
      if(path==='status')return json({version:'v0.1.0',instanceId:'fixture',port:19199,activeProfile:'official'})
      if(path==='config')return json({revision:1,server:{bind:'127.0.0.1',port:19199},edgetunnel:{},update:{channel:'auto'},optimization:{activeProfile:'official'}})
      if(path==='jobs')return json({items:[job]})
      if(path==='schedules'){reads++;return json({items:[schedule]})}
      if(path==='update/history')return json({items:[]})
      if(path==='overview')return json({})
      if(path==='update')return json({current:'v0.1.0',latest:'v0.1.0',available:false,installable:false,checkedAt:now})
      return route.fulfill({status:404,json:{error:{message:'Unexpected '+path}}})
    })
    await page.clock.install()
    await page.goto('/schedules')
    await expect(page.locator('.schedule-row')).toContainText('执行中')
    await page.getByTitle('编辑计划',{exact:true}).click()
    const dialog=page.getByRole('dialog',{name:'编辑计划'})
    await dialog.getByLabel('名称',{exact:true}).fill('Unsaved name')
    job.state='partial';job.error='IP results saved; subscriptions published 1/2'
    job.publication={state:'partial',items:[{subscriptionId:'good',name:'Good',state:'succeeded',publicationId:'published'},{subscriptionId:'bad',name:'Very long subscription name '.repeat(8),state:'failed',error:'No nodes passed filters'}]}
    const before=reads
    await page.clock.runFor(5200)
    await expect.poll(()=>reads).toBeGreaterThan(before)
    await expect(page.locator('.schedule-row')).toContainText('部分完成')
    await expect(dialog.getByLabel('名称',{exact:true})).toHaveValue('Unsaved name')
    await dialog.getByTitle('关闭',{exact:true}).click()
    await page.evaluate(job=>(window as any).fixtureEvents.dispatchEvent(new MessageEvent('snapshot',{data:JSON.stringify({jobs:[job]})})),job)
    await expect(page.locator('.toast.alert')).toContainText('部分完成，IP 已保存')
    const nav=async(name:string)=>{if(width<1024)await page.getByTitle('打开导航').click();await page.getByRole('navigation').getByRole('button',{name,exact:true}).click()}
    const expectScheduleState=async(label:string)=>{await expect.poll(async()=>{await page.clock.runFor(5200);return page.locator('.schedule-row').textContent()},{timeout:20000}).toContain(label)}
    await nav('日志')
    await page.getByLabel('程序更新').uncheck()
    await page.getByLabel('优选任务').uncheck()
    await expect(page.locator('.log-row')).toContainText('部分完成')
    await page.getByRole('button',{name:'查看结果'}).click()
    const detail=page.getByRole('dialog',{name:'日志详情'})
    await expect(detail).toContainText('IP 已保存')
    await expect(detail).toContainText('订阅发布：部分完成')
    await expect(detail.getByText('No nodes passed filters',{exact:true})).toBeVisible()
    await detail.getByRole('button',{name:'来源检查记录',exact:true}).click()
    const sourceReport=page.getByRole('dialog',{name:'来源检查记录',exact:true})
    await expect(sourceReport).toContainText('来源验证')
    await sourceReport.getByTitle('关闭',{exact:true}).click()
    await detail.getByRole('button',{name:'探测统计',exact:true}).last().click()
    const probeReport=page.getByRole('dialog',{name:'探测统计',exact:true})
    await expect(probeReport).toContainText('TLS 或证书错误：1 次')
    await expect(probeReport).toContainText('请求样本：6 次')
    await probeReport.getByTitle('关闭',{exact:true}).click()
    expect(await detail.evaluate(el=>el.scrollWidth>el.clientWidth)).toBe(false)
    await page.screenshot({path:testInfo.outputPath(`task-outcomes-${width}.png`),fullPage:true})
    await detail.getByTitle('关闭',{exact:true}).click()
    await nav('定时任务')
    expect(await page.locator('.toast.alert').count()).toBe(0)
    for(const [state,label] of [['cancelled','已取消'],['interrupted','已中断'],['expired','记录已过期']]){
      schedule.lastExecution={id:job.id,state}
      await expectScheduleState(label!)
    }
    schedule.lastExecution=null;schedule.lastJob='';schedule.lastTrigger='skipped';schedule.lastError='another optimization is running'
    await expectScheduleState('忙碌跳过')
    expect(await page.evaluate(()=>document.documentElement.scrollWidth>document.documentElement.clientWidth)).toBe(false)
    await page.reload()
    await expect(page.locator('.schedule-row')).toContainText('忙碌跳过')
    expect(await page.locator('.toast.alert').count()).toBe(0)
  })
}
