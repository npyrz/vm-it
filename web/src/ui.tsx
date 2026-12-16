import {
  createContext, useCallback, useContext, useEffect, useId, useLayoutEffect, useMemo, useRef, useState,
  type ButtonHTMLAttributes, type InputHTMLAttributes, type ReactNode,
} from 'react'
import { createPortal } from 'react-dom'
import { Icon, type IconName } from './icons'

export function Button({ icon, main, className = '', children, ...rest }: ButtonHTMLAttributes<HTMLButtonElement> & { icon?: IconName; main?: boolean }) {
  return (
    <button type="button" {...rest} className={`btn${main ? ' main' : ''} ${className}`}>
      {icon && <Icon name={icon} />}{children}
    </button>
  )
}

export function Field({ label, hint, ...rest }: InputHTMLAttributes<HTMLInputElement> & { label: string; hint?: ReactNode }) {
  const id = useId()
  return (
    <div className="field">
      <label htmlFor={id}>{label}</label>
      <input id={id} autoComplete="off" spellCheck={false} aria-describedby={hint ? id + 'h' : undefined} {...rest} />
      {hint && <p id={id + 'h'} className="hint">{hint}</p>}
    </div>
  )
}

export function Check({ label, hint, checked, disabled, onChange }: { label: string; hint?: ReactNode; checked: boolean; disabled?: boolean; onChange: (on: boolean) => void }) {
  const id = useId()
  return (
    <div className="check">
      <input id={id} type="checkbox" checked={checked} disabled={disabled} aria-describedby={hint ? id + 'h' : undefined} onChange={e => onChange(e.target.checked)} />
      <div>
        <label htmlFor={id}>{label}</label>
        {hint && <p id={id + 'h'} className="hint">{hint}</p>}
      </div>
    </div>
  )
}

export const Problem = ({ children }: { children?: ReactNode }) => (children ? <p className="problem" role="alert">{children}</p> : null)

export function Meter({ value, label, warn = 0.9 }: { value: number; label: string; warn?: number }) {
  const v = Math.min(1, Math.max(0, value))
  return (
    <div className={`meter${v >= warn ? ' high' : ''}`} role="meter" aria-label={label} aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(v * 100)}>
      <div style={{ width: `${v * 100}%` }} />
    </div>
  )
}

export function Empty({ icon, title, children }: { icon: IconName; title: string; children?: ReactNode }) {
  return <div className="empty"><Icon name={icon} size={64} /><p><strong>{title}</strong></p>{children}</div>
}

// ---- dialogs, notices and menus ----

interface Ask {
  title: string
  body?: ReactNode
  /** Text box: its label and starting value. */
  input?: { label: string; value?: string; type?: string; select?: [number, number] }
  ok?: string
  danger?: boolean
  /** Must be typed exactly to switch the button on. */
  typed?: string
  noCancel?: boolean
}
export interface MenuItem { label: string; icon?: IconName; do: () => void; off?: boolean; keys?: string }

interface Desk {
  /** Resolves to the text typed, "" for a plain yes, or null when cancelled. */
  ask: (a: Ask) => Promise<string | null>
  say: (text: string, bad?: boolean) => void
  menu: (x: number, y: number, items: (MenuItem | null)[]) => void
}
const DeskCtx = createContext<Desk>(null as unknown as Desk)
export const useDesk = () => useContext(DeskCtx)

export function DeskProvider({ children }: { children: ReactNode }) {
  const [asks, setAsks] = useState<{ a: Ask; done: (v: string | null) => void }[]>([])
  const [notes, setNotes] = useState<{ id: number; text: string; bad?: boolean }[]>([])
  const [menu, setMenu] = useState<{ x: number; y: number; items: (MenuItem | null)[] }>()
  const n = useRef(0)
  const ask = useCallback((a: Ask) => new Promise<string | null>(done => setAsks(l => [...l, { a, done }])), [])
  const say = useCallback((text: string, bad?: boolean) => {
    const id = ++n.current
    setNotes(l => [...l.slice(-3), { id, text, bad }])
    setTimeout(() => setNotes(l => l.filter(x => x.id !== id)), bad ? 8000 : 4000)
  }, [])
  const desk = useMemo<Desk>(() => ({ ask, say, menu: (x, y, items) => setMenu({ x, y, items }) }), [ask, say])
  const first = asks[0]
  return (
    <DeskCtx.Provider value={desk}>
      {children}
      {createPortal(
        <>
          <div className="notes" role="status" aria-live="polite">
            {notes.map(x => (
              <div key={x.id} className={`note${x.bad ? ' bad' : ''}`}>
                <span>{x.text}</span>
                <button type="button" aria-label="Dismiss" onClick={() => setNotes(l => l.filter(y => y.id !== x.id))}><i className="g-close" /></button>
              </div>
            ))}
          </div>
          {menu && <Menu {...menu} close={() => setMenu(undefined)} />}
          {first && <AskBox key={asks.length} a={first.a} done={v => { first.done(v); setAsks(l => l.slice(1)) }} />}
        </>, document.body)}
    </DeskCtx.Provider>
  )
}

function AskBox({ a, done }: { a: Ask; done: (v: string | null) => void }) {
  const [text, setText] = useState(a.input?.value ?? '')
  const box = useRef<HTMLDialogElement>(null)
  useEffect(() => {
    const d = box.current!
    const back = document.activeElement as HTMLElement | null
    d.showModal()
    const i = d.querySelector('input')
    if (i) { i.focus(); a.input?.select ? i.setSelectionRange(...a.input.select) : i.select() }
    return () => back?.focus?.({ preventScroll: true })
  }, [a])
  const blocked = (a.typed !== undefined && text.trim().toLowerCase() !== a.typed.toLowerCase()) || (a.input && !a.typed && !text.trim())
  return (
    <dialog ref={box} className="ask" aria-labelledby="ask-title" onCancel={e => { e.preventDefault(); done(null) }}>
      <form method="dialog" onSubmit={e => { e.preventDefault(); if (!blocked) done(a.input || a.typed ? text.trim() : '') }}>
        <h2 id="ask-title" className="tab">{a.title}</h2>
        <div className="ask-body">
          {typeof a.body === 'string' ? <p>{a.body}</p> : a.body}
          {a.input && <Field label={a.input.label} type={a.input.type} value={text} onChange={e => setText(e.target.value)} />}
          {a.typed !== undefined && <Field label={`Type ${a.typed} to confirm`} value={text} onChange={e => setText(e.target.value)} />}
          <div className="row end">
            {!a.noCancel && <Button onClick={() => done(null)}>Cancel</Button>}
            <Button type="submit" main className={a.danger ? 'danger' : ''} disabled={!!blocked}>{a.ok ?? 'OK'}</Button>
          </div>
        </div>
      </form>
    </dialog>
  )
}

function Menu({ x, y, items, close }: { x: number; y: number; items: (MenuItem | null)[]; close: () => void }) {
  const el = useRef<HTMLDivElement>(null)
  const [at, setAt] = useState({ x, y })
  useLayoutEffect(() => {
    const r = el.current!.getBoundingClientRect()
    setAt({ x: Math.max(4, Math.min(x, innerWidth - r.width - 4)), y: y + r.height > innerHeight - 4 ? Math.max(4, y - r.height) : y })
    el.current!.querySelector<HTMLButtonElement>('button:not(:disabled)')?.focus()
  }, [x, y, items])
  useEffect(() => {
    const back = document.activeElement as HTMLElement | null
    const off = (e: Event) => { if (!el.current?.contains(e.target as Node)) close() }
    addEventListener('pointerdown', off, true)
    addEventListener('blur', close)
    return () => {
      removeEventListener('pointerdown', off, true)
      removeEventListener('blur', close)
      if (el.current?.contains(document.activeElement) || document.activeElement === document.body) back?.focus?.({ preventScroll: true })
    }
  }, [close])
  const step = (by: number) => {
    const all = [...el.current!.querySelectorAll<HTMLButtonElement>('button:not(:disabled)')]
    all[(all.indexOf(document.activeElement as HTMLButtonElement) + by + all.length) % all.length]?.focus()
  }
  return (
    <div ref={el} className="menu" role="menu" style={{ left: at.x, top: at.y }} onContextMenu={e => e.preventDefault()} onKeyDown={e => {
      if (e.key === 'ArrowDown') step(1)
      else if (e.key === 'ArrowUp') step(-1)
      else if (e.key === 'Escape' || e.key === 'Tab') close()
      else return
      e.preventDefault()
      e.stopPropagation()
    }}>
      {items.map((i, k) => i ? (
        <button key={k} type="button" role="menuitem" disabled={i.off} onClick={() => { close(); i.do() }}>
          <span className="menu-icon">{i.icon && <Icon name={i.icon} />}</span>{i.label}{i.keys && <kbd>{i.keys}</kbd>}
        </button>
      ) : <hr key={k} />)}
    </div>
  )
}
