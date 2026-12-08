import { expect, test } from '@playwright/test'

for(const width of [320,390,1440]) {
  test(`exit risk selection, unknown scores and resume at ${width}px`,async({page},testInfo)=>{
    await page.setViewportSize({width,height:800})
    const rows=[{ip:'192.0.2.1',port:443,scheme:'https',colo:'SIN',region:'新加坡',tcpMeanMs:1,lossPercent:0,traceVerified:true},{ip:'192.0.2.2',port:443,scheme:'https',colo:'FRA',region:'德国法兰克福',tcpMeanMs:2,lossPercent:0,traceVerified:true}]
    const task:any={id:'risk-fixture',runId:'original',profileId:'official',provider:'IPPure',state:'interrupted',startedAt:new Date().toISOString(),items:[{endpoint:'https://192.0.2.1:443',state:'passed',info:{ip:'203.0.113.7',fraudScore:0,isResidential:false,isBroadcast:true},checkedAt:new Date().toISOString(),scoreAt:new Date().toISOString(),cached:true},{endpoint:'https://192.0.2.2:443',state:'pending'}]}
    let posted:any
    await page.route('**/api/**',route=>{
      const path=new URL(route.request().url()).pathname.slice(5)
      const json=(body:any,status=200)=>route.fulfill({json:body,status})
      if(path==='auth/state')return json({setupRequired:false})
      if(path==='auth/session')return json({csrf:'fixture'})
      if(path==='status')return json({instanceId:'fixture',version:'test'})
      if(path==='config')return json({revision:7,optimization:{activeProfile:'official'},edgetunnel:{}})
      if(path.startsWith('results?')||path==='results')return json({items:rows,total:2,history:['original'],snapshot:{runId:'original',sortMetric:'tcpMeanMs',finishedAt:new Date().toISOString()}})
      if(path==='exit-risk'){
        if(route.request().method()==='POST'){posted=route.request().postDataJSON();task.state='succeeded';task.items[1]={endpoint:'https://192.0.2.2:443',state:'unknown',info:{ip:'2001:db8::1',unknownReason:'ipv6_score_unavailable'}};return json(task,202)}
        return json({items:[task]})
      }
      if(path==='events')return route.fulfill({contentType:'text/event-stream',body:':fixture\n\n'})
      return json({items:[]})
    })
    await page.goto('/results')
    await page.getByRole('button',{name:'出口风险检测',exact:true}).click()
    const dialog=page.getByRole('dialog',{name:'出口风险检测',exact:true})
    await expect(dialog.getByRole('button',{name:'检测选中端点（0 / 20）'})).toBeDisabled()
    await expect(dialog.locator('tbody tr').first().locator('td').nth(3)).toHaveText('0')
    await dialog.getByRole('button',{name:'续测未完成项'}).click()
    await expect.poll(()=>posted).toMatchObject({profileId:'official',runId:'original',resumeId:'risk-fixture',configRevision:7})
    expect(posted.endpoints).toBeUndefined()
    await expect(dialog).toContainText('IPv6 暂无评分')
    await expect(dialog.locator('tbody tr').nth(1).locator('td').nth(3)).toHaveText('未知')
    expect(await dialog.evaluate(el=>el.scrollWidth>el.clientWidth)).toBe(false)
    await page.screenshot({path:testInfo.outputPath(`exit-risk-${width}.png`),fullPage:true})
    await page.keyboard.press('Escape')
    await page.getByRole('checkbox',{name:'选中本页端点'}).check()
    await page.getByRole('button',{name:'出口风险检测',exact:true}).click()
    await dialog.getByRole('button',{name:'检测选中端点（2 / 20）'}).click()
    await expect.poll(()=>posted?.endpoints).toEqual(rows.map(r=>`${r.scheme}://${r.ip}:${r.port}`))
    expect(posted.resumeId).toBeUndefined()
    await dialog.getByTitle('关闭',{exact:true}).click()
    await expect(dialog).toHaveCount(0)
    await expect(page.locator('tbody tr')).toHaveCount(2)
  })
}
