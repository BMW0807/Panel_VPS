import { type FormEvent, useCallback, useEffect, useState } from 'react'
import { request } from './api'
import { useJobs } from './Job'
import { Confirm, ErrorNote, PageTitle, type Question } from './ui'

type Package = { name: string; summary: string; installed: string; available: string }
export function Packages() {
  const [input, setInput] = useState('')
  const [query, setQuery] = useState('')
  const [list, setList] = useState<Package[]>()
  const { busy, finished, start: startJob } = useJobs()
  const [error, setError] = useState('')
  const [question, setQuestion] = useState<Question>()

  const load = useCallback(async () => {
    setList(undefined)
    setError('')
    try {
      setList(await request<Package[]>(`/api/packages?q=${encodeURIComponent(query)}`))
    } catch (e) {
      setError((e as Error).message)
    }
  }, [query])

  useEffect(() => void load(), [load, finished])

  const start = async (action: string, name = '') => {
    setError('')
    try {
      await startJob('/api/packages/job', { action, package: name })
    } catch (e) {
      setError((e as Error).message)
    }
  }

  const askRemove = async (name: string) => {
    setError('')
    try {
      const removed = await request<string[]>(`/api/packages/${encodeURIComponent(name)}/removal`)
      const others = removed.filter((p) => p !== name)
      setQuestion({
        title: `Usunąć pakiet ${name}?`,
        body: others.length ? (
          <>
            <p>Razem z nim znikną pakiety, które od niego zależą ({others.length}):</p>
            <p className="mt-2 max-h-48 overflow-y-auto text-ink">{others.join(', ')}</p>
          </>
        ) : (
          'Żaden inny pakiet od niego nie zależy. Pliki konfiguracyjne zostaną na serwerze.'
        ),
        action: 'Usuń',
        run: () => start('remove', name),
      })
    } catch (e) {
      setError((e as Error).message)
    }
  }

  const search = (e: FormEvent) => {
    e.preventDefault()
    setQuery(input.trim())
  }

  const upgradable = list?.filter((p) => p.available).length ?? 0
  return (
    <>
      <PageTitle title="Pakiety">
        <div className="flex flex-wrap gap-2">
          <button className="btn" disabled={busy} onClick={() => start('update')}>
            Odśwież listę
          </button>
          <button
            className="btn"
            disabled={busy || (!query && !upgradable)}
            onClick={() =>
              setQuestion({
                title: 'Zaktualizować wszystkie pakiety?',
                body: 'Niektóre usługi mogą się w trakcie zrestartować.',
                action: 'Zaktualizuj',
                run: () => start('upgrade-all'),
              })
            }
          >
            Zaktualizuj wszystkie
          </button>
        </div>
      </PageTitle>
      <form onSubmit={search} className="mb-4 flex gap-2">
        <input
          className="field"
          type="search"
          value={input}
          onChange={(e) => {
            setInput(e.target.value)
            if (!e.target.value) setQuery('')
          }}
          placeholder="Szukaj w repozytorium, np. nginx"
          aria-label="Szukaj pakietów"
          autoCapitalize="none"
        />
        <button className="btn btn-primary min-h-10">Szukaj</button>
      </form>
      <div className="grid gap-3">
        {error && <ErrorNote>{error}</ErrorNote>}
        {!error && (
          <p className="text-muted">
            {!list
              ? 'Wczytuję pakiety…'
              : query
                ? list.length
                  ? `Wyniki dla „${query}”: ${list.length}${list.length === 200 ? ' (pierwsze 200, zawęź wyszukiwanie)' : ''}`
                  : `Brak wyników dla „${query}”. Odśwież listę pakietów lub sprawdź pisownię.`
                : `Zainstalowane: ${list.length}, do aktualizacji: ${upgradable}`}
          </p>
        )}
      </div>
      <ul className="mt-2 divide-y divide-line">
        {list?.map((p) => (
          <li
            key={p.name}
            className="grid items-center gap-x-6 gap-y-2 py-2.5 [contain-intrinsic-size:auto_60px] [content-visibility:auto] sm:grid-cols-[minmax(0,1fr)_auto]"
          >
            <div className="min-w-0">
              <div className="flex flex-wrap gap-x-3">
                <span className="font-semibold">{p.name}</span>
                <span className="break-all text-muted">{p.available ? `${p.installed}, dostępna ${p.available}` : p.installed}</span>
              </div>
              <p className="truncate text-muted">{p.summary}</p>
            </div>
            <div className="flex gap-2">
              {p.available && (
                <button className="btn" disabled={busy} onClick={() => start('upgrade', p.name)}>
                  Zaktualizuj
                </button>
              )}
              {p.installed ? (
                <button className="btn btn-danger" disabled={busy} onClick={() => askRemove(p.name)}>
                  Usuń
                </button>
              ) : (
                <button className="btn" disabled={busy} onClick={() => start('install', p.name)}>
                  Zainstaluj
                </button>
              )}
            </div>
          </li>
        ))}
      </ul>
      {question && <Confirm question={question} onClose={() => setQuestion(undefined)} />}
    </>
  )
}
