import { useEffect, useState } from 'react'
import { contentURL, download } from '../api'
import { baseName, kindOf } from '../lib'
import { Button, Empty } from '../ui'
import { useWM, type Win } from '../wm'

export function Viewer({ win }: { win: Win }) {
  const { patch } = useWM()
  const [path, setPath] = useState(win.args.path as string)
  const [failed, setFailed] = useState(false)
  const [actual, setActual] = useState(false)
  const kind = kindOf(baseName(path))
  const all = ((win.args.siblings as string[] | undefined) ?? []).filter(p => ['image', 'video', 'audio'].includes(kindOf(baseName(p))))
  const at = all.indexOf(path)
  const step = (by: number) => { const p = all[at + by]; if (p) { setPath(p); setFailed(false) } }
  useEffect(() => patch(win.id, { title: baseName(path) }), [path, patch, win.id])
  const url = contentURL(path, true)
  const common = { key: path, src: url, onError: () => setFailed(true) }
  return (
    <div style={{ display: 'contents' }} onKeyDown={e => { if (kind === 'image') { if (e.key === 'ArrowLeft') step(-1); if (e.key === 'ArrowRight') step(1) } }}>
      <div className="toolbar">
        <Button className="square" aria-label="Previous" disabled={at <= 0} onClick={() => step(-1)}>◂</Button>
        <Button className="square" aria-label="Next" disabled={at < 0 || at >= all.length - 1} onClick={() => step(1)}>▸</Button>
        {kind === 'image' && <Button aria-pressed={actual} onClick={() => setActual(!actual)}>Actual size</Button>}
        <span className="grow" />
        <Button onClick={() => download(contentURL(path))}>Download</Button>
      </div>
      {failed ? <div className="paper"><Empty icon="file" title="Your browser can't show this one"><Button onClick={() => download(contentURL(path))}>Download it</Button></Empty></div> : (
        <div className={`viewer${actual ? ' actual' : ''}`} tabIndex={0} aria-label={baseName(path)}>
          {kind === 'image' ? <img {...common} alt={baseName(path)} /> : kind === 'video' ? <video {...common} controls autoPlay /> : <audio {...common} controls autoPlay />}
        </div>
      )}
      {at >= 0 && all.length > 1 && <div className="statusbar"><span>{at + 1} of {all.length}</span></div>}
    </div>
  )
}
