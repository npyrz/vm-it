import { useEffect, useState } from 'react'
import { ApiError, contentURL, download, readText, saveText } from '../api'
import { baseName, looksBinary } from '../lib'
import { Button, Empty, Problem, useDesk } from '../ui'
import { useCloseGuard, useWM, type Win } from '../wm'
import { useMachine } from '../Desktop'

const LIMIT = 2_000_000

export function Notes({ win }: { win: Win }) {
  const { patch } = useWM()
  const { ask, say } = useDesk()
  const { me } = useMachine()
  const [path, setPath] = useState(win.args.path as string | undefined)
  const [text, setText] = useState<string>()
  const [clean, setClean] = useState('')
  const [modified, setModified] = useState<string>()
  const [crlf, setCrlf] = useState(false)
  const [wrap, setWrap] = useState(true)
  const [problem, setProblem] = useState<string>()
  const [cannot, setCannot] = useState<string>()
  const dirty = text !== undefined && text !== clean

  useEffect(() => {
    if (!path) { setText(''); return }
    if (text !== undefined) return
    readText(path).then(({ raw, modified }) => {
      if (raw.length > LIMIT) return setCannot('This file is too big to edit here.')
      if (looksBinary(raw)) return setCannot("This isn't a text file.")
      let t: string
      try { t = new TextDecoder('utf-8', { fatal: true, ignoreBOM: true }).decode(raw) } catch { return setCannot("This file isn't plain UTF-8 text, so editing it here could damage it.") }
      // A text box only knows \n. Remember what the file used, and put it back.
      const dos = t.includes('\r\n')
      if (dos && /[^\r]\n/.test(t)) return setCannot('This file mixes two kinds of line ending, so saving it here would change it.')
      setCrlf(dos)
      t = t.replaceAll('\r\n', '\n')
      setText(t)
      setClean(t)
      setModified(modified)
    }, e => setCannot((e as Error).message))
  }, [path, text])
  useEffect(() => patch(win.id, { title: (dirty ? '• ' : '') + (path ? baseName(path) : 'New note') }), [dirty, path, patch, win.id])

  const save = async (): Promise<boolean> => {
    if (text === undefined) return false
    let to = path
    if (!to) {
      const win = me?.os === 'windows'
      const n = await ask({ title: 'Save as', input: { label: 'Full path', value: me?.config.files.shared ? me.config.files.shared + (win ? '\\' : '/') + 'note.txt' : win ? `C:\\Users\\${me?.account}\\note.txt` : `/home/${me?.account}/note.txt` }, ok: 'Save' })
      if (!n) return false
      to = n
    }
    const body = crlf ? text.replaceAll('\n', '\r\n') : text
    const write = async (unless?: string) => {
      const e = await saveText(to, body, unless)
      setPath(e.path)
      setClean(text)
      setModified(e.modified)
      setProblem(undefined)
    }
    try {
      await write(path ? modified : undefined)
      say('Saved.')
      return true
    } catch (e) {
      if ((e as ApiError).status === 409) {
        const yes = await ask({ title: 'Changed on the machine', body: 'Something else saved this file after you opened it. Replacing it throws that version away.', ok: 'Replace it', danger: true })
        if (yes === null) return false
        try { await write(); say('Saved.'); return true } catch (e2) { setProblem((e2 as Error).message); return false }
      }
      setProblem((e as Error).message)
      return false
    }
  }
  useCloseGuard(win.id, async () => {
    if (!dirty) return true
    return (await ask({ title: 'Close without saving?', body: "Your changes to this file haven't been saved.", ok: "Don't save", danger: true })) !== null
  })
  useEffect(() => {
    if (!dirty) return
    const warn = (e: BeforeUnloadEvent) => e.preventDefault()
    addEventListener('beforeunload', warn)
    return () => removeEventListener('beforeunload', warn)
  }, [dirty])

  if (cannot) return <div className="paper"><Empty icon="file" title={cannot}>{path && <Button onClick={() => download(contentURL(path))}>Download it</Button>}</Empty></div>
  return (
    <>
      <div className="toolbar">
        <Button main disabled={!dirty} onClick={save}>Save</Button>
        <Button aria-pressed={wrap} onClick={() => setWrap(!wrap)}>Wrap lines</Button>
        {path && <Button onClick={() => download(contentURL(path))}>Download</Button>}
      </div>
      <Problem>{problem}</Problem>
      <textarea className={`editor${wrap ? ' wrap' : ''}`} aria-label={path ? baseName(path) : 'New note'} spellCheck={false} value={text ?? ''} readOnly={text === undefined}
        placeholder={text === undefined ? 'Opening…' : ''} onChange={e => setText(e.target.value)} onKeyDown={e => {
          if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 's') { e.preventDefault(); save() }
        }} />
      <div className="statusbar"><span title={path}>{path ?? 'Not saved yet'}</span><span>{crlf ? 'Windows' : 'Unix'} line endings</span></div>
    </>
  )
}
