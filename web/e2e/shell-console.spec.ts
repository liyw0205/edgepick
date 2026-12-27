import { expect, test } from '@playwright/test'
import { resolve } from 'node:path'
import { pathToFileURL } from 'node:url'

const consoleURL = pathToFileURL(resolve(process.cwd(), '../shells/console.html')).href

async function openConsole(page: import('@playwright/test').Page, width = 390) {
  await page.setViewportSize({ width, height: 844 })
  await page.addInitScript(() => {
    ;(window as any).__bridgeMessages = []
    ;(window as any).EdgePick = {
      postMessage(raw: string) {
        ;(window as any).__bridgeMessages.push(JSON.parse(raw))
      },
    }
  })
  await page.goto(consoleURL)
  await page.evaluate(() => (window as any).edgeUpdate({
    state: 'stopped', port: 19199, bind: '127.0.0.1', autostart: false, url: '', error: '', logs: [],
  }))
}

test('listener choice stays visible while stopped and address card keeps its size', async ({ page }) => {
  await openConsole(page)
  const card = page.locator('.listen-card')
  const before = await card.boundingBox()
  await page.getByRole('button', { name: '全局' }).click()
  await expect(page.locator('#hint')).toContainText('所有网络接口')

  await page.evaluate(() => (window as any).edgeUpdate({
    state: 'stopped', port: 19199, bind: '127.0.0.1', autostart: true, url: '', error: '', logs: ['changed'],
  }))
  await expect(page.getByRole('button', { name: '全局' })).toHaveAttribute('aria-pressed', 'true')
  await expect(page.locator('#hint')).toContainText('所有网络接口')
  expect(await card.boundingBox()).toMatchObject({ height: before?.height })

  await page.getByRole('button', { name: '启动服务' }).click()
  await expect.poll(() => page.evaluate(() => (window as any).__bridgeMessages.at(-1))).toMatchObject({
    type: 'start', port: 19199, bind: '0.0.0.0',
  })
  await expect(page.locator('body')).not.toContainText('http://127.0.0.1:19199/')
})

test('running scope change can be cancelled without changing the binding', async ({ page }) => {
  await openConsole(page)
  await page.evaluate(() => (window as any).edgeUpdate({
    state: 'running', port: 19199, bind: '127.0.0.1', autostart: false,
    url: 'http://127.0.0.1:19199/', error: '', logs: [],
  }))
  await page.getByRole('button', { name: '全局' }).click()
  await expect(page.getByRole('dialog')).toBeVisible()
  await page.getByRole('button', { name: '取消' }).click()
  await expect(page.getByRole('button', { name: '本机' })).toHaveAttribute('aria-pressed', 'true')
  expect(await page.evaluate(() => (window as any).__bridgeMessages.filter((m: any) => m.type === 'restart'))).toHaveLength(0)
})

test('management start failure does not leave a stale navigation intent', async ({ page }) => {
  await openConsole(page)
  await page.getByRole('button', { name: '管理页面' }).click()
  await expect(page.getByRole('dialog')).toBeVisible()
  await page.getByRole('button', { name: '启动并进入管理页面' }).click()
  await expect.poll(() => page.evaluate(() => (window as any).__bridgeMessages.at(-1))).toMatchObject({
    type: 'start', bind: '127.0.0.1', port: 19199,
  })
  await expect(page.getByRole('button', { name: '管理页面' })).toHaveAttribute('aria-pressed', 'false')
  await page.evaluate(() => (window as any).edgeUpdate({
    state: 'error', port: 19199, bind: '127.0.0.1', autostart: false, url: '', error: 'bind failed', logs: [],
  }))
  await page.evaluate(() => (window as any).edgeUpdate({
    state: 'running', port: 19199, bind: '127.0.0.1', autostart: false,
    url: 'http://127.0.0.1:19199/', error: '', logs: [],
  }))
  await expect(page.getByRole('button', { name: '管理页面' })).toHaveAttribute('aria-pressed', 'false')
  expect(await page.evaluate(() => (window as any).__bridgeMessages.filter((m: any) => m.type === 'page' && m.visible && m.reload).length)).toBe(0)
  await page.getByRole('button', { name: '管理页面' }).click()
  await expect(page.getByRole('button', { name: '管理页面' })).toHaveAttribute('aria-pressed', 'true')
  expect(await page.evaluate(() => (window as any).__bridgeMessages.filter((m: any) => m.type === 'page' && m.visible && m.reload).length)).toBe(0)
})

test('successful confirmed management start switches and requests one reload', async ({ page }) => {
  await openConsole(page)
  await page.getByRole('button', { name: '管理页面' }).click()
  await page.getByRole('button', { name: '启动并进入管理页面' }).click()
  await page.evaluate(() => (window as any).edgeUpdate({
    state: 'starting', port: 19199, bind: '127.0.0.1', autostart: false, url: '', error: '', logs: [],
  }))
  await page.evaluate(() => (window as any).edgeUpdate({
    state: 'running', port: 19199, bind: '127.0.0.1', autostart: false,
    url: 'http://127.0.0.1:19199/', error: '', logs: [],
  }))
  await expect(page.getByRole('button', { name: '管理页面' })).toHaveAttribute('aria-pressed', 'true')
  await expect.poll(() => page.evaluate(() => (window as any).__bridgeMessages.filter((m: any) => m.type === 'page' && m.visible && m.reload).length)).toBe(1)
})

test('confirmed running scope change restarts with the requested binding', async ({ page }) => {
  await openConsole(page)
  await page.evaluate(() => (window as any).edgeUpdate({
    state: 'running', port: 19199, bind: '127.0.0.1', autostart: false,
    url: 'http://127.0.0.1:19199/', error: '', logs: [],
  }))
  await page.getByRole('button', { name: '全局' }).click()
  await page.getByRole('button', { name: '立即重启' }).click()
  await expect.poll(() => page.evaluate(() => (window as any).__bridgeMessages.at(-1))).toMatchObject({
    type: 'restart', bind: '0.0.0.0', port: 19199,
  })
})

test('starting state blocks repeated management start and 320px layout remains inside viewport', async ({ page }) => {
  await openConsole(page, 320)
  await page.evaluate(() => (window as any).edgeUpdate({
    state: 'starting', port: 19199, bind: '127.0.0.1', autostart: false, url: '', error: '', logs: [],
  }))
  await expect(page.getByRole('button', { name: '管理页面' })).toBeDisabled()
  const box = await page.locator('.listen-card').boundingBox()
  expect(box?.x).toBeGreaterThanOrEqual(0)
  expect((box?.x ?? 0) + (box?.width ?? 0)).toBeLessThanOrEqual(320)
})
