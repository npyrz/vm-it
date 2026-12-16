import { useEffect, useRef, useState } from 'react'

// ---- words and numbers ----

export function size(n: number) {
  if (n < 1000) return `${n} B`
  const units = ['KB', 'MB', 'GB', 'TB']
  let i = -1
  do { n /= 1000; i++ } while (n >= 999.5 && i < units.length - 1)
  return `${n < 10 ? n.toFixed(1) : Math.round(n)} ${units[i]}`
}

// Memory is sold in powers of two, so 16 GB of it should read as 16 GB.
export function memory(n: number) {
  const gb = n / 2 ** 30
  if (gb >= 1) return `${gb < 10 ? gb.toFixed(1) : Math.round(gb)} GB`
  return `${Math.round(n / 2 ** 20)} MB`
}

export function ago(iso: string, now = Date.now()) {
  const s = Math.round((now - new Date(iso).getTime()) / 1000)
  if (s < 45) return 'just now'
  if (s < 90 * 60) return plural(Math.max(1, Math.round(s / 60)), 'minute') + ' ago'
  if (s < 36 * 3600) return plural(Math.round(s / 3600), 'hour') + ' ago'
  return plural(Math.round(s / 86400), 'day') + ' ago'
}

export function span(ms: number) {
  const m = Math.max(0, Math.floor(ms / 60000)), d = Math.floor(m / 1440), h = Math.floor(m / 60) % 24
  if (d) return `${plural(d, 'day')} ${plural(h, 'hour')}`
  if (h) return `${plural(h, 'hour')} ${plural(m % 60, 'minute')}`
  return plural(m, 'minute')
}

export const plural = (n: number, word: string) => `${n} ${word}${n === 1 ? '' : 's'}`

const day = new Intl.DateTimeFormat(undefined, { day: 'numeric', month: 'short', year: 'numeric' })
const clock = new Intl.DateTimeFormat(undefined, { hour: 'numeric', minute: '2-digit' })
export function when(iso: string) {
  const d = new Date(iso)
  return d.toDateString() === new Date().toDateString() ? `Today, ${clock.format(d)}` : day.format(d)
}
export const stamp = (iso: string) => `${day.format(new Date(iso))}, ${clock.format(new Date(iso))}`

// ---- setting up an agent ----

/** The address agents should use: Tailscale if there is one, then the machine itself. */
export function agentURL(listening: string[], port: number) {
  const web = listening.filter(a => a.endsWith(':' + port))
  const pick = web.find(a => a.startsWith('100.')) ?? web.find(a => a.startsWith('[fd7a')) ?? `127.0.0.1:${port}`
  return `http://${pick}/mcp`
}

/** What to paste where, to give an agent its key. */
export function agentSetup(machine: string, url: string, key: string) {
  const name = machine.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-+|-+$/g, '') || 'vmit'
  const auth = `Bearer ${key}`
  return {
    claude: `claude mcp add --transport http ${name} ${url} --header "Authorization: ${auth}"`,
    codex: `[mcp_servers.${name}]\nurl = "${url}"\nhttp_headers = { Authorization = "${auth}" }`,
    json: JSON.stringify({ mcpServers: { [name]: { type: 'http', url, headers: { Authorization: auth } } } }, null, 2),
  }
}

// ---- paths, which follow the machine's rules and not the browser's ----

export const separator = (path: string) => (/^[A-Za-z]:/.test(path) ? '\\' : '/')
export const join = (dir: string, name: string) => (/[\\/]$/.test(dir) ? dir + name : dir + separator(dir) + name)
export const baseName = (path: string) => path.replace(/[\\/]+$/, '').split(path.includes('\\') ? '\\' : '/').pop() || path

export function crumbs(path: string): { name: string; path: string }[] {
  const sep = separator(path)
  const parts = path.split(sep).filter(Boolean)
  const out = sep === '/' ? [{ name: '/', path: '/' }] : []
  let at = ''
  for (const p of parts) {
    at = sep === '/' ? `${at}/${p}` : at ? join(at, p) : p + '\\'
    out.push({ name: p, path: at })
  }
  return out
}

// "a.txt" becomes "a (2).txt" when a.txt is taken.
export function freeName(name: string, taken: Set<string>) {
  const has = (n: string) => taken.has(n.toLowerCase())
  if (!has(name)) return name
  const dot = name.lastIndexOf('.')
  const [stem, ext] = dot > 0 ? [name.slice(0, dot), name.slice(dot)] : [name, '']
  for (let i = 2; ; i++) if (!has(`${stem} (${i})${ext}`)) return `${stem} (${i})${ext}`
}

export type Kind = 'folder' | 'image' | 'video' | 'audio' | 'archive' | 'code' | 'text' | 'file'
const kinds: Record<Exclude<Kind, 'folder' | 'file'>, string> = {
  image: 'png jpg jpeg gif webp avif bmp ico',
  video: 'mp4 m4v webm mov',
  audio: 'mp3 m4a wav flac ogg opus',
  archive: 'zip 7z rar gz tgz tar xz bz2 iso',
  code: 'js mjs ts tsx jsx py go rs c h cpp cs java rb php sh bash ps1 bat cmd html htm css scss json yaml yml toml xml svg sql ini conf cfg env service',
  text: 'txt md log csv tsv srt nfo',
}
export function kindOf(name: string, dir = false): Kind {
  if (dir) return 'folder'
  const ext = name.toLowerCase().split('.').pop() ?? ''
  for (const [k, list] of Object.entries(kinds)) if (list.split(' ').includes(ext)) return k as Kind
  return /^(readme|license|makefile|dockerfile|\.\w+rc|\.gitignore)$/i.test(name) ? 'text' : 'file'
}

export function looksBinary(raw: Uint8Array) {
  return raw.subarray(0, 8192).includes(0)
}

// A steady number from a name, so each machine keeps its own colour and view.
export function seed(text: string) {
  let h = 2166136261
  for (const c of text.toLowerCase()) h = Math.imul(h ^ c.codePointAt(0)!, 16777619)
  return h >>> 0
}

// Every tab colour is light enough to carry dark text.
export const accents = ['#f2a93b', '#f0806a', '#5fbf9b', '#74b3ea', '#c8ce4b', '#e08fc0']
export const accentOf = (name: string) => accents[seed(name) % accents.length]!

export async function copyText(text: string) {
  try {
    // Some browsers never answer, for example while they wait for permission.
    const late = new Promise((_, no) => setTimeout(no, 1000))
    await Promise.race([navigator.clipboard.writeText(text), late])
    return true
  } catch {
    // They also hide the clipboard on plain http, which is how Tailscale
    // addresses are usually opened.
    const t = document.createElement('textarea')
    t.value = text
    t.style.cssText = 'position:fixed;opacity:0'
    document.body.append(t)
    t.select()
    const ok = document.execCommand('copy')
    t.remove()
    return ok
  }
}

// ---- hooks ----

export function usePoll<T>(load: () => Promise<T>, every: number, deps: unknown[] = []) {
  const [data, setData] = useState<T>()
  const [error, setError] = useState<string>()
  const again = useRef(() => {})
  useEffect(() => {
    let live = true
    let timer = 0
    const run = async () => {
      clearTimeout(timer)
      if (!document.hidden) {
        try {
          const d = await load()
          if (live) { setData(d); setError(undefined) }
        } catch (e) {
          if (live) setError((e as Error).message)
        }
      }
      if (live && every) timer = window.setTimeout(run, every)
    }
    again.current = run
    run()
    const wake = () => !document.hidden && run()
    document.addEventListener('visibilitychange', wake)
    return () => { live = false; clearTimeout(timer); document.removeEventListener('visibilitychange', wake) }
    // eslint-disable-next-line
  }, deps)
  return { data, error, reload: () => again.current(), setData }
}

export function useMedia(query: string) {
  const [on, set] = useState(() => matchMedia(query).matches)
  useEffect(() => {
    const m = matchMedia(query)
    const f = () => set(m.matches)
    m.addEventListener('change', f)
    f()
    return () => m.removeEventListener('change', f)
  }, [query])
  return on
}
export const useSmall = () => useMedia('(max-width: 720px)')
export const calm = () => matchMedia('(prefers-reduced-motion: reduce)').matches

// Small per-browser preferences. They can be missing or blocked, and that's fine.
export const pref = {
  get(key: string) { try { return localStorage.getItem('vmit.' + key) } catch { return null } },
  set(key: string, v: string) { try { localStorage.setItem('vmit.' + key, v) } catch { /* private window */ } },
}

export function applyLook() {
  const want = pref.get('look')
  const night = want === 'night' || (want !== 'day' && matchMedia('(prefers-color-scheme: dark)').matches)
  document.documentElement.dataset.look = night ? 'night' : 'day'
}
