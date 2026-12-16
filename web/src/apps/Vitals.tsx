import { useEffect, useRef, useState } from 'react'
import { get, type Sample } from '../api'
import { useMachine } from '../Desktop'
import { memory, size, span } from '../lib'
import { Empty, Meter } from '../ui'

const pct = (n: number) => `${Math.round(n)}%`
const rate = (n: number) => `${size(Math.round(n))}/s`

export function Vitals() {
  const { me, now, lost } = useMachine()
  const [, tick] = useState(0)
  useEffect(() => {
    // Asking marks the machine as watched, so it samples every 2 seconds.
    const t = setInterval(() => { get('api/vitals').catch(() => {}); tick(n => n + 1) }, 10_000)
    return () => clearInterval(t)
  }, [])
  if (!now) return <div className="paper"><Empty icon="vitals" title={lost ? 'Not answering' : 'Taking its pulse…'} /></div>
  const m = now.machine, h = now.history
  const temp = now.tempC ? `${Math.round(now.tempC)} °C` : undefined
  return (
    <div className="paper">
      <div className="vitals">
        <section className="panel">
          <header><h3>Processor</h3><span className="figure">{pct(now.now.cpu)}</span></header>
          <Chart data={h} max={100} show={pct} series={[{ name: 'Processor', of: s => s.cpu, colour: 'var(--s1)' }]} />
          <p className="hint">{m.cpu}. {m.cores} cores, {m.threads} threads{temp && `, ${temp}`}.</p>
        </section>
        <section className="panel">
          <header><h3>Memory</h3><span className="figure">{pct(now.now.mem)}</span></header>
          <Chart data={h} max={100} show={pct} series={[{ name: 'Memory', of: s => s.mem, colour: 'var(--s1)' }]} />
          <p className="hint">{memory(now.memUsed)} in use of {memory(m.memory)}.</p>
        </section>
        <section className="panel wide">
          <header><h3>Network</h3>
            <div className="legend num">
              <span><i style={{ background: 'var(--s1)' }} />In {rate(now.now.down)}</span>
              <span><i style={{ background: 'var(--s2)' }} />Out {rate(now.now.up)}</span>
            </div>
          </header>
          <Chart data={h} show={rate} series={[{ name: 'In', of: s => s.down, colour: 'var(--s1)' }, { name: 'Out', of: s => s.up, colour: 'var(--s2)' }]} />
        </section>
        <section className="panel">
          <h3>Disks</h3>
          {(now.disks ?? []).map(d => (
            <div key={d.path} className="stack" style={{ gap: 4 }}>
              <div className="row" style={{ justifyContent: 'space-between' }}><span>{d.path}</span><span className="soft num">{memory(d.total - d.used)} free of {memory(d.total)}</span></div>
              <Meter value={d.used / d.total} label={`${d.path} used`} />
            </div>
          ))}
        </section>
        <section className="panel">
          <h3>This machine</h3>
          <dl className="facts">
            <dt>System</dt><dd>{m.system}</dd>
            <dt>Up for</dt><dd>{span(Date.now() - new Date(m.booted).getTime())}</dd>
            {now.battery && <><dt>Battery</dt><dd>{now.battery.percent}%, {now.battery.charging ? 'charging' : now.battery.plugged ? 'plugged in' : 'on battery'}</dd></>}
            <dt>Account</dt><dd>{me?.account}</dd>
          </dl>
        </section>
      </div>
    </div>
  )
}

interface Series { name: string; of: (s: Sample) => number; colour: string }

// A round number at or above v, so the axis label reads well.
function niceTop(v: number) {
  if (v <= 10_000) return 10_000
  const p = 10 ** Math.floor(Math.log10(v))
  return [1, 2, 5, 10].map(k => k * p).find(k => k >= v)!
}

function Chart({ data, series, show, max }: { data: Sample[]; series: Series[]; show: (n: number) => string; max?: number }) {
  const el = useRef<HTMLDivElement>(null)
  const [w, setW] = useState(300)
  const [at, setAt] = useState<number>()
  useEffect(() => {
    const ro = new ResizeObserver(() => el.current && setW(el.current.clientWidth))
    ro.observe(el.current!)
    return () => ro.disconnect()
  }, [])
  const H = 108
  // The last five minutes, placed by time: samples are further apart when
  // nobody has been watching. The one just before that is kept too, so the
  // line comes in from the left edge.
  const end = data.length ? new Date(data.at(-1)!.at).getTime() : 0
  const width = 5 * 60_000
  const pts = data.map(s => ({ s, x: w - ((end - new Date(s.at).getTime()) / width) * w })).filter((p, i, a) => p.x >= 0 || (a[i + 1]?.x ?? -1) >= 0)
  const top = max ?? niceTop(Math.max(0, ...pts.flatMap(p => series.map(q => q.of(p.s)))))
  const y = (v: number) => H - 2 - (v / top) * (H - 6)
  const hit = at === undefined ? undefined : pts.filter(p => p.x >= 0).reduce<(typeof pts)[0] | undefined>((a, p) => (!a || Math.abs(p.x - at) < Math.abs(a.x - at) ? p : a), undefined)
  const last = pts.at(-1)
  return (
    <div ref={el} className="chart" onPointerMove={e => setAt(e.clientX - e.currentTarget.getBoundingClientRect().left)} onPointerLeave={() => setAt(undefined)}>
      <svg viewBox={`0 0 ${w} ${H}`} role="img" aria-label={`${series.map(s => `${s.name} ${last ? show(s.of(last.s)) : ''}`).join(', ')}. Last five minutes.`}>
        {[0.5].map(f => <line key={f} x1={0} x2={w} y1={y(top * f)} y2={y(top * f)} stroke="var(--rule)" />)}
        {!max && <text x={6} y={14} fill="var(--soft)" fontSize={11}>{show(top)}</text>}
        {/* An inner svg trims what it holds; the outer one lets the hover dot overlap the edge. */}
        <svg width={w} height={H}>
          {series.map(q => {
            const line = pts.map((p, i) => `${i ? 'L' : 'M'}${p.x.toFixed(1)} ${y(q.of(p.s)).toFixed(1)}`).join('')
            return (
              <g key={q.name}>
                {pts.length > 1 && series.length === 1 && <path d={`${line}L${w} ${H}L${pts[0]!.x.toFixed(1)} ${H}Z`} fill={q.colour} opacity={0.1} />}
                <path d={line} fill="none" stroke={q.colour} strokeWidth={2} strokeLinejoin="round" strokeLinecap="round" />
              </g>
            )
          })}
        </svg>
        {hit && <line x1={hit.x} x2={hit.x} y1={0} y2={H} stroke="var(--soft)" />}
        {hit && series.map(q => <circle key={q.name} cx={hit.x} cy={y(q.of(hit.s))} r={4} fill={q.colour} stroke="var(--paper)" strokeWidth={2} />)}
      </svg>
      {hit && (
        <div className="tip num" style={hit.x > w / 2 ? { right: w - hit.x + 8 } : { left: hit.x + 8 }}>
          {series.length > 1 ? series.map(q => `${q.name} ${show(q.of(hit.s))}`).join('  ') : show(series[0]!.of(hit.s))}, {Math.round((end - new Date(hit.s.at).getTime()) / 1000) || 'now'}{end !== new Date(hit.s.at).getTime() && 's ago'}
        </div>
      )}
    </div>
  )
}
