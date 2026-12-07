import { expect, test } from '@playwright/test'

for (const width of [320, 390, 1440]) {
  test(`historical retest selection and quality filters at ${width}px`, async ({page}, testInfo) => {
    await page.setViewportSize({width,height:800})
    const rows=[{ip:'2001:db8:1234:5678:abcd:ef12:3456:789a',port:8443,scheme:'https',colo:'NRT',region:'日本东京',tcpMeanMs:10,ttfbMeanMs:30,totalMeanMs:40,lossPercent:0},{ip:'192.0.2.1',port:443,scheme:'https',colo:'HKG',region:'中国香港',tcpMeanMs:20,ttfbMeanMs:60,totalMeanMs:70,lossPercent:0}]
    let request:any, fail=true, configRevision=7
    await page.route('**/api/**',route=>{
      const url=new URL(route.request().url()),path=url.pathname.slice(5)
      const json=(body:unknown,status=200)=>route.fulfill({status,json:body})
      if(path==='auth/state')return json({setupRequired:false})
      if(path==='auth/session')return json({csrf:'fixture'})
      if(path==='status')return json({instanceId:'fixture',version:'test',port:19199})
      if(path==='config')return json({revision:configRevision,optimization:{activeProfile:'relay'}})
      if(path==='regions')return json({items:['日本东京','中国香港','未知地区']})
      if(path==='jobs'){
        if(route.request().method()==='POST'){request=route.request().postDataJSON();return fail?json({error:{message:'another optimization is running'}},409):json({id:'new-retest',originRunId:request.retest.runId},202)}
        return json({items:[]})
      }
      if(path==='results'){
        const region=url.searchParams.get('region'),maximum=Number(url.searchParams.get('maxLatencyMs')),metric=url.searchParams.get('metric')||'tcpMeanMs'
        const filtered=rows.filter(row=>(!region||row.region===region)&&(!maximum||(row as any)[metric]<=maximum))
        return json({items:filtered,total:filtered.length,history:['old-run'],snapshot:{runId:'old-run',finishedAt:'2026-12-08T00:00:00Z',sortMetric:'tcpMeanMs'}})
      }
      if(path==='events')return route.fulfill({contentType:'text/event-stream',body:': fixture\n\n'})
      return json({})
    })
    await page.goto('/results?profile=relay&run=old-run')
    await expect(page.locator('tbody tr')).toHaveCount(2)
    await page.getByRole('checkbox',{name:'选中本页端点'}).check()
    await page.getByRole('button',{name:'复测选中端点（2）'}).click()
    let dialog=page.getByRole('dialog',{name:'复测选中端点',exact:true})
    await expect(dialog).toContainText('old-run')
    await dialog.getByRole('button',{name:'开始复测'}).click()
    await expect(dialog.getByRole('alert')).toContainText('another optimization')
    expect(request.retest.endpoints).toEqual(['https://[2001:db8:1234:5678:abcd:ef12:3456:789a]:8443','https://192.0.2.1:443'])
    fail=false;configRevision=8
    await dialog.getByRole('button',{name:'开始复测'}).click()
    await expect(dialog).toHaveCount(0)
    expect(request.configRevision).toBe(8)
    expect(request.publishSubscriptions).toBe(false)
    await page.getByRole('button',{name:/协议与端口筛选/}).click()
    dialog=page.getByRole('dialog',{name:'协议与端口筛选',exact:true})
    await dialog.getByRole('combobox',{name:'地区',exact:true}).selectOption('日本东京')
    await dialog.getByRole('combobox',{name:'延迟指标'}).selectOption('ttfbMeanMs')
    await dialog.getByLabel('延迟上限（ms）').fill('40')
    await dialog.getByRole('button',{name:'应用筛选'}).click()
    await expect(page.locator('tbody tr')).toHaveCount(1)
    for(const format of ['csv','json','txt']){
      const href=await page.getByRole('link',{name:`导出 ${format}`}).getAttribute('href')
      const query=new URL(href!,page.url()).searchParams
      expect(query.get('region')).toBe('日本东京');expect(query.get('metric')).toBe('ttfbMeanMs');expect(query.get('maxLatencyMs')).toBe('40');expect(query.get('run')).toBe('old-run')
    }
    await page.reload()
    await expect(page.locator('tbody tr')).toHaveCount(1)
    await expect(page.getByRole('button',{name:'复测选中端点（0）'})).toBeDisabled()
    await page.getByRole('checkbox',{name:'选中本页端点'}).check()
    await page.getByRole('button',{name:'复测选中端点（1）'}).click()
    expect(await page.evaluate(()=>document.documentElement.scrollWidth>document.documentElement.clientWidth)).toBe(false)
    dialog=page.getByRole('dialog',{name:'复测选中端点',exact:true})
    expect(await dialog.evaluate(el=>el.scrollWidth>el.clientWidth)).toBe(false)
    await page.screenshot({path:testInfo.outputPath(`retest-${width}.png`),fullPage:true})
  })
}
