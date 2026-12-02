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
      if (view === 'subscriptions') await expect(page.getByLabel('订阅名称', { exact: true })).toHaveValue('EdgePick official')
      if (view === 'schedules') await expect(page.getByText('暂无计划任务')).toBeVisible()
      const overflow = await page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth)
      expect(overflow, `${view} overflows at ${width}px`).toBe(false)
      if (['subscriptions','update'].includes(view)) {await page.evaluate(()=>window.scrollTo(0,0));await page.screenshot({path:test.info().outputPath(`${view}-${width}.png`),fullPage:true,animations:'disabled'})}
    }
  })
}
