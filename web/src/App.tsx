import { useCallback, useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { base, get, inApp, onSignedOut, post, type Hello, type Me } from './api'
import { Desktop } from './Desktop'
import { Hub } from './Hub'
import { accentOf, calm, memory, pref, span } from './lib'
import { Button, DeskProvider, Field, Problem } from './ui'
import { draw } from './wallpaper'

export function App() {
  const [hello, setHello] = useState<Hello | 'hub'>()
  const [error, setError] = useState<string>()
  const load = useCallback(async () => {
    try {
      if (!inApp) {
        // Inside the desktop app, "/" is the list of machines.
        const hub = await fetch('/hub/api/hello').then(r => (r.ok && r.headers.get('content-type')?.includes('json') ? r.json() : null), () => null) as { hub?: boolean } | null
        if (hub?.hub) return setHello('hub')
      }
      setHello(await get<Hello>('api/hello'))
      setError(undefined)
    } catch (e) {
      setError((e as Error).message)
    }
  }, [])
  useEffect(() => {
    load()
    onSignedOut(() => setHello(h => (h && h !== 'hub' ? { ...h, signedIn: false } : h)))
  }, [load])
  useEffect(() => {
    if (!error || hello) return
    const t = setInterval(load, 4000)
    return () => clearInterval(t)
  }, [error, hello, load])

  const name = hello && hello !== 'hub' ? hello.name : 'vmit'
  useLayoutEffect(() => {
    document.documentElement.style.setProperty('--accent', accentOf(name))
    document.title = name === 'vmit' ? 'vmit' : `${name} – vmit`
  }, [name])

  if (hello === 'hub') return <DeskProvider><Hub /></DeskProvider>
  if (!hello) {
    return (
      <div className="desktop">
        <Wallpaper name="vmit" />
        {error && (
          <div className="gate"><div className="card"><h2 className="tab">No answer</h2><div className="ask-body">
            <p>{error} Trying again every few seconds.</p>
            <p className="soft">Check that the machine is on and awake, and that you're on the same network or connected to Tailscale.</p>
            {inApp && <Button onClick={() => { location.href = '/' }}>All machines</Button>}
          </div></div></div>
        )}
      </div>
    )
  }
  return (
    <DeskProvider>
      {hello.signedIn
        ? <PowerOn><Desktop hello={hello} refresh={load} /></PowerOn>
        : <div className="desktop"><Wallpaper name={hello.name} time={hello.time} /><Gate hello={hello} done={load} /></div>}
    </DeskProvider>
  )
}

/** The machine's own view. time is its clock, offset included. */
export function Wallpaper({ name, time, load = 0.15 }: { name: string; time?: string; load?: number }) {
  const el = useRef<HTMLCanvasElement>(null)
  const steps = Math.round(load * 6) / 6 // redraw only when it would look different
  useEffect(() => {
    const paint = () => el.current && draw(el.current, name, hourThere(time), steps)
    paint()
    const ro = new ResizeObserver(paint)
    ro.observe(el.current!)
    const t = setInterval(paint, 5 * 60_000)
    return () => { ro.disconnect(); clearInterval(t) }
  }, [name, steps, time && offset(time)])
  return <canvas ref={el} className="wallpaper" aria-hidden="true" />
}

const offset = (iso: string) => /([+-])(\d\d):(\d\d)$/.exec(iso)?.[0] ?? 'Z'
export function hourThere(time?: string) {
  const now = new Date()
  if (!time) return now.getHours() + now.getMinutes() / 60
  const m = /([+-])(\d\d):(\d\d)$/.exec(time)
  const mins = m ? (m[1] === '-' ? -1 : 1) * (Number(m[2]) * 60 + Number(m[3])) : 0
  return (((now.getTime() / 60000 + mins) % 1440) + 1440) % 1440 / 60
}

function Gate({ hello, done }: { hello: Hello; done: () => void }) {
  const [code, setCode] = useState('')
  const [a, setA] = useState('')
  const [b, setB] = useState('')
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const setup = hello.needsSetup
  const submit = async () => {
    if (setup && a !== b) return setError("Those passwords don't match.")
    setBusy(true)
    setError(undefined)
    try {
      await post(setup ? 'api/setup' : 'api/login', setup ? { code, password: a } : { password: a })
      sessionStorage.removeItem('vmit.post' + base)
      done()
    } catch (e) {
      setError((e as Error).message)
      setBusy(false)
    }
  }
  if (inApp) {
    return (
      <div className="gate"><div className="card"><h2 className="tab">{hello.name}</h2><div className="ask-body">
        <p>This machine no longer knows the app. Its password may have changed, or the app was signed out there.</p>
        <p>Remove it from your list and add it again with its current password.</p>
        <Button main onClick={() => { location.href = '/' }}>All machines</Button>
      </div></div></div>
    )
  }
  return (
    <div className="gate">
      <form onSubmit={e => { e.preventDefault(); submit() }}>
        <h2 className="tab">{setup ? 'First-time setup' : 'Sign in'}</h2>
        <div className="ask-body">
          <h1>{hello.name}</h1>
          {setup && (
            <>
              <p>Prove this machine is yours: run <code>vmit code</code> on it and type the code it shows. Then choose a password.</p>
              <Field label="Setup code" placeholder="XXXX-XXXX-XXXX" autoFocus value={code} onChange={e => setCode(e.target.value)} autoCapitalize="characters" />
            </>
          )}
          <Field label={setup ? 'New password' : 'Password'} type="password" autoFocus={!setup} value={a} onChange={e => setA(e.target.value)}
            autoComplete={setup ? 'new-password' : 'current-password'} hint={setup ? 'At least 10 characters. It opens a shell on this machine, so make it a good one.' : undefined} />
          {setup && <Field label="Same again" type="password" autoComplete="new-password" value={b} onChange={e => setB(e.target.value)} />}
          <Problem>{error}</Problem>
          <div className="row end"><Button type="submit" main disabled={busy || !a || (setup && (!code || !b))}>{busy ? 'One moment…' : setup ? 'Set up' : 'Sign in'}</Button></div>
        </div>
      </form>
    </div>
  )
}

/** Old machines counted their memory out loud when you switched them on. This
    one does too, with its real numbers, once per visit. */
function PowerOn({ children }: { children: ReactNode }) {
  const key = 'vmit.post' + base
  const [on, setOn] = useState(() => {
    try { return !sessionStorage.getItem(key) && !calm() && pref.get('post') !== 'off' } catch { return false }
  })
  const [me, setMe] = useState<Me>()
  useEffect(() => {
    if (!on) return
    let t = setTimeout(() => setOn(false), 4000) // never hold anyone up
    get<Me>('api/me').then(m => {
      setMe(m)
      clearTimeout(t)
      t = setTimeout(() => setOn(false), 1900)
    }, () => setOn(false))
    const skip = () => setOn(false)
    addEventListener('keydown', skip)
    return () => { clearTimeout(t); removeEventListener('keydown', skip) }
  }, [on])
  useEffect(() => { if (!on) try { sessionStorage.setItem(key, '1') } catch { /* private window */ } }, [on, key])
  if (!on) return children
  const m = me?.machine
  const fact = (name: string, value: ReactNode) => <span className="fact"><span>{name}</span><span>{value}</span></span>
  const lines: ReactNode[] = m ? [
    <><b>vmit</b> {me.version}</>,
    ' ',
    fact('Machine', <b>{me.name}</b>),
    fact('Processor', m.cpu || m.arch),
    fact('Memory', `${memory(m.memory)} OK`),
    fact('System', m.system),
    fact('Account', me.account),
    fact('Up for', span(Date.now() - new Date(m.booted).getTime())),
    ' ',
    fact('Guards', me.config.guard.power || me.config.guard.processes?.length || me.config.guard.paths?.length ? 'on' : 'none set'),
    <>Starting desktop…</>,
  ] : []
  return (
    <div className="post" onClick={() => setOn(false)} role="status">
      {lines.map((l, i) => <p key={i} style={{ animationDelay: `${i * 90}ms` }}>{l}</p>)}
    </div>
  )
}
