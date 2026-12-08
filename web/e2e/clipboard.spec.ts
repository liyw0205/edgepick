import { expect, test } from '@playwright/test'

test('native clipboard remains available when selection copying is blocked', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'], { origin: 'http://127.0.0.1:4173' })
  await page.route('**/api/**', route => route.fulfill({ json: { setupRequired: true } }))
  await page.goto('/')
  await page.setContent('<button type="button" id="copy">Copy</button><output id="result"></output>')
  const value = 'https://panel.example/v2ray?token=' + 'b'.repeat(64)
  await page.evaluate(async ({ modulePath, value }) => {
    const { copyText } = await import(modulePath)
    document.execCommand = () => false
    document.getElementById('copy')!.addEventListener('click', async () => {
      document.getElementById('result')!.textContent = String(await copyText(value))
    })
  }, { modulePath: '/src/clipboard.ts', value })
  await page.getByRole('button', { name: 'Copy', exact: true }).click()
  await expect(page.locator('#result')).toHaveText('true')
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(value)
})

test('empty copy requests do not clear the existing clipboard', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'], { origin: 'http://127.0.0.1:4173' })
  await page.route('**/api/**', route => route.fulfill({ json: { setupRequired: true } }))
  await page.goto('/')
  expect(await page.evaluate(async modulePath => {
    const { copyText } = await import(modulePath)
    await navigator.clipboard.writeText('existing-fixture-text')
    return { result: await copyText(''), text: await navigator.clipboard.readText() }
  }, '/src/clipboard.ts')).toEqual({ result: false, text: 'existing-fixture-text' })
})
