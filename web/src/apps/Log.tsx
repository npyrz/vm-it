import { useState } from 'react'
import { get, type LogEvent } from '../api'
import { sentence } from '../api'
import { stamp, usePoll } from '../lib'
import { Check, Empty, Problem } from '../ui'

export function Log() {
  const list = usePoll(() => get<LogEvent[]>('api/log'), 10_000)
  const [bad, setBad] = useState(false)
  const rows = (list.data ?? []).filter(e => !bad || e.bad)
  return (
    <>
      <div className="toolbar" style={{ padding: 6 }}><Check label="Only refused attempts" checked={bad} onChange={setBad} /></div>
      <div className="paper">
        <Problem>{list.error}</Problem>
        {list.data && !rows.length && <Empty icon="log" title={bad ? 'Nothing has been refused' : 'Nothing logged yet'} />}
        {!!rows.length && (
          <table>
            <thead><tr><th><span>When</span></th><th><span>What</span></th><th className="hide-small"><span>From</span></th></tr></thead>
            <tbody>{rows.map((e, i) => (
              <tr key={i}>
                <td className="nowrap soft">{stamp(e.at)}</td>
                <td style={{ overflowWrap: 'anywhere' }}>{e.by && <strong>{e.by}: </strong>}{e.bad && <strong>Refused: </strong>}{sentence(e.what).slice(0, -1)}{e.note && <span className="soft"> {e.note}</span>}</td>
                <td className="soft hide-small nowrap">{e.from}</td>
              </tr>
            ))}</tbody>
          </table>
        )}
      </div>
    </>
  )
}
