import { expect, test } from '@playwright/test'
import updateExperience from '../../scripts/browser/update-experience.mjs'

for (const width of [320, 390, 1440]) {
  for (const scenario of ['cache', 'progress']) {
    test(`update ${scenario} workflow at ${width}px`, async ({ page }, testInfo) => {
      await updateExperience(page, { scenario, width, screenshotDir: testInfo.outputPath('.') })
    })
  }
}

test('release cache stays scoped and failed checks back off', async ({ page }) => {
  await page.goto('/')
  await page.clock.install()
  const result = await page.evaluate(async () => {
    const { createReleaseCheck } = await import('/src/releaseCheck.ts')
    let calls = 0, fail = false, instanceId = 'one', version = 'v0.1.0'
    const make = () => createReleaseCheck({ request: async (tag: string) => {
      calls++
      if (fail) throw new Error('offline')
      return { status: { instanceId, version }, info: { current: version, latest: tag || 'v0.2.0', target: 'linux-arm64', channel: 'stable', checkedAt: new Date().toISOString(), notes: '更新说明', available: true, installable: true, state: {} } }
    } })
    const scope = () => ({ instanceId, version, channel: 'stable', intervalHours: 1 })
    const checks = make(); checks.configure(scope()); checks.setEnabled(true)
    await Promise.all([checks.refresh(), checks.refresh(), checks.refresh()])
    const once = calls === 1 && checks.isVerified()
    checks.select('v0.3.0'); await checks.refresh()
    const restored = make(); restored.configure(scope()); restored.setEnabled(true)
    const cached = restored.info.value?.latest === 'v0.3.0' && restored.latest.value?.latest === 'v0.2.0' && !restored.isVerified()
    fail = true; await restored.refresh(true)
    const before = calls; await restored.refresh(); await restored.refresh()
    const backedOff = before === calls && restored.info.value?.latest === 'v0.3.0' && !restored.isVerified()
    restored.configure({ ...scope(), instanceId: 'another-instance' })
    const foreignInstance = !restored.info.value && !restored.latest.value
    restored.configure({ ...scope(), version: 'v0.1.1' })
    const foreignVersion = !restored.info.value
    restored.configure({ ...scope(), channel: 'prerelease' })
    const foreignChannel = !restored.info.value
    restored.setEnabled(false); await restored.refresh(true)
    return { once, cached, backedOff, foreignInstance, foreignVersion, foreignChannel, stopped: calls === before }
  })
  expect(result).toEqual({ once: true, cached: true, backedOff: true, foreignInstance: true, foreignVersion: true, foreignChannel: true, stopped: true })
})

test('late responses cannot refresh a stopped or timed-out restart attempt', async ({ page }) => {
  await page.goto('/')
  await page.clock.install()
  await page.evaluate(async () => {
    const { pollRestart } = await import('/src/restartPolling.ts')
    const data = { probes: 0, ready: 0, failed: 0, timeout: 0 }
    ;(window as any).__restart = data
    const stop = pollRestart({
      probe: async () => { data.probes++; if (data.probes === 1) await new Promise(resolve => setTimeout(resolve, 1600)); return { state: 'ready' } },
      onReady: () => data.ready++, onFailed: () => data.failed++, onTimeout: () => data.timeout++,
    })
    ;(window as any).__stopRestart = stop
  })
  await page.clock.runFor(1700)
  expect(await page.evaluate(() => (window as any).__restart)).toEqual({ probes: 1, ready: 0, failed: 0, timeout: 0 })
  await page.clock.runFor(600)
  expect(await page.evaluate(() => (window as any).__restart)).toEqual({ probes: 2, ready: 1, failed: 0, timeout: 0 })
  await page.evaluate(async () => {
    const { pollRestart } = await import('/src/restartPolling.ts')
    const data = (window as any).__restart
    const stop = pollRestart({ probe: async () => { await new Promise(resolve => setTimeout(resolve, 100)); return { state: 'ready' } }, onReady: () => data.ready++, onFailed: () => data.failed++, onTimeout: () => data.timeout++ })
    stop()
  })
  await page.clock.runFor(11000)
  expect(await page.evaluate(() => (window as any).__restart)).toEqual({ probes: 2, ready: 1, failed: 0, timeout: 0 })
})
