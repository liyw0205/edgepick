import { test } from '@playwright/test'
import subscriptionClients from '../../scripts/browser/subscription-clients.mjs'

for (const width of [320, 390, 1440]) {
  for (const linkOrigin of ['http://panel.example:19199', 'https://panel.example']) {
    test(`Android imports and copies preserve matching formats at ${width}px from ${linkOrigin}`, async ({ page }, testInfo) => {
      await subscriptionClients(page, { width, linkOrigin, screenshotDir: testInfo.outputPath('.') })
    })
  }
}
