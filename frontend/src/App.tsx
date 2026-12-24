import { Activity, Box, LogOut, Package, SquareTerminal } from 'lucide-react'
import { useEffect, useState } from 'react'
import { session, useMetrics } from './api'
import { Containers } from './Containers'
import { Dashboard } from './Dashboard'
import { Login } from './Login'
import { Packages } from './Packages'
import { TerminalView } from './Term'

const views = [
  { hash: '#zasoby', label: 'Zasoby', Icon: Activity },
  { hash: '#kontenery', label: 'Kontenery', Icon: Box },
  { hash: '#pakiety', label: 'Pakiety', Icon: Package },
  { hash: '#terminal', label: 'Terminal', Icon: SquareTerminal },
]

const currentView = () => views.find((v) => v.hash === location.hash)?.hash ?? views[0].hash

function Shell() {
  const { samples, online } = useMetrics()
  const [view, setView] = useState(currentView)
  const [terminalOpened, setTerminalOpened] = useState(view === '#terminal')
  useEffect(() => {
    const change = () => {
      setView(currentView())
      if (currentView() === '#terminal') setTerminalOpened(true)
    }
    window.addEventListener('hashchange', change)
    return () => window.removeEventListener('hashchange', change)
  }, [])

  return (
    <div className="flex h-full flex-col-reverse pt-[env(safe-area-inset-top)] md:flex-row">
      <nav
        aria-label="Główne menu"
        className="flex shrink-0 border-t border-line pb-[env(safe-area-inset-bottom)] md:w-52 md:flex-col md:gap-1 md:border-t-0 md:border-r md:p-3"
      >
        <div className="mb-4 hidden items-center gap-2.5 px-2 pt-1 md:flex">
          <img src="/icon.svg" alt="" className="size-6" />
          <span className="font-semibold">Panel VPS</span>
        </div>
        {views.map(({ hash, label, Icon }) => (
          <a
            key={hash}
            href={hash}
            aria-current={view === hash ? 'page' : undefined}
            className="flex flex-1 flex-col items-center gap-1 rounded-md py-2 text-xs text-muted hover:text-ink aria-[current]:text-ink md:flex-none md:flex-row md:gap-2.5 md:px-2 md:text-sm md:aria-[current]:bg-raised"
          >
            <Icon size={18} aria-hidden /> {label}
          </a>
        ))}
        <button
          onClick={() => session.logout()}
          className="flex flex-1 flex-col items-center gap-1 rounded-md py-2 text-xs text-muted hover:text-ink md:mt-auto md:flex-none md:flex-row md:gap-2.5 md:px-2 md:text-sm"
        >
          <LogOut size={18} aria-hidden /> Wyloguj
        </button>
      </nav>
      <div className="flex min-h-0 min-w-0 flex-1 flex-col">
        {!online && samples.length > 0 && (
          <p role="status" className="bg-raised px-4 py-2 text-center">
            Utracono połączenie z serwerem. Łączę ponownie…
          </p>
        )}
        <main className="min-h-0 flex-1 overflow-y-auto p-4 md:p-6">
          {view === '#zasoby' && <Dashboard samples={samples} />}
          {view === '#kontenery' && <Containers />}
          {view === '#pakiety' && <Packages />}
          {/* Stays mounted, so changing views does not end the shell session */}
          {terminalOpened && (
            <div className="h-full" hidden={view !== '#terminal'}>
              <TerminalView />
            </div>
          )}
        </main>
      </div>
    </div>
  )
}

export function App() {
  const [loggedIn, setLoggedIn] = useState(session.token !== null)
  useEffect(() => {
    const logout = () => setLoggedIn(false)
    window.addEventListener('logout', logout)
    return () => window.removeEventListener('logout', logout)
  }, [])
  return loggedIn ? <Shell /> : <Login onLogin={() => setLoggedIn(true)} />
}
