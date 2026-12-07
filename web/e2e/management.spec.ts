import { expect, test } from '@playwright/test'

const config = {
  schemaVersion: 2, revision: 1,
  server: { bind: '0.0.0.0', port: 19199, publicBaseUrl: '' },
  edgetunnel: { host: 'long-hostname-for-responsive-layout.example.com', wsPath: '/very-long-path?ed=2560&key='+ 'x'.repeat(120), serverName: '' }, uuidConfigured: false,
  optimization: { activeProfile: 'official', workers: 64, samples: 3, connectTimeoutMs: 2000, probeTimeoutMs: 5000, topN: 100, perRegionLimit: 10, maxLossPercent: 0, sortMetric: 'tcpMeanMs', verifyWsBeforePublish: true, candidateLimitPerFamily: 8192 },
  profiles: { official: { family: 'ipv4', httpPorts: [], httpsPorts: [443, 8443], sourceIds: ['official-v4', 'official-v6'], respectDeclaredPorts: true }, relay: { family: 'ipv4', httpPorts: [], httpsPorts: [443, 8443], sourceIds: ['builtin-relay'], respectDeclaredPorts: true } },
  sources: [],
  update: {channel:'auto'},
}

test.beforeEach(async ({ page }) => {
  let updateChannel = 'stable'
  await page.route('**/api/**', async route => {
    const request = route.request()
    const path = new URL(request.url()).pathname.replace('/api/', '')
    const json = (body: unknown, status = 200) => route.fulfill({ status, contentType: 'application/json', body: JSON.stringify(body) })
    if (path === 'auth/state') return json({ setupRequired: true })
    if (path === 'auth/setup' || path === 'auth/session') return json({ csrf: 'csrf-fixture', expires: new Date(Date.now() + 86400000).toISOString() })
    if (path === 'status') return json({ version: 'v0.1.0', instanceId: 'fixture', startedAt: new Date().toISOString(), port: 19199, configuredPort: 19199, activeProfile: 'official', setupRequired: false, dataDir: '/tmp/.cfip', activeJob: '' })
    if (path === 'config') return request.method() === 'PATCH' ? json({ config, restartRequired: false }) : json(config)
    if (path === 'jobs') return json({ items: [] })
    if (path === 'overview') return json({ resultCount:0 })
    if (path === 'service/autostart') return json({supported:true,installed:true,enabled:false,active:true,scope:'system'})
    if (path.startsWith('results')) return json({ items: [{ip:'2001:db8:1234:5678:abcd:ef12:3456:789a',port:8443,scheme:'https',tcpMeanMs:20,ttfbMeanMs:32.5,totalMeanMs:40,lossPercent:0,colo:'HKG',region:'中国香港',source:'official',wsVerified:true}], history: [], total: 1 })
    if (path === 'subscriptions') return json({ items: [{ id: 'official', name: 'EdgePick official', profileIds: ['official'], family: 'dual', scheme: 'all', nodeLimit: 50, revision: 1, nodeCount: 0, currentRevision: '' }] })
    if (path.endsWith('/publication')) return json({id:'published',sortMetric:'',sources:[]})
    if (path === 'clients') return json({ items: [] })
    if (path === 'sources') return json({ items: [] })
    if (path === 'schedules') return json({ items: [] })
    if (path === 'update/state') return json({})
    if (path === 'update/sources') return json({items:[{id:'direct',name:'GitHub 直连'},{id:'gh-proxy',name:'gh-proxy.com'},{id:'ghfast',name:'ghfast.top'}]})
    if (path === 'update/sources/test') return json({id:request.postDataJSON().source,version:request.postDataJSON().version,target:'linux-amd64',ok:true,latencyMs:40})
    if (path === 'update/releases') return json({items:[{tag_name:'v0.2.0',body:'Fixture release notes',published_at:'2026-12-02T00:00:00Z',prerelease:false}]})
    if (path === 'update') return json({ current:'v0.1.0',latest:'v0.2.0',target:'linux-amd64',channel:updateChannel,checkedAt:new Date().toISOString(),available:true,installable:true,notes:'Fixture release notes',state:{} })
    if (path === 'events') return route.fulfill({ status: 200, contentType: 'text/event-stream', body: ': fixture\n\n' })
    return json({ error: { message: `unhandled fixture route ${path}` } }, 404)
  })
  page.on('request', request => { if (request.url().endsWith('/api/config') && request.method() === 'PATCH') { const channel = request.postDataJSON()?.update?.channel; if (channel) updateChannel = channel === 'auto' ? 'stable' : channel } })
})

for (const width of [320, 390, 1440]) {
  test(`systemd autostart toggles without changing config or stopping service at ${width}px`, async ({page}, testInfo) => {
    await page.setViewportSize({width, height:800})
    let enabled = false, failed = false, configWrites = 0
    await page.route('**/api/service/autostart', route => {
      if (route.request().method() === 'PUT') {
        if (failed) return route.fulfill({status:409,json:{error:{message:'systemd 测试失败'}}})
        enabled = route.request().postDataJSON().enabled
      }
      return route.fulfill({json:{supported:true,installed:true,enabled,active:true,scope:'system'}})
    })
    page.on('request',request=>{if(request.url().endsWith('/api/config')&&request.method()==='PATCH')configWrites++})
    await page.goto('/settings')
    await page.getByLabel('Token',{exact:true}).fill('fixture8')
    await page.getByLabel('确认 Token').fill('fixture8')
    await page.getByRole('button',{name:'保存并进入'}).click()
    const toggle = page.getByRole('switch',{name:'开机自启'})
    await expect(toggle).not.toBeChecked()
    await toggle.click()
    await expect(toggle).toBeChecked()
    await expect(page.getByRole('status')).toHaveText('开机自启已开启')
    await toggle.click()
    await expect(toggle).not.toBeChecked()
    await expect(page.getByRole('status')).toHaveText('开机自启已关闭')
    failed = true
    await toggle.click()
    await expect(toggle).not.toBeChecked()
    await expect(page.getByRole('alert')).toHaveText('systemd 测试失败')
    await expect(page.getByText('运行中',{exact:true})).toBeVisible()
    expect(configWrites).toBe(0)
    expect(await page.evaluate(()=>document.documentElement.scrollWidth>document.documentElement.clientWidth)).toBe(false)
    await page.screenshot({path:testInfo.outputPath(`systemd-${width}.png`),fullPage:true,animations:'disabled'})
  })
}

test('user services display login autostart and non-Linux hides systemd controls', async ({page}) => {
  let enabled = false, scope = 'user'
  await page.route('**/api/service/autostart', route => {
    if (route.request().method() === 'PUT') enabled = route.request().postDataJSON().enabled
    return route.fulfill({json:{supported:!!scope,installed:true,enabled,active:true,scope}})
  })
  await page.goto('/settings')
  await page.getByLabel('Token',{exact:true}).fill('fixture8')
  await page.getByLabel('确认 Token').fill('fixture8')
  await page.getByRole('button',{name:'保存并进入'}).click()
  const toggle = page.getByRole('switch',{name:'登录自启'})
  await toggle.click()
  await expect(toggle).toBeChecked()
  await expect(page.getByRole('status')).toHaveText('登录自启已开启')
  scope = ''
  await page.getByRole('button',{name:'刷新服务状态'}).click()
  await expect(page.getByRole('heading',{name:'系统服务'})).toHaveCount(0)
})

test('first-run token setup opens management controls', async ({ page }) => {
  await page.goto('/')
  await expect(page.getByLabel('Bootstrap Code')).toHaveCount(0)
  const token = page.getByLabel('Token', { exact: true })
  await token.fill('1234567')
  expect(await token.evaluate((input: HTMLInputElement) => input.checkValidity())).toBe(false)
  await token.fill('fixture8')
  await page.getByLabel('确认 Token').fill('fixture8')
  await page.getByRole('button', { name: '保存并进入' }).click()
  await expect(page.getByRole('heading', { name: '概览' })).toBeVisible()
  await expect(page.getByRole('button', { name: '订阅管理' })).toBeVisible()
  await page.getByRole('button', { name: '定时任务' }).click()
  await expect(page.getByRole('heading', { name: '定时任务' })).toBeVisible()
})

for (const width of [320, 390, 768, 900, 1024, 1440]) {
  test(`setup and dashboard remain inside viewport at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: width===900?420:900 })
    await page.goto('/')
    await expect(page.getByRole('heading', { name: '设置管理 Token' })).toBeVisible()
    await page.getByLabel('Token', { exact: true }).fill('this-is-a-long-fixture-token')
    await page.getByLabel('确认 Token').fill('this-is-a-long-fixture-token')
    await page.getByRole('button', { name: '保存并进入' }).click()
    await expect(page.getByRole('heading', { name: '概览' })).toBeVisible()
    for (const view of ['optimize', 'results', 'sources', 'subscriptions', 'schedules', 'settings', 'update']) {
      if (width < 1024) await page.getByRole('button', { name: '打开导航' }).click()
      const names: Record<string, string> = { optimize: '优选任务', results: 'IP 结果', sources: '来源管理', subscriptions: '订阅管理', schedules: '定时任务', settings: '设置', update:'程序更新' }
      const name = names[view]
      await page.getByRole('button', { name }).click()
      if (width < 1024) await expect(page.locator('.sidebar')).not.toBeInViewport()
      await expect(page.locator('.page-heading h1')).toHaveText(name)
      if (view === 'subscriptions') {
        await page.getByRole('button', {name:'编辑配置'}).click()
        const dialog = page.getByRole('dialog', {name:'编辑订阅配置'})
        await expect(dialog.getByLabel('订阅名称')).toHaveValue('EdgePick official')
        await dialog.getByLabel('订阅名称').fill('未保存的修改')
        await page.keyboard.press('Escape')
        await expect(dialog).toHaveCount(0)
        await expect(page.getByRole('combobox', {name:'订阅', exact:true}).locator('option:checked')).toHaveText('EdgePick official')
      }
      if (view === 'optimize') {
        await expect(page.getByLabel('并发数')).toBeHidden()
        await page.locator('summary').filter({hasText:'延迟测试'}).click()
        await expect(page.getByLabel('并发数')).toBeVisible()
        await expect(page.getByLabel('每地区保留数')).toHaveValue('10')
        await expect(page.getByLabel('保留 IP 数')).toHaveValue('100')
        await expect(page.getByLabel('排序指标')).toHaveValue('tcpMeanMs')
        await expect(page.getByLabel('排序指标').locator('option')).toHaveCount(3)
        await expect(page.getByText('代理延迟（gstatic 204）',{exact:true})).toHaveCount(0)
      }
      if (view === 'results') {
        await expect(page.getByRole('columnheader',{name:'TCP 延迟',exact:true})).toBeVisible()
        await expect(page.getByRole('columnheader',{name:'gstatic 204',exact:true})).toHaveCount(0)
      }
      if (view === 'schedules') await expect(page.getByText('暂无计划任务')).toBeVisible()
      const overflow = await page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth)
      expect(overflow, `${view} overflows at ${width}px`).toBe(false)
      if (['results','subscriptions','update'].includes(view)) {await page.evaluate(()=>window.scrollTo(0,0));await page.screenshot({path:test.info().outputPath(`${view}-${width}.png`),fullPage:true,animations:'disabled'})}
    }
  })
}

for (const width of [320,390,1440]) {
  test(`per-region limit can be disabled and saved at ${width}px`, async ({page},testInfo)=>{
    await page.setViewportSize({width,height:800})
    let saved=structuredClone(config)
    await page.route('**/api/config',route=>{
      if(route.request().method()==='PATCH')saved={...route.request().postDataJSON(),revision:saved.revision+1}
      return route.fulfill({json:route.request().method()==='PATCH'?{config:saved}:saved})
    })
    await page.goto('/optimize')
    await page.getByLabel('Token',{exact:true}).fill('fixture8');await page.getByLabel('确认 Token').fill('fixture8');await page.getByRole('button',{name:'保存并进入'}).click()
    await page.locator('summary').filter({hasText:'延迟测试'}).click()
    const limit=page.getByLabel('每地区保留数')
    await expect(limit).toHaveValue('10')
    for(const invalid of ['-1','1001','1.5']){
      await limit.fill(invalid)
      expect(await limit.evaluate((el:HTMLInputElement)=>el.checkValidity())).toBe(false)
    }
    for(const value of ['0','5']){
      await limit.fill(value)
      await page.getByRole('button',{name:'保存配置',exact:true}).click()
      await expect(page.getByRole('status')).toHaveText('优选配置已保存')
      expect(saved.optimization.perRegionLimit).toBe(Number(value))
      await expect(page.locator('summary').filter({hasText:'延迟测试'})).toContainText(value==='0'?'地区不限':'每地区 5')
      await page.reload()
      // The fixture requires setup for every new browser page.
      await page.getByLabel('Token',{exact:true}).fill('fixture8');await page.getByLabel('确认 Token').fill('fixture8');await page.getByRole('button',{name:'保存并进入'}).click()
      await page.locator('summary').filter({hasText:'延迟测试'}).click()
      await expect(limit).toHaveValue(value)
    }
    expect(await page.evaluate(()=>document.documentElement.scrollWidth>document.documentElement.clientWidth)).toBe(false)
    await page.screenshot({path:testInfo.outputPath(`region-limit-${width}.png`),fullPage:true,animations:'disabled'})
  })
}

for (const width of [320, 390, 1440]) {
test(`source editor keeps failures visible and success follows the viewport at ${width}px`, async ({page}, testInfo) => {
  await page.setViewportSize({width, height: 460})
  const sources = Array.from({length: 14}, (_, i) => ({
    id: 'fixture-' + i, name: '中转来源 ' + i, kind: 'text', url: '', enabled: true
  }))
  let failSave = true
  await page.route('**/api/config', async route => {
    if (route.request().method() !== 'PATCH') return route.fulfill({json: {...config, sources}})
    if (failSave) {
      failSave = false
      return route.fulfill({status: 409, json: {error: {message: '保存失败，请重试'}}})
    }
    return route.fulfill({json: {config: route.request().postDataJSON()}})
  })
  await page.route('**/api/sources/*/refresh', route => route.fulfill({json:{candidateCount: 7}}))
  await page.goto('/sources')
  await page.getByLabel('Token', {exact:true}).fill('fixture8')
  await page.getByLabel('确认 Token').fill('fixture8')
  await page.getByRole('button', {name:'保存并进入'}).click()
  // The asynchronous release reminder changes the page height independently of the dialog.
  await expect(page.getByRole('complementary', {name:'版本更新提醒'})).toBeVisible()

  const opener = page.getByRole('button', {name:'添加来源', exact:true})
  await expect(opener).toBeVisible()
  const height = await page.evaluate(() => document.documentElement.scrollHeight)
  await opener.click()
  const dialog = page.getByRole('dialog', {name:'添加中转来源'})
  await expect(dialog).toBeVisible()
  expect(await page.evaluate(() => document.documentElement.scrollHeight)).toBe(height)
  await dialog.getByLabel('名称').fill('来源草稿')
  await dialog.getByRole('button', {name:'添加来源'}).click()
  await expect(dialog.getByRole('alert')).toHaveText('保存失败，请重试')
  await expect(dialog.getByRole('alert')).toBeInViewport({ratio:1})
  await expect(dialog.getByLabel('名称')).toHaveValue('来源草稿')
  await page.screenshot({path:testInfo.outputPath('source-dialog-error.png')})
  await dialog.getByRole('button', {name:'添加来源'}).click()
  await expect(dialog).toHaveCount(0)
  await expect(page.getByRole('status')).toHaveText('已添加中转来源')

  await page.getByRole('button', {name:'刷新 来源草稿'}).click()
  expect(await page.evaluate(() => scrollY)).toBeGreaterThan(100)
  await expect(page.getByRole('status')).toHaveText('已拉取 7 个候选')
  await expect(page.getByRole('status')).toBeInViewport({ratio:1})
  await page.getByRole('button', {name:'关闭提示'}).click()
  await expect(page.getByRole('status')).toHaveCount(0)
})
}

test('subscription links require successful first publication and preserve later snapshots', async ({page}) => {
  const item = {id:'official', name:'EdgePick official', profileIds:['official'], family:'dual', scheme:'all', nodeLimit:50, nodeCount:0, currentRevision:''}
  let attempts = 0, linkRequests = 0
  const calls:string[] = []
  await page.route('**/api/subscriptions', route => route.fulfill({json:{items:[item]}}))
  await page.route('**/api/subscriptions/official/generate', route => {
    calls.push('generate')
    if (++attempts === 1) return route.fulfill({status:422, json:{error:{message:'尚无优选结果'}}})
    item.currentRevision = 'first-publication'
    item.nodeCount = 2
    return route.fulfill({json:item})
  })
  await page.route('**/api/subscriptions/official/links', route => {
    calls.push('links')
    linkRequests++
    expect(item.currentRevision).not.toBe('')
    return route.fulfill({json:{links:Object.fromEntries(['sub','v2ray','clash','singbox','vless'].map(f=>[f, 'http://panel.example/'+f+'?token=fixture']))}})
  })
  await page.goto('/subscriptions')
  await page.getByLabel('Token', {exact:true}).fill('fixture8')
  await page.getByLabel('确认 Token').fill('fixture8')
  await page.getByRole('button', {name:'保存并进入'}).click()
  await page.getByRole('button', {name:'生成并获取链接'}).click()
  await expect(page.getByRole('alert')).toHaveText('尚无优选结果')
  expect(linkRequests).toBe(0)
  await expect(page.getByTitle('复制 V2Ray Base64')).toHaveCount(0)
  await page.getByRole('button', {name:'生成并获取链接'}).click()
  await expect(page.getByTitle('复制 V2Ray Base64')).toBeVisible()
  const addressDialog=page.getByRole('dialog',{name:'订阅地址',exact:true})
  await expect(addressDialog).toBeVisible()
  expect(calls).toEqual(['generate','generate','links'])
  await addressDialog.getByTitle('关闭',{exact:true}).click()
  await page.getByRole('button', {name:'获取链接',exact:true}).click()
  await expect.poll(() => linkRequests).toBe(2)
  expect(attempts).toBe(2)
})

for (const width of [320,390,1440]) {
  test(`subscription naming, link and node dialogs at ${width}px`,async({page},testInfo)=>{
    await page.setViewportSize({width,height:800})
    const item={id:'official',name:'测试订阅',profileIds:['official'],family:'dual',scheme:'all',nodeLimit:50,nodeCount:2,currentRevision:'published',nameTemplate:'{name}#{region}#{source}#{ip}#{latency}',revision:2}
    const nodes=[{name:'测试订阅#中国香港#official#192.0.2.1#12.34ms',address:'192.0.2.1',port:443,source:'official',region:'中国香港',latencyMs:12.34,tls:true,host:'worker.example.com',path:'/ws',serverName:'worker.example.com'},{name:'测试订阅#日本东京#relay#2001:db8::1#20.00ms',address:'2001:db8::1',port:8443,source:'relay',region:'日本东京',latencyMs:20,tls:true,host:'worker.example.com',path:'/ws',serverName:'worker.example.com'}]
    await page.route('**/api/subscriptions',route=>route.fulfill({json:{items:[item]}}))
    await page.route('**/api/subscriptions/official',route=>{const body=route.request().postDataJSON();expect(body.nameTemplate).toBe('{region}#{ip}#{latency}');item.nameTemplate=body.nameTemplate;return route.fulfill({json:item})})
    await page.route('**/api/subscriptions/official/nodes',route=>route.fulfill({json:{items:nodes,revision:'published'}}))
    await page.route('**/api/subscriptions/official/links',route=>route.fulfill({json:{links:Object.fromEntries(['sub','v2ray','clash','singbox','vless'].map(f=>[f,'http://panel.example:19199/'+f+'?token='+ 'a'.repeat(64)]))}}))
    await page.goto('/subscriptions')
    await page.getByLabel('Token',{exact:true}).fill('fixture8');await page.getByLabel('确认 Token').fill('fixture8');await page.getByRole('button',{name:'保存并进入'}).click()
    await page.getByRole('button',{name:'编辑配置'}).click()
    const editor=page.getByRole('dialog',{name:'编辑订阅配置'})
    await expect(editor.getByLabel('节点名格式',{exact:true})).toHaveValue(item.nameTemplate)
    await editor.getByLabel('节点名格式',{exact:true}).fill('{region}#{ip}#{latency}')
    await expect(editor.locator('output')).toHaveText('中国香港#192.0.2.1#12.34ms')
    await editor.getByRole('button',{name:'保存配置'}).click();await expect(editor).toHaveCount(0)
    // Compare idle layouts, not the shorter labels shown while save/load is pending.
    await expect(page.getByRole('button',{name:'获取链接',exact:true})).toBeEnabled()
    const initialHeight=await page.evaluate(()=>document.documentElement.scrollHeight)
    await page.getByRole('button',{name:'获取链接',exact:true}).click()
    const links=page.getByRole('dialog',{name:'订阅地址',exact:true});await expect(links).toBeVisible()
    await expect(page.locator('.content button').filter({hasText:/^获取链接$/})).toBeEnabled()
    expect(await page.evaluate(()=>document.documentElement.scrollHeight)).toBe(initialHeight)
    await expect(links.getByLabel('V2Ray Base64 链接')).toHaveValue(/\/v2ray\?token=/)
    await links.getByTitle('自动识别 /sub 二维码').click()
    const qr=page.getByRole('dialog',{name:'订阅链接',exact:true});await expect(qr.locator('img')).toBeVisible()
    await qr.getByTitle('关闭',{exact:true}).click();await expect(links).toBeVisible()
    await links.getByTitle('复制 V2Ray Base64').click();await expect(links.getByRole('status')).toBeInViewport()
    await links.getByTitle('关闭',{exact:true}).click()
    await page.getByRole('button',{name:'订阅节点',exact:true}).click()
    const list=page.getByRole('dialog',{name:'订阅节点',exact:true});await expect(list.getByRole('listitem')).toHaveCount(2)
    await list.getByRole('button',{name:nodes[1].name+' 日本东京 · 20.00 ms'}).click()
    await expect(list.locator('.node-details')).toContainText('relay');await expect(list.locator('.node-details')).toContainText('8443')
    await list.getByLabel('筛选节点').fill('中国香港');await expect(list.getByRole('listitem')).toHaveCount(1)
    expect(await list.evaluate(el=>el.scrollWidth>el.clientWidth)).toBe(false)
    await page.screenshot({path:testInfo.outputPath(`nodes-${width}.png`)})
  })

  test(`download-only sources, latency limit and release dialogs at ${width}px`,async({page},testInfo)=>{
    await page.setViewportSize({width,height:800})
    let savedConfig=structuredClone(config)
    let requests:string[]=[],patches:any[]=[],installation:any
    await page.route('**/api/config',route=>{
      if(route.request().method()==='PATCH'){const body=route.request().postDataJSON();patches.push(body);savedConfig={...savedConfig,revision:2,update:body.update};return route.fulfill({json:{config:savedConfig}})}
      return route.fulfill({json:savedConfig})
    })
    await page.route('**/api/update/sources/test',route=>{const body=route.request().postDataJSON();expect(body.version).toBe('v0.2.0');const id=body.source;requests.push(id);return route.fulfill({json:{id,version:body.version,target:'linux-amd64',ok:id!=='direct',timedOut:id==='direct',latencyMs:id==='direct'?10000:25}})})
    await page.route('**/api/update/install',route=>{installation=route.request().postDataJSON();return route.fulfill({json:{phase:'downloading',version:'v0.2.0'}})})
    await page.goto('/update');await page.getByLabel('Token',{exact:true}).fill('fixture8');await page.getByLabel('确认 Token').fill('fixture8');await page.getByRole('button',{name:'保存并进入'}).click()
    await page.getByLabel('更新通道').selectOption('prerelease')
    await expect(page.locator('.toast')).toContainText('更新通道已保存')
    await page.getByRole('button',{name:'下载源',exact:true}).click()
    const dialog=page.getByRole('dialog',{name:'下载源',exact:true})
    await expect(dialog.getByLabel('自定义加速源',{exact:true})).toHaveCount(0)
    await dialog.getByRole('button',{name:'批量测速'}).click()
    await expect(dialog.getByRole('status')).toContainText('测速完成')
    expect(requests.sort()).toEqual(['direct','gh-proxy','ghfast'])
    await expect(dialog).toContainText('超时（10000 ms）')
    await expect(dialog).not.toContainText('版本接口')
    await expect(dialog.getByRole('button',{name:'保存配置'})).toHaveCount(0)
    await dialog.getByRole('radio',{name:/gh-proxy.com/}).check()
    expect(await dialog.evaluate(el=>el.scrollWidth>el.clientWidth)).toBe(false)
    await page.screenshot({path:testInfo.outputPath(`sources-${width}.png`)})
    await dialog.getByTitle('关闭',{exact:true}).click();await expect(dialog).toHaveCount(0)
    expect(patches).toHaveLength(1);expect(savedConfig.update).toEqual({channel:'prerelease'})
    await page.getByRole('button',{name:'版本列表'}).click()
    const releases=page.getByRole('dialog',{name:'版本列表'});await expect(releases).toContainText('v0.2.0')
    await releases.getByRole('button',{name:'更新日志'}).click()
    const notes=page.getByRole('dialog',{name:'v0.2.0 更新日志'});await expect(notes).toContainText('Fixture release notes')
    await notes.getByTitle('关闭',{exact:true}).click();await releases.getByRole('button',{name:'选择版本'}).click()
    await expect(page.getByRole('definition').filter({hasText:'v0.2.0'})).toHaveCount(2)
    await expect(page.getByRole('button',{name:'安装 v0.2.0'})).toBeVisible()
    await page.getByRole('button',{name:'安装 v0.2.0'}).click()
    await expect(dialog.getByRole('radio',{name:/gh-proxy.com/})).toBeChecked()
    page.once('dialog',dialog=>dialog.accept())
    await dialog.getByRole('button',{name:'下载并安装 v0.2.0'}).click();await expect(dialog).toHaveCount(0)
    expect(installation).toEqual({version:'v0.2.0',configRevision:2,source:'gh-proxy'})
    expect(patches).toHaveLength(1)
    expect(await page.evaluate(()=>document.documentElement.scrollWidth>document.documentElement.clientWidth)).toBe(false)
  })
}

test('source requests stop at the browser 10000ms deadline',async({page})=>{
  let pending=0
  await page.route('**/api/update/sources/test',()=>{pending++})
  await page.goto('/update');await page.getByLabel('Token',{exact:true}).fill('fixture8');await page.getByLabel('确认 Token').fill('fixture8');await page.getByRole('button',{name:'保存并进入'}).click()
  await page.getByRole('button',{name:'下载源',exact:true}).click()
  const dialog=page.getByRole('dialog',{name:'下载源',exact:true})
  await page.clock.install()
  await dialog.getByRole('button',{name:'批量测速'}).click()
  await expect.poll(()=>pending).toBe(3)
  await page.clock.fastForward(10000)
  await expect(dialog.getByRole('status')).toContainText('测速完成')
  await expect(dialog.getByText('超时（10000 ms）',{exact:true})).toHaveCount(3)
  await expect(dialog.getByRole('button',{name:'批量测速'})).toBeEnabled()
})

for(const mode of ['http','denied','blocked'] as const){
  test(`subscription copy inside modal with ${mode} clipboard`,async({page})=>{
    const link='http://panel.example:19199/v2ray?token='+ 'a'.repeat(64)
    await page.addInitScript(mode=>{
      if(mode!=='http')Object.defineProperty(navigator,'clipboard',{configurable:true,value:{writeText:()=>Promise.reject(new DOMException('Permission denied','NotAllowedError'))}})
      if(mode==='blocked')document.execCommand=()=>false
      ;(window as any).__copies=[]
      document.addEventListener('copy',()=>{
        const input=document.activeElement as HTMLTextAreaElement
        ;(window as any).__copies.push({value:input.value.slice(input.selectionStart,input.selectionEnd),dialog:input.closest('dialog')?.querySelector('h2')?.textContent})
      })
    },mode)
    await page.route('**/api/subscriptions',route=>route.fulfill({json:{items:[{id:'official',name:'测试订阅',profileIds:['official'],family:'dual',scheme:'all',nodeLimit:50,nodeCount:1,currentRevision:'published',revision:2}]}}))
    await page.route('**/api/subscriptions/official/links',route=>route.fulfill({json:{links:Object.fromEntries(['sub','v2ray','clash','singbox','vless'].map(f=>[f,link.replace('/v2ray?','/'+f+'?')]))}}))
    await page.route('**/api/clients',route=>route.fulfill({json:{items:[{id:'fixture',name:'Fixture Client',platforms:['Android'],format:'v2ray'}]}}))
    if(mode==='http'){
      await page.route('http://edgepick-http.test:4173/**',async route=>{
        const url=new URL(route.request().url())
        if(url.pathname.startsWith('/api/'))return route.fallback()
        url.hostname='127.0.0.1'
        await route.fulfill({response:await route.fetch({url:url.toString()})})
      })
    }
    await page.goto(mode==='http'?'http://edgepick-http.test:4173/subscriptions':'/subscriptions')
    if(mode==='http')expect(await page.evaluate(()=>({secure:isSecureContext,clipboard:typeof navigator.clipboard}))).toEqual({secure:false,clipboard:'undefined'})
    await page.getByLabel('Token',{exact:true}).fill('fixture8');await page.getByLabel('确认 Token').fill('fixture8');await page.getByRole('button',{name:'保存并进入'}).click()
    await page.getByRole('button',{name:'获取链接',exact:true}).click()
    const links=page.getByRole('dialog',{name:'订阅地址',exact:true})
    await links.getByTitle('复制 V2Ray Base64').click()
    const qr=page.getByRole('dialog',{name:'订阅链接',exact:true})
    if(mode==='blocked'){
      await expect(qr).toBeVisible()
      await expect(qr.getByRole('alert')).toContainText('浏览器未允许复制')
      expect(await qr.getByLabel('URL',{exact:true}).evaluate((el:HTMLInputElement)=>document.activeElement===el&&el.value.slice(el.selectionStart!,el.selectionEnd!))).toBe(link)
      await qr.getByRole('button',{name:'复制链接',exact:true}).click()
      await expect(qr.getByRole('button',{name:'已复制',exact:true})).toHaveCount(0)
      expect(await qr.getByLabel('URL',{exact:true}).evaluate((el:HTMLInputElement)=>el.value.slice(el.selectionStart!,el.selectionEnd!))).toBe(link)
      return
    }
    await expect(links.getByRole('status')).toContainText('订阅链接已复制')
    await expect(qr).toHaveCount(0)
    expect(await page.evaluate(()=>(window as any).__copies)).toEqual([{value:link,dialog:'订阅地址'}])
    await links.getByTitle('V2Ray Base64 二维码').click()
    await qr.getByRole('button',{name:'复制链接',exact:true}).click()
    await expect(qr.getByRole('button',{name:'已复制',exact:true})).toBeVisible()
    expect(await page.evaluate(()=>(window as any).__copies[1])).toEqual({value:link,dialog:'订阅链接'})
    await qr.getByTitle('关闭',{exact:true}).click()
    await links.locator('.client-item').getByRole('button',{name:'复制链接',exact:true}).click()
    expect(await page.evaluate(()=>(window as any).__copies[2])).toEqual({value:link,dialog:'订阅地址'})
  })
}
