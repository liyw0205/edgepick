import { expect, test } from '@playwright/test'

for (const width of [320, 390, 1440]) {
  test(`result exports preserve filters, custom ports and history at ${width}px`, async ({ page }, testInfo) => {
    await page.setViewportSize({ width, height: 800 })
    const config = { revision: 1, server: { bind: '0.0.0.0', port: 19199 }, edgetunnel: { host: '', wsPath: '/', serverName: '' }, optimization: { activeProfile: 'official' } }
    const rows = [
      ...Array.from({ length: 60 }, (_, i) => ({ ip: `192.0.2.${i + 1}`, port: 443, scheme: 'https' })),
      { ip: '192.0.2.100', port: 12345, scheme: 'http' },
      { ip: '2001:db8::1', port: 8443, scheme: 'https' },
      { ip: '2001:db8::2', port: 8080, scheme: 'http' },
    ].map(row => ({ ...row, tcpMeanMs: 12, lossPercent: 0, region: '中国香港', source: 'relay', traceVerified: true }))
    let setupRequired = true
    await page.route('**/api/**', route => {
      const url = new URL(route.request().url())
      const path = url.pathname.replace('/api/', '')
      const json = (body: unknown) => route.fulfill({ json: body })
      if (path === 'auth/state') return json({ setupRequired })
      if (path === 'auth/setup') { setupRequired = false; return json({ csrf: 'fixture' }) }
      if (path === 'auth/session') return json({ csrf: 'fixture' })
      if (path === 'status') return json({ version: 'test', instanceId: 'fixture', port: 19199 })
      if (path === 'config') return json(config)
      if (path === 'jobs') return json({ items: [] })
      if (path === 'regions') return json({ items: ['中国香港','日本东京','未知地区'] })
      if (path === 'results') {
        const q = url.searchParams
        const filtered = rows.filter(row => (!q.get('family') || (q.get('family') === 'ipv6') === row.ip.includes(':')) && (!q.get('scheme') || q.get('scheme') === row.scheme) && (!q.get('port') || q.get('port') === String(row.port)))
        const offset = Number(q.get('offset')) || 0
        return json({ items: filtered.slice(offset, offset + 50), total: filtered.length, history: ['older'] })
      }
      if (path === 'events') return route.fulfill({ contentType: 'text/event-stream', body: ': fixture\n\n' })
      return route.fulfill({ status: 404, json: { error: { message: `unexpected route ${path}` } } })
    })
    await page.goto('/results?profile=relay&family=ipv6&run=older')
    await page.getByLabel('Token', { exact: true }).fill('fixture8')
    await page.getByLabel('确认 Token').fill('fixture8')
    await page.getByRole('button', { name: '保存并进入' }).click()
    await expect(page.locator('tbody tr')).toHaveCount(2)
    const assertLinks = async (filters: Record<string, string>) => {
      for (const format of ['txt', 'csv', 'json']) {
        const href = await page.getByRole('link', { name: `导出 ${format}` }).getAttribute('href')
        const url = new URL(href!, page.url())
        expect(url.pathname).toBe('/api/results/export')
        for (const [key, value] of Object.entries({ profile: 'relay', run: 'older', format, ...filters })) expect(url.searchParams.get(key) || '').toBe(value)
        expect(url.searchParams.has('offset')).toBe(false)
        expect(url.searchParams.has('limit')).toBe(false)
      }
    }
    await assertLinks({ family: 'ipv6' })
    const openFilters = async () => {
      await page.getByRole('button', { name: /协议与端口筛选/ }).click()
      return page.getByRole('dialog', { name: '协议与端口筛选', exact: true })
    }
    let dialog = await openFilters()
    await dialog.getByRole('combobox', { name: '协议', exact: true }).selectOption('https')
    await dialog.getByLabel('端口', { exact: true }).fill('0')
    await dialog.getByRole('button', { name: '应用筛选' }).click()
    await expect(dialog).toBeVisible()
    await dialog.getByLabel('端口', { exact: true }).fill('8443')
    await dialog.getByRole('button', { name: '应用筛选' }).click()
    await expect(dialog).toHaveCount(0)
    await expect(page.locator('tbody tr')).toHaveCount(1)
    await assertLinks({ family: 'ipv6', scheme: 'https', port: '8443' })
    await page.reload()
    await expect(page.getByRole('combobox', { name: '地址族', exact: true })).toHaveValue('ipv6')
    await expect(page.getByRole('combobox', { name: '结果版本', exact: true })).toHaveValue('older')
    await expect(page.locator('tbody tr')).toHaveCount(1)
    await assertLinks({ family: 'ipv6', scheme: 'https', port: '8443' })
    dialog = await openFilters()
    await expect(dialog.getByRole('combobox', { name: '协议', exact: true })).toHaveValue('https')
    await expect(dialog.getByLabel('端口', { exact: true })).toHaveValue('8443')
    await dialog.getByRole('combobox', { name: '协议', exact: true }).selectOption('http')
    await dialog.getByLabel('端口', { exact: true }).fill('12345')
    await dialog.getByRole('button', { name: '应用筛选' }).click()
    await expect(page.getByText('尚无符合条件的结果', { exact: true })).toBeVisible()
    await assertLinks({ family: 'ipv6', scheme: 'http', port: '12345' })
    await page.getByRole('combobox', { name: '地址族', exact: true }).selectOption('')
    await expect(page.locator('tbody tr')).toHaveCount(1)
    await expect(page.locator('tbody tr')).toContainText('192.0.2.100:12345')
    dialog = await openFilters()
    await dialog.getByRole('button', { name: '重置筛选' }).click()
    await dialog.getByRole('button', { name: '应用筛选' }).click()
    await expect(page.locator('tbody tr')).toHaveCount(50)
    await page.getByRole('button', { name: '下一页' }).click()
    await expect(page.locator('tbody tr')).toHaveCount(13)
    await assertLinks({ family: '', scheme: '', port: '' })
    await page.getByRole('combobox', { name: '地址族', exact: true }).selectOption('ipv6')
    await expect(page.locator('tbody tr')).toHaveCount(2)
    expect(new URL(page.url()).searchParams.get('offset')).toBe('0')
    expect(await page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth)).toBe(false)
    dialog = await openFilters()
    expect(await dialog.evaluate(el => el.scrollWidth > el.clientWidth)).toBe(false)
    await page.screenshot({ path: testInfo.outputPath(`results-filters-${width}.png`), fullPage: true, animations: 'disabled' })
  })
}
