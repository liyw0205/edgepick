import { expect, test } from '@playwright/test'

const config = {
  schemaVersion: 1, revision: 1,
  server: { bind: '0.0.0.0', port: 19199, publicBaseUrl: '' },
  edgetunnel: { host: 'long-hostname-for-responsive-layout.example.com', wsPath: '/very-long-path?ed=2560&key='+ 'x'.repeat(120), serverName: '' }, uuidConfigured: false,
  optimization: { activeProfile: 'official', workers: 64, samples: 3, connectTimeoutMs: 2000, probeTimeoutMs: 5000, topN: 50, maxLossPercent: 0, sortMetric: 'tcpMeanMs', verifyWsBeforePublish: true, candidateLimitPerFamily: 8192 },
  profiles: { official: { family: 'ipv4', httpPorts: [], httpsPorts: [443, 8443], sourceIds: ['official-v4', 'official-v6'], respectDeclaredPorts: true }, relay: { family: 'ipv4', httpPorts: [], httpsPorts: [443, 8443], sourceIds: ['builtin-relay'], respectDeclaredPorts: true } },
  sources: [],
}

test.beforeEach(async ({ page }) => {
  await page.route('**/api/**', async route => {
    const request = route.request()
    const path = new URL(request.url()).pathname.replace('/api/', '')
    const json = (body: unknown, status = 200) => route.fulfill({ status, contentType: 'application/json', body: JSON.stringify(body) })
    if (path === 'auth/state') return json({ setupRequired: true })
    if (path === 'auth/setup' || path === 'auth/session') return json({ csrf: 'csrf-fixture', expires: new Date(Date.now() + 86400000).toISOString() })
    if (path === 'status') return json({ version: 'test', instanceId: 'fixture', startedAt: new Date().toISOString(), port: 19199, configuredPort: 19199, activeProfile: 'official', setupRequired: false, dataDir: '/tmp/.cfip', activeJob: '' })
    if (path === 'config') return request.method() === 'PATCH' ? json({ config, restartRequired: false }) : json(config)
    if (path === 'jobs') return json({ items: [] })
    if (path === 'overview') return json({ resultCount:0 })
    if (path.startsWith('results')) return json({ items: [{ip:'2001:db8:1234:5678:abcd:ef12:3456:789a',port:8443,scheme:'https',tcpMeanMs:20,lossPercent:0,colo:'HKG',wsVerified:true}], history: [], total: 1 })
    if (path === 'subscriptions') return json({ items: [{ id: 'official', name: 'EdgePick official', profileIds: ['official'], family: 'dual', scheme: 'all', nodeLimit: 50, revision: 1, nodeCount: 0, currentRevision: '' }] })
    if (path === 'clients') return json({ items: [] })
    if (path === 'sources') return json({ items: [] })
    if (path === 'schedules') return json({ items: [] })
    if (path === 'update/state') return json({})
    if (path === 'update') return json({ current:'v0.1.0',latest:'v0.2.0',target:'linux-amd64',available:true,installable:true,notes:'Fixture release notes',state:{} })
    if (path === 'events') return route.fulfill({ status: 200, contentType: 'text/event-stream', body: ': fixture\n\n' })
    return json({ error: { message: `unhandled fixture route ${path}` } }, 404)
  })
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
      }
      if (view === 'schedules') await expect(page.getByText('暂无计划任务')).toBeVisible()
      const overflow = await page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth)
      expect(overflow, `${view} overflows at ${width}px`).toBe(false)
      if (['subscriptions','update'].includes(view)) {await page.evaluate(()=>window.scrollTo(0,0));await page.screenshot({path:test.info().outputPath(`${view}-${width}.png`),fullPage:true,animations:'disabled'})}
    }
  })
}

test('source editor keeps failures visible and success follows the viewport', async ({page}, testInfo) => {
  await page.setViewportSize({width: 390, height: 460})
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

  const opener = page.getByRole('button', {name:'添加来源', exact:true})
  await expect(opener).toBeVisible()
  const height = await page.evaluate(() => document.documentElement.scrollHeight)
  await opener.click()
  const dialog = page.getByRole('dialog', {name:'添加中转来源'})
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
  expect(calls).toEqual(['generate','generate','links'])
  await page.getByRole('button', {name:'获取链接',exact:true}).click()
  await expect.poll(() => linkRequests).toBe(2)
  expect(attempts).toBe(2)
})
