export default async function subscriptionClients(page, { width = 390, baseURL = 'http://127.0.0.1:4173', linkOrigin = 'https://panel.example', screenshotDir } = {}) {
  const context = await page.context().browser().newContext({ viewport: { width, height: 800 } });
  const view = await context.newPage();
  view.setDefaultTimeout(5000);
  const check = (condition, message) => { if (!condition) throw new Error(message); };
  const name = '\u4e2d\u6587\u8ba2\u9605 #1 & + / ? %';
  const links = Object.fromEntries(['sub', 'v2ray', 'clash', 'singbox', 'vless'].map(format => [format, `${linkOrigin}/${format}?token=${'a'.repeat(64)}&format=${format}&label=a%2Bb%26c%23d`]));
  const clients = [
    { id: 'v2rayng', name: 'v2rayNG', platforms: ['Android'], format: 'v2ray', scheme: 'v2rayng://install-sub?url={url}#{name}', sourceUrl: 'https://github.com/2dust/v2rayNG' },
    { id: 'flclash', name: 'FlClash', platforms: ['Android', 'Windows', 'Linux', 'macOS'], format: 'clash', scheme: 'flclash://install-config?url={url}', sourceUrl: 'https://github.com/chen08209/FlClash' },
    { id: 'clash-meta-android', name: 'Clash Meta for Android', platforms: ['Android'], format: 'clash', scheme: 'clashmeta://install-config?url={url}&name={name}', sourceUrl: 'https://github.com/MetaCubeX/ClashMetaForAndroid' },
    { id: 'nekobox-android', name: 'NekoBox for Android', platforms: ['Android'], format: 'v2ray', scheme: 'sn://subscription?url={url}&name={name}', sourceUrl: 'https://github.com/Matsuridayo/NekoBoxForAndroid' },
    { id: 'singbox', name: 'sing-box', platforms: ['Android', 'iOS', 'macOS'], format: 'singbox', scheme: 'sing-box://import-remote-profile?url={url}#{name}', sourceUrl: 'https://sing-box.sagernet.org/clients/general/' },
    { id: 'mihomo', name: 'Clash Meta / Mihomo', platforms: ['Android', 'Windows', 'Linux', 'macOS'], format: 'clash', scheme: '', sourceUrl: 'https://wiki.metacubex.one/' },
    { id: 'v2rayn', name: 'v2rayN', platforms: ['Windows', 'Linux', 'macOS'], format: 'v2ray', scheme: '', sourceUrl: 'https://github.com/2dust/v2rayN' },
    { id: 'shadowrocket', name: 'Shadowrocket', platforms: ['iOS'], format: 'v2ray', scheme: '', sourceUrl: 'https://apps.apple.com/app/shadowrocket/id932747118' },
    { id: 'hiddify', name: 'Hiddify', platforms: ['Android', 'iOS', 'Windows', 'Linux', 'macOS'], format: 'v2ray', scheme: '', sourceUrl: 'https://github.com/hiddify/hiddify-app' },
  ];
  const errors = [], requests = [];
  view.on('pageerror', error => errors.push(error.message));
  await view.addInitScript(() => {
    window.EventSource = class extends EventTarget { close() {} };
    window.__copies = [];
    window.__imports = [];
    document.execCommand = command => {
      if (command !== 'copy') return false;
      window.__copies.push(document.activeElement.value);
      return true;
    };
  });
  await view.route('**/api/**', route => {
    const request = route.request(), path = request.url().split('/api/')[1].split('?')[0];
    requests.push({ path, method: request.method() });
    const send = json => route.fulfill({ json });
    if (path === 'auth/state') return send({ setupRequired: true });
    if (path === 'auth/setup' || path === 'auth/session') return send({ csrf: 'fixture' });
    if (path === 'status') return send({ version: 'fixture', port: 19199, activeProfile: 'official', startedAt: '2026-12-08T00:00:00Z' });
    if (path === 'config') return send({ revision: 1, update: { channel: 'auto' }, optimization: { activeProfile: 'official' } });
    if (path === 'jobs') return send({ items: [] });
    if (path === 'subscriptions') return send({ items: [{ id: 'official', name, profileIds: ['official'], family: 'dual', scheme: 'all', nodeLimit: 50, nodeCount: 11, currentRevision: 'published', revision: 2 }] });
    if (path === 'subscriptions/official/publications') return send({ items: [] });
    if (path === 'subscriptions/official/links') return send({ links });
    if (path === 'subscriptions/official/publication') return send({ id: 'published', sources: [] });
    if (path === 'clients') return send({ items: clients });
    if (path === 'update') return send({ current: 'fixture', latest: 'fixture', available: false, installable: false });
    if (path === 'update/state') return send({});
    errors.push(`Unhandled fixture route: ${path}`);
    return route.fulfill({ status: 404, json: { error: { message: path } } });
  });
  const style = el => { const s = getComputedStyle(el); return { background: s.backgroundColor, border: s.border, radius: s.borderRadius, padding: s.padding, color: s.color, shadow: s.boxShadow }; };
  try {
    await view.goto(`${baseURL}/subscriptions`);
    await view.getByLabel('Token', { exact: true }).fill('fixture8');
    await view.getByLabel('\u786e\u8ba4 Token').fill('fixture8');
    await view.getByRole('button', { name: '\u4fdd\u5b58\u5e76\u8fdb\u5165', exact: true }).click();
    await view.getByRole('button', { name: '\u83b7\u53d6\u94fe\u63a5', exact: true }).click();
    const dialog = view.getByRole('dialog', { name: '\u8ba2\u9605\u5730\u5740', exact: true });
    await dialog.locator('.client-item').first().waitFor();
    check(await dialog.locator('.client-item').count() === clients.length, 'Client catalogue incomplete');
    for (const client of clients) {
      const item = dialog.locator('.client-item').filter({ has: view.getByRole('heading', { name: client.name, exact: true }) });
      const importer = item.getByRole('link', { name: '\u5bfc\u5165', exact: true });
      const copy = item.getByRole('button', { name: '\u590d\u5236\u94fe\u63a5', exact: true });
      const source = item.getByRole('link', { name: `${client.name} \u5b98\u65b9\u9879\u76ee`, exact: true });
      check(await source.getAttribute('href') === client.sourceUrl, `${client.id}: wrong official project`);
      check(await source.getAttribute('rel') === 'noopener noreferrer', `${client.id}: unsafe external link`);
      if (client.scheme) {
        const expected = client.scheme.replace('{url}', encodeURIComponent(links[client.format])).replace('{name}', encodeURIComponent(name));
        check(await importer.getAttribute('href') === expected, `${client.id}: lost subscription URL or name`);
        await importer.evaluate(el => el.addEventListener('click', event => { window.__imports.push(el.getAttribute('href')); event.preventDefault(); }, { once: true }));
        await importer.scrollIntoViewIfNeeded();
        await view.mouse.move(0, 0);
        check(JSON.stringify(await importer.evaluate(style)) === JSON.stringify(await copy.evaluate(style)), `${client.id}: import is not styled as a button`);
        await source.focus();
        await view.keyboard.press('Tab');
        check(await importer.evaluate(el => document.activeElement === el), `${client.id}: import is not keyboard reachable`);
        check(await importer.evaluate(el => getComputedStyle(el).outlineStyle) !== 'none', `${client.id}: missing keyboard focus`);
        const bounds = await item.boundingBox(), button = await importer.boundingBox();
        check(button.height >= 44 && button.x >= bounds.x && button.x + button.width <= bounds.x + bounds.width, `${client.id}: button overflows`);
        await importer.hover();
        const hoverColor = await importer.evaluate(el => getComputedStyle(el).color);
        await copy.hover();
        check(hoverColor === await copy.evaluate(el => getComputedStyle(el).color), `${client.id}: hover style mismatch`);
        await importer.hover();
        await view.mouse.down();
        check((await importer.evaluate(style)).shadow.includes('inset'), `${client.id}: missing active style`);
        await view.mouse.up();
        check(await view.evaluate(() => window.__imports.at(-1)) === expected, `${client.id}: click did not use the real import link`);
        check(await dialog.getByRole('status').textContent() === '\u5df2\u8bf7\u6c42\u6253\u5f00\u5ba2\u6237\u7aef', `${client.id}: misleading import status`);
      } else check(await importer.count() === 0, `${client.id}: undocumented import button`);
      await copy.click();
      check(await view.evaluate(() => window.__copies.at(-1)) === links[client.format], `${client.id}: copied wrong format`);
    }
    check(await view.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth), 'Page overflows');
    check(await dialog.evaluate(el => el.scrollWidth <= el.clientWidth), 'Dialog overflows');
    check(requests.every(r => r.method === 'GET' || ['auth/setup', 'subscriptions/official/links'].includes(r.path)), 'Import or copy mutated subscription data');
    check(errors.length === 0, errors.join('\n'));
    if (screenshotDir) {
      await dialog.locator('.client-grid').evaluate(el => el.scrollIntoView({ block: 'start' }));
      await view.screenshot({ path: `${screenshotDir}/android-imports-${width}.png`, animations: 'disabled' });
    }
    return { width, linkOrigin, clients: clients.length, imports: clients.filter(c => c.scheme).length, copies: clients.length, errors };
  } finally { await context.close(); }
}
