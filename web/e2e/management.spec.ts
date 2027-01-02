import { expect, test } from '@playwright/test'

const config = {
  schemaVersion: 2, revision: 1,
  server: { bind: '0.0.0.0', port: 19199, publicBaseUrl: '' },
  edgetunnel: { host: 'long-hostname-for-responsive-layout.example.com', wsPath: '/very-long-path?ed=2560&key='+ 'x'.repeat(120), serverName: '' }, uuidConfigured: false,
  optimization: { activeProfile: 'official', workers: 64, samples: 3, connectTimeoutMs: 2000, probeTimeoutMs: 5000, topN: 100, perRegionLimit: 10, maxLossPercent: 0, sortMetric: 'tcpMeanMs', verifyWsBeforePublish: true, candidateLimitPerFamily: 8192, sourceCandidateLimit: 5000, sourceCacheMaxAgeHours: 0 },
  profiles: { official: { family: 'ipv4', httpPorts: [], httpsPorts: [443, 8443], sourceIds: ['official-v4', 'official-v6'], respectDeclaredPorts: true }, relay: { family: 'ipv4', httpPorts: [], httpsPorts: [443, 8443], sourceIds: ['builtin-relay'], respectDeclaredPorts: true } },
  sources: [],
  update: {channel:'auto'},
}

for(const width of [320,390,1440]) {
  test(`quality and download limits save without changing defaults at ${width}px`,async({page},testInfo)=>{
    await page.setViewportSize({width,height:800})
    let saved:any
    await page.route('**/api/config',route=>{
      if(route.request().method()==='PATCH'){saved=route.request().postDataJSON();return route.fulfill({json:{config:{...saved,revision:2},restartRequired:false}})}
      return route.fulfill({json:structuredClone(config)})
    })
    await page.goto('/optimize')
    await page.getByLabel('Token',{exact:true}).fill('fixture8')
    await page.getByLabel('确认 Token').fill('fixture8')
    await page.getByRole('button',{name:'保存并进入'}).click()
    await page.locator('summary').filter({hasText:'地区与延迟筛选'}).click()
    await page.getByRole('button',{name:/包含地区/}).click()
    const includeDialog=page.getByRole('dialog',{name:'包含地区',exact:true})
    await includeDialog.getByText('日本东京',{exact:true}).click()
    await includeDialog.getByText('未知地区',{exact:true}).click()
    await includeDialog.getByRole('button',{name:/应用选择/}).click()
    await page.getByRole('button',{name:/排除地区/}).click()
    const excludeDialog=page.getByRole('dialog',{name:'排除地区',exact:true})
    await excludeDialog.getByText('中国香港',{exact:true}).click()
    await excludeDialog.getByRole('button',{name:/应用选择/}).click()
    await page.getByLabel('所选指标延迟上限').fill('150')
    await page.locator('summary').filter({hasText:'下载测试'}).click()
    await expect(page.getByRole('switch',{name:'启用下载测试'})).toBeChecked()
    await page.getByRole('switch',{name:'启用下载测试'}).uncheck()
    await expect(page.getByLabel('任务正文总预算')).toBeDisabled()
    await page.getByRole('switch',{name:'启用下载测试'}).check()
    await expect(page.getByLabel('测速文件 URL')).toHaveValue('')
    await expect(page.getByLabel('测速文件 URL')).toHaveAttribute('placeholder','留空使用内置 Cloudflare 测速源')
    await page.getByLabel('最多测试端点').fill('5')
    await page.getByLabel('任务正文总预算').fill('8')
    await page.getByLabel('最低吞吐量').fill('0.5')
    await page.getByRole('button',{name:'保存配置',exact:true}).click()
    await expect(page.getByRole('status')).toHaveText('优选配置已保存')
    expect(saved.profiles.official).toMatchObject({includeRegions:['日本东京','未知地区'],excludeRegions:['中国香港'],maxLatencyMs:150})
    expect(saved.optimization.download).toMatchObject({enabled:true,url:'',maxCandidates:5,workers:1,timeoutMs:3000,maxMiB:16,totalMiB:8,minMiBps:0.5})
    expect(saved.optimization.sortMetric).toBe('tcpMeanMs')
    expect(saved.profiles.relay.includeRegions||[]).toEqual([])
    expect(await page.evaluate(()=>document.documentElement.scrollWidth>document.documentElement.clientWidth)).toBe(false)
    await page.screenshot({path:testInfo.outputPath(`quality-download-${width}.png`),fullPage:true,animations:'disabled'})
  })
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
    if (path === 'service/restart') return json({state:{},configRevision:1,instanceId:'fixture',bind:'0.0.0.0',port:19199,required:false,reconnectUrl:''})
    if (path === 'health') return json({items:{}})
    if (path.startsWith('results')) return json({ items: [{ip:'2001:db8:1234:5678:abcd:ef12:3456:789a',port:8443,scheme:'https',tcpMeanMs:20,ttfbMeanMs:32.5,totalMeanMs:40,lossPercent:0,colo:'HKG',region:'中国香港',source:'official',wsVerified:true}], history: [], total: 1 })
    if (path === 'subscriptions') return json({ items: [{ id: 'official', name: 'EdgePick official', profileIds: ['official'], family: 'dual', scheme: 'all', nodeLimit: 50, revision: 1, nodeCount: 0, currentRevision: '' }] })
    if (path.endsWith('/publications')) return json({items:[]})
    if (path.endsWith('/preview')) return json({nodes:[],additions:[],removals:[],dropPercent:0,confirmationRequired:false,wsVerificationRequired:false,wsVerificationPending:0})
    if (path.endsWith('/progress')) return json({active:false})
    if (path.endsWith('/cancel')) return json({ok:true})
    if (path.endsWith('/publication')) return json({id:'published',sortMetric:'',sources:[]})
    if (path === 'clients') return json({ items: [] })
    if (path === 'sources') return json({ items: [] })
    if (path === 'regions') return json({ items: ['中国香港','日本东京','未知地区'] })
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

test('same-source subscriptions can independently use bandwidth and latency', async ({page})=>{
  await page.setViewportSize({width:320,height:800})
  const original={id:'official',name:'低延迟',profileIds:['official'],family:'ipv4',scheme:'https',nodeLimit:15,minimumNodes:2,maxResultAgeHours:72,sortMetric:'tcpMeanMs',revision:3,currentRevision:'original',nameTemplate:'{tcp}'}
  const items=[original]
  await page.route('**/api/subscriptions',route=>{
    if(route.request().method()==='POST')items.push(route.request().postDataJSON())
    return route.fulfill({json:{items}})
  })
  await page.route('**/api/subscriptions/official/publication',route=>route.fulfill({json:{id:'original',sortMetric:'tcpMeanMs'}}))
  await page.goto('/subscriptions')
  await page.getByLabel('Token',{exact:true}).fill('fixture8')
  await page.getByLabel('确认 Token').fill('fixture8')
  await page.getByRole('button',{name:'保存并进入'}).click()
  await page.getByRole('button',{name:'同来源另建'}).click()
  const dialog=page.getByRole('dialog',{name:'新建订阅'})
  await expect(dialog.getByLabel('排序规则')).toHaveValue('downloadMiBps')
  await expect(dialog.getByLabel('中转结果')).not.toBeChecked()
  await dialog.getByLabel('订阅名称').fill('高带宽')
  await dialog.getByLabel('插入字段').selectOption('download')
  await expect(dialog.locator('output')).toContainText('8.50MiB/s')
  await dialog.getByRole('button',{name:'创建订阅'}).click()
  const select=page.getByRole('combobox',{name:'订阅',exact:true})
  await expect(select.locator('option:checked')).toHaveText('高带宽')
  expect(items[1]).toMatchObject({name:'高带宽',sortMetric:'downloadMiBps',profileIds:['official'],nodeLimit:15,family:'ipv4',scheme:'https',minimumNodes:2,maxResultAgeHours:72,nameTemplate:'{tcp}{download}'})
  expect(items[1]?.id).not.toBe('official')
  expect(items[1]).not.toHaveProperty('currentRevision')
  await page.getByRole('button',{name:'同来源另建'}).click()
  await expect(dialog.getByLabel('排序规则')).toHaveValue('tcpMeanMs')
  await page.keyboard.press('Escape')
  await select.selectOption('official')
  await expect(page.getByText('TCP 延迟',{exact:true})).toBeVisible()
  await expect(page.getByText('original',{exact:true})).toBeVisible()
  expect(await page.evaluate(()=>document.documentElement.scrollWidth>document.documentElement.clientWidth)).toBe(false)
})

test('selected endpoint retest defaults to merge and sends the chosen mode', async ({page})=>{
  let request:any
  await page.route('**/api/results*',route=>route.fulfill({json:{
    items:[{ip:'192.0.2.1',port:443,scheme:'https',tcpMeanMs:20,ttfbMeanMs:32.5,totalMeanMs:40,lossPercent:0,colo:'HKG',region:'中国香港',source:'official',traceVerified:true}],
    total:1,history:['run-fixture'],snapshot:{runId:'run-fixture',sortMetric:'tcpMeanMs',finishedAt:new Date().toISOString(),warnings:[]},
  }}))
  await page.route('**/api/jobs',route=>route.request().method()==='POST'?(
    request=route.request().postDataJSON(),route.fulfill({status:202,json:{id:'job-fixture',state:'running'}})
  ):route.fulfill({json:{items:[]}}))
  await page.goto('/results')
  await page.getByLabel('Token',{exact:true}).fill('fixture8')
  await page.getByLabel('确认 Token').fill('fixture8')
  await page.getByRole('button',{name:'保存并进入'}).click()
  await page.getByRole('checkbox',{name:'选中 https://192.0.2.1:443'}).check()
  await page.getByRole('button',{name:'复测选中端点（1）'}).click()
  const dialog=page.getByRole('dialog',{name:'复测选中端点'})
  await expect(dialog.getByLabel('复测结果')).toHaveValue('merge')
  await expect(dialog.getByText(/合并模式会更新/)).toBeVisible()
  await dialog.getByLabel('复测结果').selectOption('only')
  await expect(dialog.getByLabel('复测成功后发布订阅')).toBeDisabled()
  await dialog.getByLabel('复测结果').selectOption('merge')
  await dialog.getByRole('button',{name:'开始复测'}).click()
  await expect.poll(()=>request?.retest?.retestMode).toBe('merge')
})

test('publication history can pin and restore an old revision without rotating its link', async ({page})=>{
  await page.setViewportSize({width:320,height:800})
  page.on('dialog',dialog=>dialog.accept())
  const item:any={id:'official',name:'EdgePick official',profileIds:['official'],family:'dual',scheme:'all',nodeLimit:50,nodeCount:2,currentRevision:'rev-current',revision:4}
  let versions:any[]=[
    {id:'rev-current',createdAt:'2027-01-01T00:00:00Z',nodeCount:2,current:true,pinned:false},
    {id:'rev-old',createdAt:'2026-12-31T00:00:00Z',nodeCount:3,current:false,pinned:false},
  ]
  await page.route('**/api/subscriptions',route=>route.fulfill({json:{items:[item]}}))
  await page.route('**/api/subscriptions/official/publications**',route=>{
    const request=route.request(),path=new URL(request.url()).pathname
    const match=path.match(/\/publications\/([^/]+)\/(pin|rollback)$/)
    if(match&&match[2]==='pin'){
      const pinned=request.postDataJSON().pinned
      versions=versions.map(version=>version.id===match[1]?{...version,pinned}:version)
      return route.fulfill({json:{ok:true}})
    }
    if(match&&match[2]==='rollback'){
      item.currentRevision=match[1];item.revision++
      versions=versions.map(version=>({...version,current:version.id===match[1]}))
      return route.fulfill({json:item})
    }
    if(request.method()==='DELETE')return route.fulfill({json:{ok:true}})
    return route.fulfill({json:{items:versions}})
  })
  await page.route('**/api/subscriptions/official/publication',route=>route.fulfill({json:{id:item.currentRevision,sortMetric:'tcpMeanMs',sources:[]}}))
  await page.goto('/subscriptions')
  await page.getByLabel('Token',{exact:true}).fill('fixture8')
  await page.getByLabel('确认 Token').fill('fixture8')
  await page.getByRole('button',{name:'保存并进入'}).click()
  const history=page.locator('details[aria-label="历史发布版本"]')
  await history.locator('summary').click()
  const old=history.locator('.publication-version').filter({hasText:'rev-old'})
  await old.getByRole('button',{name:'锁定'}).click()
  await expect(old).toContainText('已锁定')
  await expect(old.getByRole('button',{name:'删除'})).toHaveCount(0)
  await old.getByRole('button',{name:'恢复'}).click()
  await expect(old).toContainText('当前')
  expect(item.currentRevision).toBe('rev-old')
})

test('manual network profile isolates optimizer history and advises rerunning after a switch',async({page})=>{
  const networkConfig={...structuredClone(config),networks:[
    {id:'home',name:'Home',fingerprint:'a'.repeat(64)},
    {id:'work',name:'Work',fingerprint:'b'.repeat(64)},
  ],optimization:{...config.optimization,networkId:''}}
  let saved:any
  await page.route('**/api/config',route=>{
    if(route.request().method()==='PATCH'){
      saved=route.request().postDataJSON()
      return route.fulfill({json:{config:{...saved,revision:networkConfig.revision+1},restartRequired:false}})
    }
    return route.fulfill({json:structuredClone(networkConfig)})
  })
  await page.goto('/optimize')
  await page.getByLabel('Token',{exact:true}).fill('fixture8')
  await page.getByLabel('确认 Token').fill('fixture8')
  await page.getByRole('button',{name:'保存并进入'}).click()
  await page.locator('summary').filter({hasText:'延迟测试'}).click()
  const network=page.getByLabel('手动网络档案')
  await expect(network).toHaveValue('')
  await expect(page.getByText(/更换档案后请重新运行优选/)).toBeVisible()
  await network.selectOption('home')
  await page.getByRole('button',{name:'保存配置',exact:true}).click()
  await expect(page.getByRole('status')).toHaveText('优选配置已保存')
  expect(saved.optimization.networkId).toBe('home')
  await network.selectOption('work')
  await page.getByRole('button',{name:'保存配置',exact:true}).click()
  expect(saved.optimization.networkId).toBe('work')
  expect(await page.evaluate(()=>document.documentElement.scrollWidth>document.documentElement.clientWidth)).toBe(false)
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
        await expect(page.getByLabel('并发数',{exact:true})).toBeHidden()
        await page.locator('summary').filter({hasText:'延迟测试'}).click()
        await expect(page.getByLabel('并发数',{exact:true})).toBeVisible()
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
    await page.locator('summary').filter({hasText:'高级参数'}).click()
    await page.getByLabel('来源缓存最大年龄（小时，0 不限）').fill('24')
    for(const invalid of ['-1','1001','1.5']){
      await limit.fill(invalid)
      expect(await limit.evaluate((el:HTMLInputElement)=>el.checkValidity())).toBe(false)
    }
    for(const value of ['0','5']){
      await limit.fill(value)
      await page.getByRole('button',{name:'保存配置',exact:true}).click()
      await expect(page.getByRole('status')).toHaveText('优选配置已保存')
      expect(saved.optimization.perRegionLimit).toBe(Number(value))
      expect(saved.optimization.sourceCacheMaxAgeHours).toBe(24)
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
  let sources = Array.from({length: 14}, (_, i) => ({
    id: 'fixture-' + i, name: '中转来源 ' + i, kind: 'text', url: '', enabled: true
  }))
  let failSave = true
  await page.route('**/api/config', async route => {
    if (route.request().method() !== 'PATCH') return route.fulfill({json: {...config, sources}})
    if (failSave) {
      failSave = false
      return route.fulfill({status: 409, json: {error: {message: '保存失败，请重试'}}})
    }
    sources = route.request().postDataJSON().sources
    return route.fulfill({json: {config: route.request().postDataJSON()}})
  })
  await page.route('**/api/sources', route => route.fulfill({json:{items:sources,reports:{}}}))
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
  await expect(page.getByRole('status')).toHaveText('来源检查完成：7 个候选')
  await expect(page.getByRole('status')).toBeInViewport({ratio:1})
  await page.getByRole('button', {name:'关闭提示'}).click()
  await expect(page.getByRole('status')).toHaveCount(0)
})
}

test('manual WS cache and forced recheck use distinct requests', async ({page}) => {
  await page.setViewportSize({width:320,height:800})
  const flags:boolean[]=[]
  await page.route('**/api/subscriptions/official/generate', route => {
    const {forceVerify}=route.request().postDataJSON()
    flags.push(forceVerify)
    return route.fulfill({json:{generationReport:{candidates:2,filtered:0,wsPassed:2,wsAttempted:2,wsCached:forceVerify?0:2,nodes:2}}})
  })
  await page.goto('/subscriptions')
  await page.getByLabel('Token',{exact:true}).fill('fixture8')
  await page.getByLabel('确认 Token').fill('fixture8')
  await page.getByRole('button',{name:'保存并进入'}).click()
  await page.getByRole('button',{name:'从已保存 IP 生成'}).click()
  const report=page.getByRole('region',{name:'本次发布检查'})
  await expect(report).toContainText('缓存命中 2')
  await page.getByRole('button',{name:'重新校验并发布'}).click()
  await expect(page.getByRole('status')).toHaveText('已重新校验并发布订阅')
  await expect(report).not.toContainText('缓存命中')
  expect(flags).toEqual([false,true])
  expect(await page.evaluate(()=>document.documentElement.scrollWidth>document.documentElement.clientWidth)).toBe(false)
})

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

for (const width of [320,390,1440]) {
  test(`source diagnostics reject stale cache and hide unsaved URL reports at ${width}px`,async({page},testInfo)=>{
    await page.setViewportSize({width,height:800})
    const source={id:'fixture',name:'本地验证来源 '+ 'long-source-name-'.repeat(8),kind:'text',url:'https://source.example.test/ips',enabled:true}
    let saved={...structuredClone(config),sources:[source]},reads=0
    let report:any={sourceId:source.id,sourceName:source.name,status:'fetched',family:'ipv4',checkedAt:'2026-12-07T12:00:00Z',fetchedAt:'2026-12-07T10:00:00Z',validatedAt:'2026-12-07T12:00:00Z',cacheUsed:false,cacheAgeSeconds:7200,candidateCount:4,invalidEntryCount:1}
    await page.route('**/api/config',route=>{
      if(route.request().method()==='PATCH'){saved={...route.request().postDataJSON(),revision:saved.revision+1};report=null;return route.fulfill({json:{config:saved}})}
      return route.fulfill({json:saved})
    })
    await page.route('**/api/sources',route=>{reads++;return route.fulfill({json:{items:saved.sources,reports:report?{fixture:report}:{}}})})
    await page.route('**/api/sources/fixture/refresh',route=>{
      report={...report,status:'failed',failureCategory:'cache_expired',message:'validated source cache exceeds the configured maximum age',cacheUsed:false,candidateCount:0}
      return route.fulfill({status:422,json:{ok:false,error:{message:report.message},report}})
    })
    await page.goto('/sources')
    const login=async()=>{await page.getByLabel('Token',{exact:true}).fill('fixture8');await page.getByLabel('确认 Token').fill('fixture8');await page.getByRole('button',{name:'保存并进入'}).click()}
    await login()
    const row=page.locator('.source-row')
    await expect(row.locator('.source-report strong')).toHaveText('已抓取 · 4 个候选')
    await row.getByRole('button',{name:'来源检查记录',exact:true}).click()
    const sourceDialog=page.getByRole('dialog',{name:'来源检查记录',exact:true})
    await expect(sourceDialog).toContainText('2 小时')
    await sourceDialog.getByTitle('关闭',{exact:true}).click()
    await row.getByTitle('刷新 '+source.name,{exact:true}).click()
    await expect(row.locator('.source-report strong')).toHaveText('检查失败 · 0 个候选')
    await expect(page.getByRole('alert')).toContainText('configured maximum age')
    await row.getByRole('button',{name:'来源检查记录',exact:true}).click()
    await expect(sourceDialog).toContainText('缓存已过期')
    await sourceDialog.getByTitle('关闭',{exact:true}).click()
    expect(await page.evaluate(()=>document.documentElement.scrollWidth>document.documentElement.clientWidth)).toBe(false)
    await page.screenshot({path:testInfo.outputPath(`source-diagnostics-${width}.png`),fullPage:true})
    const before=reads
    await row.getByLabel('来源 URL').fill('https://changed.example.test/new-ips')
    await expect(row.locator('.source-report')).toHaveCount(0)
    await expect(row.getByTitle('刷新 '+source.name,{exact:true})).toBeDisabled()
    expect(reads).toBe(before)
    await page.getByRole('button',{name:'保存',exact:true}).click()
    await expect(row.getByTitle('刷新 '+source.name,{exact:true})).toBeEnabled()
    await expect(row.locator('.source-report')).toHaveCount(0)
  })

  test(`publication diagnostics survive reload and failed gates preserve published version at ${width}px`,async({page},testInfo)=>{
    await page.setViewportSize({width,height:800})
    let item:any={id:'official',name:'订阅质量验证',profileIds:['official'],family:'dual',scheme:'all',nodeLimit:50,minimumNodes:0,maxResultAgeHours:0,nodeCount:2,currentRevision:'published-before',revision:2}
    const diagnostics={attempts:3,failures:{ws:1},sources:{fixture:{passed:2,failed:1,cancelled:0,attempts:3,failures:{ws:1}}},examples:[{endpoint:'https://[2001:db8:1234:5678:abcd:ef12:3456:789a]:8443',category:'ws'}]}
    const report={candidates:4,filtered:1,wsPassed:2,wsAttempted:3,nodes:2,minimumNodes:0,maxResultAgeHours:0,diagnostics}
    await page.route('**/api/subscriptions',route=>route.fulfill({json:{items:[item]}}))
    await page.route('**/api/subscriptions/official',route=>{item={...route.request().postDataJSON(),revision:item.revision+1};return route.fulfill({json:item})})
    await page.route('**/api/subscriptions/official/publication',route=>route.fulfill({json:{id:'published-before',sortMetric:'tcpMeanMs',subscriptionRevision:1,minimumNodes:0,maxResultAgeHours:0,sources:[],diagnostics:report}}))
    await page.route('**/api/subscriptions/official/generate',route=>route.fulfill({status:422,json:{error:{message:'最低有效节点数不足，保留已发布版本'},report:{...report,wsPassed:0,nodes:0,minimumNodes:2,diagnostics:{...diagnostics,failures:{ws:3},sources:{fixture:{passed:0,failed:3,cancelled:0,attempts:3,failures:{ws:3}}}}}}}))
    const login=async()=>{await page.getByLabel('Token',{exact:true}).fill('fixture8');await page.getByLabel('确认 Token').fill('fixture8');await page.getByRole('button',{name:'保存并进入'}).click()}
    await page.goto('/subscriptions');await login()
    const published=page.locator('details[aria-label="已发布版本检查"]')
    await published.locator('summary').first().click()
    await expect(published).toContainText('WS 通过 2 / 3')
    await page.getByRole('button',{name:'编辑配置'}).click()
    const editor=page.getByRole('dialog',{name:'编辑订阅配置'})
    await editor.getByLabel('最低有效节点数（0 不限）').fill('2')
    await editor.getByLabel('结果最大年龄（小时，0 不限）').fill('24')
    await editor.getByRole('button',{name:'保存配置'}).click()
    await expect(editor).toHaveCount(0)
    expect(item.minimumNodes).toBe(2);expect(item.maxResultAgeHours).toBe(24)
    await page.getByRole('button',{name:'从已保存 IP 生成'}).click()
    await expect(page.getByRole('alert')).toContainText('最低有效节点数不足')
    const attempt=page.getByRole('region',{name:'本次发布检查'})
    await expect(attempt).toContainText('WS 通过 0 / 3')
    await attempt.getByRole('button',{name:'探测统计',exact:true}).click()
    const probeDialog=page.getByRole('dialog',{name:'探测统计',exact:true})
    await expect(probeDialog).toContainText('WebSocket 升级失败：3 次')
    await probeDialog.getByTitle('关闭',{exact:true}).click()
    await expect(published).toContainText('WS 通过 2 / 3')
    await expect(page.getByText('published-before',{exact:true})).toBeVisible()
    expect(item.currentRevision).toBe('published-before')
    expect(await page.evaluate(()=>document.documentElement.scrollWidth>document.documentElement.clientWidth)).toBe(false)
    await page.screenshot({path:testInfo.outputPath(`publication-diagnostics-${width}.png`),fullPage:true})
    await page.reload();await login()
    await published.locator('summary').first().click()
    await expect(published).toContainText('WS 通过 2 / 3')
    await expect(page.getByRole('region',{name:'本次发布检查'})).toHaveCount(0)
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

for(const mode of ['http','denied','blocked','pending','pending-blocked'] as const){
  test(`subscription copy inside modal with ${mode} clipboard`,async({page,context})=>{
    const link='http://panel.example:19199/v2ray?token='+ 'a'.repeat(64)
    await context.grantPermissions(['clipboard-read','clipboard-write'],{origin:'http://127.0.0.1:4173'})
    await page.addInitScript(mode=>{
      if(mode!=='http')Object.defineProperty(navigator,'clipboard',{configurable:true,value:{writeText:()=>mode.startsWith('pending')?new Promise(()=>{}):Promise.reject(new DOMException('Permission denied','NotAllowedError'))}})
      if(mode==='blocked'||mode==='pending-blocked')document.execCommand=()=>false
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
    if(mode==='blocked'||mode==='pending-blocked'){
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
    const reader=await context.newPage()
    try{
      await reader.route('**/api/**',route=>route.fulfill({json:{setupRequired:true}}))
      await reader.goto('http://127.0.0.1:4173/')
      await expect.poll(()=>reader.evaluate(()=>navigator.clipboard.readText())).toBe(link)
      await page.bringToFront()
      await links.getByTitle('复制 Mihomo YAML').click()
      await reader.bringToFront()
      await expect.poll(()=>reader.evaluate(()=>navigator.clipboard.readText())).toBe(link.replace('/v2ray?','/clash?'))
      await page.bringToFront()
      await links.getByTitle('复制 V2Ray Base64').click()
      await reader.bringToFront()
      await expect.poll(()=>reader.evaluate(()=>navigator.clipboard.readText())).toBe(link)
    }finally{await reader.close()}
  })
}

for(const width of [320,390,1440]){
test(`v2rayNG import is a named subscription link with the exact encoded URL at ${width}px`,async({page},testInfo)=>{
  await page.setViewportSize({width,height:800})
  const link='https://panel.example/v2ray?token='+ 'a'.repeat(64)+'&format=v2ray'
  const name='EdgePick official #1'
  await page.route('**/api/subscriptions',route=>route.fulfill({json:{items:[{id:'official',name,profileIds:['official'],family:'dual',scheme:'all',nodeLimit:50,nodeCount:11,currentRevision:'published',revision:2}]}}))
  await page.route('**/api/subscriptions/official/links',route=>route.fulfill({json:{links:{v2ray:link}}}))
  await page.route('**/api/clients',route=>route.fulfill({json:{items:[{id:'v2rayng',name:'v2rayNG',platforms:['Android'],format:'v2ray',scheme:'v2rayng://install-sub?url={url}#{name}'}]}}))
  await page.goto('/subscriptions')
  await page.getByLabel('Token',{exact:true}).fill('fixture8')
  await page.getByLabel('确认 Token').fill('fixture8')
  await page.getByRole('button',{name:'保存并进入'}).click()
  await page.getByRole('button',{name:'获取链接',exact:true}).click()
  const client=page.getByRole('dialog',{name:'订阅地址',exact:true}).locator('.client-item')
  const button=client.getByRole('link',{name:'导入',exact:true})
  await expect(button).toBeVisible()
  await page.mouse.move(0,0)
  const buttonStyle=await client.getByRole('button',{name:'复制链接',exact:true}).evaluate(el=>{const s=getComputedStyle(el);return {background:s.backgroundColor,border:s.border,radius:s.borderRadius,padding:s.padding,color:s.color,shadow:s.boxShadow}})
  expect(await button.evaluate(el=>{const s=getComputedStyle(el);return {background:s.backgroundColor,border:s.border,radius:s.borderRadius,padding:s.padding,color:s.color,shadow:s.boxShadow}})).toEqual(buttonStyle)
  expect(await button.evaluate(el=>el.getBoundingClientRect().height)).toBeGreaterThanOrEqual(44)
  const uri=new URL((await button.getAttribute('href'))!)
  expect(uri.protocol).toBe('v2rayng:')
  expect(uri.hostname).toBe('install-sub')
  expect(uri.searchParams.get('url')).toBe(link)
  expect(decodeURIComponent(uri.hash.slice(1))).toBe(name)
  expect(await page.getByRole('alert').count()).toBe(0)
  expect(await page.evaluate(()=>document.documentElement.scrollWidth>document.documentElement.clientWidth)).toBe(false)
  await button.scrollIntoViewIfNeeded()
  await page.screenshot({path:testInfo.outputPath(`v2rayng-import-${width}.png`),fullPage:true,animations:'disabled'})
})
}
