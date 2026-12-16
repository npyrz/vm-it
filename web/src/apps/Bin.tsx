import { useState } from 'react'
import { get, post, type Binned } from '../api'
import { Icon } from '../icons'
import { ago, kindOf, plural, size, usePoll } from '../lib'
import { Button, Empty, Problem, useDesk } from '../ui'

export function Bin() {
  const list = usePoll(() => get<Binned[]>('api/bin'), 10_000)
  const { ask, say } = useDesk()
  const [pick, setPick] = useState<string>()
  const chosen = list.data?.find(b => b.id === pick)
  const run = async (work: () => Promise<unknown>, done: string) => {
    try { await work(); say(done) } catch (e) { say((e as Error).message, true) }
    list.reload()
  }
  const empty = async () => {
    const n = list.data?.length ?? 0
    if ((await ask({ title: 'Empty the bin?', body: `${plural(n, 'item')} will be gone for good.`, ok: 'Empty it', danger: true })) !== null) run(() => post('api/bin/purge', { all: true }), 'The bin is empty.')
  }
  return (
    <>
      <div className="toolbar">
        <Button disabled={!chosen} onClick={() => chosen && run(() => post('api/bin/restore', { id: chosen.id }), `Put ${chosen.name} back.`)}>Put back</Button>
        <Button disabled={!chosen} onClick={async () => {
          if (chosen && (await ask({ title: `Delete ${chosen.name}?`, body: "There's no way to get it back after this.", ok: 'Delete', danger: true })) !== null) run(() => post('api/bin/purge', { id: chosen.id }), `Deleted ${chosen.name}.`)
        }}>Delete for good</Button>
        <span className="grow" />
        <Button icon="binFull" disabled={!list.data?.length} onClick={empty}>Empty the bin</Button>
      </div>
      <div className="paper">
        <Problem>{list.error}</Problem>
        {list.data?.length === 0 && <Empty icon="bin" title="The bin is empty"><p>Things you delete in Files wait here until you empty it.</p></Empty>}
        {!!list.data?.length && (
          <table>
            <thead><tr><th><span>Name</span></th><th className="hide-small"><span>Came from</span></th><th className="right"><span>Size</span></th><th><span>Deleted</span></th></tr></thead>
            <tbody>{list.data.map(b => (
              <tr key={b.id} aria-selected={b.id === pick} onClick={() => setPick(b.id)}>
                <td><div className="name"><Icon name={kindOf(b.name, b.dir)} /><span>{b.name}</span></div></td>
                <td className="soft hide-small">{b.from.slice(0, -b.name.length)}</td>
                <td className="right num nowrap soft">{b.dir ? '' : size(b.size)}</td>
                <td className="nowrap soft">{ago(b.deleted)}</td>
              </tr>
            ))}</tbody>
          </table>
        )}
      </div>
    </>
  )
}
