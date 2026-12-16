import { useMachine } from '../Desktop'
import { Icon } from '../icons'
import { memory } from '../lib'

export function About() {
  const { me } = useMachine()
  return (
    <div className="paper pad stack">
      <div className="row" style={{ gap: 16, flexWrap: 'nowrap' }}><Icon name="laptop" size={64} /><div><p style={{ font: '22px/1.2 var(--pixel)' }}>vmit</p><p className="soft">Version {me?.version}</p></div></div>
      <p>Spare hardware, put back to work. vmit runs on the system this machine already has and gives you its files, a shell and its vitals from anywhere you can reach it.</p>
      {me && <p className="soft">{me.name}: {me.machine.cpu || me.machine.arch}, {memory(me.machine.memory)} of memory, {me.machine.system}.</p>}
      <p>The hills on the desktop are made from this machine's name, the sky follows its clock, and more windows light up in the village when it's busy.</p>
      <p><a href="https://github.com/npyrz/vm-it" target="_blank" rel="noreferrer">Source code and guide</a>. MIT licence, and <a href="./licences.txt" target="_blank">the work it builds on</a>.</p>
    </div>
  )
}
