import { type ReactNode, useCallback, useEffect, useState } from 'react'
import { bytes, isApp, request } from './api'
import { useJobs } from './Job'
import { Confirm, ErrorNote, PageTitle, type Question } from './ui'

type Info = { version: string; changes: string[]; updateError: string }

function Row({ title, children, action }: { title: string; children: ReactNode; action: ReactNode }) {
  return (
    <section className="flex flex-wrap items-start justify-between gap-4 py-5">
      <div className="max-w-[60ch] min-w-0 flex-1 basis-72">
        <h2 className="font-semibold">{title}</h2>
        <div className="mt-1 text-muted">{children}</div>
      </div>
      {action}
    </section>
  )
}

export function System() {
  const { busy, start } = useJobs()
  const [info, setInfo] = useState<Info>()
  const [updatingFrom, setUpdatingFrom] = useState('')
  const [message, setMessage] = useState('')
  const [error, setError] = useState('')
  const [cleaning, setCleaning] = useState(false)
  const [question, setQuestion] = useState<Question>()

  const load = useCallback(() => request<Info>('/api/system').then(setInfo, (e) => setError(e.message)), [])
  useEffect(() => void load(), [load])

  // The update restarts the panel; when a new version answers, load its interface.
  useEffect(() => {
    if (!updatingFrom) return
    const timer = setInterval(async () => {
      const now = await request<Info>('/api/system').catch(() => undefined)
      if (now && now.version !== updatingFrom) {
        if (!isApp) return location.reload()
        setUpdatingFrom('')
        setInfo(now)
        setMessage('Panel zaktualizowany.')
      }
    }, 5000)
    return () => clearInterval(timer)
  }, [updatingFrom])

  const clean = async () => {
    setCleaning(true)
    setError('')
    try {
      const { reclaimed } = await request<{ reclaimed: number }>('/api/system/cleanup', 'POST')
      setMessage(`Zwolniono ${bytes(reclaimed)}.`)
    } catch (e) {
      setError((e as Error).message)
    }
    setCleaning(false)
  }

  const update = () => {
    setError('')
    start('/api/system/update').then(
      () => setUpdatingFrom(info!.version),
      (e) => setError(e.message),
    )
  }

  return (
    <>
      <PageTitle title="Serwer" />
      <div className="grid gap-3">
        {error && <ErrorNote>{error}</ErrorNote>}
        {message && (
          <p role="status" className="rounded-md bg-surface px-3 py-2">
            {message}
          </p>
        )}
      </div>
      <div className="divide-y divide-line">
        <Row
          title="Aktualizacja panelu"
          action={
            <button className="btn btn-primary" disabled={busy || !info?.changes.length} onClick={update}>
              Zaktualizuj panel
            </button>
          }
        >
          {!info ? (
            'Sprawdzam, czy jest nowsza wersja…'
          ) : info.updateError ? (
            `Nie udało się sprawdzić aktualizacji: ${info.updateError}`
          ) : info.changes.length ? (
            <>
              <p>Dostępne zmiany. Panel zrestartuje się na chwilę, kontenery i gry będą działać dalej.</p>
              <ul className="mt-2 list-disc pl-5 text-ink">
                {info.changes.map((c, i) => (
                  <li key={i}>{c}</li>
                ))}
              </ul>
            </>
          ) : (
            `Masz najnowszą wersję (${info.version}).`
          )}
        </Row>
        <Row
          title="Nieużywane obrazy Dockera"
          action={
            <button
              className="btn"
              disabled={cleaning || busy}
              onClick={() =>
                setQuestion({
                  title: 'Usunąć nieużywane obrazy?',
                  body: 'Znikną obrazy, z których nie korzysta żaden kontener, oraz pamięć podręczna budowania. Kontenery i wolumeny zostaną.',
                  action: 'Usuń obrazy',
                  run: clean,
                })
              }
            >
              {cleaning ? 'Usuwam…' : 'Zwolnij miejsce'}
            </button>
          }
        >
          Stare wersje obrazów zostają na dysku po aktualizacjach.
        </Row>
        <Row
          title="Restart serwera"
          action={
            <button
              className="btn btn-danger"
              disabled={busy}
              onClick={() =>
                setQuestion({
                  title: 'Zrestartować cały serwer?',
                  body: 'Wszystkie usługi, kontenery i gry zatrzymają się na kilka minut. Panel połączy się sam, gdy serwer wstanie.',
                  action: 'Zrestartuj serwer',
                  run: () =>
                    request('/api/system/reboot', 'POST').then(
                      () => setMessage('Serwer się restartuje.'),
                      (e) => setError(e.message),
                    ),
                })
              }
            >
              Zrestartuj serwer
            </button>
          }
        >
          Potrzebny na przykład po aktualizacji jądra.
        </Row>
      </div>
      {question && <Confirm question={question} onClose={() => setQuestion(undefined)} />}
    </>
  )
}
