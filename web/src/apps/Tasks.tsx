import { useState } from 'react'
import { get, post, type Process } from '../api'
import { Icon } from '../icons'
import { plural, size, usePoll } from '../lib'
import { Button, Problem, useDesk } from '../ui'

type Sort = 'cpu' | 'memory' | 'name'

export function Tasks() {
  const list = usePoll(() => get<Process[]>('api/processes'), 3000)
  const { ask, say } = useDesk()
  const [find, setFind] = useState('')
  const [sort, setSort] = useState<Sort>('cpu')
  const [pick, setPick] = useState<number>()
  const q = find.trim().toLowerCase()
  const all = list.data ?? []
  const rows = all.filter(p => !q || p.name.toLowerCase().includes(q) || String(p.pid) === q)
    .sort((a, b) => (sort === 'name' ? a.name.localeCompare(b.name) : b[sort] - a[sort]) || b.memory - a.memory)
  const chosen = all.find(p => p.pid === pick)
  const end = async () => {
    if (!chosen) return
    const sure = await ask({ title: `End ${chosen.name}?`, body: "It stops at once, without saving. If something else depends on it, that can stop too.", ok: 'End it', danger: true })
    if (sure === null) return
    try {
      await post('api/processes/end', { pid: chosen.pid, started: chosen.started })
      say(`Ended ${chosen.name}.`)
    } catch (e) { say((e as Error).message, true) }
    list.reload()
  }
  const head = (by: Sort, text: string, cls?: string) => (
    <th className={cls} aria-sort={sort === by ? (by === 'name' ? 'ascending' : 'descending') : undefined}><button type="button" onClick={() => setSort(by)}>{text}{sort === by && (by === 'name' ? ' ▴' : ' ▾')}</button></th>
  )
  return (
    <>
      <div className="toolbar">
        <input className="grow" style={{ width: 'auto' }} type="search" placeholder="Find a program" aria-label="Find a program" value={find} onChange={e => setFind(e.target.value)} />
        <Button disabled={!chosen || chosen.guarded} onClick={end}>End program</Button>
      </div>
      <div className="paper">
        <Problem>{list.error}</Problem>
        <table>
          <thead><tr>{head('name', 'Name')}{head('cpu', 'CPU', 'right')}{head('memory', 'Memory', 'right')}<th className="right hide-small"><span>ID</span></th></tr></thead>
          <tbody>
            {rows.map(p => (
              <tr key={p.pid} aria-selected={p.pid === pick} onClick={() => setPick(p.pid)}>
                <td><div className="name"><span>{p.name}</span>{p.guarded && <span title="Guarded: it can't be ended from here"><Icon name="lock" /></span>}</div></td>
                <td className="right num">{p.cpu.toFixed(1)}%</td>
                <td className="right num nowrap">{p.memory ? size(p.memory) : ''}</td>
                <td className="right num soft hide-small">{p.pid}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <div className="statusbar"><span>{chosen?.guarded ? `${chosen.name} is guarded, so it can't be ended from here.` : q ? `${rows.length} of ${plural(all.length, 'program')}` : plural(all.length, 'program')}</span></div>
    </>
  )
}
