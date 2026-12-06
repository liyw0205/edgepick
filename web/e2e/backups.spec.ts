import { expect, test } from '@playwright/test'

for (const width of [320, 390, 768, 1024, 1440]) {
  test(`backup controls, upload, confirmations and capacity at ${width}px`, async ({page}, testInfo) => {
    await page.setViewportSize({width,height:width===768?460:800})
    let items: any[] = [], nextID = 0, restoreCalls = 0, failedRestore = true
    let failedUpload = true
    const config = {revision:1,server:{bind:'0.0.0.0',port:19199},edgetunnel:{host:'worker.example.com',wsPath:'/',serverName:''},optimization:{activeProfile:'official'},profiles:{},sources:[],update:{channel:'auto'}}
    const newItem = () => {
      const id = (++nextID).toString(16).padStart(24,'0')
      return {id,name:`edgepick-20261206T123456-${id}.zip`,createdAt:'2026-12-06T04:34:56Z',size:2256,version:'v0.1.0-rc.12',subscriptionCount:2,scheduleCount:2}
    }
    await page.route('**/api/**', async route => {
      const request = route.request(), path = new URL(request.url()).pathname.replace('/api/','')
      if (path==='auth/state') return route.fulfill({json:{setupRequired:false}})
      if (path==='auth/session') return route.fulfill({json:{csrf:'fixture-csrf'}})
      if (path==='config') return route.fulfill({json:config})
      if (path==='status') return route.fulfill({json:{version:'test',port:19199,startedAt:new Date().toISOString()}})
      if (path==='jobs') return route.fulfill({json:{items:[]}})
      if (path==='events') return route.fulfill({contentType:'text/event-stream',body:': fixture\n\n'})
      if (path==='backups' && request.method()==='GET') return route.fulfill({json:{items,limit:5,maxUploadBytes:8*1024*1024}})
      if (path==='backups' && request.method()==='POST') {
        const item = newItem(); items.push(item)
        return route.fulfill({status:201,json:item})
      }
      if (path==='backups/upload') {
        expect(request.headers()['x-csrf-token']).toBe('fixture-csrf')
        expect(request.headers()['content-type']).toContain('multipart/form-data; boundary=')
        if (failedUpload) return route.fulfill({status:422,json:{error:{message:'无效的 EdgePick 配置备份压缩包'}}})
        const item = newItem(); items.push(item)
        return route.fulfill({status:201,json:item})
      }
      if (path.endsWith('/download')) return route.fulfill({contentType:'application/zip',body:Buffer.from('PK-fixture'),headers:{'Content-Disposition':'attachment; filename="fixture.zip"'}})
      if (path.endsWith('/restore')) {
        restoreCalls++
        expect(request.headers()['x-csrf-token']).toBe('fixture-csrf')
        expect(request.postDataJSON()).toEqual({configRevision:config.revision})
        if (failedRestore) return route.fulfill({status:409,json:{error:{message:'请等待优选完成后恢复'}}})
        config.revision++
        return route.fulfill({json:{ok:true,config,restartRequired:false}})
      }
      if (request.method()==='DELETE') {
        items=items.filter(item=>!path.endsWith(item.id))
        return route.fulfill({json:{ok:true}})
      }
      return route.fulfill({status:404,json:{error:{message:'unexpected route '+path}}})
    })
    await page.goto('/backups')
    await expect(page.locator('.page-heading h1')).toHaveText('备份管理')
    await expect(page.getByText('暂无配置备份')).toBeVisible()
    const download = page.waitForEvent('download')
    await page.getByRole('button',{name:'创建并下载'}).click()
    expect((await download).suggestedFilename()).toMatch(/\.zip$/)
    await expect(page.locator('.backup-row')).toHaveCount(1)
    await page.getByRole('button',{name:'恢复',exact:true}).click()
    let dialog = page.getByRole('dialog',{name:'恢复配置备份'})
    await expect(dialog).toBeVisible()
    await page.keyboard.press('Escape')
    await expect(dialog).toHaveCount(0)
    expect(restoreCalls).toBe(0)
    await page.getByRole('button',{name:'恢复',exact:true}).click()
    await page.getByRole('button',{name:'确认恢复'}).click()
    await expect(dialog.getByRole('alert')).toHaveText('请等待优选完成后恢复')
    await expect(dialog.getByRole('alert')).toBeInViewport()
    failedRestore=false
    await page.getByRole('button',{name:'确认恢复'}).click()
    await expect(dialog).toHaveCount(0)
    await expect(page.getByRole('status')).toContainText('配置已恢复')
    await page.getByRole('button',{name:'上传压缩包',exact:true}).click()
    dialog=page.getByRole('dialog',{name:'上传配置备份'})
    await expect(dialog.getByRole('button',{name:'仅上传'})).toBeDisabled()
    await page.getByLabel('备份压缩包').setInputFiles({name:'broken.zip',mimeType:'application/zip',buffer:Buffer.from('broken')})
    await page.getByRole('button',{name:'仅上传'}).click()
    await expect(dialog.getByRole('alert')).toContainText('无效的 EdgePick')
    failedUpload=false
    await page.getByLabel('备份压缩包').setInputFiles({name:'backup.zip',mimeType:'application/zip',buffer:Buffer.from('PK-fixture')})
    await page.getByRole('button',{name:'仅上传'}).click()
    await expect(dialog).toHaveCount(0)
    await expect(page.locator('.backup-row')).toHaveCount(2)
    await page.getByRole('button',{name:'上传压缩包',exact:true}).click()
    await page.getByLabel('备份压缩包').setInputFiles({name:'backup.zip',mimeType:'application/zip',buffer:Buffer.from('PK-fixture')})
    await page.getByRole('button',{name:'上传并恢复'}).click()
    dialog=page.getByRole('dialog',{name:'恢复配置备份'})
    await expect(dialog).toBeVisible()
    await expect(dialog.getByText('主配置、订阅设置与定时计划将被替换。管理 Token、自启设置和已保存 IP 不变。')).toBeVisible()
    await page.getByRole('button',{name:'确认恢复'}).click()
    await expect(dialog).toHaveCount(0)
    for(let i=0;i<2;i++) {
      const event=page.waitForEvent('download')
      await page.getByRole('button',{name:'创建并下载'}).click()
      await event
      await expect(page.locator('.backup-row')).toHaveCount(4+i)
    }
    await expect(page.getByRole('button',{name:'创建并下载'})).toBeDisabled()
    await expect(page.getByRole('button',{name:'上传压缩包',exact:true})).toBeDisabled()
    await page.locator('.backup-row').last().getByTitle(/^删除 /).click()
    await page.getByRole('button',{name:'取消',exact:true}).click()
    await expect(page.locator('.backup-row')).toHaveCount(5)
    await page.locator('.backup-row').last().getByTitle(/^删除 /).click()
    await page.getByRole('button',{name:'确认删除'}).click()
    await expect(page.locator('.backup-row')).toHaveCount(4)
    await expect(page.getByRole('status')).toHaveText('备份已删除')
    await expect(page.getByRole('status')).toBeInViewport()
    await expect(page.getByRole('button',{name:'创建并下载'})).toBeEnabled()
    expect(await page.evaluate(()=>document.documentElement.scrollWidth>document.documentElement.clientWidth)).toBe(false)
    await page.evaluate(()=>window.scrollTo(0,0))
    await page.screenshot({path:testInfo.outputPath(`backups-${width}.png`),fullPage:true,animations:'disabled'})
    await page.getByRole('button',{name:'上传压缩包',exact:true}).click()
    expect(await page.getByRole('dialog').evaluate(el=>el.scrollWidth>el.clientWidth)).toBe(false)
    await page.screenshot({path:testInfo.outputPath(`backup-upload-${width}.png`),animations:'disabled'})
  })
}
