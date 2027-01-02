export default async function updateExperience(page, { scenario = 'cache', width = 1440, baseURL = 'http://127.0.0.1:4173', screenshotDir } = {}) {
  const context = await page.context().browser().newContext({ viewport: { width, height: 850 } });
  const view = await context.newPage(); view.setDefaultTimeout(5000);
  const check = (condition, message) => { if (!condition) throw new Error(message); };
  const screenshot = name => screenshotDir ? view.screenshot({ path: `${screenshotDir}/edgepick-${name}-${width}.png`, fullPage: true }) : Promise.resolve();
  const task = { id: 'update-one', phase: 'downloading', version: 'v0.2.0', previousVersion: 'v0.1.0', startedAt: '2026-12-07T00:00:00Z', downloadedBytes: 1048576, totalBytes: 4194304 };
  const historical = { ...task, phase: 'failed', error: 'historical update failure raw error', finishedAt: '2026-12-07T00:01:00Z' };
  const data = { state: historical, current: 'v0.1.0', instance: 'instance-one', checkMode: 'ok', checks: [], probes: [], installs: [], stateReads: 0, ready: true, auth: true, reloads: 0, stateOffline: false, maxPending: 0 };
  const config = { revision: 1, server: { bind: '0.0.0.0', port: 19199 }, update: { channel: 'auto', checkIntervalHours: 1 }, edgetunnel: { host: 'worker.example.com', wsPath: '/', serverName: '' }, optimization: { activeProfile: 'official' } };
  const jobs = [{ id: 'old-job', state: 'failed', profileId: 'official', startedAt: task.startedAt, progress: { done: 1, total: 2, passed: 0, failed: 1 }, error: 'historical optimization error' }];
  const errors = [], inFlight = new Set();
  view.on('pageerror', e => errors.push(e.message));
  view.on('request', request => { if (request.url().endsWith('/api/update/state')) { inFlight.add(request); data.maxPending = Math.max(data.maxPending, inFlight.size); } });
  view.on('requestfinished', request => inFlight.delete(request));
  view.on('requestfailed', request => inFlight.delete(request));
  await view.addInitScript(() => { window.EventSource = class extends EventTarget { close() {} }; });
  await view.route('**/readyz', route => route.fulfill({ json: { ready: data.ready } }));
  await view.route('**/api/**', async route => {
    const request = route.request(), path = request.url().split('/api/')[1].split('?')[0], body = request.method() === 'GET' ? undefined : request.postDataJSON();
    const send = (json, status = 200) => route.fulfill({ status, json });
    if (path === 'auth/state') return send({ setupRequired: false });
    if (path === 'auth/session') return send(data.auth ? { csrf: 'fixture' } : { error: { message: 'unauthorized' } }, data.auth ? 200 : 401);
    if (path === 'auth/logout') { data.auth = false; return send({ ok: true }); }
    if (path === 'auth/login') { data.auth = true; return send({ csrf: 'fixture' }); }
    if (path === 'status') return send({ version: data.current, instanceId: data.instance, port: 19199, dataDir: '/fixture', activeProfile: 'official', startedAt: task.startedAt });
    if (path === 'config') { if (request.method() === 'PATCH') { Object.assign(config.update, body.update); config.revision++; return send({ config }); } return send(config); }
    if (path === 'jobs') return send({ items: jobs });
    if (path === 'overview') return send({});
    if (path === 'schedules') return send({ items: [{ id: 'schedule', name: '定时测试', lastAt: task.startedAt, lastError: 'historical schedule error', enabled: false, kind: 'interval', intervalMinutes: 60 }] });
    if (path === 'service/autostart') return send({ supported: false });
    if (path === 'update/history') return send({ items: [historical] });
    if (path === 'update/state') { data.stateReads++; if (data.stateOffline) return route.abort('connectionrefused'); return send(data.state); }
    if (path === 'update/sources') return send({ items: [{ id: 'direct', name: 'GitHub 直连' }, { id: 'ghfast', name: 'ghfast.top' }] });
    if (path === 'update/sources/test') { data.probes.push(body); return send({ id: body.source, version: body.version, target: 'linux-arm64', ok: true, latencyMs: 23 }); }
    if (path === 'update/releases') return send({ items: [{ tag_name: 'v0.3.0', body: '中文更新说明：改进检测体验', published_at: task.startedAt }, { tag_name: 'v0.2.0', body: '中文修复说明' }] });
    if (path === 'update') {
      const version = decodeURIComponent((request.url().split('version=')[1] || '').split('&')[0]); data.checks.push(version);
      if (data.checkMode === 'fail') return send({ error: { message: 'fixture offline' } }, 503);
      const latest = version || 'v0.2.0';
      return send({ current: data.checkMode === 'mismatch' ? 'v0.0.1' : data.current, latest, channel: config.update.channel === 'auto' ? 'stable' : config.update.channel, target: 'linux-arm64', available: latest !== data.current, installable: latest !== data.current, checkedAt: await view.evaluate(() => new Date().toISOString()), notes: '中文更新说明', state: data.state });
    }
    if (path === 'update/install') { data.installs.push(body); data.state = { ...task, version: body.version }; return send(data.state, 202); }
    return send({ error: { message: `Unhandled fixture: ${path}` } }, 404);
  });
  const nav = async name => { if (width < 1024) await view.getByTitle('打开导航').click(); await view.getByRole('navigation').getByRole('button', { name, exact: true }).click(); };
  const enabled = async locator => { await locator.waitFor(); await view.waitForFunction(el => !el.disabled, await locator.elementHandle()); };
  const absent = async text => check(await view.getByText(text, { exact: true }).count() === 0, `Unexpected old error: ${text}`);
  try {
    if (scenario === 'cache' || scenario === 'progress') await view.clock.install();
    if (scenario.startsWith('restart')) data.state = { ...task, phase: 'restarting' };
    if (scenario === 'progress') data.state = { ...task };
    await view.goto(baseURL + '/' + (scenario === 'cache' ? 'overview' : 'update'));
    await view.locator('.page-heading').waitFor();
    if (scenario === 'cache') {
      await view.locator('.release-reminder').waitFor();
      check(data.checks.length === 1, 'Duplicate login checks');
      await absent('historical optimization error');
      await nav('设置'); await view.getByLabel('HOST', { exact: true }).fill('unsaved.example.com');
      await view.clock.fastForward(3601000); await view.clock.runFor(20000); await view.waitForTimeout(500);
      check(data.checks.length === 2, 'Automatic interval did not check once: '+data.checks.length);
      check(await view.getByLabel('HOST', { exact: true }).inputValue() === 'unsaved.example.com', 'Auto check discarded form');
      await nav('程序更新'); await view.getByRole('button', { name: '版本列表', exact: true }).click();
      const versions = view.getByRole('dialog', { name: '版本列表' });
      await versions.getByRole('button', { name: '更新日志' }).first().click();
      await view.getByText('中文更新说明：改进检测体验', { exact: true }).waitFor();
      await view.getByRole('dialog', { name: 'v0.3.0 更新日志' }).getByTitle('关闭', { exact: true }).click();
      await versions.getByRole('button', { name: '选择版本' }).first().click();
      const install = view.getByRole('button', { name: '安装 v0.3.0', exact: true }); await enabled(install);
      await view.getByRole('button', { name: '下载源', exact: true }).click();
      const sources = view.getByRole('dialog', { name: '下载源', exact: true });
      await sources.getByRole('radio', { name: /ghfast/ }).check();
      await sources.getByTitle('测速 ghfast.top', { exact: true }).click();
      await sources.getByText('23 ms', { exact: true }).waitFor();
      check(data.probes.length === 1 && data.probes[0].version === 'v0.3.0', 'Probe ignored selected version');
      await sources.getByRole('button', { name: '批量测速', exact: true }).click();
      await view.waitForFunction(() => !Array.from(document.querySelectorAll('button')).some(b => b.textContent.includes('测速中')));
      check(data.probes.length === 3 && data.probes.every(p => p.version === 'v0.3.0'), 'Batch probe mismatch');
      await screenshot('sources');
      await sources.getByTitle('关闭', { exact: true }).click();
      data.checkMode = 'fail';
      await view.getByRole('button', { name: '检查更新', exact: true }).click();
      await view.getByText(/暂时无法检测更新，保留上次结果/).waitFor();
      check(await install.isDisabled(), 'Failed check left candidate installable');
      await view.reload(); await view.getByText(/暂时无法检测更新，保留上次结果/).waitFor();
      check(await view.getByRole('button', { name: '安装 v0.3.0', exact: true }).isDisabled(), 'Cached candidate authorized install');
      check((await view.locator('.release-reminder').innerText()).includes('v0.2.0'), 'Latest cache was replaced by selected version');
      await view.getByRole('button', { name: '下载源', exact: true }).click();
      check(await sources.getByRole('radio', { name: /ghfast/ }).isChecked(), 'Source preference lost');
      await sources.getByTitle('关闭', { exact: true }).click();
      await absent(historical.error); check(await view.locator('.update-download').count() === 0, 'Historical progress remained');
      await nav('日志'); await view.getByText(historical.error, { exact: true }).waitFor();
      await view.locator('.log-row').filter({ hasText: historical.error }).getByRole('button', { name: '查看结果' }).click();
      check((await view.getByRole('dialog', { name: '日志详情' }).innerText()).includes('"phase": "failed"'), 'Missing raw result JSON');
      await view.getByRole('dialog', { name: '日志详情' }).getByTitle('关闭', { exact: true }).click();
      await view.getByLabel('程序更新').uncheck(); await view.getByLabel('定时任务').uncheck();
      await view.getByText('historical optimization error', { exact: true }).waitFor();
      await view.getByLabel('优选任务').uncheck(); await view.getByLabel('定时任务').check();
      await view.getByText('historical schedule error', { exact: true }).waitFor();
      await screenshot('logs');
      await nav('程序更新'); check(await view.locator('.toast.alert').count() === 0, 'Historical result replayed toast');
      data.checkMode = 'ok'; await view.getByRole('button', { name: '检查更新', exact: true }).click(); await enabled(install);
      await install.click(); view.once('dialog', d => d.accept());
      data.checkMode = 'mismatch'; await sources.getByRole('button', { name: '下载并安装 v0.3.0' }).click();
      await view.getByText('运行版本或更新信息已变化，请重新检查', { exact: true }).first().waitFor();
      check(data.installs.length === 0, 'Install skipped fresh revalidation');
      await sources.getByTitle('关闭', { exact: true }).click();
      await view.evaluate(() => { Object.defineProperty(document, 'hidden', { configurable: true, value: true }); document.dispatchEvent(new Event('visibilitychange')); });
      const hiddenChecks = data.checks.length; await view.clock.fastForward(3601000); await view.waitForTimeout(100);
      check(data.checks.length === hiddenChecks, 'Hidden page kept checking');
      await view.evaluate(() => { Object.defineProperty(document, 'hidden', { configurable: true, value: false }); document.dispatchEvent(new Event('visibilitychange')); });
      if (width < 1024) await view.getByTitle('打开导航').click();
      await view.getByRole('button', { name: '退出登录', exact: true }).click();
      await view.getByRole('heading', { name: '登录 EdgePick' }).waitFor();
      const loggedOut = data.checks.length; await view.clock.fastForward(3601000); await view.waitForTimeout(100);
      check(data.checks.length === loggedOut, 'Logged-out page kept checking');
    } else if (scenario === 'progress') {
      const progress = view.getByRole('progressbar', { name: '发行包下载进度' });
      await progress.waitFor(); check(await progress.getAttribute('value') === '25', 'Wrong byte progress');
      data.state = { ...task, totalBytes: 0 }; await view.clock.runFor(1200);
      await view.waitForFunction(() => !document.querySelector('progress[aria-label="发行包下载进度"]')?.hasAttribute('value'));
      data.state = { ...task, phase: 'verifying', downloadedBytes: task.totalBytes }; await view.clock.runFor(1200);
      await view.getByText('校验中', { exact: true }).waitFor();
      check(await progress.getAttribute('value') === '100', 'Missing final bytes');
      check(!view.url().endsWith('/login'), 'Unexpected navigation');
      await screenshot('progress');
      data.state = { ...task, phase: 'failed', error: 'new failure' }; await view.clock.runFor(1200);
      await view.locator('.toast.alert').getByText(/new failure/).waitFor();
      check(await view.locator('.update-download').count() === 0, 'Completed progress remained');
      await nav('概览'); await nav('程序更新');
      check(await view.locator('.toast.alert').count() === 0, 'Failure toast replayed');
      data.state = { ...task, phase: 'interrupted', recoveryPending: true, error: 'unresolved restore' }; await view.clock.runFor(5200);
      await view.getByRole('alert').getByText(/恢复尚未完成/).waitFor();
      check(await view.getByRole('button', { name: '检查更新', exact: true }).isDisabled(), 'Pending recovery enabled checks');
    } else {
      await view.locator('.reconnect-message').waitFor();
      view.on('framenavigated', frame => { if (frame === view.mainFrame()) data.reloads++; });
      if (scenario === 'restart-timeout') {
        data.stateOffline = true;
        await view.getByText(/重连超时（10 秒）/).first().waitFor({ timeout: 12000 });
        const reads = data.stateReads; await view.waitForTimeout(700); check(data.stateReads === reads, 'Polling after deadline');
        data.stateOffline = false; data.current = 'v0.2.0'; data.instance = 'instance-two'; data.state = { ...task, phase: 'succeeded' };
        await view.getByRole('button', { name: '重试连接', exact: true }).click();
        await view.waitForEvent('framenavigated', { predicate: f => f === view.mainFrame(), timeout: 3000 });
      } else if (scenario === 'restart-leave') {
        await nav('概览'); const reads = data.stateReads;
        data.state = { ...task, phase: 'succeeded' }; data.current = 'v0.2.0'; data.instance = 'instance-two';
        await view.waitForTimeout(1800); check(data.stateReads === reads && data.reloads === 1, 'Leaving view did not cancel restart');
      } else if (scenario === 'restart-rollback') {
        data.state = { ...task, phase: 'rolled_back', error: 'old program restored and ready' };
        await view.locator('.toast.alert').getByText(/old program restored and ready/).waitFor();
        check(data.reloads === 0, 'Rollback refreshed as success');
        check(await view.locator('.update-download').count() === 0, 'Rollback retained progress');
      } else {
        data.state = { ...task, phase: 'succeeded' };
        await view.waitForTimeout(700); check(data.reloads === 0, 'Old running version counted as success');
        data.current = 'v0.2.0'; data.instance = 'instance-two'; data.ready = false;
        await view.waitForTimeout(700); check(data.reloads === 0, 'Unready service counted as success');
        data.state = { ...task, id: 'another-update', phase: 'succeeded' }; data.ready = true;
        await view.waitForTimeout(700); check(data.reloads === 0, 'Another update triggered reload');
        data.state = { ...task, phase: 'succeeded' };
        await view.waitForEvent('framenavigated', { predicate: f => f === view.mainFrame(), timeout: 3000 });
        await view.locator('.page-heading').waitFor(); await view.waitForTimeout(700); check(data.reloads === 1, 'Reload loop');
      }
      check(data.maxPending <= 1, `Overlapping state probes: ${data.maxPending}`);
    }
    check(errors.length === 0, `Browser errors: ${errors.join(';')}`);
    check(await view.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth), `Viewport overflow ${width}`);
    return { scenario, width, checks: data.checks.length, probes: data.probes.length, installs: data.installs.length, maxPending: data.maxPending, errors };
  } finally { await context.close(); }
}
