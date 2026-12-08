import { readFile } from 'node:fs/promises'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

export async function checkVersion(root) {
  const read = path => readFile(resolve(root, path), 'utf8')
  const version = (await read('VERSION')).trim()
  if (!/^v\d+\.\d+\.\d+(?:-[A-Za-z0-9.-]+)?$/.test(version)) throw new Error('Invalid VERSION')
  const expected = version.slice(1)
  const pkg = JSON.parse(await read('web/package.json'))
  const lock = JSON.parse(await read('web/package-lock.json'))
  for (const [name, actual] of [['web/package.json', pkg.version], ['web/package-lock.json', lock.version], ['web/package-lock.json packages root', lock.packages?.['']?.version]]) {
    if (actual !== expected) throw new Error(`${name}: ${actual} != ${expected}`)
  }
  const readme = await read('docs/README.md')
  const refs = [readme.match(/^当前为 \*\*(v[^\s]+) /m)?.[1], ...[...readme.matchAll(/(?:--version|-Version)\s+(v\d+\.\d+\.\d+(?:-[A-Za-z0-9.-]+)?)/g)].map(match => match[1])]
  if (refs.length < 4 || refs.some(ref => ref !== version)) throw new Error(`Current documentation versions must all equal ${version}: ${refs.join(', ')}`)
  const rootReadme = await read('README.md')
  const rootVersion = rootReadme.match(/^当前版本：\*\*(v[^\s]+) /m)?.[1]
  if (rootVersion !== version) throw new Error(`README.md current version must equal ${version}: ${rootVersion || 'missing'}`)
  const rootExamples = [...rootReadme.matchAll(/(?:--version|-Version)\s+(v\d+\.\d+\.\d+(?:-[A-Za-z0-9.-]+)?)/g)].map(match => match[1])
  if (rootExamples.some(ref => ref !== version)) throw new Error(`README.md examples must all equal ${version}: ${rootExamples.join(', ')}`)
  const notes = await read(`changes/${version}.md`)
  if (!notes.trim() || !notes.split('\n')[0].includes(version)) throw new Error(`Release notes heading must include ${version}`)
  return version
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  try { console.log(`Version metadata consistent: ${await checkVersion(process.argv[2] || fileURLToPath(new URL('..', import.meta.url)))}`) }
  catch (error) { console.error(error.message); process.exitCode = 1 }
}
