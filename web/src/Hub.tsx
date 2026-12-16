import { useState } from 'react'
import { ApiError, request, sentence, type Reading } from './api'
import { Wallpaper } from './App'
import { Icon } from './icons'
import { accentOf, usePoll } from './lib'
import { Button, Field, Meter, Problem, useDesk } from './ui'

interface Row { id: string; name: string; url: string; macs: string[] }
type Status = { state: 'on' | 'off' | 'signed-out'; name: string; why?: string; reading?: Reading }

const hub = <T,>(method: string, path: string, body?: unknown) => request<T>(method, 'hub/api/' + path, body, '/')

/** The desktop app's front page: every machine you've added. */
export function Hub() {
  const list = usePoll(() => hub<Row[]>('GET', 'machines'), 0)
  const [adding, setAdding] = useState(false)
  const rows = list.data
  return (
    <div className="desktop">
      <Wallpaper name="vmit" />
      <main className="hub">
        <h1>{rows?.length ? 'Your machines' : 'Add your first machine'}</h1>
        <Problem>{list.error}</Problem>
        {!!rows?.length && <div className="machines">{rows.map(r => <MachineCard key={r.id} row={r} reload={list.reload} />)}</div>}
        {rows && (adding || !rows.length
          ? <Add cancel={rows.length ? () => setAdding(false) : undefined} done={() => { setAdding(false); list.reload() }} />
          : <Button main onClick={() => setAdding(true)}>Add a machine</Button>)}
      </main>
    </div>
  )
}

function MachineCard({ row, reload }: { row: Row; reload: () => void }) {
  const { ask, say, menu } = useDesk()
  const st = usePoll(() => hub<Status>('GET', `machines/${row.id}/status`), 5000, [row.id])
  const state = st.data?.state
  const now = st.data?.reading
  const name = st.data?.name ?? row.name // it may have been renamed since
  const wake = async () => {
    try {
      const r = await hub<{ via: string[] }>('POST', `machines/${row.id}/wake`, {})
      say(`Wake-up call sent${r.via.length ? ` from here and from ${r.via.join(', ')}` : ''}. It can take a minute.`)
    } catch (e) { say((e as Error).message, true) }
  }
  const remove = async () => {
    const sure = await ask({ title: `Remove ${name}?`, body: "It disappears from this list and the app is signed out of it. Nothing on the machine itself changes.", ok: 'Remove' })
    if (sure === null) return
    try { await hub('DELETE', 'machines/' + row.id); reload() } catch (e) { say((e as Error).message, true) }
  }
  const go = () => { location.href = `/m/${row.id}/` }
  return (
    <div className={`machine${state === 'off' ? ' off' : ''}`} style={{ '--accent': accentOf(name) } as React.CSSProperties}>
      <h2 className="tab" style={{ background: 'var(--accent)', color: '#1d1a29', display: 'inline-flex', paddingRight: 14 }}>{name}</h2>
      <button type="button" className="open" onClick={go} aria-label={`Open ${name}`}>
        <Icon name="laptop" size={80} />
        <div className="stats">
          {state === 'on' && now ? (
            <>
              <div>CPU<Meter value={now.now.cpu / 100} label="Processor" /></div>
              <div>RAM<Meter value={now.now.mem / 100} label="Memory" /></div>
              <span className="soft system">{now.machine.system}</span>
            </>
          ) : <span className="soft">{!state ? 'Checking…' : state === 'signed-out' ? 'Signed out. Remove it and add it again.' : st.data?.why ? sentence(st.data.why) : 'Not answering'}</span>}
        </div>
      </button>
      <Button className="small square more" aria-label={`More for ${name}`} onClick={e => {
        const r = e.currentTarget.getBoundingClientRect()
        menu(r.left, r.bottom, [
          { label: 'Open', icon: 'laptop', do: go },
          { label: 'Wake up', icon: 'power', do: wake, off: !row.macs?.length },
          null,
          { label: 'Remove', icon: 'bin', do: remove },
        ])
      }}>⋯</Button>
    </div>
  )
}

function Add({ done, cancel }: { done: () => void; cancel?: () => void }) {
  const [url, setUrl] = useState('')
  const [password, setPassword] = useState('')
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const { ask } = useDesk()
  const add = async (fingerprint?: string) => {
    setBusy(true)
    setError(undefined)
    try {
      const r = await hub<{ fingerprint?: string }>('POST', 'machines', { url, password, fingerprint })
      if (r.fingerprint) {
        const yes = await ask({
          title: 'First time here', ok: 'Trust it',
          body: <><p>Nobody has vouched for this machine's certificate, which is normal on a home network. If you're on your own network, carry on. The app will remember it and warn you if it ever changes.</p><p><code>{r.fingerprint.match(/.{4}/g)?.slice(0, 8).join(' ')}</code></p></>,
        })
        if (yes === null) return
        return await add(r.fingerprint)
      }
      done()
    } catch (e) {
      setError((e as ApiError).message)
    } finally { setBusy(false) }
  }
  return (
    <form className="ask" onSubmit={e => { e.preventDefault(); add() }}>
      <h2 className="tab">Add a machine</h2>
      <div className="ask-body">
        <p>Run <code>vmit install</code> on the spare machine and set its password there first. Then add it here.</p>
        <Field label="Address" placeholder="100.101.102.103 or old-laptop" autoFocus value={url} onChange={e => setUrl(e.target.value)} hint="vmit status shows it on the machine." />
        <Field label="Its password" type="password" autoComplete="off" value={password} onChange={e => setPassword(e.target.value)} hint="Used once, to get the app its own key. It isn't saved." />
        <Problem>{error}</Problem>
        <div className="row end">
          {cancel && <Button onClick={cancel}>Cancel</Button>}
          <Button type="submit" main disabled={busy || !url.trim() || !password}>{busy ? 'Connecting…' : 'Add'}</Button>
        </div>
      </div>
    </form>
  )
}
