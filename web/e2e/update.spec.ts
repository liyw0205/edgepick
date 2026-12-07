import { expect, test, type Page } from '@playwright/test'

const task = { id: 'update-fixture', version: 'v0.2.0', phase: 'downloading', startedAt: '2026-12-06T00:00:00Z', downloadedBytes: 1048576, totalBytes: 4194304 }

async function fixture(page: Page) {
  const data = {
    state: {} as any,
    runtime: { version: 'v0.1.0', instanceId: 'old-process', port: 19199 },
    setupRequired: true, stall: false, offline: false, stateRequests: 0,
    installation: undefined as any, configWrites: 0,
  }
  await page.route('**/readyz', route => route.fulfill({ json: { ready: true } }))
  await page.route('**/api/**', async route => {
    const request = route.request(), path = new URL(request.url()).pathname.slice(5)
    const json = (body: any) => route.fulfill({ json: body })
    if (path === 'auth/state') return json({ setupRequired: data.setupRequired })
    if (path.startsWith('auth/')) { data.setupRequired = false; return json({ csrf: 'fixture' }) }
    if (path === 'status') return json(data.runtime)
    if (path === 'config') {
      if (request.method() === 'PATCH') data.configWrites++
      return json({ revision: 1, update: { channel: 'auto' }, edgetunnel: { host: '' }, server: { port: 19199 } })
    }
    if (path === 'jobs') return json({ items: [] })
    if (path === 'overview') return json({})
    if (path === 'update/state') {
      data.stateRequests++
      if (data.stall) return
      if (data.offline) return route.abort('connectionrefused')
      return json(data.state)
    }
    if (path === 'update/sources') return json({ items: [{ id: 'direct', name: 'GitHub 直连' }, { id: 'ghfast', name: 'ghfast.top' }] })
    if (path === 'update') {
      expect(new URL(request.url()).searchParams.has('source')).toBe(false)
      return json({ current: data.runtime.version, latest: 'v0.2.0', channel: 'stable', target: 'linux-arm64', checkedAt: new Date().toISOString(), notes: '中文更新说明', available: data.runtime.version !== 'v0.2.0', installable: data.runtime.version !== 'v0.2.0', state: data.state })
    }
    if (path === 'update/install') {
      data.installation = request.postDataJSON()
      data.state = { ...task }
      return json(data.state)
    }
    if (path === 'events') return route.fulfill({ contentType: 'text/event-stream', body: ': fixture\n\n' })
    return route.fulfill({ status: 404, json: {} })
  })
  return data
}

async function openUpdate(page: Page) {
  await page.goto('/update')
  await page.getByLabel('Token', { exact: true }).fill('fixture8')
  await page.getByLabel('确认 Token').fill('fixture8')
  await page.getByRole('button', { name: '保存并进入' }).click()
  await expect(page.getByRole('heading', { name: '程序更新', exact: true })).toBeVisible()
}

async function install(page: Page) {
  await page.getByRole('button', { name: '检查更新', exact: true }).click()
  await page.getByRole('button', { name: '安装 v0.2.0', exact: true }).click()
  page.once('dialog', dialog => dialog.accept())
  await page.getByRole('button', { name: '下载并安装 v0.2.0', exact: true }).click()
  await expect(page.getByRole('progressbar', { name: '发行包下载进度' })).toHaveAttribute('value', '25')
}

for (const width of [320, 390, 1440]) {
  test(`real byte progress and unknown totals fit at ${width}px`, async ({ page }, testInfo) => {
    const data = await fixture(page)
    data.state = { ...task }
    await page.setViewportSize({ width, height: 800 })
    await openUpdate(page)
    const progress = page.getByRole('progressbar', { name: '发行包下载进度' })
    await expect(progress).toHaveAttribute('value', '25')
    await expect(page.locator('.update-download')).toContainText('1.00 MiB / 4.00 MiB')
    expect(await progress.evaluate(el => el.getBoundingClientRect().width)).toBeGreaterThan(100)
    expect(await page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth)).toBe(false)
    await page.screenshot({ path: testInfo.outputPath(`download-progress-${width}.png`), fullPage: true })
    data.state = { ...task, downloadedBytes: 2097152, totalBytes: 0 }
    await expect(progress).not.toHaveAttribute('value')
    await expect(page.locator('.update-download')).toContainText('总大小未知')
    data.state = { ...task, downloadedBytes: 4194304, phase: 'verifying' }
    await expect(progress).toHaveAttribute('value', '100')
  })
}

test('download source survives navigation and reload without changing server settings', async ({ page }) => {
  const data = await fixture(page)
  await openUpdate(page)
  await page.getByRole('button', { name: '下载源', exact: true }).click()
  const dialog = page.getByRole('dialog', { name: '下载源', exact: true })
  await dialog.getByRole('radio', { name: /ghfast.top/ }).check()
  await dialog.getByTitle('关闭', { exact: true }).click()
  await page.getByRole('navigation').getByRole('button', { name: '概览', exact: true }).click()
  await page.getByRole('navigation').getByRole('button', { name: '程序更新', exact: true }).click()
  await page.getByRole('button', { name: '下载源', exact: true }).click()
  await expect(dialog.getByRole('radio', { name: /ghfast.top/ })).toBeChecked()
  await page.reload()
  await page.getByRole('button', { name: '下载源', exact: true }).click()
  await expect(dialog.getByRole('radio', { name: /ghfast.top/ })).toBeChecked()
  await dialog.getByTitle('关闭', { exact: true }).click()
  await install(page)
  expect(data.installation).toEqual({ version: 'v0.2.0', configRevision: 1, source: 'ghfast' })
  expect(data.configWrites).toBe(0)
})

test('removed remembered source falls back to direct', async ({ page }) => {
  await fixture(page)
  await page.addInitScript(() => localStorage.setItem('edgepick-download-source', 'removed-mirror'))
  await openUpdate(page)
  await page.getByRole('button', { name: '下载源', exact: true }).click()
  await expect(page.getByRole('radio', { name: /GitHub 直连/ })).toBeChecked()
})

test('blocked browser storage does not prevent using the updater', async ({ page }) => {
  await fixture(page)
  await page.addInitScript(() => {
    Storage.prototype.getItem = () => { throw new Error('Storage blocked') }
    Storage.prototype.setItem = () => { throw new Error('Storage blocked') }
  })
  await openUpdate(page)
  await page.getByRole('button', { name: '下载源', exact: true }).click()
  await expect(page.getByRole('radio', { name: /GitHub 直连/ })).toBeChecked()
  await page.getByRole('radio', { name: /ghfast.top/ }).check()
})

test('restart refreshes immediately only after the same task succeeds on the new service', async ({ page }) => {
  const data = await fixture(page)
  await openUpdate(page)
  await install(page)
  let reloads = 0
  page.on('framenavigated', frame => { if (frame === page.mainFrame()) reloads++ })
  data.state = { ...task, phase: 'restarting', downloadedBytes: task.totalBytes }
  await expect(page.locator('.reconnect-message')).toContainText('正在重新连接服务')
  data.state = { ...data.state, phase: 'succeeded' }
  await expect(page.locator('.update-download')).toHaveCount(0)
  await page.waitForTimeout(1200)
  expect(reloads).toBe(0)
  data.runtime = { ...data.runtime, version: 'v0.2.0', instanceId: 'new-process' }
  await expect.poll(() => reloads, { timeout: 2000 }).toBe(1)
  await expect(page.getByRole('heading', { name: '程序更新', exact: true })).toBeVisible()
  await expect(page.locator('.sidebar-bottom')).toContainText('v0.2.0')
  await page.waitForTimeout(1200)
  expect(reloads).toBe(1)
})

test('a replacement already running when the update page opens is confirmed without a reload loop', async ({ page }) => {
  const data = await fixture(page)
  data.state = { ...task, phase: 'restarting' }
  data.runtime = { ...data.runtime, version: 'v0.2.0', instanceId: 'new-process' }
  await openUpdate(page)
  let reloads = 0
  page.on('framenavigated', frame => { if (frame === page.mainFrame()) reloads++ })
  data.state = { ...task, phase: 'succeeded' }
  await expect.poll(() => reloads, { timeout: 2000 }).toBe(1)
  await expect(page.getByRole('heading', { name: '程序更新', exact: true })).toBeVisible()
  await page.waitForTimeout(1200)
  expect(reloads).toBe(1)
})

test('a different task cannot trigger a refresh', async ({ page }) => {
  const data = await fixture(page)
  data.state = { ...task, phase: 'restarting' }
  await openUpdate(page)
  let reloads = 0
  page.on('framenavigated', frame => { if (frame === page.mainFrame()) reloads++ })
  data.state = { ...task, id: 'another-task', phase: 'succeeded' }
  data.runtime = { ...data.runtime, version: 'v0.2.0', instanceId: 'new-process' }
  await page.waitForTimeout(1000)
  expect(reloads).toBe(0)
})

test('rollback and failure show their cause instead of refreshing the old service', async ({ page }) => {
  const data = await fixture(page)
  data.state = { ...task, phase: 'restarting' }
  await openUpdate(page)
  let reloads = 0
  page.on('framenavigated', frame => { if (frame === page.mainFrame()) reloads++ })
  data.offline = true
  await expect.poll(() => data.stateRequests).toBeGreaterThan(1)
  data.offline = false
  data.state = { ...task, phase: 'rolled_back', error: 'new service failed health checks; previous executable restored' }
  await expect(page.locator('.toast.alert')).toContainText('已恢复旧版本：new service failed health checks')
  await expect(page.locator('.reconnect-message')).toHaveCount(0)
  expect(reloads).toBe(0)
})

test('a stalled backend times out at 10 seconds and a manual retry can reconnect', async ({ page }) => {
  const data = await fixture(page)
  data.state = { ...task, phase: 'restarting' }
  await openUpdate(page)
  data.stall = true
  await expect(page.locator('.reconnect-message')).toContainText('正在重新连接服务')
  const start = Date.now()
  await expect(page.locator('.toast.alert')).toContainText('重连超时（10 秒）', { timeout: 12000 })
  expect(Date.now() - start).toBeLessThan(11000)
  const requests = data.stateRequests
  await page.waitForTimeout(600)
  expect(data.stateRequests).toBe(requests)
  let reloads = 0
  page.on('framenavigated', frame => { if (frame === page.mainFrame()) reloads++ })
  data.stall = false
  data.state = { ...task, phase: 'succeeded' }
  data.runtime = { ...data.runtime, version: 'v0.2.0', instanceId: 'new-process' }
  await page.getByRole('button', { name: '重试连接', exact: true }).click()
  await expect.poll(() => reloads, { timeout: 2000 }).toBe(1)
  await expect(page.getByRole('heading', { name: '程序更新', exact: true })).toBeVisible()
})

test('the restart deadline does not limit long downloads', async ({ page }) => {
  const data = await fixture(page)
  data.state = { ...task }
  await openUpdate(page)
  await page.clock.install()
  await page.clock.fastForward(12000)
  await expect(page.getByRole('progressbar')).toHaveAttribute('value', '25')
  await expect(page.getByText(/重连超时/)).toHaveCount(0)
  await expect(page.locator('.reconnect-message')).toHaveCount(0)
})

test('leaving the update page cancels restart polling and timeout notifications', async ({ page }) => {
  const data = await fixture(page)
  data.state = { ...task, phase: 'restarting' }
  await openUpdate(page)
  data.stall = true
  await expect.poll(() => data.stateRequests).toBeGreaterThan(1)
  await page.getByRole('navigation').getByRole('button', { name: '概览', exact: true }).click()
  const requests = data.stateRequests
  await page.clock.install()
  await page.clock.fastForward(12000)
  await expect(page.getByRole('heading', { name: '概览', exact: true })).toBeVisible()
  await expect(page.getByText(/重连超时/)).toHaveCount(0)
  expect(data.stateRequests).toBe(requests)
})
