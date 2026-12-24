import { FitAddon } from '@xterm/addon-fit'
import { Terminal } from '@xterm/xterm'
import '@xterm/xterm/css/xterm.css'
import { X } from 'lucide-react'
import { type FormEvent, useEffect, useRef, useState } from 'react'
import { openSocket, request } from './api'
import { Dialog, ErrorNote, PageTitle } from './ui'

const keys = [
  ['Esc', '\x1b'],
  ['Tab', '\t'],
  ['Ctrl+C', '\x03'],
  ['Ctrl+D', '\x04'],
  ['↑', '\x1b[A'],
  ['↓', '\x1b[B'],
  ['←', '\x1b[D'],
  ['→', '\x1b[C'],
]

type Props = { path: string; interactive?: boolean; onEnd?: () => void }

/** Shows a server stream in xterm.js; with `interactive`, also sends keystrokes. */
function Term({ path, interactive = false, onEnd }: Props) {
  const box = useRef<HTMLDivElement>(null)
  const term = useRef<Terminal>(null)
  const ended = useRef(onEnd)
  ended.current = onEnd

  useEffect(() => {
    const t = new Terminal({
      convertEol: !interactive,
      disableStdin: !interactive,
      cursorBlink: interactive,
      cursorInactiveStyle: interactive ? 'outline' : 'none',
      fontFamily: 'ui-monospace, "JetBrains Mono", "Cascadia Mono", Menlo, Consolas, monospace',
      fontSize: 13,
      scrollback: 5000,
      theme: { background: '#12161e', foreground: '#e7eaf0', cursor: interactive ? '#338ced' : '#12161e' },
    })
    term.current = t
    const fit = new FitAddon()
    t.loadAddon(fit)
    t.open(box.current!)

    const ws = openSocket(path)
    const send = (data: string | Uint8Array<ArrayBuffer>) => ws.readyState === WebSocket.OPEN && ws.send(data)
    const sendSize = () => interactive && send(JSON.stringify({ cols: t.cols, rows: t.rows }))
    let disposed = false
    ws.onopen = sendSize
    ws.onmessage = (e) => t.write(new Uint8Array(e.data))
    ws.onclose = (e) => {
      if (disposed) return
      if (e.code !== 1000) t.write(`\r\n\x1b[31mPołączenie przerwane. ${e.reason}\x1b[0m\r\n`)
      ended.current?.()
    }
    t.onData((data) => send(new TextEncoder().encode(data)))
    t.onResize(sendSize)
    // Hidden views have no size; fitting them would shrink the terminal to nothing.
    const resize = new ResizeObserver(() => box.current?.offsetWidth && fit.fit())
    resize.observe(box.current!)
    if (interactive) t.focus()
    return () => {
      disposed = true
      resize.disconnect()
      ws.close()
      t.dispose()
    }
  }, [path, interactive])

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-2">
      <div className="min-h-0 flex-1 rounded-lg bg-canvas p-2">
        <div ref={box} className="h-full overflow-hidden" />
      </div>
      {interactive && (
        <div className="hidden gap-1.5 overflow-x-auto pointer-coarse:flex">
          {keys.map(([label, code]) => (
            // preventDefault keeps focus in the terminal, so the phone keyboard stays open
            <button key={label} className="btn" onPointerDown={(e) => e.preventDefault()} onClick={() => term.current?.input(code)}>
              {label}
            </button>
          ))}
        </div>
      )}
    </div>
  )
}

/** A line of input for a program that is shown as a log. */
function CommandLine({ path }: { path: string }) {
  const [error, setError] = useState('')
  const submit = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    const form = e.currentTarget
    const command = String(new FormData(form).get('command')).trim()
    if (!command) return
    form.reset()
    setError('')
    await request(path, 'POST', { command }).catch((e) => setError(e.message))
  }
  return (
    <form onSubmit={submit} className="mt-3 grid gap-2">
      {error && <ErrorNote>{error}</ErrorNote>}
      <div className="flex gap-2">
        <input className="field" name="command" placeholder="Polecenie gry" aria-label="Polecenie gry" autoComplete="off" autoCapitalize="none" data-autofocus />
        <button className="btn btn-primary min-h-10">Wyślij</button>
      </div>
    </form>
  )
}

export type Stream = {
  title: string
  path: string
  interactive?: boolean
  hint?: string
  /** Where to send commands typed below the log. */
  commandPath?: string
}

export function StreamDialog({ title, path, interactive, hint, commandPath, onClose }: Stream & { onClose: () => void }) {
  return (
    <Dialog onClose={onClose} className="h-[82dvh] w-[min(64rem,94vw)] max-w-none p-4 open:flex open:flex-col">
      <div className="mb-3 flex items-center justify-between gap-3">
        <h2 className="truncate text-base font-semibold">{title}</h2>
        <button className="btn" onClick={onClose} aria-label="Zamknij">
          <X size={16} />
        </button>
      </div>
      {hint && <p className="mb-3 text-muted">{hint}</p>}
      <Term path={path} interactive={interactive} />
      {commandPath && <CommandLine path={commandPath} />}
    </Dialog>
  )
}

export function TerminalView() {
  const [run, setRun] = useState(0)
  const [ended, setEnded] = useState(false)
  return (
    <div className="flex h-full flex-col">
      <PageTitle title="Terminal">
        {ended && (
          <button
            className="btn btn-primary"
            onClick={() => {
              setEnded(false)
              setRun(run + 1)
            }}
          >
            Otwórz nową sesję
          </button>
        )}
      </PageTitle>
      <Term key={run} path="/ws/terminal" interactive onEnd={() => setEnded(true)} />
    </div>
  )
}
