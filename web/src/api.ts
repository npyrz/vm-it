// Everything the UI asks of a machine. The same UI runs in two places: served
// by the machine itself at "/", and inside the desktop app at "/m/<id>/", where
// the app passes requests along. Only `base` differs.

export const base = /^\/m\/[^/]+\//.exec(location.pathname)?.[0] ?? '/'
export const inApp = base !== '/'

export class ApiError extends Error {
  constructor(message: string, readonly status: number) {
    super(message)
  }
}

// Called when the machine says we're no longer signed in.
let signedOut = () => {}
export const onSignedOut = (fn: () => void) => { signedOut = fn }

export async function request<T>(method: string, path: string, body?: unknown, from = base): Promise<T> {
  let res: Response
  try {
    res = await fetch(from + path, {
      method,
      headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body),
    })
  } catch {
    throw new ApiError("Can't reach this machine right now.", 0)
  }
  if (!res.ok) {
    const text = await res.json().then((j: { error?: string }) => j.error, () => undefined)
    if (res.status === 401 && path !== 'api/hello') signedOut()
    throw new ApiError(sentence(text ?? `Something went wrong (${res.status})`), res.status)
  }
  return res.json() as Promise<T>
}

// The server writes errors the Go way, "like this"; people read "Like this."
export const sentence = (s: string) => {
  const t = s.charAt(0).toUpperCase() + s.slice(1)
  return /[.!?]$/.test(t) ? t : t + '.'
}

export const get = <T,>(path: string) => request<T>('GET', path)
export const post = <T,>(path: string, body: unknown = {}) => request<T>('POST', path, body)
export const patch = <T,>(path: string, body: unknown) => request<T>('PATCH', path, body)
export const del = <T,>(path: string) => request<T>('DELETE', path)

export const contentURL = (path: string, view = false) =>
  `${base}api/files/content?${view ? 'view=1&' : ''}path=${encodeURIComponent(path)}`
export const zipURL = (paths: string[]) =>
  `${base}api/files/zip?${paths.map(p => 'path=' + encodeURIComponent(p)).join('&')}`

export function download(url: string) {
  const a = document.createElement('a')
  a.href = url
  a.download = ''
  document.body.append(a)
  a.click()
  a.remove()
}

// fetch can't report upload progress, so this uses the older API.
export function upload(
  path: string, data: Blob, opts: { overwrite?: boolean; onProgress?: (share: number) => void; signal?: AbortSignal } = {},
) {
  return new Promise<Entry>((resolve, reject) => {
    const x = new XMLHttpRequest()
    x.open('PUT', `${base}api/files/content?path=${encodeURIComponent(path)}${opts.overwrite ? '&overwrite=1' : ''}`)
    x.upload.onprogress = e => e.lengthComputable && opts.onProgress?.(e.loaded / e.total)
    x.onload = () => {
      let body: { error?: string } = {}
      try { body = JSON.parse(x.responseText) } catch { /* not JSON */ }
      if (x.status === 200) resolve(body as Entry)
      else reject(new ApiError(sentence(body.error ?? `Upload failed (${x.status})`), x.status))
    }
    x.onerror = () => reject(new ApiError('The connection dropped during the upload.', 0))
    x.onabort = () => reject(new ApiError('Upload cancelled.', -1))
    opts.signal?.addEventListener('abort', () => x.abort())
    x.send(data)
  })
}

export async function readText(path: string) {
  const res = await fetch(contentURL(path))
  if (!res.ok) {
    const j = await res.json().catch(() => ({})) as { error?: string }
    throw new ApiError(sentence(j.error ?? 'Could not open that file'), res.status)
  }
  const raw = new Uint8Array(await res.arrayBuffer())
  return { raw, modified: res.headers.get('X-Modified') ?? '' }
}

export async function saveText(path: string, text: string, unless?: string) {
  const res = await fetch(
    `${base}api/files/content?overwrite=1&path=${encodeURIComponent(path)}${unless ? '&unless=' + encodeURIComponent(unless) : ''}`,
    { method: 'PUT', body: new Blob([text]) },
  ).catch(() => { throw new ApiError("Can't reach this machine right now.", 0) })
  const j = await res.json().catch(() => ({})) as { error?: string }
  if (!res.ok) throw new ApiError(sentence(j.error ?? 'Could not save'), res.status)
  return j as unknown as Entry
}

export const shellURL = (q: Record<string, string | number>) => {
  const u = new URL(`${base}api/shell`, location.href)
  u.protocol = u.protocol === 'https:' ? 'wss:' : 'ws:'
  for (const [k, v] of Object.entries(q)) u.searchParams.set(k, String(v))
  return u.href
}

// ---- what the machine sends back ----

export interface Hello { vmit: number; name: string; needsSetup: boolean; signedIn: boolean; version?: string; time: string }
export interface Entry {
  name: string; path: string; dir: boolean; size: number; modified: string
  link?: boolean; hidden?: boolean; guarded?: boolean
}
export interface Listing { path: string; parent?: string; guarded: boolean; entries: Entry[]; skipped?: number }
export interface Place { name: string; path: string; kind: 'home' | 'shared' | 'drive' | 'folder'; total?: number; free?: number }
export interface Binned { id: string; name: string; from: string; dir: boolean; size: number; deleted: string }
export interface Share {
  id: string; key: string; path: string; name: string; dir: boolean; size: number
  created: string; expires?: string; limit: number; downloads: number
}
export interface Guard { power: boolean; processes: string[] | null; paths: string[] | null }
export interface Machine {
  host: string; os: 'windows' | 'linux' | 'darwin'; system: string; arch: string
  cpu: string; cores: number; threads: number; memory: number; booted: string
}
export interface Me {
  name: string; version: string; account: string; os: Machine['os']; machine: Machine; macs: string[]
  listening: string[]; dryRun: boolean; configPath: string
  config: {
    name: string; port: number; listen: string[]; terminal: boolean; ssh: { enabled: boolean; port: number }
    files: { roots: string[] | null; shared: string }; guard: Guard; keepAwake: boolean
  }
  ssh: { fingerprint: string; system: boolean }
}
export interface Sample { at: string; cpu: number; mem: number; down: number; up: number }
export interface Reading {
  machine: Machine; now: Sample; memUsed: number; cores: number[] | null
  disks: { path: string; total: number; used: number }[] | null
  battery?: { percent: number; charging: boolean; plugged: boolean }
  tempC?: number; time: string; history: Sample[]
}
export interface Process { pid: number; name: string; cpu: number; memory: number; started: number; guarded: boolean }
export interface ShellInfo { id: string; shell: string; started: string; viewers: number }
export interface Token { id: string; kind: 'session' | 'app'; label: string; created: string; used: string; me: boolean }
export interface SSHKey { id: string; label: string; key: string; added: string }
export interface Agent { id: string; label: string; folders: string[]; allFolders: boolean; change: boolean; run: boolean; created: string; used?: string }
export interface LogEvent { at: string; what: string; note?: string; from?: string; by?: string; bad?: boolean }
