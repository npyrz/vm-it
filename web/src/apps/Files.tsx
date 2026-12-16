import { useCallback, useEffect, useMemo, useRef, useState, type DragEvent, type KeyboardEvent, type MouseEvent } from 'react'
import { ApiError, contentURL, download, get, post, upload, zipURL, type Entry, type Listing, type Place } from '../api'
import { useOpenFile } from '../Desktop'
import { Icon, type IconName } from '../icons'
import { baseName, crumbs, freeName, join, kindOf, memory, plural, size, useMedia, useSmall, when } from '../lib'
import { Button, Empty, Meter, Problem, useDesk, type MenuItem } from '../ui'
import { useWM, type Win } from '../wm'
import { useShareDialog } from './Shares'

// Cut and copied files, shared between every Files window.
let clip: { paths: string[]; cut: boolean } | undefined

type Sort = 'name' | 'size' | 'modified'
const placeIcon: Record<Place['kind'], IconName> = { home: 'home', shared: 'shared', drive: 'drive', folder: 'folder' }

interface Up { id: number; name: string; share: number; stop: AbortController }
let upId = 0

export function Files({ win }: { win: Win }) {
  const { patch } = useWM()
  const { ask, say, menu } = useDesk()
  const openFile = useOpenFile()
  const shareDialog = useShareDialog()
  const small = useSmall()
  const touch = useMedia('(pointer: coarse)')
  const [places, setPlaces] = useState<Place[]>([])
  const [path, setPath] = useState<string | undefined>(win.args.path as string | undefined)
  const [back, setBack] = useState<string[]>([])
  const [list, setList] = useState<Listing>()
  const [error, setError] = useState<string>()
  const [picked, setPicked] = useState<Set<string>>(new Set())
  const [sort, setSort] = useState<{ by: Sort; up: boolean }>({ by: 'name', up: true })
  const [hidden, setHidden] = useState(false)
  const [typing, setTyping] = useState(false)
  const [over, setOver] = useState(false)
  const [ups, setUps] = useState<Up[]>([])
  const [, bump] = useState(0)
  const anchor = useRef<string>(undefined)
  const body = useRef<HTMLDivElement>(null)
  const chooser = useRef<HTMLInputElement>(null)
  const trail = useRef<HTMLDivElement>(null)
  const typed = useRef({ text: '', at: 0 })

  useEffect(() => { trail.current?.scrollTo(trail.current.scrollWidth, 0) }, [path, typing])
  useEffect(() => {
    get<Place[]>('api/places').then(p => {
      setPlaces(p)
      setPath(now => now ?? p[0]?.path ?? '/')
    }, e => setError((e as Error).message))
  }, [])

  const load = useCallback(async (p: string, keep = false) => {
    try {
      const l = await get<Listing>('api/files?path=' + encodeURIComponent(p))
      setList(l)
      setError(undefined)
      setPicked(old => (keep ? new Set(l.entries.filter(e => old.has(e.path)).map(e => e.path)) : new Set()))
    } catch (e) {
      setError((e as Error).message)
      if (!keep) setList(undefined)
    }
  }, [])
  useEffect(() => {
    if (!path) return
    setTyping(false)
    load(path)
    patch(win.id, { title: baseName(path) })
  }, [path, load, patch, win.id])

  const go = (to: string) => {
    if (to === path) return load(to)
    if (path) setBack(b => [...b.slice(-50), path])
    setPath(to)
    body.current?.focus()
  }
  const goBack = () => {
    const to = back.at(-1)
    if (to) { setBack(b => b.slice(0, -1)); setPath(to) }
  }

  const rows = useMemo(() => {
    const f = sort.up ? 1 : -1
    return (list?.entries ?? []).filter(e => hidden || !e.hidden).sort((a, b) =>
      Number(b.dir) - Number(a.dir) ||
      (sort.by === 'size' ? (a.size - b.size) * f : sort.by === 'modified' ? a.modified.localeCompare(b.modified) * f : 0) ||
      a.name.localeCompare(b.name, undefined, { numeric: true }) * (sort.by === 'name' ? f : 1))
  }, [list, sort, hidden])
  const chosen = rows.filter(e => picked.has(e.path))
  const locked = list?.guarded ?? false

  const run = async (work: () => Promise<unknown>, done?: string) => {
    try { await work(); if (done) say(done) } catch (e) { say((e as Error).message, true) }
    if (path) load(path, true)
  }
  const act = (d: string, p: string, to = '') => post('api/files/do', { do: d, path: p, to })

  const openEntry = (e: Entry) => {
    if (e.dir) return go(e.path)
    if (!openFile(e.path, rows.filter(r => !r.dir).map(r => r.path))) download(contentURL(e.path))
  }
  const save = (es: Entry[]) => {
    if (es.length === 1 && !es[0]!.dir) download(contentURL(es[0]!.path))
    else if (es.length) download(zipURL(es.map(e => e.path)))
  }
  const names = () => new Set((list?.entries ?? []).map(e => e.name.toLowerCase()))
  const newFolder = async () => {
    const n = await ask({ title: 'New folder', input: { label: 'Name', value: freeName('New folder', names()) }, ok: 'Make it' })
    if (n && path) run(() => act('mkdir', join(path, n)))
  }
  const newFile = async () => {
    const n = await ask({ title: 'New text file', input: { label: 'Name', value: freeName('notes.txt', names()) }, ok: 'Make it' })
    if (!n || !path) return
    await run(() => upload(join(path, n), new Blob([''])))
    openFile(join(path, n))
  }
  const rename = async (e: Entry) => {
    const dot = e.dir ? -1 : e.name.lastIndexOf('.')
    const n = await ask({ title: 'Rename', input: { label: 'New name', value: e.name, select: [0, dot > 0 ? dot : e.name.length] }, ok: 'Rename' })
    if (n && n !== e.name && path) run(() => act('move', e.path, join(path, n)))
  }
  const trash = async (es: Entry[], forGood = false) => {
    if (!es.length) return
    const what = es.length === 1 ? es[0]!.name : plural(es.length, 'item')
    if (forGood && (await ask({ title: 'Delete for good?', body: `${what} won't go to the recycle bin. There's no way to get it back.`, ok: 'Delete', danger: true })) === null) return
    run(async () => { for (const e of es) await act(forGood ? 'delete' : 'trash', e.path) }, forGood ? `Deleted ${what}.` : `Moved ${what} to the recycle bin.`)
  }
  const take = (es: Entry[], cut: boolean) => {
    if (!es.length) return
    clip = { paths: es.map(e => e.path), cut }
    bump(n => n + 1)
    say(`${cut ? 'Cut' : 'Copied'} ${plural(es.length, 'item')}. Paste it wherever you like.`)
  }
  const paste = () => {
    const c = clip
    if (!c || !path) return
    run(async () => {
      const taken = names()
      for (const p of c.paths) {
        const n = baseName(p)
        // Copying something next to itself makes a second one.
        const to = c.cut ? n : freeName(n, taken)
        if (c.cut && join(path, n) === p) continue
        await act(c.cut ? 'move' : 'copy', p, join(path, to))
        taken.add(to.toLowerCase())
      }
      if (c.cut) clip = undefined
    })
  }

  const sendFiles = async (files: { file: File; rel: string }[]) => {
    if (!path || !files.length) return
    const into = path
    let all: 'replace' | 'skip' | undefined
    let sent = 0
    const made = new Set<string>()
    for (const { file, rel } of files) {
      const parts = rel.split('/')
      let dir = into
      try {
        for (const p of parts.slice(0, -1)) {
          dir = join(dir, p)
          if (made.has(dir)) continue
          await act('mkdir', dir).catch(e => { if ((e as ApiError).status !== 409) throw e })
          made.add(dir)
        }
        const to = join(dir, parts.at(-1)!)
        const u: Up = { id: ++upId, name: file.name, share: 0, stop: new AbortController() }
        const go = async (overwrite: boolean) => {
          setUps(l => [...l, u])
          try {
            await upload(to, file, { overwrite, signal: u.stop.signal, onProgress: s => setUps(l => l.map(x => (x.id === u.id ? { ...x, share: s } : x))) })
            sent++
          } finally { setUps(l => l.filter(x => x.id !== u.id)) }
        }
        try { await go(false) } catch (e) {
          if ((e as ApiError).status !== 409) throw e
          all ??= (await ask({
            title: 'Already there', ok: 'Replace',
            body: `${file.name} is already in this folder.${files.length > 1 ? ' Your choice applies to the rest of this upload too.' : ''}`,
          })) === null ? 'skip' : 'replace'
          if (all === 'replace') await go(true)
        }
      } catch (e) {
        if ((e as ApiError).status !== -1) say(`${file.name}: ${(e as Error).message}`, true)
        if ((e as ApiError).status === 0) break
      }
    }
    if (sent) say(`Uploaded ${plural(sent, 'file')}.`)
    load(into, true)
  }
  const drop = async (e: DragEvent) => {
    e.preventDefault()
    setOver(false)
    if (locked) return say('This folder is guarded, so nothing can be added here.', true)
    // Read everything out before waiting for anything: the list empties itself.
    const items = [...e.dataTransfer.items].map(i => i.webkitGetAsEntry?.()).filter(x => x != null)
    if (items.length) sendFiles((await Promise.all(items.map(i => walk(i)))).flat())
    else sendFiles([...e.dataTransfer.files].map(file => ({ file, rel: file.name })))
  }

  const pick = (e: Entry, ev: { ctrlKey: boolean; metaKey: boolean; shiftKey: boolean }) => {
    if (ev.shiftKey && anchor.current) {
      const [a, b] = [rows.findIndex(r => r.path === anchor.current), rows.indexOf(e)].sort((x, y) => x - y)
      return setPicked(new Set(rows.slice(Math.max(0, a!), b! + 1).map(r => r.path)))
    }
    anchor.current = e.path
    setPicked(old => {
      if (!ev.ctrlKey && !ev.metaKey) return new Set([e.path])
      const s = new Set(old)
      if (!s.delete(e.path)) s.add(e.path)
      return s
    })
  }
  const itemsFor = (es: Entry[]): (MenuItem | null)[] => {
    const one = es.length === 1 ? es[0]! : undefined
    const held = locked || es.some(e => e.guarded)
    return [
      ...(one ? [{ label: 'Open', icon: one.dir ? 'folder' : 'file', do: () => openEntry(one), keys: 'Enter' } satisfies MenuItem] : []),
      { label: one && !one.dir ? 'Download' : 'Download as a zip', do: () => save(es) },
      ...(one ? [{ label: 'Share a link…', icon: 'shares', do: () => shareDialog(one) } satisfies MenuItem] : []),
      null,
      { label: 'Cut', do: () => take(es, true), keys: 'Ctrl X', off: held },
      { label: 'Copy', do: () => take(es, false), keys: 'Ctrl C' },
      ...(one ? [{ label: 'Rename…', do: () => rename(one), keys: 'F2', off: held } satisfies MenuItem] : []),
      null,
      { label: 'Move to the recycle bin', icon: 'bin', do: () => trash(es), keys: 'Del', off: held },
      { label: 'Delete for good…', do: () => trash(es, true), keys: 'Shift Del', off: held },
    ]
  }
  const folderItems: (MenuItem | null)[] = [
    { label: 'New folder…', icon: 'folder', do: newFolder, off: locked },
    { label: 'New text file…', icon: 'text', do: newFile, off: locked },
    { label: 'Upload files…', do: () => chooser.current?.click(), off: locked },
    null,
    { label: 'Paste', do: paste, off: !clip || locked, keys: 'Ctrl V' },
    { label: 'Select everything', do: () => setPicked(new Set(rows.map(r => r.path))), keys: 'Ctrl A' },
    { label: hidden ? "Don't show hidden files" : 'Show hidden files', do: () => setHidden(!hidden) },
    { label: 'Refresh', do: () => path && load(path, true), keys: 'F5' },
  ]
  const context = (ev: MouseEvent, e?: Entry) => {
    ev.preventDefault()
    ev.stopPropagation()
    if (!e) return menu(ev.clientX, ev.clientY, folderItems)
    const es = picked.has(e.path) ? chosen : [e]
    if (!picked.has(e.path)) { setPicked(new Set([e.path])); anchor.current = e.path }
    menu(ev.clientX, ev.clientY, itemsFor(es))
  }

  // iPhones have no long press for this, so touch screens get a button.
  const more = (ev: MouseEvent, e: Entry) => {
    ev.stopPropagation()
    const r = ev.currentTarget.getBoundingClientRect()
    if (!picked.has(e.path)) { setPicked(new Set([e.path])); anchor.current = e.path }
    menu(r.left, r.bottom, itemsFor(picked.has(e.path) ? chosen : [e]))
  }

  const keys = (ev: KeyboardEvent) => {
    const mod = ev.ctrlKey || ev.metaKey
    const at = rows.findIndex(r => r.path === anchor.current)
    const held = locked || chosen.some(e => e.guarded)
    const move = (to: number) => {
      const r = rows[Math.min(rows.length - 1, Math.max(0, to))]
      if (!r) return
      if (ev.shiftKey) {
        setPicked(old => new Set(old).add(r.path))
        anchor.current = r.path
      } else pick(r, { ctrlKey: false, metaKey: false, shiftKey: false })
      body.current?.querySelectorAll('tbody tr')[rows.indexOf(r)]?.scrollIntoView({ block: 'nearest' })
    }
    if (ev.key === 'ArrowDown') move(at + 1)
    else if (ev.key === 'ArrowUp' && ev.altKey) list?.parent && go(list.parent)
    else if (ev.key === 'ArrowUp') move(at < 0 ? 0 : at - 1)
    else if (ev.key === 'Home') move(0)
    else if (ev.key === 'End') move(rows.length - 1)
    else if (ev.key === 'Enter' && chosen[0]) openEntry(chosen[0])
    else if (ev.key === 'Backspace' || (ev.key === 'ArrowLeft' && ev.altKey)) goBack()
    else if (ev.key === 'Delete' && !held) trash(chosen, ev.shiftKey)
    else if (ev.key === 'F2' && chosen.length === 1 && !held) rename(chosen[0]!)
    else if (ev.key === 'F5') path && load(path, true)
    else if (ev.key === 'Escape') setPicked(new Set())
    else if (mod && ev.key === 'a') setPicked(new Set(rows.map(r => r.path)))
    else if (mod && ev.key === 'c') take(chosen, false)
    else if (mod && ev.key === 'x' && !held) take(chosen, true)
    else if (mod && ev.key === 'v' && !locked) paste()
    else if (!mod && !ev.altKey && ev.key.length === 1) {
      // Typing a few letters jumps to the first match.
      const now = Date.now()
      typed.current = { text: (now - typed.current.at < 800 ? typed.current.text : '') + ev.key.toLowerCase(), at: now }
      const i = rows.findIndex(r => r.name.toLowerCase().startsWith(typed.current.text))
      if (i >= 0) move(i)
    } else return
    ev.preventDefault()
  }

  const heading = (by: Sort, text: string, cls = '') => (
    <th className={cls} aria-sort={sort.by === by ? (sort.up ? 'ascending' : 'descending') : undefined}>
      <button type="button" onClick={() => setSort({ by, up: sort.by === by ? !sort.up : by === 'name' })}>{text}{sort.by === by && (sort.up ? ' ▴' : ' ▾')}</button>
    </th>
  )
  const total = chosen.reduce((n, e) => n + e.size, 0)

  return (
    <>
      <div className="toolbar">
        <Button className="square" aria-label="Back" title="Back" disabled={!back.length} onClick={goBack}>◂</Button>
        <Button className="square" aria-label="Up one folder" title="Up one folder" disabled={!list?.parent} onClick={() => list?.parent && go(list.parent)}>▴</Button>
        {typing && path ? (
          <form className="path" onSubmit={e => { e.preventDefault(); const v = new FormData(e.currentTarget).get('path'); if (v) go(String(v)); setTyping(false) }}>
            <input name="path" aria-label="Folder" defaultValue={path} autoFocus onFocus={e => e.target.select()} onBlur={() => setTyping(false)} onKeyDown={e => e.key === 'Escape' && setTyping(false)} style={{ border: 0, boxShadow: 'none', minHeight: 0 }} />
          </form>
        ) : (
          <div ref={trail} className="path" onClick={e => e.target === e.currentTarget && setTyping(true)} title="Click the empty part to type a path">
            {path && crumbs(path).map(c => <button key={c.path} type="button" onClick={() => go(c.path)}>{c.name}</button>)}
          </div>
        )}
        <Button icon="folder" disabled={locked || !list} onClick={newFolder}>New folder</Button>
        <Button disabled={locked || !list} onClick={() => chooser.current?.click()}>Upload</Button>
        <input ref={chooser} type="file" multiple hidden onChange={e => { sendFiles([...(e.target.files ?? [])].map(file => ({ file, rel: file.name }))); e.target.value = '' }} />
      </div>
      <div className="files">
        <nav className="places" aria-label="Places">
          {places.map(p => (
            <button key={p.path} type="button" aria-current={p.path === path ? 'page' : undefined} onClick={() => go(p.path)}>
              <Icon name={placeIcon[p.kind]} /><span>{p.name}</span>
              {!!p.total && <><Meter value={1 - (p.free ?? 0) / p.total} label={`${p.name} space used`} /><span className="hint">{memory(p.free ?? 0)} free</span></>}
            </button>
          ))}
        </nav>
        <div ref={body} className={`paper drop${over ? ' over' : ''}`} tabIndex={0} aria-label="Files in this folder" onKeyDown={keys}
          onClick={e => e.target === e.currentTarget && setPicked(new Set())} onContextMenu={e => context(e)}
          onDragOver={e => { if (e.dataTransfer.types.includes('Files')) { e.preventDefault(); setOver(true) } }} onDragLeave={e => e.currentTarget.contains(e.relatedTarget as Node) || setOver(false)} onDrop={drop}>
          {locked && <div className="guarded-note"><Icon name="lock" />Guarded: you can look and copy things out, but not change anything here.</div>}
          {error && <div className="pad stack"><Problem>{error}</Problem><div><Button onClick={() => path && load(path)}>Try again</Button></div></div>}
          {list && !error && !rows.length && (
            <Empty icon="folder" title={list.entries.length ? 'Only hidden files here' : 'Nothing here yet'}>
              {list.entries.length ? <Button onClick={() => setHidden(true)}>Show hidden files</Button> : !locked && <p>Drop files here, or use Upload.</p>}
            </Empty>
          )}
          {!!rows.length && !error && (
            <table aria-multiselectable="true">
              <thead><tr>{heading('name', 'Name')}{heading('size', 'Size', 'col-size right')}{heading('modified', 'Changed', 'col-date')}{touch && <th className="col-more" aria-label="More" />}</tr></thead>
              <tbody>
                {rows.map(e => (
                  <tr key={e.path} aria-selected={picked.has(e.path)} className={e.hidden || (clip?.cut && clip.paths.includes(e.path)) ? 'faded' : undefined}
                    onClick={ev => (small && !ev.ctrlKey && !picked.size ? openEntry(e) : pick(e, ev))}
                    onDoubleClick={() => !small && openEntry(e)} onContextMenu={ev => context(ev, e)}>
                    <td><div className="name"><Icon name={kindOf(e.name, e.dir)} /><span>{e.name}</span>{e.guarded && !locked && <Icon name="lock" />}</div></td>
                    <td className="right num nowrap col-size soft">{e.dir ? '' : size(e.size)}</td>
                    <td className="nowrap col-date soft">{when(e.modified)}</td>
                    {touch && <td className="col-more"><button type="button" aria-label={`More for ${e.name}`} onClick={ev => more(ev, e)}>⋮</button></td>}
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </div>
      </div>
      {!!ups.length && (
        <div className="uploads">
          {ups.map(u => <div key={u.id}><span>{u.name}</span><Meter value={u.share} warn={2} label={`Uploading ${u.name}`} /><Button className="small" onClick={() => u.stop.abort()}>Cancel</Button></div>)}
        </div>
      )}
      <div className="statusbar">
        <span>{chosen.length ? `${plural(chosen.length, 'item')} selected${total ? `, ${size(total)}` : ''}` : list ? plural(rows.length, 'item') : ''}{list?.skipped ? `, ${list.skipped} unreadable` : ''}</span>
        {!!chosen.length && (
          <>
            <Button className="small" onClick={() => save(chosen)}>Download</Button>
            <Button className="small" onClick={e => { const r = e.currentTarget.getBoundingClientRect(); menu(r.left, r.top, itemsFor(chosen)) }}>More…</Button>
          </>
        )}
      </div>
    </>
  )
}

// Turns a dropped folder into its files, with their places inside it.
async function walk(entry: FileSystemEntry, dir = ''): Promise<{ file: File; rel: string }[]> {
  const rel = dir + entry.name
  if (entry.isFile) {
    return new Promise(done => (entry as FileSystemFileEntry).file(file => done([{ file, rel }]), () => done([])))
  }
  const reader = (entry as FileSystemDirectoryEntry).createReader()
  const out: { file: File; rel: string }[] = []
  for (;;) { // gives at most 100 at a time
    const batch = await new Promise<FileSystemEntry[]>(done => reader.readEntries(done, () => done([])))
    if (!batch.length) return out
    for (const e of batch) out.push(...await walk(e, rel + '/'))
  }
}
