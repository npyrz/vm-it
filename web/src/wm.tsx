import {
  createContext, useCallback, useContext, useEffect, useMemo, useRef, useState,
  type ComponentType, type PointerEvent as RPointerEvent, type ReactNode,
} from 'react'
import { Icon, type IconName } from './icons'
import { calm, useSmall } from './lib'

export interface AppDef {
  title: string
  icon: IconName
  size: [number, number]
  view: ComponentType<{ win: Win }>
  /** Opening it again brings the open one forward. */
  single?: boolean
}

export interface Win {
  id: number
  app: string
  title: string
  icon: IconName
  args: Record<string, unknown>
  x: number; y: number; w: number; h: number; z: number
  min: boolean
  max: boolean
}

interface WM {
  wins: Win[]
  top: number | undefined
  open: (app: string, args?: Record<string, unknown>, from?: DOMRect) => void
  close: (id: number) => void
  focus: (id: number) => void
  patch: (id: number, p: Partial<Win>) => void
  minimize: (id: number) => void
  showDesktop: () => void
  guards: Map<number, () => boolean | Promise<boolean>>
}

const Ctx = createContext<WM>(null as unknown as WM)
export const useWM = () => useContext(Ctx)

const BAR = 44

/** Lets a window object to being closed, for example with unsaved text in it. */
export function useCloseGuard(id: number, allow: () => boolean | Promise<boolean>) {
  const { guards } = useWM()
  const latest = useRef(allow)
  latest.current = allow
  useEffect(() => {
    guards.set(id, () => latest.current())
    return () => { guards.delete(id) }
  }, [guards, id])
}

export function WindowManager({ apps, children }: { apps: Record<string, AppDef>; children: ReactNode }) {
  const [wins, setWins] = useState<Win[]>([])
  const next = useRef(1)
  const guards = useRef(new Map<number, () => boolean | Promise<boolean>>()).current
  const winsNow = useRef(wins)
  winsNow.current = wins
  const highest = (l: Win[]) => l.reduce((m, w) => Math.max(m, w.z), 0)

  const focus = useCallback((id: number) => setWins(l => {
    const w = l.find(w => w.id === id)
    if (!w || (!w.min && w.z === highest(l))) return l
    return l.map(w => (w.id === id ? { ...w, min: false, z: highest(l) + 1 } : w))
  }), [])

  const open = useCallback((app: string, args: Record<string, unknown> = {}, from?: DOMRect) => {
    const def = apps[app]
    if (!def) return
    const have = def.single && winsNow.current.find(w => w.app === app)
    if (have) {
      setWins(l => l.map(w => (w.id === have.id ? { ...w, args: { ...w.args, ...args }, min: false, z: highest(l) + 1 } : w)))
      return
    }
    const id = next.current++
    const w = Math.min(def.size[0], innerWidth - 32), h = Math.min(def.size[1], innerHeight - BAR - 24)
    // Each new window steps down and right a little, and wraps around.
    const n = (id - 1) % 6
    const x = Math.max(8, Math.min((innerWidth - w) / 2 - 60 + n * 30, innerWidth - w - 8))
    const y = Math.max(8, Math.min((innerHeight - BAR - h) / 2 - 50 + n * 28, innerHeight - BAR - h - 8))
    setWins(l => [...l, { id, app, args, title: def.title, icon: def.icon, x, y, w, h, z: highest(l) + 1, min: false, max: false }])
    if (from) zoomRects(from, new DOMRect(x, y, w, h))
  }, [apps])

  const close = useCallback(async (id: number) => {
    if (guards.has(id) && !(await guards.get(id)!())) return
    setWins(l => l.filter(w => w.id !== id))
  }, [guards])

  const patch = useCallback((id: number, p: Partial<Win>) => setWins(l => l.map(w => (w.id === id ? { ...w, ...p } : w))), [])
  const minimize = useCallback((id: number) => patch(id, { min: true }), [patch])
  const showDesktop = useCallback(() => setWins(l => (l.every(w => w.min) ? l.map(w => ({ ...w, min: false })) : l.map(w => ({ ...w, min: true })))), [])

  const shown = wins.filter(w => !w.min)
  const top = shown.reduce<Win | undefined>((a, b) => (!a || b.z > a.z ? b : a), undefined)?.id
  const value = useMemo<WM>(() => ({ wins, top, open, close, focus, patch, minimize, showDesktop, guards }),
    [wins, top, open, close, focus, patch, minimize, showDesktop, guards])

  return (
    <Ctx.Provider value={value}>
      {children}
      {wins.map(w => {
        const View = apps[w.app]!.view
        return <Frame key={w.id} win={w} active={w.id === top}><View win={w} /></Frame>
      })}
    </Ctx.Provider>
  )
}

type Edge = 'move' | 'n' | 's' | 'e' | 'w' | 'ne' | 'nw' | 'se' | 'sw'
const edges: Edge[] = ['n', 's', 'e', 'w', 'ne', 'nw', 'se', 'sw']

function Frame({ win, active, children }: { win: Win; active: boolean; children: ReactNode }) {
  const { close, focus, patch, minimize } = useWM()
  const small = useSmall()
  const el = useRef<HTMLElement>(null)
  const full = win.max || small

  useEffect(() => {
    if (active && !el.current?.contains(document.activeElement)) el.current?.focus({ preventScroll: true })
  }, [active])

  const drag = (edge: Edge) => (e: RPointerEvent) => {
    if (e.button !== 0 || full || (e.target as HTMLElement).closest('button')) return
    const node = el.current!
    e.currentTarget.setPointerCapture(e.pointerId)
    const from = { x: e.clientX, y: e.clientY }
    let box = pick(win)
    const minW = 280, minH = 160
    const move = (m: PointerEvent) => {
      const dx = m.clientX - from.x, dy = m.clientY - from.y
      let { x, y, w, h } = { x: win.x, y: win.y, w: win.w, h: win.h }
      if (edge === 'move') {
        // Some of the title always stays reachable.
        x = Math.min(Math.max(x + dx, 80 - w), innerWidth - 80)
        y = Math.min(Math.max(y + dy, 0), innerHeight - BAR - 30)
      } else {
        if (edge.includes('e')) w = Math.max(minW, w + dx)
        if (edge.includes('s')) h = Math.max(minH, h + dy)
        if (edge.includes('w')) { const nw = Math.max(minW, w - dx); x += w - nw; w = nw }
        if (edge.includes('n')) { const nh = Math.max(minH, Math.min(h - dy, y + h)); y += h - nh; h = nh }
      }
      box = { x, y, w, h }
      // Write straight to the element; React hears about it once, at the end.
      node.style.transform = `translate(${x}px, ${y}px)`
      node.style.width = w + 'px'
      node.style.height = h + 'px'
    }
    const end = () => {
      removeEventListener('pointermove', move)
      removeEventListener('pointerup', end)
      removeEventListener('pointercancel', end)
      patch(win.id, box)
    }
    addEventListener('pointermove', move)
    addEventListener('pointerup', end)
    addEventListener('pointercancel', end)
  }

  return (
    <section
      ref={el} tabIndex={-1} role="dialog" aria-label={win.title}
      className={`win${active ? ' active' : ''}${full ? ' full' : ''}`}
      hidden={win.min}
      style={full ? { zIndex: win.z } : { zIndex: win.z, width: win.w, height: win.h, transform: `translate(${win.x}px, ${win.y}px)` }}
      onPointerDownCapture={() => focus(win.id)}
      onFocusCapture={() => active || focus(win.id)}
    >
      <header className="tab" onPointerDown={drag('move')} onDoubleClick={e => {
        if (!(e.target as HTMLElement).closest('button')) patch(win.id, { max: !win.max })
      }}>
        <Icon name={win.icon} />
        <h2>{win.title}</h2>
        <div className="tab-buttons">
          <button type="button" aria-label="Minimize" title="Minimize" onClick={() => minimize(win.id)}><i className="g-min" /></button>
          {!small && (
            <button type="button" aria-label={win.max ? 'Restore' : 'Maximize'} title={win.max ? 'Restore' : 'Maximize'} onClick={() => patch(win.id, { max: !win.max })}>
              <i className={win.max ? 'g-restore' : 'g-max'} />
            </button>
          )}
          <button type="button" aria-label="Close" title="Close" onClick={() => close(win.id)}><i className="g-close" /></button>
        </div>
      </header>
      <div className="win-body">{children}</div>
      {!full && edges.map(e => <div key={e} className={`edge edge-${e}`} onPointerDown={drag(e)} />)}
    </section>
  )
}

const pick = ({ x, y, w, h }: Win) => ({ x, y, w, h })

// The outline that used to race from an icon to its new window, back when
// machines were too slow to animate the window itself.
function zoomRects(from: DOMRect, to: DOMRect) {
  if (calm() || innerWidth <= 720) return
  for (let i = 0; i < 4; i++) {
    const d = document.createElement('div')
    d.className = 'zoom-rect'
    document.body.append(d)
    const at = (r: DOMRect) => ({ transform: `translate(${r.x}px, ${r.y}px)`, width: r.width + 'px', height: r.height + 'px' })
    d.animate([{ ...at(from), opacity: 1 }, { ...at(to), opacity: 1 }], { duration: 190, delay: i * 28, easing: 'cubic-bezier(.2,.7,.3,1)', fill: 'backwards' })
      .finished.finally(() => d.remove())
  }
}
