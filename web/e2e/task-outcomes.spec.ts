import { expect, test } from '@playwright/test'

for (const width of [320, 390, 1440]) {
  test(`publication outcomes and schedule polling preserve drafts at ${width}px`, async ({page}, testInfo) => {
    await page.setViewportSize({width,height:850})
    const now='2026-12-07T00:00:00Z'
    const job:any={id:'task',profileId:'official',state:'running',stage:'subscriptions',startedAt:now,progress:{done:2,total:2,passed:2,failed:0},warnings:[],resultsSaved:true,resultCount:2,publishSubscriptions:true,publication:{state:'running',items:[]}}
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
    await nav('日志')
    await page.getByLabel('日志分类').selectOption('schedules')
    await expect(page.locator('.log-row')).toContainText('部分完成')
    await page.getByRole('button',{name:'查看结果'}).click()
    const detail=page.getByRole('dialog',{name:'日志详情'})
    await expect(detail).toContainText('IP 已保存')
    await expect(detail).toContainText('订阅发布：部分完成')
    await expect(detail.getByText('No nodes passed filters',{exact:true})).toBeVisible()
    expect(await detail.evaluate(el=>el.scrollWidth>el.clientWidth)).toBe(false)
    await page.screenshot({path:testInfo.outputPath(`task-outcomes-${width}.png`),fullPage:true})
    await detail.getByTitle('关闭',{exact:true}).click()
    await nav('定时任务')
    expect(await page.locator('.toast.alert').count()).toBe(0)
    for(const [state,label] of [['cancelled','已取消'],['interrupted','已中断'],['expired','记录已过期']]){
      schedule.lastExecution={id:job.id,state}
      await page.clock.runFor(5200)
      await expect(page.locator('.schedule-row')).toContainText(label!)
    }
    schedule.lastExecution=null;schedule.lastJob='';schedule.lastTrigger='skipped';schedule.lastError='another optimization is running'
    await page.clock.runFor(5200)
    await expect(page.locator('.schedule-row')).toContainText('忙碌跳过')
    expect(await page.evaluate(()=>document.documentElement.scrollWidth>document.documentElement.clientWidth)).toBe(false)
    await page.reload()
    await expect(page.locator('.schedule-row')).toContainText('忙碌跳过')
    expect(await page.locator('.toast.alert').count()).toBe(0)
  })
}
