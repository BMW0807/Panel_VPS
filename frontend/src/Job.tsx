import { type ReactNode, createContext, useCallback, useContext, useEffect, useState } from 'react'
import { request } from './api'
import { StreamDialog } from './Term'

type Job = { action: string; subject: string; running: boolean; error: string }

const titles: Record<string, string> = {
  update: 'Odświeżanie listy pakietów',
  'upgrade-all': 'Aktualizacja wszystkich pakietów',
  install: 'Instalacja pakietu',
  upgrade: 'Aktualizacja pakietu',
  remove: 'Usuwanie pakietu',
  create: 'Tworzenie kontenera',
  backup: 'Kopia zapasowa serwera',
  restore: 'Przywracanie serwera',
  paper: 'Zmiana na Paper, serwer',
  'panel-update': 'Aktualizacja panelu',
}

type Jobs = {
  busy: boolean
  /** Grows each time a job ends; views use it to reload their data. */
  finished: number
  /** Starts a long task on the server and opens its log. Throws when refused. */
  start: (path: string, body?: unknown) => Promise<void>
}

const Context = createContext<Jobs>(null!)
export const useJobs = () => useContext(Context)

export function JobProvider({ children }: { children: ReactNode }) {
  const [job, setJob] = useState<Job>()
  const [finished, setFinished] = useState(0)
  const [showLog, setShowLog] = useState(false)
  const [visible, setVisible] = useState(false)

  useEffect(() => {
    request<Job>('/api/job').then(
      (now) => {
        setJob(now)
        setVisible(now.running)
      },
      () => {},
    )
  }, [])

  // While a job runs, watch it even when the log window is closed.
  useEffect(() => {
    if (!job?.running) return
    const timer = setInterval(async () => {
      const now = await request<Job>('/api/job').catch(() => undefined)
      if (!now || now.running) return
      setJob(now)
      setFinished((n) => n + 1)
    }, 1500)
    return () => clearInterval(timer)
  }, [job])

  const start = useCallback(async (path: string, body?: unknown) => {
    setJob(await request<Job>(path, 'POST', body))
    setVisible(true)
    setShowLog(true)
  }, [])

  const title = job && `${titles[job.action] ?? ''} ${job.subject}`.trim()
  return (
    <Context value={{ busy: job?.running ?? false, finished, start }}>
      {children}
      {visible && job?.action && (
        <div role="status" className="flex flex-wrap items-center justify-between gap-3 border-t border-line bg-surface px-4 py-2 md:px-6">
          <span>
            {title}: {job.running ? 'w toku' : job.error ? <strong className="text-danger">nie powiodło się</strong> : 'zakończono'}
          </span>
          <span className="flex gap-2">
            <button className="btn" onClick={() => setShowLog(true)}>
              Pokaż log
            </button>
            {!job.running && (
              <button className="btn" onClick={() => setVisible(false)}>
                Ukryj
              </button>
            )}
          </span>
        </div>
      )}
      {showLog && title && <StreamDialog title={title} path="/ws/job" onClose={() => setShowLog(false)} />}
    </Context>
  )
}
