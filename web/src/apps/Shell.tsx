import { FitAddon } from '@xterm/addon-fit'
import { Terminal } from '@xterm/xterm'
import { useEffect, useRef, useState } from 'react'
import { del, get, shellURL, type ShellInfo } from '../api'
import { ago, copyText, useMedia } from '../lib'
import { Button } from '../ui'
import { useCloseGuard, useWM, type Win } from '../wm'

type State = { at: 'choose'; running: ShellInfo[] } | { at: 'open'; id?: string } | undefined

export function Shell({ win }: { win: Win }) {
  const [state, setState] = useState<State>()
  useEffect(() => {
    // Shells keep going when a browser goes away, so offer those first.
    get<ShellInfo[]>('api/shells').then(
      l => { const alone = l.filter(s => !s.viewers); setState(alone.length ? { at: 'choose', running: alone } : { at: 'open' }) },
      () => setState({ at: 'open' }))
  }, [])
  if (!state) return <div className="screen" />
  if (state.at === 'choose') {
    return (
      <div className="paper pad stack">
        <p><strong>Pick up where you left off?</strong></p>
        <ul className="list">
          {state.running.map(s => (
            <li key={s.id}><div>{s.shell} <span className="soft">started {ago(s.started)}</span></div>
              <Button className="small" onClick={() => setState({ at: 'open', id: s.id })}>Open</Button>
              <Button className="small" onClick={async () => {
                await del('api/shells/' + s.id).catch(() => {})
                const running = state.running.filter(x => x.id !== s.id)
                setState(running.length ? { at: 'choose', running } : { at: 'open' })
              }}>End</Button>
            </li>
          ))}
        </ul>
        <div><Button main onClick={() => setState({ at: 'open' })}>New shell</Button></div>
      </div>
    )
  }
  return <Screen win={win} first={state.id} />
}

const colours = {
  background: '#17141f', foreground: '#e6e2f2', cursor: '#f2a93b', cursorAccent: '#17141f', selectionBackground: '#4a4468',
  black: '#2a2638', red: '#f0706a', green: '#6cc08b', yellow: '#f0c35a', blue: '#7f9bff', magenta: '#d98ac4', cyan: '#67c3cf', white: '#d4d0e0',
  brightBlack: '#8b85a0', brightRed: '#ff9189', brightGreen: '#8fdcab', brightYellow: '#ffdb85', brightBlue: '#a5b9ff', brightMagenta: '#eeaddc', brightCyan: '#92dfe8', brightWhite: '#ffffff',
}

// Keys a phone keyboard doesn't have.
const extras: [string, string][] = [['Esc', '\x1b'], ['Tab', '\t'], ['Ctrl C', '\x03'], ['Ctrl D', '\x04'], ['←', '\x1b[D'], ['↑', '\x1b[A'], ['↓', '\x1b[B'], ['→', '\x1b[C']]

function Screen({ win, first }: { win: Win; first?: string }) {
  const { patch, top } = useWM()
  const touch = useMedia('(pointer: coarse)')
  const box = useRef<HTMLDivElement>(null)
  const term = useRef<Terminal>(undefined)
  const ws = useRef<WebSocket>(undefined)
  const id = useRef(first)
  const [over, setOver] = useState(false) // the shell has ended
  const [round, setRound] = useState(0)

  useCloseGuard(win.id, () => { if (id.current && !over) del('api/shells/' + id.current).catch(() => {}); return true })

  useEffect(() => {
    const t = new Terminal({
      theme: { ...colours, cursor: getComputedStyle(document.documentElement).getPropertyValue('--accent').trim() || colours.cursor },
      fontFamily: '"Cascadia Mono", "SF Mono", Menlo, Consolas, "DejaVu Sans Mono", monospace', fontSize: 14, lineHeight: 1.15,
      cursorBlink: true, scrollback: 8000, allowProposedApi: false,
    })
    const fit = new FitAddon()
    t.loadAddon(fit)
    t.open(box.current!)
    fit.fit()
    term.current = t
    let stopped = false, tries = 0, timer = 0, replaying = false

    const connect = () => {
      const s = new WebSocket(shellURL(id.current ? { id: id.current } : { cols: t.cols, rows: t.rows }))
      s.binaryType = 'arraybuffer'
      ws.current = s
      s.onmessage = m => {
        if (typeof m.data !== 'string') {
          const was = replaying
          // A replay can contain old questions to the terminal. Answers to
          // those would show up as junk typed at the prompt, so drop them.
          t.write(new Uint8Array(m.data as ArrayBuffer), () => { if (was) replaying = false })
          return
        }
        const j = JSON.parse(m.data) as { id?: string; shell?: string; again?: boolean; ended?: number; error?: string }
        if (j.id) {
          id.current = j.id
          tries = 0
          if (j.again) { t.reset(); replaying = true; setTimeout(() => { replaying = false }, 1500) }
          if (j.shell) patch(win.id, { title: j.shell })
          s.send(JSON.stringify({ cols: t.cols, rows: t.rows }))
        }
        if (j.error) { t.write(`\r\n${j.error}\r\n`); stopped = true; setOver(true) }
        if (j.ended !== undefined) {
          t.write(`\r\n\x1b[90m${j.ended === -1 ? 'This shell is gone.' : j.ended ? `The shell ended with code ${j.ended}.` : 'The shell ended.'}\x1b[0m\r\n`)
          stopped = true
          id.current = undefined
          setOver(true)
        }
      }
      s.onclose = () => {
        if (stopped) return
        if (!tries) t.write('\r\n\x1b[90mConnection lost. Reconnecting…\x1b[0m\r\n')
        // Without an ID nothing was ever opened, so don't keep opening more.
        if (++tries > (id.current ? 1000 : 3)) { t.write('\r\nCould not open a shell on this machine.\r\n'); setOver(true); return }
        timer = window.setTimeout(connect, Math.min(1000 * tries, 8000))
      }
    }
    connect()
    const send = (d: string) => { if (ws.current?.readyState === WebSocket.OPEN) ws.current.send(new TextEncoder().encode(d)) }
    t.onData(d => replaying || send(d))
    t.onResize(({ cols, rows }) => { if (ws.current?.readyState === WebSocket.OPEN) ws.current.send(JSON.stringify({ cols, rows })) })
    t.attachCustomKeyEventHandler(e => {
      if (e.type !== 'keydown') return true
      // Ctrl+C copies when text is selected, and interrupts when it isn't.
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'c' && t.hasSelection()) { copyText(t.getSelection()); t.clearSelection(); t.focus(); return false }
      // Let the browser paste, so it arrives as a paste.
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'v') return false
      return true
    })
    const ro = new ResizeObserver(() => { if (box.current?.offsetParent) fit.fit() })
    ro.observe(box.current!)
    t.focus()
    return () => { stopped = true; clearTimeout(timer); ro.disconnect(); ws.current?.close(); t.dispose() }
  }, [round, patch, win.id])

  const mine = top === win.id
  useEffect(() => { if (mine) term.current?.focus() }, [mine])

  return (
    <>
      <div className="screen" ref={box} />
      {over && <div className="statusbar"><span>This shell has ended.</span><Button className="small" onClick={() => { id.current = undefined; setOver(false); setRound(round + 1) }}>New shell</Button></div>}
      {touch && !over && (
        <div className="keys">{extras.map(([k, v]) => (
          <Button key={k} onPointerDown={e => e.preventDefault()} onClick={() => { if (ws.current?.readyState === WebSocket.OPEN) ws.current.send(new TextEncoder().encode(v)) }}>{k}</Button>
        ))}</div>
      )}
    </>
  )
}
