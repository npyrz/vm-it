// Writes web/public/licences.txt: the licence of everything that ends up
// inside vmit. Run it after changing dependencies: node scripts/licences.mjs
import { execFileSync } from 'node:child_process'
import { existsSync, readdirSync, readFileSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'

const parts = new Map() // "name version" -> folder
for (const [GOOS, GOARCH] of [['linux', 'amd64'], ['windows', 'amd64'], ['darwin', 'arm64']]) {
  const out = execFileSync('go', ['list', '-deps', '-f', '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}}\t{{.Dir}}{{end}}{{end}}', './cmd/...'], { encoding: 'utf8', env: { ...process.env, GOOS, GOARCH, CGO_ENABLED: '0' } })
  for (const line of out.split(/\r?\n/).filter(Boolean)) parts.set(...line.split('\t'))
}
parts.set('Go standard library', execFileSync('go', ['env', 'GOROOT'], { encoding: 'utf8' }).trim())

for (const [name, dir] of parts) if (name.startsWith('github.com/jchv/go-webview2 ')) parts.set('Microsoft WebView2 loader', join(dir, 'webviewloader/sdk'))

const seen = new Set()
const node = name => {
  if (seen.has(name)) return
  seen.add(name)
  const dir = join('web/node_modules', name)
  const pkg = JSON.parse(readFileSync(join(dir, 'package.json'), 'utf8'))
  parts.set(`${name} ${pkg.version}`, dir)
  for (const d of Object.keys(pkg.dependencies ?? {})) node(d)
}
for (const d of Object.keys(JSON.parse(readFileSync('web/package.json', 'utf8')).dependencies)) node(d)

let text = 'vmit is MIT licensed: https://github.com/npyrz/vm-it\nIt includes the work below. Thank you to everyone who made it.\n'
for (const name of [...parts.keys()].sort()) {
  const dir = parts.get(name)
  const files = existsSync(dir) ? readdirSync(dir).filter(f => /^(licen[cs]e|copying|notice)/i.test(f)) : []
  if (!files.length) throw new Error(`no licence found for ${name} in ${dir}`)
  text += `\n\n${'='.repeat(72)}\n${name}\n${'='.repeat(72)}\n\n` + files.map(f => readFileSync(join(dir, f), 'utf8').replaceAll('\r\n', '\n').trim()).join('\n\n') + '\n'
}
writeFileSync('web/public/licences.txt', text)
console.log(`${parts.size} parts, ${Math.round(text.length / 1024)} KB`)
