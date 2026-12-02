import { expect, test } from '@playwright/test'
import { spawn, type ChildProcess } from 'node:child_process'
import { createInterface } from 'node:readline'
import { fileURLToPath } from 'node:url'

test('real backend: setup, both optimizations, subscriptions and schedules', async ({ page, request }, testInfo) => {
  test.setTimeout(120_000)
  let child: ChildProcess | undefined
  try {
    const fixture = await new Promise<{url:string}>((resolve, reject) => {
      child = spawn(fileURLToPath(new URL('../../build/e2e-server', import.meta.url)), [], { cwd: fileURLToPath(new URL('../..', import.meta.url)) })
      let errors = ''
      child.stderr!.on('data', data => { errors += data.toString() })
      const timer = setTimeout(() => reject(new Error(`fixture timeout: ${errors}`)), 60_000)
      child.once('exit', code => { clearTimeout(timer); reject(new Error(`fixture exited ${code}: ${errors}`)) })
      const lines = createInterface({ input: child.stdout! })
      lines.once('line', line => { clearTimeout(timer); resolve(JSON.parse(line)) })
    })
    await page.goto(fixture.url)
    await page.getByLabel('Token', {exact:true}).fill('fixture8')
    await page.getByLabel('确认 Token').fill('fixture8')
    await page.getByRole('button', {name:'保存并进入'}).click()
    const navigate = async (name:string) => {
      if (await page.getByRole('button', {name:'打开导航'}).isVisible()) await page.getByRole('button', {name:'打开导航'}).click()
      await page.getByRole('button', {name,exact:true}).click()
      await expect(page.locator('.page-heading h1')).toHaveText(name)
    }
    await navigate('设置')
    await expect(page.getByLabel('对外访问地址')).toHaveCount(0)
    await expect(page.getByLabel('服务器名称 (SNI)')).toBeHidden()
    await page.getByLabel('HOST', {exact:true}).fill('example.com')
    await page.getByLabel('UUID', {exact:true}).fill('12345678-1234-4234-8234-123456789abc')
    await page.getByRole('button', {name:'保存配置',exact:true}).click()
    await expect(page.getByRole('status')).toContainText('配置已保存')
    await navigate('优选任务')
    await page.locator('summary').filter({hasText:'延迟测试'}).click()
    const regionLimit=page.getByLabel('每地区保留数')
    await expect(regionLimit).toHaveValue('10')
    await regionLimit.fill('1')
    await page.getByRole('button', {name:'开始优选'}).click()
    await expect(page.locator('.job-row').first()).toContainText('succeeded', {timeout:30_000})
    const limited=await(await page.request.get(fixture.url+'/api/results?profile=official')).json()
    expect(limited.items).toHaveLength(1)
    await regionLimit.fill('0')
    await page.getByRole('button', {name:'开始优选'}).click()
    await expect.poll(async()=>{const jobs=await(await page.request.get(fixture.url+'/api/jobs')).json();return jobs.items[0].state}).toBe('succeeded')
    expect((await(await page.request.get(fixture.url+'/api/config')).json()).optimization.perRegionLimit).toBe(0)
    await page.getByRole('button', {name:'中转优选',exact:true}).click()
    await page.getByRole('button', {name:'开始优选'}).click()
    await expect(page.locator('.job-row').first()).toContainText('succeeded', {timeout:30_000})
    await navigate('IP 结果')
    await expect(page.locator('tbody tr')).toHaveCount(2)
    await expect(page.locator('tbody tr').first()).toContainText('中国香港')
    await page.evaluate(()=>window.scrollTo(0,0))
    await page.screenshot({path:testInfo.outputPath('results.png'),fullPage:true,animations:'disabled'})
    await navigate('订阅管理')
    await expect(page.getByLabel('对外访问地址')).toHaveCount(0)
    const subscriptions = await (await page.request.get(fixture.url + '/api/subscriptions')).json()
    expect(subscriptions.items.find((item:any) => item.id === 'official').currentRevision).toBe('')
    const linkResponse = page.waitForResponse(response => new URL(response.url()).pathname === '/api/subscriptions/official/links')
    await page.getByRole('button', {name:'生成并获取链接'}).click()
    await expect(page.getByText('自动识别 /sub',{exact:true})).toBeVisible()
    const { links } = await (await linkResponse).json()
    for (const [format,link] of Object.entries(links)) {
      const url = new URL(link as string)
      expect(url.origin).toBe(new URL(fixture.url).origin)
      expect(url.pathname).toBe('/'+format)
    }
    await page.getByTitle('自动识别 /sub 二维码').click()
    await expect(page.getByLabel('URL', {exact:true})).toHaveValue(links.sub)
    await page.getByRole('dialog',{name:'订阅链接',exact:true}).getByTitle('关闭', {exact:true}).click()
    for (const format of ['sub','v2ray','clash','singbox','vless']) {
      const response = await request.get(links[format]); expect(response.status()).toBe(200)
      const body = await response.text(); expect(body.length).toBeGreaterThan(50)
      if (format==='sub'||format==='v2ray') {
        const uris = Buffer.from(body,'base64').toString().trim().split('\n')
        expect(uris).toHaveLength(2)
        for (const uri of uris) {
          const node = new URL(uri)
          expect(node.protocol).toBe('vless:')
          expect(node.username).toBe('12345678-1234-4234-8234-123456789abc')
          expect(node.searchParams.get('type')).toBe('ws')
          expect(node.searchParams.get('host')).toBe('example.com')
          expect(node.hash).toContain(encodeURIComponent('中国香港'))
          expect(decodeURIComponent(node.hash)).toMatch(/^#EdgePick official#中国香港#official#[^#]+#[\d.]+ms$/)
        }
      }
      if (format==='singbox') expect(JSON.parse(body).outbounds.length).toBeGreaterThan(2)
    }
    await page.evaluate(()=>window.scrollTo(0,0))
    await page.screenshot({path:testInfo.outputPath('subscriptions.png'),fullPage:true,animations:'disabled'})
    await page.getByRole('dialog',{name:'订阅地址',exact:true}).getByTitle('关闭',{exact:true}).click()
    await page.getByRole('button',{name:'订阅节点',exact:true}).click()
    const nodes=page.getByRole('dialog',{name:'订阅节点',exact:true})
    await expect(nodes.getByRole('listitem')).toHaveCount(2)
    await expect(nodes.locator('.node-details')).toContainText('中国香港')
    await nodes.getByTitle('关闭',{exact:true}).click()
    await navigate('定时任务')
    await page.getByRole('button',{name:'添加计划'}).click()
    await page.getByLabel('名称',{exact:true}).fill('每日优选测试')
    await page.getByRole('button',{name:'预览执行时间'}).click()
    await expect(page.locator('.time-preview li')).toHaveCount(5)
    await page.getByRole('button',{name:'保存计划'}).click()
    await expect(page.getByRole('heading',{name:'每日优选测试'})).toBeVisible()
    await page.getByRole('switch',{name:'启用 每日优选测试'}).uncheck()
    await expect(page.getByText('已暂停',{exact:true})).toBeVisible()
    await navigate('程序更新')
    await page.getByRole('button',{name:'检查更新'}).click()
    await expect(page.getByText('此版本没有当前平台的完整发行包')).toBeVisible()
    await expect(page.getByRole('alert')).toHaveCount(0)
    await navigate('管理认证')
    await page.getByLabel('当前 Token').fill('fixture8')
    await page.getByLabel('新 Token', {exact:true}).fill('rotated8')
    await page.getByLabel('确认新 Token').fill('rotated8')
    await page.getByRole('button', {name:'保存并重新登录'}).click()
    await expect(page.getByRole('heading', {name:'登录 EdgePick'})).toBeVisible()
    await page.getByLabel('Token', {exact:true}).fill('rotated8')
    await page.getByRole('button', {name:'登录',exact:true}).click()
    await expect(page.locator('.page-heading h1')).toHaveText('管理认证')
  } finally {
    if (child?.pid && child.exitCode===null) {
      child.kill('SIGINT')
      await new Promise<void>(resolve=>{
        const timer=setTimeout(()=>{child?.kill('SIGKILL');resolve()},5000)
        child!.once('exit',()=>{clearTimeout(timer);resolve()})
      })
    }
  }
})
