import { type FormEvent, useCallback, useEffect, useState } from 'react'
import { bytes, request } from './api'
import { Dialog, ErrorNote } from './ui'
import { X } from 'lucide-react'

type Mods = {
  folder: string
  extensions: string[]
  loaders: string[] | null
  reason: string
  version: string
  files: { name: string; size: number }[]
}
type Hit = { project_id: string; slug: string; title: string; description: string; downloads: number }

export function ModsDialog({ id, name, running, onClose }: { id: string; name: string; running: boolean; onClose: () => void }) {
  const base = `/api/containers/${id}/mods`
  const [mods, setMods] = useState<Mods>()
  const [hits, setHits] = useState<Hit[]>()
  const [busy, setBusy] = useState('')
  const [error, setError] = useState('')
  const [message, setMessage] = useState('')

  const load = useCallback(() => request<Mods>(base).then(setMods, (e) => setError(e.message)), [base])
  useEffect(() => void load(), [load])

  /** Runs one change at a time and reports how it went. */
  const work = async (label: string, run: () => Promise<string | void>) => {
    setBusy(label)
    setError('')
    setMessage('')
    try {
      const done = await run()
      if (done) setMessage(running ? `${done} Zrestartuj serwer, żeby wczytać zmiany.` : done)
    } catch (e) {
      setError((e as Error).message)
    }
    await load()
    setBusy('')
  }

  const search = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    const q = String(new FormData(e.currentTarget).get('q')).trim()
    work('search', async () => setHits((await request<Hit[] | null>(`${base}/search?q=${encodeURIComponent(q)}`)) ?? []))
  }

  return (
    <Dialog onClose={onClose} className="max-h-[88dvh] w-[min(46rem,94vw)] p-5">
      <div className="mb-4 flex items-center justify-between gap-3">
        <h2 className="truncate text-base font-semibold">Mody i wtyczki: {name}</h2>
        <button className="btn" onClick={onClose} aria-label="Zamknij">
          <X size={16} />
        </button>
      </div>
      <div className="grid gap-4">
        {error && <ErrorNote>{error}</ErrorNote>}
        {message && (
          <p role="status" className="rounded-md bg-raised px-3 py-2">
            {message}
          </p>
        )}
        {!mods && !error && <p className="text-muted">Wczytuję…</p>}
        {mods && !mods.folder && <p>{mods.reason}</p>}
        {mods?.folder && (
          <>
            {mods.loaders && (
              <section>
                <form onSubmit={search} className="flex gap-2">
                  <input className="field" type="search" name="q" placeholder="Szukaj w Modrinth, np. WorldEdit" aria-label="Szukaj modów i wtyczek" />
                  <button className="btn btn-primary min-h-10" disabled={!!busy || !mods.version}>
                    {busy === 'search' ? 'Szukam…' : 'Szukaj'}
                  </button>
                </form>
                <p className="mt-2 text-muted">
                  {mods.version
                    ? `Pasujące do Minecrafta ${mods.version} (${mods.loaders[0]}). Wymagane dodatki zainstalują się same.`
                    : 'Uruchom serwer i poczekaj, aż wystartuje. Panel musi poznać wersję gry, żeby dobrać dodatki.'}
                </p>
                {hits?.length === 0 && <p className="mt-3">Brak dodatków dla tej wersji. Spróbuj innej nazwy.</p>}
                <ul className="mt-2 divide-y divide-line">
                  {hits?.map((h) => (
                    <li key={h.project_id} className="flex items-center justify-between gap-4 py-2.5">
                      <div className="min-w-0">
                        <span className="font-semibold">{h.title}</span>
                        <span className="ml-3 text-muted">{h.downloads.toLocaleString('pl', { notation: 'compact' })} pobrań</span>
                        <p className="line-clamp-2 text-muted">{h.description}</p>
                      </div>
                      <button
                        className="btn"
                        disabled={!!busy}
                        onClick={() =>
                          work(h.project_id, async () => {
                            const files = await request<string[]>(base, 'POST', { project: h.project_id })
                            return `Zainstalowano: ${files.join(', ')}.`
                          })
                        }
                      >
                        {busy === h.project_id ? 'Instaluję…' : 'Zainstaluj'}
                      </button>
                    </li>
                  ))}
                </ul>
              </section>
            )}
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
          </>
        )}
      </div>
    </Dialog>
  )
}
