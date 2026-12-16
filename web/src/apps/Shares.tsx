import { useState } from 'react'
import { del, get, inApp, post, type Entry, type Share } from '../api'
import { useMachine } from '../Desktop'
import { Icon } from '../icons'
import { copyText, kindOf, size, usePoll } from '../lib'
import { Button, Check, Empty, Problem, useDesk } from '../ui'

/** The address other people can open. In the desktop app the page's own
    address only works on this computer, so use the machine's instead. */
function useLink() {
  const { me } = useMachine()
  return (s: Share) => {
    if (!inApp) return `${location.origin}/s/${s.key}`
    const a = me?.listening.find(x => !x.startsWith('127.') && !x.startsWith('[') && x.endsWith(':' + me.config.port))
    if (!a) return `http://127.0.0.1:${me?.config.port ?? 8420}/s/${s.key}`
    return `${a.startsWith('100.') ? 'http' : 'https'}://${a}/s/${s.key}`
  }
}

export function useShareDialog() {
  const { ask, say } = useDesk()
  const link = useLink()
  return async (e: Entry) => {
    const pick = { hours: 24, once: false }
    const go = await ask({ title: 'Share a link', ok: 'Make the link', body: <Options name={e.name} dir={e.dir} set={p => Object.assign(pick, p)} /> })
    if (go === null) return
    try {
      const s = await post<Share>('api/shares', { path: e.path, hours: pick.hours, limit: pick.once ? 1 : 0 })
      const url = link(s)
      const copied = await copyText(url)
      await ask({ title: 'Link ready', noCancel: true, ok: 'Done', body: <><p>{copied ? "It's on your clipboard." : 'Copy it from here:'}</p><LinkBox url={url} /></> })
    } catch (err) { say((err as Error).message, true) }
  }
}

function Options({ name, dir, set }: { name: string; dir: boolean; set: (p: { hours?: number; once?: boolean }) => void }) {
  const [once, setOnce] = useState(false)
  return (
    <div className="stack">
      <p>Anyone with the link can download <strong>{name}</strong>{dir && ' as a zip'} without signing in, as long as they can reach this machine: they're on the same Tailscale or home network.</p>
      <div className="field">
        <label htmlFor="share-life">The link works for</label>
        <select id="share-life" defaultValue="24" onChange={e => set({ hours: Number(e.target.value) })}>
          <option value="1">1 hour</option><option value="24">1 day</option><option value="168">1 week</option><option value="0">Until I turn it off</option>
        </select>
      </div>
      <Check label="One download only" checked={once} onChange={v => { setOnce(v); set({ once: v }) }} />
    </div>
  )
}

function LinkBox({ url }: { url: string }) {
  const [done, setDone] = useState(false)
  return (
    <div className="copy">
      <input readOnly value={url} aria-label="Link" onFocus={e => e.target.select()} />
      <Button onClick={async () => { if (await copyText(url)) setDone(true) }}>{done ? 'Copied' : 'Copy'}</Button>
    </div>
  )
}

function left(iso: string) {
  const m = (new Date(iso).getTime() - Date.now()) / 60000
  if (m > 2880) return `${Math.floor(m / 1440)} days left`
  if (m > 120) return `${Math.floor(m / 60)} hours left`
  return `${Math.max(1, Math.round(m))} min left`
}

export function Shares() {
  const list = usePoll(() => get<Share[]>('api/shares'), 10_000)
  const link = useLink()
  const { say } = useDesk()
  const off = async (s: Share) => {
    try { await del('api/shares/' + s.id); say(`The link to ${s.name} no longer works.`) } catch (e) { say((e as Error).message, true) }
    list.reload()
  }
  return (
    <div className="paper">
      <Problem>{list.error}</Problem>
      {list.data?.length === 0 && <Empty icon="shares" title="No links yet"><p>In Files, right-click something and choose "Share a link".</p></Empty>}
      {!!list.data?.length && (
        <table>
          <thead><tr><th><span>Name</span></th><th className="hide-small"><span>Used</span></th><th><span>Ends</span></th><th><span>Link</span></th></tr></thead>
          <tbody>
            {list.data.map(s => (
              <tr key={s.id}>
                <td title={s.path}><div className="name"><Icon name={kindOf(s.name, s.dir)} /><span>{s.name}</span>{!s.dir && <span className="soft hide-small">{size(s.size)}</span>}</div></td>
                <td className="hide-small nowrap">{s.limit ? `${s.downloads} of ${s.limit}` : s.downloads}</td>
                <td className="nowrap">{s.expires ? left(s.expires) : 'Never'}</td>
                <td className="nowrap"><div className="row" style={{ flexWrap: 'nowrap' }}>
                  <Button className="small" onClick={async () => say((await copyText(link(s))) ? 'Link copied.' : link(s))}>Copy</Button>
                  <Button className="small" onClick={() => off(s)}>Turn off</Button>
                </div></td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </div>
  )
}
