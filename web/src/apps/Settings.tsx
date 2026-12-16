import { useEffect, useId, useRef, useState, type ReactNode } from 'react'
import { ApiError, del, get, inApp, patch, post, type Agent, type Guard, type SSHKey, type Token } from '../api'
import { useMachine } from '../Desktop'
import { Icon } from '../icons'
import { agentSetup, agentURL, ago, applyLook, copyText, pref, usePoll } from '../lib'
import { Button, Check, Field, Problem, useDesk } from '../ui'
import type { Win } from '../wm'

const pages = { machine: 'This machine', reach: 'Who can reach it', ssh: 'SSH', agents: 'AI agents', guard: 'Guards', devices: 'Signed in', password: 'Password', look: 'Look' }
type Page = keyof typeof pages

export function Settings({ win }: { win: Win }) {
  const [page, setPage] = useState<Page>((win.args.page as Page) ?? 'machine')
  const { me } = useMachine()
  const Show = { machine: MachinePage, reach: Reach, ssh: SSH, agents: Agents, guard: Guards, devices: Devices, password: Password, look: Look }[page]
  return (
    <div className="settings">
      <nav aria-label="Settings">{(Object.keys(pages) as Page[]).map(p => <button key={p} type="button" aria-current={p === page ? 'page' : undefined} onClick={() => setPage(p)}>{pages[p]}</button>)}</nav>
      <div className="paper" key={page}>{me ? <Show /> : 'Loading…'}</div>
    </div>
  )
}

function useSave() {
  const { reload } = useMachine()
  const { say } = useDesk()
  return async (change: Record<string, unknown>, done = 'Saved.') => {
    try { await patch('api/settings', change); say(done); return true } catch (e) { say((e as Error).message, true); return false } finally { reload() }
  }
}

const Head = ({ title, children }: { title: string; children?: ReactNode }) => <div><h3>{title}</h3>{children && <p className="soft">{children}</p>}</div>

function MachinePage() {
  const { me } = useMachine()
  const save = useSave()
  const c = me!.config
  const [name, setName] = useState(me!.name)
  const [shared, setShared] = useState(c.files.shared)
  return (
    <div className="stack" style={{ gap: 20 }}>
      <form className="stack" onSubmit={e => { e.preventDefault(); save({ name, shared }) }}>
        <Field label="Name" value={name} maxLength={40} onChange={e => setName(e.target.value)} hint="Also picks the machine's colour and the view on its desktop." />
        <Field label="Shared folder" value={shared} onChange={e => setShared(e.target.value)} placeholder={me!.os === 'windows' ? 'D:\\Shared' : '/srv/shared'} hint="Optional. A shortcut in Files for the folder you use most. The full path, please." />
        <div><Button type="submit" main disabled={name === me!.name && shared === c.files.shared}>Save</Button></div>
      </form>
      <Check label="Keep it awake" checked={c.keepAwake} onChange={v => save({ keepAwake: v }, v ? "It won't go to sleep by itself while vmit runs." : 'It can go to sleep again.')}
        hint={me!.os === 'windows' ? "Stops it going to sleep by itself. Closing the lid can still do it; the guide shows the Windows setting for that." : 'Stops it going to sleep by itself while vmit runs.'} />
      <p className="hint">Two limits can only be changed on the machine itself, so that nobody can lift them from a browser: whether shells are allowed, and which folders Files can open. They're in <code>{me!.configPath}</code></p>
    </div>
  )
}

function Reach() {
  const { me } = useMachine()
  const { ask } = useDesk()
  const save = useSave()
  const c = me!.config
  const lan = c.listen.includes('lan')
  const web = me!.listening.filter(a => a.endsWith(':' + c.port))
  return (
    <div className="stack">
      <Head title="Who can reach it">Nobody outside these networks can open this page, even with the password.</Head>
      <ul className="list">
        {web.map(a => {
          const local = a.startsWith('127.'), ts = a.startsWith('100.') || a.startsWith('[fd7a')
          return <li key={a}><div><code>{local || ts ? 'http' : 'https'}://{a}</code><br /><span className="soft">{local ? 'Only this machine itself' : ts ? 'Your Tailscale network, from anywhere' : 'Your home network'}</span></div></li>
        })}
      </ul>
      <Check label="Let my home network in" checked={lan} hint="Anyone on the same Wi-Fi can then see the sign-in page. Browsers warn once, because the machine vouches for itself."
        onChange={async v => {
          if (!v && !inApp && location.protocol === 'https:' && (await ask({ title: 'Lock yourself out?', body: "You're using the home network right now. This page will stop working until you open the machine another way.", ok: 'Turn it off', danger: true })) === null) return
          save({ lan: v })
        }} />
      {c.listen.includes('lan') && me!.os === 'windows' && <p className="hint">If other computers still can't connect, run <code>vmit install --lan</code> on the machine as administrator. That updates its firewall rule.</p>}
      <p className="hint">Don't forward this port on your router. To get in from outside, use Tailscale on both ends.</p>
    </div>
  )
}

function SSH() {
  const { me, reload } = useMachine()
  const save = useSave()
  const { say } = useDesk()
  const keys = usePoll(() => get<SSHKey[]>('api/ssh/keys'), 0)
  const [key, setKey] = useState('')
  const [password, setPassword] = useState('')
  const [error, setError] = useState<string>()
  const c = me!.config
  const host = (me!.listening.find(a => a.startsWith('100.')) ?? me!.listening.find(a => !a.startsWith('127.') && !a.startsWith('[')) ?? '127.0.0.1:0').split(':')[0]
  const cmd = `ssh -p ${c.ssh.port} ${me!.account}@${host}`
  const add = async () => {
    setError(undefined)
    try {
      await post('api/ssh/keys', { key, password })
      setKey(''); setPassword('')
      say('Key added.')
      keys.reload()
      setTimeout(reload, 500)
    } catch (e) { setError((e as Error).message) }
  }
  if (!c.terminal) return <div className="stack"><Head title="SSH">Shells are turned off on this machine, so SSH can't be managed from here.</Head></div>
  return (
    <div className="stack">
      {me!.ssh.system && (
        <div><Head title="This machine has its own SSH">It's answering on the usual port, 22, and vmit leaves it alone. Connect with <code>ssh {me!.account}@{host}</code></Head></div>
      )}
      <Head title="vmit's SSH and file transfer">For machines without their own. It takes keys only, never passwords, and works with ssh, sftp, and apps like WinSCP or Cyberduck.</Head>
      <Check label="Turn it on" checked={c.ssh.enabled} onChange={v => save({ ssh: v })} hint={c.ssh.enabled && !keys.data?.length ? "It starts listening once you've added a key." : undefined} />
      {c.ssh.enabled && !!keys.data?.length && (
        <Copy label="Connect with" text={cmd}>The first time, ssh asks about this fingerprint: <code>{me!.ssh.fingerprint}</code></Copy>
      )}
      {c.ssh.enabled && (
        <>
          {!!keys.data?.length && <ul className="list">{keys.data.map(k => (
            <li key={k.id}><div><strong>{k.label}</strong><br /><span className="soft">{k.key.split(' ')[0]}, added {ago(k.added)}</span></div>
              <Button className="small" onClick={async () => { await del('api/ssh/keys/' + k.id).catch(e => say((e as Error).message, true)); keys.reload() }}>Remove</Button></li>
          ))}</ul>}
          <form className="stack" onSubmit={e => { e.preventDefault(); add() }}>
            <Field label="Add a public key" value={key} onChange={e => setKey(e.target.value)} placeholder="ssh-ed25519 AAAA… you@laptop" hint={<>On your computer it's in <code>~/.ssh/id_ed25519.pub</code>. No file? Run <code>ssh-keygen</code> first.</>} />
            {key && <Field label="This machine's vmit password" type="password" value={password} onChange={e => setPassword(e.target.value)} autoComplete="current-password" hint="Asked again because a key keeps working after you sign out." />}
            <Problem>{error}</Problem>
            <div><Button type="submit" disabled={!key.trim() || !password}>Add key</Button></div>
          </form>
        </>
      )}
    </div>
  )
}

const lines = (s: string) => s.split('\n').map(x => x.trim()).filter(Boolean)

const guide = 'https://github.com/npyrz/vm-it/blob/main/docs/ai-agents.md'
const allows = (a: Agent) => [
  a.allFolders ? 'Opens every folder' : 'Opens ' + a.folders.join(', '), a.change && 'changes files', a.run && 'runs commands',
].filter(Boolean).join(', ')

function Agents() {
  const { me } = useMachine()
  const { ask, say } = useDesk()
  const list = usePoll(() => get<Agent[]>('api/agents').catch(e => {
    throw e instanceof ApiError && e.status === 404 ? new Error('This machine runs an older vmit that has no keys for agents yet. Update it first.') : e
  }), 15_000)
  const c = me!.config
  const blank = { label: '', all: false, folders: c.files.shared, change: false, run: false, password: '' }
  const [form, setForm] = useState(blank)
  const set = (change: Partial<typeof blank>) => setForm(f => ({ ...f, ...change }))
  const [error, setError] = useState<string>()
  const [made, setMade] = useState<{ key: string; agent: Agent }>()
  const add = async () => {
    setError(undefined)
    try {
      setMade(await post('api/agents', { label: form.label, folders: form.all ? [] : lines(form.folders), allFolders: form.all, change: form.change, run: form.run, password: form.password }))
      setForm(blank)
      list.reload()
    } catch (e) { setError((e as Error).message) }
  }
  if (made) return <NewKey secret={made.key} agent={made.agent} done={() => setMade(undefined)} />
  return (
    <div className="stack">
      <Head title="AI agents">Let an agent such as Claude Code, Codex or T3 Code look after this machine for you. Each one gets a key of its own, which does only what you tick here. <a href={guide} target="_blank" rel="noreferrer">Guide</a></Head>
      <Problem>{list.error}</Problem>
      {!!list.data?.length && <ul className="list">{list.data.map(a => (
        <li key={a.id}><div><strong>{a.label}</strong><br /><span className="soft">{allows(a)}. {a.used ? `Last used ${ago(a.used)}` : 'Not used yet'}</span></div>
          <Button className="small" onClick={async () => {
            if ((await ask({ title: 'Take the key away?', body: `${a.label} can't use this machine after that, and any command it's running stops.`, ok: 'Take it away', danger: true })) === null) return
            await del('api/agents/' + a.id).catch(e => say((e as Error).message, true))
            list.reload()
          }}>Remove</Button></li>
      ))}</ul>}
      <form className="stack" onSubmit={e => { e.preventDefault(); add() }}>
        <Field label="Name for a new one" value={form.label} maxLength={80} onChange={e => set({ label: e.target.value })} placeholder="T3 Code on my laptop" />
        {!form.all && (
          <div className="field"><label htmlFor="agent-folders">Folders it can open</label>
            <textarea id="agent-folders" rows={3} spellCheck={false} aria-describedby="agent-folders-h" value={form.folders} onChange={e => set({ folders: e.target.value })} placeholder={me!.os === 'windows' ? 'D:\\Shared' : '/srv/shared'} />
            <p id="agent-folders-h" className="hint">One full path on each line. Folders inside them count too.</p></div>
        )}
        <Check label="Let it open everything I can" checked={form.all} onChange={all => set({ all })} hint={form.all ? 'That includes saved passwords, keys and private files, but never vmit\'s own folder.' : undefined} />
        <Check label="Let it change files" checked={form.change} onChange={change => set({ change })} hint="In those folders, apart from guarded ones. What it deletes goes to the recycle bin." />
        <Check label="Let it run commands" checked={form.run} disabled={!c.terminal} onChange={run => set({ run })}
          hint={c.terminal ? 'A command can do anything your account can. The folders above and the guards don\'t limit it.' : 'Shells are turned off on this machine.'} />
        {form.label && <Field label="This machine's vmit password" type="password" value={form.password} onChange={e => set({ password: e.target.value })} autoComplete="current-password" hint="Asked again because a key keeps working after you sign out." />}
        <Problem>{error}</Problem>
        <div><Button type="submit" disabled={!form.label.trim() || !form.password || (!form.all && !lines(form.folders).length)}>Make a key</Button></div>
      </form>
    </div>
  )
}

function NewKey({ secret, agent, done }: { secret: string; agent: Agent; done: () => void }) {
  const { me } = useMachine()
  const url = agentURL(me!.listening, me!.config.port)
  const how = agentSetup(me!.name, url, secret)
  const top = useRef<HTMLDivElement>(null)
  useEffect(() => { top.current!.parentElement!.scrollTop = 0; top.current!.focus({ preventScroll: true }) }, [])
  return (
    <div className="stack" ref={top} tabIndex={-1}>
      <Head title={`The key for ${agent.label}`}>Copy what you need now. The key isn't shown again, and whoever has it can use it, so keep it out of chats and shared files.</Head>
      {url.startsWith('http://127.') && <p className="problem">vmit can't be reached over Tailscale here, so this address only works for agents on the machine itself. On a home network, agents elsewhere can use <code>vmit mcp</code>: see <a href={guide} target="_blank" rel="noreferrer">the guide</a>.</p>}
      <Copy label="Claude Code" text={how.claude}>Run this in a terminal. Add <code>--scope user</code> to have it in every project.</Copy>
      <Copy label="Codex" text={how.codex}>Add this to <code>~/.codex/config.toml</code>.</Copy>
      <Copy label="Apps that take JSON" text={how.json}>Most other agents have a settings file with an <code>mcpServers</code> part.</Copy>
      <Head title="T3 Code and anything else">Add an MCP server over HTTP, with this address and header.</Head>
      <Copy label="Address" text={url} />
      <Copy label="Authorization header" text={`Bearer ${secret}`} />
      <div><Button main onClick={done}>I've copied it</Button></div>
    </div>
  )
}

function Copy({ label, text, children }: { label: string; text: string; children?: ReactNode }) {
  const { say } = useDesk()
  const id = useId()
  return (
    <div className="field"><label htmlFor={id}>{label}</label>
      <div className="copy">
        {text.includes('\n')
          ? <textarea id={id} readOnly rows={Math.min(12, text.split('\n').length)} wrap="off" value={text} onFocus={e => e.target.select()} />
          : <input id={id} readOnly value={text} onFocus={e => e.target.select()} />}
        <Button aria-label={`Copy: ${label}`} onClick={async () => say((await copyText(text)) ? 'Copied.' : 'Press Ctrl C to copy.')}>Copy</Button>
      </div>
      {children && <p className="hint">{children}</p>}</div>
  )
}

function Guards() {
  const { me } = useMachine()
  const { ask } = useDesk()
  const save = useSave()
  const g = me!.config.guard
  const [power, setPower] = useState(g.power)
  const [procs, setProcs] = useState((g.processes ?? []).join('\n'))
  const [paths, setPaths] = useState((g.paths ?? []).join('\n'))
  const next: Guard = { power, processes: lines(procs), paths: lines(paths) }
  const same = JSON.stringify(next) === JSON.stringify({ power: g.power, processes: g.processes ?? [], paths: g.paths ?? [] })
  const loosens = (g.power && !power) || (g.processes ?? []).some(p => !next.processes!.includes(p)) || (g.paths ?? []).some(p => !next.paths!.includes(p))
  return (
    <form className="stack" onSubmit={async e => {
      e.preventDefault()
      if (loosens && (await ask({ title: 'Remove protection?', body: 'This takes away a guard somebody set on purpose. Is whatever it was protecting safe to touch now?', ok: 'Remove it', danger: true })) === null) return
      save({ guard: next })
    }}>
      <Head title="Guards">For a machine that already has a job to do. Guards stop an accident in this app; a shell can still do anything.</Head>
      <Check label="Block restart, shut down and sleep" checked={power} onChange={setPower} />
      <div className="field"><label htmlFor="g-procs">Programs that can't be ended</label><textarea id="g-procs" rows={4} spellCheck={false} value={procs} onChange={e => setProcs(e.target.value)} placeholder={'backup.exe\npostgres'} /><p className="hint">One name per line, as it appears in Running programs.</p></div>
      <div className="field"><label htmlFor="g-paths">Folders that are read-only in Files</label><textarea id="g-paths" rows={4} spellCheck={false} value={paths} onChange={e => setPaths(e.target.value)} placeholder={me!.os === 'windows' ? 'C:\\Important' : '/srv/important'} /><p className="hint">One full path per line.</p></div>
      <div><Button type="submit" main disabled={same}>Save</Button></div>
    </form>
  )
}

function Devices() {
  const list = usePoll(() => get<Token[]>('api/tokens'), 15_000)
  const { say } = useDesk()
  return (
    <div className="stack">
      <Head title="Signed in">Every browser and app that can open this machine. Signing one out also closes the shells it has open.</Head>
      <Problem>{list.error}</Problem>
      <ul className="list">{(list.data ?? []).sort((a, b) => Number(b.me) - Number(a.me) || b.used.localeCompare(a.used)).map(t => (
        <li key={t.id}><Icon name={t.kind === 'app' ? 'laptop' : 'home'} /><div><strong>{t.label || 'Unnamed'}</strong>{t.me && ' (you, right now)'}<br /><span className="soft">{t.kind === 'app' ? 'Desktop app' : 'Browser'}, last used {ago(t.used)}</span></div>
          {!t.me && <Button className="small" onClick={async () => { await del('api/tokens/' + t.id).then(() => say('Signed out.'), e => say((e as Error).message, true)); list.reload() }}>Sign out</Button>}</li>
      ))}</ul>
    </div>
  )
}

function Password() {
  const { say } = useDesk()
  const [old, setOld] = useState('')
  const [a, setA] = useState('')
  const [b, setB] = useState('')
  const [error, setError] = useState<string>()
  if (inApp) return <div className="stack"><Head title="Password">Changing it signs everyone out, this app included, and ends the keys of AI agents. Open the machine in a browser to do it, or run <code>vmit passwd</code> on the machine.</Head></div>
  return (
    <form className="stack" onSubmit={async e => {
      e.preventDefault()
      if (a !== b) return setError("Those passwords don't match.")
      try { await post('api/password', { old, new: a }); setOld(''); setA(''); setB(''); setError(undefined); say('Password changed. Everyone else was signed out.') } catch (err) { setError((err as Error).message) }
    }}>
      <Head title="Password">Changing it signs out every other browser and app, and ends the keys of AI agents.</Head>
      <Field label="Current password" type="password" autoComplete="current-password" value={old} onChange={e => setOld(e.target.value)} />
      <Field label="New password" type="password" autoComplete="new-password" value={a} onChange={e => setA(e.target.value)} hint="At least 10 characters." />
      <Field label="Same again" type="password" autoComplete="new-password" value={b} onChange={e => setB(e.target.value)} />
      <Problem>{error}</Problem>
      <div><Button type="submit" main disabled={!old || !a || !b}>Change it</Button></div>
    </form>
  )
}

function Look() {
  const [look, setLook] = useState(pref.get('look') ?? 'auto')
  const [boot, setBoot] = useState(pref.get('post') !== 'off')
  useEffect(() => { pref.set('look', look); applyLook() }, [look])
  return (
    <div className="stack">
      <Head title="Look">These are kept in this browser only.</Head>
      <div className="field"><label htmlFor="look">Colours</label><select id="look" value={look} onChange={e => setLook(e.target.value)}><option value="auto">Same as my computer</option><option value="day">Day</option><option value="night">Night</option></select></div>
      <Check label="Show the power-on check" hint="The list of facts you see when you sign in." checked={boot} onChange={v => { setBoot(v); pref.set('post', v ? 'on' : 'off') }} />
    </div>
  )
}
