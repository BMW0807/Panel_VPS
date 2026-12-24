import { useCallback, useEffect, useState } from 'react'
import { request } from './api'
import { StreamDialog } from './Term'
import { Confirm, ErrorNote, PageTitle, type Question } from './ui'

type Service = { unit: string; description: string; active: string; sub: string; startup: string }

const states: Record<string, string> = { active: 'działa', inactive: 'zatrzymana', failed: 'błąd', activating: 'uruchamia się', deactivating: 'zatrzymuje się' }

export function Services() {
  const [list, setList] = useState<Service[]>()
  const [filter, setFilter] = useState('')
  const [busy, setBusy] = useState('')
  const [error, setError] = useState('')
  const [logs, setLogs] = useState('')
  const [question, setQuestion] = useState<Question>()

  const load = useCallback(() => request<Service[]>('/api/services').then(setList, (e) => setError(e.message)), [])
  useEffect(() => void load(), [load])

  const act = async (unit: string, action: string) => {
    setBusy(unit)
    setError('')
    await request(`/api/services/${encodeURIComponent(unit)}/${action}`, 'POST').catch((e) => setError(`${unit}: ${e.message}`))
    await load()
    setBusy('')
  }

  const short = (s: Service) => s.unit.replace(/\.service$/, '')
  const text = filter.trim().toLowerCase()
  const shown = list
    ?.filter((s) => `${s.unit} ${s.description}`.toLowerCase().includes(text))
    .sort((a, b) => Number(b.active === 'failed') - Number(a.active === 'failed') || Number(b.sub === 'running') - Number(a.sub === 'running') || a.unit.localeCompare(b.unit))
  const failed = list?.filter((s) => s.active === 'failed').length
  return (
    <>
      <PageTitle title="Usługi systemowe" />
      <input className="field mb-4" type="search" value={filter} onChange={(e) => setFilter(e.target.value)} placeholder="Filtruj, np. ssh" aria-label="Filtruj usługi" autoCapitalize="none" />
      <div className="grid gap-3">
        {error && <ErrorNote>{error}</ErrorNote>}
        {!list && !error && <p className="text-muted">Wczytuję usługi…</p>}
        {shown && (
          <p className="text-muted">
            Usługi: {shown.length}
            {failed ? <strong className="text-danger">, z błędem: {failed}</strong> : ''}
          </p>
        )}
      </div>
      <ul className="mt-2 divide-y divide-line">
        {shown?.map((s) => (
          <li key={s.unit} className="grid items-center gap-x-6 gap-y-2 py-2.5 lg:grid-cols-[minmax(0,1fr)_auto]">
            <div className="min-w-0">
              <div className="flex flex-wrap items-center gap-x-2.5">
                <span className={`size-2 rounded-full ${s.active === 'failed' ? 'bg-danger' : s.active === 'active' ? 'bg-good' : 'bg-muted'}`} />
                <span className="font-semibold break-all">{short(s)}</span>
                <span className="text-muted">
                  {states[s.active] ?? s.active}
                  {s.startup === 'enabled' && ', startuje z systemem'}
                </span>
              </div>
              <p className="truncate pl-4.5 text-muted">{s.description}</p>
            </div>
            <div className="flex flex-wrap gap-2 pl-4.5 lg:pl-0">
              <button className="btn" onClick={() => setLogs(s.unit)}>
                Logi
              </button>
              {(s.startup === 'enabled' || s.startup === 'disabled') && (
                <button className="btn" disabled={!!busy} onClick={() => act(s.unit, s.startup === 'enabled' ? 'disable' : 'enable')}>
                  {s.startup === 'enabled' ? 'Wyłącz autostart' : 'Włącz autostart'}
                </button>
              )}
              {s.active === 'active' ? (
                <>
                  <button className="btn" disabled={!!busy} onClick={() => act(s.unit, 'restart')}>
                    Restartuj
                  </button>
                  <button
                    className="btn"
                    disabled={!!busy}
                    onClick={() =>
                      setQuestion({
                        title: `Zatrzymać ${short(s)}?`,
                        body: 'Zatrzymanie usług sieciowych lub SSH może odciąć dostęp do serwera.',
                        action: 'Zatrzymaj',
                        run: () => act(s.unit, 'stop'),
                      })
                    }
                  >
                    Zatrzymaj
                  </button>
                </>
              ) : (
                <button className="btn" disabled={!!busy} onClick={() => act(s.unit, 'start')}>
                  Uruchom
                </button>
              )}
            </div>
          </li>
        ))}
      </ul>
      {logs && <StreamDialog title={`Logi: ${logs}`} path={`/ws/services/${encodeURIComponent(logs)}/logs`} onClose={() => setLogs('')} />}
      {question && <Confirm question={question} onClose={() => setQuestion(undefined)} />}
    </>
  )
}
