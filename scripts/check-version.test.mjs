import { test } from 'node:test'
import assert from 'node:assert/strict'
import { mkdtemp, mkdir, readFile, writeFile, rm } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { checkVersion } from './check-version.mjs'

test('current metadata and examples are checked without rejecting historical notes', async () => {
  const root = await mkdtemp(join(tmpdir(), 'edgepick-version-'))
  try {
    for (const dir of ['web', 'docs', 'changes']) await mkdir(join(root, dir))
    const files = {
      'VERSION': 'v1.2.3\n', 'web/package.json': '{"version":"1.2.3"}',
      'web/package-lock.json': '{"version":"1.2.3","packages":{"":{"version":"1.2.3"}}}',
      'README.md': '当前版本：**v1.2.3 候选版**。\nsh install --version v1.2.3\n./install -Version v1.2.3\n',
      'docs/README.md': '当前为 **v1.2.3 候选版本**\nsh install --version v1.2.3\n./install -Version v1.2.3\nedgepick update --version v1.2.3\n',
      'changes/v1.2.3.md': '# v1.2.3\nCurrent release\n', 'changes/v0.1.0.md': '# v0.1.0\nOld release\n',
    }
    for (const [path, text] of Object.entries(files)) await writeFile(join(root, path), text)
    assert.equal(await checkVersion(root), 'v1.2.3')
    for (const path of ['web/package.json', 'web/package-lock.json', 'README.md', 'docs/README.md', 'changes/v1.2.3.md']) {
      const original = await readFile(join(root, path), 'utf8')
      await writeFile(join(root, path), original.replace('1.2.3', '1.2.2'))
      await assert.rejects(checkVersion(root), undefined, path)
      await writeFile(join(root, path), original)
    }
    const readme = await readFile(join(root, 'README.md'), 'utf8')
    for (const option of ['--version', '-Version']) {
      await writeFile(join(root, 'README.md'), readme.replace(`${option} v1.2.3`, `${option} v1.2.2`))
      await assert.rejects(checkVersion(root), /README.md/, `${option} example must match VERSION`)
      await writeFile(join(root, 'README.md'), readme)
    }
    await writeFile(join(root, 'web/package-lock.json'), '{"version":"1.2.3","packages":{"":{"version":"1.2.2"}}}')
    await assert.rejects(checkVersion(root), /packages root/)
  } finally { await rm(root, { recursive: true, force: true }) }
})
