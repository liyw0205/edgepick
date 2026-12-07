import { expect, test } from '@playwright/test'

for (const width of [320, 390, 1440]) {
  test(`history cleanup lists, confirms and removes selected data at ${width}px`, async ({ page }, testInfo) => {
    await page.setViewportSize({ width, height: 800 })
    const config = { revision: 1, server: { bind: '0.0.0.0', port: 19199 }, edgetunnel: { host: '', wsPath: '/', serverName: '' }, optimization: { activeProfile: 'official' } }
    const entries = [
      { id: 'result:official:20261205T010000-aaaaaaaaaaaa', kind: 'result', label: '官方优选 · 20261205', profileId: 'official', createdAt: '2026-12-05T01:00:00Z', bytes: 4096 },
      { id: 'subscription:official:20261205T020000-bbbbbbbbbbbb', kind: 'subscription', label: '订阅发布 · official', createdAt: '2026-12-05T02:00:00Z', bytes: 1024 },
      { id: 'update:cccccccccccccccccccccccc', kind: 'update', label: '更新临时文件 · cccccccc', createdAt: '2026-12-04T02:00:00Z', bytes: 8192 },
    ]
    let setupRequired = true
    let failHistoryScan = false
    const deleted: string[] = []
    await page.route('**/api/**', async route => {
      const url = new URL(route.request().url())
      const path = url.pathname.replace('/api/', '')
      const json = (body: unknown) => route.fulfill({ json: body })
      if (path === 'auth/state') return json({ setupRequired })
      if (path === 'auth/setup') { setupRequired = false; return json({ csrf: 'fixture' }) }
      if (path === 'auth/session') return json({ csrf: 'fixture' })
      if (path === 'status') return json({ version: 'test', instanceId: 'fixture', port: 19199 })
      if (path === 'config') return json(config)
      if (path === 'storage/retention') return json({preview:{items:[],bytes:0,token:'preview'},lastRun:{}})
      if (path === 'jobs') return json({ items: [] })
      if (path === 'storage/history' && route.request().method() === 'GET') {
        if (failHistoryScan) return route.fulfill({ status: 500, json: { error: { message: 'fixture scan failed' } } })
        return json({ items: entries.filter(item => !deleted.includes(item.id)), totalBytes: 13212 })
      }
      if (path.startsWith('storage/history/') && route.request().method() === 'DELETE') {
        deleted.push(decodeURIComponent(path.slice('storage/history/'.length)))
        return json({ ok: true })
      }
      if (path === 'events') return route.fulfill({ contentType: 'text/event-stream', body: ': fixture\n\n' })
      return route.fulfill({ status: 404, json: { error: { message: `unexpected route ${path}` } } })
    })
    await page.goto('/storage')
    await page.getByLabel('Token', { exact: true }).fill('fixture8')
    await page.getByLabel('确认 Token').fill('fixture8')
    await page.getByRole('button', { name: '保存并进入' }).click()
    await expect(page.getByRole('heading', { name: '历史数据' })).toBeVisible()
    await expect(page.getByRole('list', { name: '可清理的历史数据' }).getByRole('listitem')).toHaveCount(3)
    await page.getByLabel('选择 订阅发布 · official').check()
    await page.getByRole('button', { name: /删除所选 1/ }).click()
    const dialog = page.getByRole('dialog', { name: '删除历史数据' })
    await expect(dialog).toContainText('将删除 1 项，共 1.0 KiB')
    await dialog.getByRole('button', { name: '确认删除' }).click()
    await expect(page.getByRole('list', { name: '可清理的历史数据' }).getByRole('listitem')).toHaveCount(2)
    expect(deleted).toEqual([entries[1].id])
    await page.getByLabel('类别').selectOption('update')
    await expect(page.getByRole('list', { name: '可清理的历史数据' }).getByRole('listitem')).toHaveCount(1)
    expect(await page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth)).toBe(false)
    await page.screenshot({ path: testInfo.outputPath(`storage-${width}.png`), fullPage: true, animations: 'disabled' })
    failHistoryScan = true
    await page.getByRole('button', { name: '重新扫描' }).click()
    await expect(page.getByText('历史数据未能完整扫描')).toBeVisible()
    await expect(page.getByRole('list', { name: '可清理的历史数据' })).toHaveCount(0)
  })
}
