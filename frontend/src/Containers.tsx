import { Play, RotateCw, ScrollText, Square, Trash2 } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { bytes, request } from './api'
import { StreamDialog } from './Term'
import { Confirm, ErrorNote, PageTitle, type Question } from './ui'

type Container = {
  id: string
  name: string
  image: string
  state: string
  status: string
  ports: { private: number; public: number; type: string }[]
  self: boolean
}
type Usage = { cpu: number; memUsed: number; memLimit: number }

export function Containers() {
  const [list, setList] = useState<Container[]>()
  const [stats, setStats] = useState<Record<string, Usage>>({})
  const [busy, setBusy] = useState<string[]>([])
  const [loadError, setLoadError] = useState('')
  const [actionError, setActionError] = useState('')
  const [logs, setLogs] = useState<Container>()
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
  }, [refresh])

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

  return (
    <>
      <PageTitle title="Kontenery" />
      <div className="grid gap-3">
        {loadError && <ErrorNote>{loadError}</ErrorNote>}
        {actionError && <ErrorNote>{actionError}</ErrorNote>}
        {!list && !loadError && <p className="text-muted">Wczytuję kontenery…</p>}
        {list?.length === 0 && <p className="text-muted">Na serwerze nie ma kontenerów. Uruchom pierwszy w terminalu poleceniem docker run.</p>}
      </div>
      <ul className="divide-y divide-line">
        {list?.map((c) => {
          const running = c.state === 'running'
          const usage = running ? stats[c.id] : undefined
          const disabled = busy.includes(c.id)
          return (
            <li key={c.id} className="grid items-center gap-x-6 gap-y-3 py-3.5 lg:grid-cols-[minmax(0,1fr)_9rem_19rem]">
              <div className="min-w-0">
                <div className="flex items-center gap-2.5">
                  <span className={`size-2 shrink-0 rounded-full ${running ? 'bg-good' : 'bg-muted'}`} />
                  <span className="truncate font-semibold">{c.name}</span>
                  <span className="truncate text-muted">{c.status || c.state}</span>
                </div>
                <div className="mt-1 flex flex-wrap gap-x-4 pl-4.5 text-muted">
                  <span className="max-w-full truncate" title={c.image}>{c.image}</span>
                  {c.ports.map((p) => (
                    <span key={`${p.public}:${p.private}/${p.type}`}>
                      {p.public ? `${p.public}:` : ''}
                      {p.private}/{p.type}
                    </span>
                  ))}
                </div>
              </div>
              <dl className="flex gap-6 pl-4.5 tabular-nums lg:pl-0">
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
              <div className="flex flex-wrap gap-2 pl-4.5 lg:justify-end lg:pl-0">
                <button className="btn" onClick={() => setLogs(c)}>
                  <ScrollText size={15} /> Logi
                </button>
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
                          title: `Usunąć kontener ${c.name}?`,
                          body: 'Dane zapisane wewnątrz kontenera przepadną. Wolumeny i obraz zostaną na serwerze.',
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
      {logs && <StreamDialog title={`Logi: ${logs.name}`} path={`/ws/containers/${logs.id}/logs`} onClose={() => setLogs(undefined)} />}
      {question && <Confirm question={question} onClose={() => setQuestion(undefined)} />}
    </>
  )
}
