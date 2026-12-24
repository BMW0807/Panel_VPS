import { Archive, Play, Plus, Puzzle, RotateCw, ScrollText, Square, SquareTerminal, Trash2 } from 'lucide-react'
import { type ReactNode, useCallback, useEffect, useState } from 'react'
import { bytes, request } from './api'
import { useJobs } from './Job'
import { ModsDialog } from './Mods'
import { NewContainer } from './NewContainer'
import { type Stream, StreamDialog } from './Term'
import { Confirm, ErrorNote, PageTitle, type Question } from './ui'

export type Container = {
  id: string
  name: string
  image: string
  state: string
  status: string
  ports: { private: number; public: number; type: string }[]
  self: boolean
  game: string
}
type Usage = { cpu: number; memUsed: number; memLimit: number }

/** Port lists can hold whole ranges; show neighbours as one entry. */
function portLabels(ports: Container['ports']) {
  const groups: { from: Container['ports'][number]; to: Container['ports'][number] }[] = []
  for (const p of [...ports].sort((a, b) => a.type.localeCompare(b.type) || a.private - b.private)) {
    const last = groups.at(-1)
    if (last && last.to.type === p.type && last.to.private + 1 === p.private && p.public === (p.public && last.to.public + 1)) last.to = p
    else groups.push({ from: p, to: p })
  }
  const range = (a: number, b: number) => (a === b ? a : `${a}-${b}`)
  return groups.map(({ from, to }) => `${from.public ? `${range(from.public, to.public)}:` : ''}${range(from.private, to.private)}/${from.type}`)
}

type ListProps = {
  /** Which containers to show. */
  filter: (c: Container) => boolean
  empty: ReactNode
  details?: (c: Container) => ReactNode
  /** Game options: `commands` shows the log with a command line instead of a shell. */
  console?: (c: Container) => { commands?: boolean; hint?: string } | undefined
  mods?: (c: Container) => boolean
  backups?: boolean
  /** Shown below the list, with the containers in it. */
  children?: (shown: Container[]) => ReactNode
}

export function ContainerList({ filter, empty, details, console, mods, backups, children }: ListProps) {
  const { busy: jobRunning, finished, start } = useJobs()
  const [list, setList] = useState<Container[]>()
  const [stats, setStats] = useState<Record<string, Usage>>({})
  const [busy, setBusy] = useState<string[]>([])
  const [loadError, setLoadError] = useState('')
  const [actionError, setActionError] = useState('')
  const [stream, setStream] = useState<Stream>()
  const [modsOf, setModsOf] = useState<Container>()
  const [question, setQuestion] = useState<Question>()

  const refresh = useCallback(async () => {
    try {
      setList(await request<Container[]>('/api/containers'))
      setLoadError('')
    } catch (e) {
      setLoadError((e as Error).message)
    }
  }, [])

  useEffect(() => {
    let timer: number
    let stopped = false
    // Each round waits for the previous one, so a slow server is never flooded.
    const loop = async () => {
      if (!document.hidden) {
        await refresh()
        await request<Record<string, Usage>>('/api/containers/stats').then(setStats, () => {})
      }
      if (!stopped) timer = window.setTimeout(loop, 3000)
    }
    loop()
    return () => {
      stopped = true
      clearTimeout(timer)
    }
  }, [refresh, finished])

  const act = async (c: Container, path: string, method = 'POST') => {
    setBusy((b) => [...b, c.id])
    setActionError('')
    try {
      await request(`/api/containers/${c.id}${path}`, method)
    } catch (e) {
      setActionError(`${c.name}: ${(e as Error).message}`)
    }
    await refresh()
    setBusy((b) => b.filter((id) => id !== c.id))
  }

  const shown = list?.filter(filter)
  return (
    <>
      <div className="grid gap-3">
        {loadError && <ErrorNote>{loadError}</ErrorNote>}
        {actionError && <ErrorNote>{actionError}</ErrorNote>}
        {!list && !loadError && <p className="text-muted">Wczytuję…</p>}
        {shown?.length === 0 && <p className="text-muted">{empty}</p>}
      </div>
      <ul className="divide-y divide-line">
        {shown?.map((c) => {
          const running = c.state === 'running'
          const usage = running ? stats[c.id] : undefined
          const disabled = busy.includes(c.id)
          const consoleOptions = console ? console(c) : {}
          return (
            <li key={c.id} className="grid items-center gap-x-6 gap-y-3 py-3.5 xl:grid-cols-[minmax(0,1fr)_9rem_auto]">
              <div className="min-w-0">
                <div className="flex items-center gap-2.5">
                  <span className={`size-2 shrink-0 rounded-full ${running ? 'bg-good' : 'bg-muted'}`} />
                  <span className="truncate font-semibold">{c.name}</span>
                  <span className="truncate text-muted">{c.status || c.state}</span>
                </div>
                <div className="mt-1 flex flex-wrap gap-x-4 pl-4.5 text-muted">
                  {details ? (
                    details(c)
                  ) : (
                    <>
                      <span className="max-w-full truncate" title={c.image}>
                        {c.image}
                      </span>
                      {portLabels(c.ports).map((p) => (
                        <span key={p}>{p}</span>
                      ))}
                    </>
                  )}
                </div>
              </div>
              <dl className="flex gap-6 pl-4.5 tabular-nums xl:pl-0">
                {usage && (
                  <>
                    <div>
                      <dt className="text-xs text-muted">Procesor</dt>
                      <dd>{usage.cpu.toLocaleString('pl', { maximumFractionDigits: 1 })}%</dd>
                    </div>
                    <div>
                      <dt className="text-xs text-muted">Pamięć</dt>
                      <dd title={`Limit ${bytes(usage.memLimit)}`}>{bytes(usage.memUsed)}</dd>
                    </div>
                  </>
                )}
              </dl>
              <div className="flex flex-wrap gap-2 pl-4.5 xl:w-[38rem] xl:justify-end xl:pl-0">
                <button className="btn" onClick={() => setStream({ title: `Logi: ${c.name}`, path: `/ws/containers/${c.id}/logs` })}>
                  <ScrollText size={15} /> Logi
                </button>
                {running && !c.self && consoleOptions && (
                  <button
                    className="btn"
                    onClick={() =>
                      setStream({
                        title: `Konsola: ${c.name}`,
                        path: `/ws/containers/${c.id}/${consoleOptions.commands ? 'logs' : 'console'}`,
                        interactive: !consoleOptions.commands,
                        commandPath: consoleOptions.commands ? `/api/containers/${c.id}/command` : undefined,
                        hint: consoleOptions.hint,
                      })
                    }
                  >
                    <SquareTerminal size={15} /> Konsola
                  </button>
                )}
                {mods?.(c) && (
                  <button className="btn" onClick={() => setModsOf(c)}>
                    <Puzzle size={15} /> Mody
                  </button>
                )}
                {backups && (
                  <button
                    className="btn"
                    disabled={disabled || jobRunning}
                    onClick={() =>
                      setQuestion({
                        title: `Zrobić kopię serwera ${c.name}?`,
                        body: running ? 'Serwer zatrzyma się na czas kopiowania i sam uruchomi ponownie. Gracze zostaną rozłączeni.' : 'Kopia obejmie świat i ustawienia.',
                        action: 'Zrób kopię',
                        run: () => start(`/api/containers/${c.id}/backup`).catch((e) => setActionError(`${c.name}: ${e.message}`)),
                      })
                    }
                  >
                    <Archive size={15} /> Kopia
                  </button>
                )}
                {c.self ? (
                  <span className="self-center text-muted">To ten panel</span>
                ) : running ? (
                  <>
                    <button className="btn" disabled={disabled} onClick={() => act(c, '/restart')}>
                      <RotateCw size={15} /> Restartuj
                    </button>
                    <button className="btn" disabled={disabled} onClick={() => act(c, '/stop')}>
                      <Square size={15} /> Zatrzymaj
                    </button>
                  </>
                ) : (
                  <>
                    <button className="btn" disabled={disabled} onClick={() => act(c, '/start')}>
                      <Play size={15} /> Uruchom
                    </button>
                    <button
                      className="btn btn-danger"
                      disabled={disabled}
                      onClick={() =>
                        setQuestion({
                          title: `Usunąć ${c.name}?`,
                          body: c.game
                            ? 'Świat i ustawienia zostaną na serwerze. Gdy utworzysz tę samą grę pod tą samą nazwą, wrócą.'
                            : 'Dane zapisane wewnątrz kontenera przepadną. Wolumeny i obraz zostaną na serwerze.',
                          action: 'Usuń',
                          run: () => act(c, '', 'DELETE'),
                        })
                      }
                    >
                      <Trash2 size={15} /> Usuń
                    </button>
                  </>
                )}
              </div>
            </li>
          )
        })}
      </ul>
      {shown && children?.(shown)}
      {modsOf && <ModsDialog id={modsOf.id} name={modsOf.name} running={modsOf.state === 'running'} onClose={() => setModsOf(undefined)} />}
      {stream && <StreamDialog {...stream} onClose={() => setStream(undefined)} />}
      {question && <Confirm question={question} onClose={() => setQuestion(undefined)} />}
    </>
  )
}

export function Containers() {
  const { busy } = useJobs()
  const [creating, setCreating] = useState(false)
  return (
    <>
      <PageTitle title="Kontenery">
        <button className="btn btn-primary" disabled={busy} onClick={() => setCreating(true)}>
          <Plus size={15} /> Nowy kontener
        </button>
      </PageTitle>
      <ContainerList filter={() => true} empty="Na serwerze nie ma kontenerów. Dodaj pierwszy przyciskiem Nowy kontener." />
      {creating && <NewContainer onClose={() => setCreating(false)} />}
    </>
  )
}
