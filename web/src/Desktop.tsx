import { createContext, useContext, useEffect, useRef, useState } from 'react'
import { get, inApp, post, type Hello, type Me, type Reading } from './api'
import { Wallpaper, hourThere } from './App'
import { About } from './apps/About'
import { Bin } from './apps/Bin'
import { Files } from './apps/Files'
import { Log } from './apps/Log'
import { Notes } from './apps/Notes'
import { Settings } from './apps/Settings'
import { Shares } from './apps/Shares'
import { Shell } from './apps/Shell'
import { Tasks } from './apps/Tasks'
import { Viewer } from './apps/Viewer'
import { Vitals } from './apps/Vitals'
import { Icon } from './icons'
import { baseName, kindOf, usePoll } from './lib'
import { useDesk } from './ui'
import { WindowManager, useWM, type AppDef } from './wm'

const apps: Record<string, AppDef> = {
  files: { title: 'Files', icon: 'folder', size: [860, 540], view: Files },
  shell: { title: 'Shell', icon: 'shell', size: [780, 480], view: Shell },
  vitals: { title: 'Vitals', icon: 'vitals', size: [720, 560], view: Vitals, single: true },
  tasks: { title: 'Running programs', icon: 'tasks', size: [620, 520], view: Tasks, single: true },
  shares: { title: 'Shared links', icon: 'shares', size: [720, 400], view: Shares, single: true },
  bin: { title: 'Recycle bin', icon: 'bin', size: [680, 400], view: Bin, single: true },
  log: { title: 'Logbook', icon: 'log', size: [720, 460], view: Log, single: true },
  settings: { title: 'Control panel', icon: 'settings', size: [720, 540], view: Settings, single: true },
  about: { title: 'About', icon: 'about', size: [420, 400], view: About, single: true },
  notes: { title: 'Notes', icon: 'text', size: [680, 500], view: Notes },
  viewer: { title: 'Viewer', icon: 'image', size: [760, 560], view: Viewer },
}
const onDesktop = ['files', 'shell', 'vitals', 'tasks', 'shares', 'bin', 'log', 'settings']
const inStart = ['files', 'shell', 'notes', 'vitals', 'tasks', 'shares', 'bin', 'log', 'settings', 'about']

interface Machine {
  me: Me | undefined
  reload: () => void
  now: Reading | undefined
  /** True when the machine has stopped answering. */
  lost: boolean
}
const MachineCtx = createContext<Machine>({ me: undefined, reload() {}, now: undefined, lost: false })
export const useMachine = () => useContext(MachineCtx)

/** Opens a file in whatever suits it. Returns false when only a download will do. */
export function useOpenFile() {
  const { open } = useWM()
  return (path: string, siblings: string[] = []) => {
    const k = kindOf(baseName(path))
    if (k === 'image' || k === 'video' || k === 'audio') open('viewer', { path, siblings })
    else if (k === 'text' || k === 'code' || k === 'file') open('notes', { path })
    else return false
    return true
  }
}

export function Desktop({ hello, refresh }: { hello: Hello; refresh: () => void }) {
  const me = usePoll(() => get<Me>('api/me'), 60_000)
  const vit = usePoll(() => get<Reading>('api/vitals'), 2500)
  const name = me.data?.name ?? hello.name
  // Renaming the machine changes its colour and view, so reload the basics.
  useEffect(() => { if (name !== hello.name) refresh() }, [name, hello.name, refresh])
  return (
    <MachineCtx.Provider value={{ me: me.data, reload: me.reload, now: vit.data, lost: !!vit.error }}>
      <div className="desktop">
        <Wallpaper name={hello.name} time={hello.time} load={(vit.data?.now.cpu ?? 15) / 100} />
        <WindowManager apps={apps}>
          <Shortcuts />
          <Taskbar name={name} time={hello.time} />
        </WindowManager>
      </div>
    </MachineCtx.Provider>
  )
}

function Shortcuts() {
  const { open } = useWM()
  const { me } = useMachine()
  return (
    <div className="shortcuts">
      {onDesktop.filter(a => a !== 'shell' || me?.config.terminal !== false).map(a => (
        <button key={a} type="button" className="shortcut" onClick={e => open(a, {}, e.currentTarget.getBoundingClientRect())}>
          <Icon name={apps[a]!.icon} size={48} /><span>{apps[a]!.title}</span>
        </button>
      ))}
    </div>
  )
}

const two = (n: number) => String(n).padStart(2, '0')

function Taskbar({ name, time }: { name: string; time: string }) {
  const { wins, top, open, focus, minimize, showDesktop } = useWM()
  const { me, now, lost } = useMachine()
  const { ask, say } = useDesk()
  const [menu, setMenu] = useState(false)
  const el = useRef<HTMLDivElement>(null)
  const [, tick] = useState(0)
  useEffect(() => { const t = setInterval(() => tick(n => n + 1), 10_000); return () => clearInterval(t) }, [])
  useEffect(() => {
    if (!menu) return
    const off = (e: Event) => { if (!el.current?.contains(e.target as Node)) setMenu(false) }
    const esc = (e: KeyboardEvent) => e.key === 'Escape' && setMenu(false)
    addEventListener('pointerdown', off, true)
    addEventListener('keydown', esc)
    el.current?.querySelector<HTMLButtonElement>('.startmenu nav button')?.focus()
    return () => { removeEventListener('pointerdown', off, true); removeEventListener('keydown', esc) }
  }, [menu])

  const power = async (action: 'restart' | 'shutdown' | 'sleep', label: string, body: string) => {
    setMenu(false)
    const typed = await ask({ title: `${label} ${name}?`, body, typed: name, ok: label, danger: true })
    if (typed === null) return
    try {
      const r = await post<{ dryRun: boolean }>('api/power', { action, name: typed })
      say(r.dryRun ? 'Dry run: nothing really happened.' : `${name} is on its way. This page reconnects if it comes back.`)
    } catch (e) { say((e as Error).message, true) }
  }
  const out = async () => {
    setMenu(false)
    await post('api/logout').catch(() => {})
    location.reload()
  }
  const guarded = me?.config.guard.power
  const hour = hourThere(time), h = Math.floor(hour), m = Math.floor((hour % 1) * 60)
  const cpu = now?.now.cpu ?? 0
  const step = (e: React.KeyboardEvent) => {
    if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return
    e.preventDefault()
    const all = [...e.currentTarget.querySelectorAll<HTMLButtonElement>('button:not(:disabled)')]
    all[(all.indexOf(document.activeElement as HTMLButtonElement) + (e.key === 'ArrowDown' ? 1 : all.length - 1)) % all.length]?.focus()
  }
  return (
    <div ref={el}>
      {menu && (
        <div className="startmenu" onKeyDown={step}>
          <div className="spine" aria-hidden="true">{name}</div>
          <nav aria-label="Programs">
            {inStart.filter(a => a !== 'shell' || me?.config.terminal !== false).map(a => (
              <button key={a} type="button" onClick={() => { setMenu(false); open(a) }}><Icon name={apps[a]!.icon} />{apps[a]!.title}</button>
            ))}
            <hr />
            {guarded ? <button type="button" disabled><Icon name="lock" />Power is guarded</button> : (
              <>
                <button type="button" onClick={() => power('sleep', 'Sleep', "It stops answering until something wakes it. If it can't be woken over the network, someone has to press a key on it.")}><Icon name="power" />Sleep</button>
                <button type="button" onClick={() => power('restart', 'Restart', 'Everything running on it stops, shells included. It should be back in a few minutes.')}><Icon name="power" />Restart</button>
                <button type="button" onClick={() => power('shutdown', 'Shut down', 'Everything running on it stops. Someone will have to switch it on again.')}><Icon name="power" />Shut down</button>
              </>
            )}
            <hr />
            {inApp
              ? <button type="button" onClick={() => { location.href = '/' }}><Icon name="laptop" />All machines</button>
              : <button type="button" onClick={out}><Icon name="lock" />Sign out</button>}
          </nav>
        </div>
      )}
      <div className="taskbar">
        <button type="button" className="btn start" aria-expanded={menu} aria-haspopup="true" aria-label={`${name}: programs and power`} onClick={() => setMenu(!menu)}>
          <Icon name="laptop" /><span>{name}</span>
        </button>
        <div className="running">
          {wins.map(w => (
            <button key={w.id} type="button" className="btn" aria-pressed={w.id === top} title={w.title} onClick={() => (w.id === top ? minimize(w.id) : focus(w.id))}>
              <Icon name={w.icon} /><span>{w.title}</span>
            </button>
          ))}
        </div>
        <div className="tray">
          <button type="button" onClick={() => open('vitals')} title={lost ? 'Not answering' : `Processor ${Math.round(cpu)}% busy`} aria-label={lost ? 'Not answering' : `Processor ${Math.round(cpu)} percent busy. Open vitals`}>
            {lost ? <span className="offline">No answer</span> : <span className="load">{[10, 30, 50, 70, 90].map(v => <i key={v} className={cpu >= v ? 'on' : ''} />)}</span>}
          </button>
          <button type="button" onClick={showDesktop} title="The machine's own clock. Click to show the desktop." aria-label={`${two(h)}:${two(m)} on ${name}. Show the desktop`}>{two(h)}:{two(m)}</button>
        </div>
      </div>
    </div>
  )
}
