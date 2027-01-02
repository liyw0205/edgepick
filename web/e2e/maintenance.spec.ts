import { expect, test } from '@playwright/test'

const baseConfig = { revision: 2, server: { bind: '0.0.0.0', port: 19200 }, edgetunnel: { host: '', wsPath: '/', serverName: '' }, optimization: { activeProfile: 'official' }, update: { channel: 'auto' } }

async function setup(page: any, routeExtra: (path: string, route: any) => any) {
  await page.route('**/api/**', async (route: any) => {
    const path = new URL(route.request().url()).pathname.replace('/api/', '')
    if (await routeExtra(path, route)) return
    const json = (value: any) => route.fulfill({ json: value })
    if (path === 'auth/state') return json({ setupRequired: true })
    if (path === 'auth/setup' || path === 'auth/session') return json({ csrf: 'fixture' })
    if (path === 'config') return json(structuredClone(baseConfig))
    if (path === 'status') return json({ version: 'test', instanceId: 'old', port: 19199, dataDir: '/tmp/fixture' })
    if (path === 'jobs' || path === 'storage/history') return json({ items: [] })
    if (path === 'health') return json({ items: {} })
    if (path === 'service/autostart') return json({ scope: '' })
    if (path === 'service/restart') return json({ state: {}, required: false, instanceId: 'old', configRevision: 2, bind: '0.0.0.0', port: 19200 })
    if (path === 'events') return route.fulfill({ contentType: 'text/event-stream', body: ': fixture\n\n' })
    return json({})
  })
}

async function login(page: any, path: string) {
  await page.goto(path)
  await page.getByLabel('Token', { exact: true }).fill('fixture8')
  await page.getByLabel('确认 Token').fill('fixture8')
  await page.getByRole('button', { name: '保存并进入' }).click()
}

for (const width of [320, 390, 1440]) {
  test(`listener restart confirms matching instance and retention preview at ${width}px`, async ({ page }, info) => {
    await page.setViewportSize({ width, height: 850 })
    let requested = false, ready = false, requestCount = 0, saved: any, clean = false
    const state = { id: 'restart-fixture', phase: 'prepared', previousInstanceId: 'old', configRevision: 2, previous: { bind: '0.0.0.0', port: 19199 }, target: { bind: '0.0.0.0', port: 19200 } }
    const previewItem = { id: 'result:official:old', kind: 'result', label: '官方历史', bytes: 4096, createdAt: '2026-01-01T00:00:00Z' }
    await setup(page, async (path, route) => {
      if (path === 'service/restart') {
        if (route.request().method() === 'POST') { expect(route.request().postDataJSON()).toEqual({ configRevision: 2 }); requestCount++; requested = true; await route.fulfill({ status: 202, json: { state, reconnectUrl: 'http://127.0.0.1:19200/settings' } }); return true }
        await route.fulfill({ json: { state: requested ? { ...state, phase: 'succeeded', instanceId: 'new' } : {}, instanceId: ready ? 'new' : 'old', configRevision: 2, bind: '0.0.0.0', port: ready ? 19200 : 19199, required: !ready, reconnectUrl: '' } }); return true
      }
      if (path === 'config' && route.request().method() === 'PATCH') { saved = route.request().postDataJSON(); await route.fulfill({ json: { config: { ...baseConfig, revision: 3, retention: saved.retention } } }); return true }
      if (path === 'storage/retention') {
        if (route.request().method() === 'POST') { expect(route.request().postDataJSON()).toEqual({ configRevision: 3, token: 'reviewed' }); clean = true; await route.fulfill({ json: { removed: 1, bytes: 4096, checkedAt: new Date().toISOString() } }); return true }
        await route.fulfill({ json: { preview: { items: clean ? [] : [previewItem], bytes: clean ? 0 : 4096, token: 'reviewed' }, lastRun: {} } }); return true
      }
      return false
    })
    await login(page, '/settings')
    await page.getByRole('button', { name: '重启并应用', exact: true }).click()
    await expect(page.getByText('等待服务重连', { exact: true })).toBeVisible()
    await expect(page.getByText('新监听已生效', { exact: true })).toHaveCount(0)
    await expect(page.getByRole('link', { name: '打开管理地址' })).toHaveAttribute('href', 'http://127.0.0.1:19200/settings')
    ready = true
    await expect(page.getByText('新监听已生效', { exact: true })).toBeVisible()
    expect(requestCount).toBe(1)
    expect(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth)).toBe(false)
    await page.screenshot({ path: info.outputPath(`listener-${width}.png`), fullPage: true })
    await page.goto('/storage')
    await page.getByLabel('Token', { exact: true }).fill('fixture8')
    await page.getByLabel('确认 Token').fill('fixture8')
    await page.getByRole('button', { name: '保存并进入' }).click()
    await expect(page.getByRole('button', { name: '保存保留策略' })).toBeEnabled()
    await page.getByRole('switch', { name: '启用自动清理' }).check()
    await page.getByLabel('每个配置保留历史快照').fill('5')
    await page.getByRole('button', { name: '保存保留策略' }).click()
    expect(saved.retention).toMatchObject({ enabled: true, keepRuns: 5, keepPublications: 10, minAgeDays: 30 })
    await page.getByRole('button', { name: '清理预览项目' }).click()
    await page.getByRole('dialog', { name: '执行保留策略' }).getByRole('button', { name: '确认清理' }).click()
    await expect(page.getByText('0 项可清理 · 0.00 MiB', { exact: true })).toBeVisible()
    expect(clean).toBe(true)
    await expect(page.getByRole('status')).toHaveText('已清理 1 项')
    expect(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth)).toBe(false)
    await page.screenshot({ path: info.outputPath(`retention-${width}.png`), fullPage: true })
  })
}

test('health checks use saved revision, retain diagnostics and cancel', async ({ page }) => {
  let running = false, cancelled = false, calls = 0
  await setup(page, async (path, route) => {
    if (path !== 'health') return false
    if (route.request().method() === 'POST') { expect(route.request().postDataJSON()).toEqual({ profileId: 'official', configRevision: 2 }); running = true; calls++ }
    if (route.request().method() === 'DELETE') { running = false; cancelled = true }
    await route.fulfill({ json: { items: calls ? { official: { id: 'check', state: cancelled ? 'cancelled' : running ? 'running' : 'degraded', startedAt: new Date().toISOString(), total: 10, passed: 1, failed: 1, unfinished: 8, diagnostics: { attempts: 2, failures: { tls: 1 }, sources: {}, examples: [] } } } : {} } }); return true
  })
  await login(page, '/settings')
  await expect(page.getByRole('switch', { name: '启用周期健康检查' })).not.toBeChecked()
  await page.getByRole('button', { name: '检查官方端点' }).click()
  await expect(page.getByRole('button', { name: '检查中转端点' })).toBeDisabled()
  await page.getByRole('button', { name: '取消健康检查' }).click()
  await expect(page.getByText('已取消', { exact: true })).toBeVisible()
  expect(calls).toBe(1)
  await page.getByRole('button',{name:'探测统计',exact:true}).click()
  await expect(page.getByText('请求样本：2 次')).toBeVisible()
})

const restartState = { id: 'listener-test', phase: 'restarting', previousInstanceId: 'old', configRevision: 2, previous: { bind: '0.0.0.0', port: 19199 }, target: { bind: '0.0.0.0', port: 19200 } }
const oldListener = { state: {}, instanceId: 'old', configRevision: 2, bind: '0.0.0.0', port: 19199, required: true, reconnectUrl: '' }

for (const phase of ['rolled_back', 'failed']) {
  test(`listener restart displays ${phase} without claiming success`, async ({ page }) => {
    let started = false
    await setup(page, async (path, route) => {
      if (path !== 'service/restart') return false
      if (route.request().method() === 'POST') {
        started = true
        await route.fulfill({ status: 202, json: { state: restartState, reconnectUrl: '' } })
      } else {
        await route.fulfill({ json: started ? { ...oldListener, configRevision: 3, instanceId: 'recovered', required: false, state: { ...restartState, phase, instanceId: 'recovered', error: 'target port is occupied', recoveryPending: phase === 'failed' } } : oldListener })
      }
      return true
    })
    await login(page, '/settings')
    await page.getByRole('button', { name: '重启并应用', exact: true }).click()
    await expect(page.getByText('target port is occupied', { exact: true })).toBeVisible()
    await expect(page.getByText('新监听已生效', { exact: true })).toHaveCount(0)
    if (phase === 'rolled_back') await expect(page.getByText('已恢复原监听', { exact: true })).toBeVisible()
    else await expect(page.getByRole('button', { name: '重新检查', exact: true })).toBeVisible()
  })
}

test('listener timeout preserves manual confirmation when terminal state does not match runtime', async ({ page }) => {
  let started = false, ready = false, requests = 0
  await setup(page, async (path, route) => {
    if (path !== 'service/restart') return false
    if (route.request().method() === 'POST') {
      started = true
      await route.fulfill({ status: 202, json: { state: restartState, reconnectUrl: '' } })
    } else {
      requests++
      await route.fulfill({ json: started ? { ...oldListener, instanceId: ready ? 'new' : 'old', port: 19200, required: false, state: { ...restartState, phase: 'succeeded', instanceId: 'new' } } : oldListener })
    }
    return true
  })
  await login(page, '/settings')
  await page.clock.install()
  await page.getByRole('button', { name: '重启并应用', exact: true }).click()
  await expect.poll(() => requests).toBeGreaterThan(1)
  await expect(page.getByText('新监听已生效', { exact: true })).toHaveCount(0)
  await page.clock.fastForward(80000)
  await expect(page.getByText('尚未确认服务恢复', { exact: true })).toBeVisible()
  const stopped = requests
  await page.clock.fastForward(5000)
  expect(requests).toBe(stopped)
  await expect(page.getByRole('button', { name: '重新检查', exact: true })).toBeVisible()
  ready = true
  await page.getByRole('button', { name: '重新检查', exact: true }).click()
  await expect(page.getByText('新监听已生效', { exact: true })).toBeVisible()
})

test('leaving settings ignores a late restart submission response', async ({ page }) => {
  let held: any, requests = 0
  await setup(page, async (path, route) => {
    if (path !== 'service/restart') return false
    if (route.request().method() === 'POST') held = route
    else { requests++; await route.fulfill({ json: oldListener }) }
    return true
  })
  await login(page, '/settings')
  await page.getByRole('button', { name: '重启并应用', exact: true }).click()
  await expect.poll(() => !!held).toBe(true)
  await page.getByRole('navigation').getByRole('button', { name: '概览', exact: true }).click()
  await expect(page.locator('.page-heading h1')).toHaveText('概览')
  const stopped = requests
  await held.fulfill({ status: 202, json: { state: restartState, reconnectUrl: '' } })
  await page.waitForTimeout(1200)
  expect(requests).toBe(stopped)
  await expect(page.getByRole('alert')).toHaveCount(0)
})

test('leaving settings cancels active listener polling and its deadline', async ({ page }) => {
  let requests = 0
  await setup(page, async (path, route) => {
    if (path !== 'service/restart') return false
    requests++
    await route.fulfill({ json: { ...oldListener, state: restartState } })
    return true
  })
  await login(page, '/settings')
  await expect.poll(() => requests).toBeGreaterThan(1)
  await page.getByRole('navigation').getByRole('button', { name: '概览', exact: true }).click()
  await expect(page.locator('.page-heading h1')).toHaveText('概览')
  const stopped = requests
  await page.clock.install()
  await page.clock.fastForward(80000)
  expect(requests).toBe(stopped)
  await expect(page.getByText('尚未确认服务恢复', { exact: true })).toHaveCount(0)
})

test('a confirmed listener restart does not block applying a newer saved configuration', async ({ page }) => {
  let cfg = structuredClone(baseConfig), started = false
  await setup(page, async (path, route) => {
    if (path === 'config') {
      if (route.request().method() === 'PATCH') {
        cfg = { ...route.request().postDataJSON(), revision: 3 }
        await route.fulfill({ json: { config: cfg, restartRequired: true } })
      } else await route.fulfill({ json: cfg })
      return true
    }
    if (path !== 'service/restart') return false
    if (route.request().method() === 'POST') {
      expect(route.request().postDataJSON()).toEqual({ configRevision: 3 })
      started = true
      await route.fulfill({ status: 202, json: { state: { ...restartState, id: 'next', configRevision: 3 }, reconnectUrl: '' } })
    } else {
      await route.fulfill({ json: { ...oldListener, configRevision: cfg.revision, instanceId: started ? 'next-instance' : 'new', port: started ? 19300 : 19200, required: cfg.revision === 3 && !started, state: started ? { ...restartState, id: 'next', phase: 'succeeded', configRevision: 3, previousInstanceId: 'new', instanceId: 'next-instance', target: { bind: '0.0.0.0', port: 19300 } } : { ...restartState, phase: 'succeeded', instanceId: 'new' } } })
    }
    return true
  })
  await login(page, '/settings')
  await expect(page.getByText('新监听已生效', { exact: true })).toBeVisible()
  await page.getByLabel('端口', { exact: true }).fill('19300')
  await page.getByRole('button', { name: '保存配置', exact: true }).click()
  await expect(page.getByRole('button', { name: '重启并应用', exact: true })).toBeVisible()
  await expect(page.getByText('等待服务重连', { exact: true })).toHaveCount(0)
  await page.getByRole('button', { name: '重启并应用', exact: true }).click()
  await expect(page.getByText('新监听已生效', { exact: true })).toBeVisible()
  expect(started).toBe(true)
})
