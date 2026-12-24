import { X } from 'lucide-react'
import { type FormEvent, useCallback, useEffect, useState } from 'react'
import { bytes, request } from './api'
import { useJobs } from './Job'
import { Confirm, Dialog, ErrorNote } from './ui'

type ModsInfo = {
  folder: string
  extensions: string[]
  loaders: string[] | null
  reason: string
  canSwitch: boolean
  version: string
  files: { name: string; size: number }[]
}
type Hit = { project_id: string; slug: string; title: string; description: string; downloads: number }

const categories = {
  '': 'Popularne',
  management: 'Zarządzanie',
  economy: 'Ekonomia',
  'game-mechanics': 'Rozgrywka',
  minigame: 'Minigry',
  adventure: 'Przygoda',
  social: 'Społeczność',
  worldgen: 'Świat',
  optimization: 'Wydajność',
  utility: 'Narzędzia',
}

export function ModsDialog({ id, name, running, onClose }: { id: string; name: string; running: boolean; onClose: () => void }) {
  return (
    <Dialog onClose={onClose} className="max-h-[88dvh] w-[min(46rem,94vw)] p-5">
      <div className="mb-4 flex items-center justify-between gap-3">
        <h2 className="truncate text-base font-semibold">Mody: {name}</h2>
        <button className="btn" onClick={onClose} aria-label="Zamknij">
          <X size={16} />
        </button>
      </div>
      <Mods id={id} running={running} />
    </Dialog>
  )
}

/** Modrinth's catalogue for one server: popular first, then by category or name. */
function Catalogue({ base, busy, onInstall }: { base: string; busy: string; onInstall: (h: Hit) => void }) {
  const [query, setQuery] = useState({ q: '', category: '' })
  const [hits, setHits] = useState<Hit[]>()
  const [error, setError] = useState('')
  useEffect(() => {
    let current = true
    setHits(undefined)
    setError('')
    request<Hit[] | null>(`${base}/search?${new URLSearchParams(query)}`).then(
      (found) => current && setHits(found ?? []),
      (e) => current && setError(e.message),
    )
    return () => {
      current = false // a slower, older answer must not replace a newer one
    }
  }, [base, query])
  const search = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    setQuery({ ...query, q: String(new FormData(e.currentTarget).get('q')).trim() })
  }
  return (
    <>
      <form onSubmit={search} className="flex gap-2">
        <input className="field" type="search" name="q" placeholder="Szukaj w Modrinth, np. WorldEdit" aria-label="Szukaj wtyczek i modów" />
        <button className="btn btn-primary min-h-10">Szukaj</button>
      </form>
      <div role="group" aria-label="Kategoria" className="mt-3 flex flex-wrap gap-2">
        {Object.entries(categories).map(([category, label]) => (
          <button
            key={category}
            className="btn aria-pressed:border-series-1 aria-pressed:text-ink"
            aria-pressed={query.category === category}
            onClick={() => setQuery({ ...query, category })}
          >
            {label}
          </button>
        ))}
      </div>
      <div className="mt-3">
        {error && <ErrorNote>{error}</ErrorNote>}
        {!hits && !error && <p className="text-muted">Szukam…</p>}
        {hits?.length === 0 && <p>Brak dodatków dla tej wersji gry. Spróbuj innej nazwy lub kategorii.</p>}
      </div>
      <ul className="divide-y divide-line">
        {hits?.map((h) => (
          <li key={h.project_id} className="flex items-center justify-between gap-4 py-2.5">
            <div className="min-w-0">
              <a className="font-semibold hover:underline" href={`https://modrinth.com/project/${encodeURIComponent(h.slug)}`} target="_blank" rel="noreferrer">
                {h.title}
              </a>
              <span className="ml-3 text-muted">{h.downloads.toLocaleString('pl', { notation: 'compact' })} pobrań</span>
              <p className="line-clamp-2 text-muted">{h.description}</p>
            </div>
            <button className="btn" disabled={!!busy} onClick={() => onInstall(h)} aria-label={`Zainstaluj ${h.title}`}>
              {busy === h.project_id ? 'Instaluję…' : 'Zainstaluj'}
            </button>
          </li>
        ))}
      </ul>
    </>
  )
}

export function Mods({ id, running }: { id: string; running: boolean }) {
  const base = `/api/containers/${id}/mods`
  const { busy: jobRunning, start } = useJobs()
  const [mods, setMods] = useState<ModsInfo>()
  const [busy, setBusy] = useState('')
  const [error, setError] = useState('')
  const [message, setMessage] = useState('')
  const [changed, setChanged] = useState(false)
  const [asking, setAsking] = useState(false)

  const load = useCallback(() => request<ModsInfo>(base).then(setMods, (e) => setError(e.message)), [base])
  useEffect(() => void load(), [load])
  // The version appears in the log once the server has started.
  const waiting = running && !!mods?.loaders && !mods.version
  useEffect(() => {
    if (!waiting) return
    const timer = setInterval(load, 5000)
    return () => clearInterval(timer)
  }, [waiting, load])

  /** Runs one change at a time and reports how it went. */
  const work = async (label: string, run: () => Promise<string>, needsRestart = true) => {
    setBusy(label)
    setError('')
    setMessage('')
    try {
      setMessage(await run())
      setChanged(needsRestart)
    } catch (e) {
      setError((e as Error).message)
    }
    await load()
    setBusy('')
  }
  const restart = () =>
    work(
      'restart',
      async () => {
        await request(`/api/containers/${id}/restart`, 'POST')
        return 'Serwer startuje ponownie i wczytuje dodatki.'
      },
      false,
    )

  return (
    <div className="grid gap-4">
      {error && <ErrorNote>{error}</ErrorNote>}
      {message && (
        <div role="status" className="flex flex-wrap items-center justify-between gap-3 rounded-md bg-raised px-3 py-2">
          <span className="min-w-0 break-words">{message}</span>
          {changed && running && (
            <button className="btn" disabled={!!busy} onClick={restart}>
              {busy === 'restart' ? 'Restartuję…' : 'Zrestartuj, żeby wczytać'}
            </button>
          )}
        </div>
      )}
      {!mods && !error && <p className="text-muted">Wczytuję…</p>}
      {mods && !mods.folder && (
        <>
          <p>{mods.reason}</p>
          {mods.canSwitch && (
            <button className="btn btn-primary justify-self-start" disabled={jobRunning} onClick={() => setAsking(true)}>
              Zmień na Paper
            </button>
          )}
        </>
      )}
      {mods?.folder && (
        <>
          <section>
            <div className="flex flex-wrap items-center justify-between gap-3">
              <h3 className="font-semibold">Zainstalowane ({mods.files.length})</h3>
              <label className={`btn focus-within:outline-2 focus-within:outline-series-1 ${busy ? 'opacity-50' : 'cursor-pointer'}`}>
                {busy === 'upload' ? 'Wgrywam…' : `Wgraj plik (${mods.extensions.join(', ')})`}
                <input
                  type="file"
                  className="sr-only"
                  accept={mods.extensions.join(',')}
                  disabled={!!busy}
                  onChange={(e) => {
                    const file = e.target.files?.[0]
                    e.target.value = ''
                    if (file)
                      work('upload', async () => {
                        await request(`${base}/file?name=${encodeURIComponent(file.name)}`, 'PUT', file)
                        return `Wgrano ${file.name}.`
                      })
                  }}
                />
              </label>
            </div>
            <p className="mt-1 text-muted">Zanim zainstalujesz nowszą wersję, usuń starą. Wgrywaj tylko pliki z zaufanych źródeł.</p>
            <ul className="mt-2 divide-y divide-line">
              {mods.files.map((f) => (
                <li key={f.name} className="flex items-center justify-between gap-4 py-2">
                  <span className="min-w-0 break-all">
                    {f.name}
                    {f.size > 0 && <span className="ml-3 text-muted">{bytes(f.size)}</span>}
                  </span>
                  <button
                    className="btn btn-danger"
                    disabled={!!busy}
                    aria-label={`Usuń ${f.name}`}
                    onClick={() =>
                      work(f.name, async () => {
                        await request(`${base}/file/${encodeURIComponent(f.name)}`, 'DELETE')
                        return `Usunięto ${f.name}.`
                      })
                    }
                  >
                    Usuń
                  </button>
                </li>
              ))}
            </ul>
          </section>
          {mods.loaders && (
            <section>
              <h3 className="font-semibold">Katalog</h3>
              <p className="mt-1 mb-3 text-muted">
                {mods.version
                  ? `Pasujące do Minecrafta ${mods.version} (${mods.loaders[0]}). Wymagane dodatki zainstalują się same.`
                  : running
                    ? 'Serwer jeszcze startuje. Katalog pojawi się, gdy panel pozna wersję gry.'
                    : 'Uruchom serwer, żeby panel poznał wersję gry i dobrał dodatki.'}
              </p>
              {mods.version && (
                <Catalogue
                  base={base}
                  busy={busy}
                  onInstall={(h) =>
                    work(h.project_id, async () => {
                      const files = await request<string[]>(base, 'POST', { project: h.project_id })
                      return `Zainstalowano: ${files.join(', ')}.`
                    })
                  }
                />
              )}
            </section>
          )}
        </>
      )}
      {asking && (
        <Confirm
          question={{
            title: 'Zmienić serwer na Paper?',
            body: 'Panel zatrzyma serwer, zrobi kopię świata i uruchomi go jako Paper w tej samej wersji gry. Gracze zostaną rozłączeni. Dla najnowszych wersji Minecrafta Paper bywa jeszcze wydaniem testowym. Powrót do zwykłego serwera wymaga przywrócenia kopii.',
            action: 'Zmień na Paper',
            run: () => start(`/api/containers/${id}/paper`).catch((e) => setError(e.message)),
          }}
          onClose={() => setAsking(false)}
        />
      )}
    </div>
  )
}
