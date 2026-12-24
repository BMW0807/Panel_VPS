import { type FormEvent, useState } from 'react'
import { isApp, request, session } from './api'
import { ErrorNote } from './ui'

export function Login({ onLogin }: { onLogin: () => void }) {
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  const submit = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    const form = new FormData(e.currentTarget)
    setBusy(true)
    setError('')
    try {
      if (isApp) {
        const typed = String(form.get('server')).trim()
        localStorage.setItem('server', new URL(/^https?:\/\//.test(typed) ? typed : `https://${typed}`).origin)
      }
      const { token } = await request<{ token: string }>('/api/login', 'POST', {
        username: form.get('username'),
        password: form.get('password'),
      })
      localStorage.setItem('token', token)
      onLogin()
    } catch (e) {
      setError(e instanceof TypeError ? 'Adres serwera jest nieprawidłowy, przykład: panel.mojadomena.pl' : (e as Error).message)
      setBusy(false)
    }
  }

  return (
    <main className="grid min-h-full place-items-center p-5">
      <form onSubmit={submit} className="grid w-full max-w-80 gap-4">
        <div className="flex items-center gap-3">
          <img src="/icon.svg" alt="" className="size-9" />
          <h1 className="text-xl font-semibold">Panel VPS</h1>
        </div>
        {isApp && (
          <label className="grid gap-1.5">
            Adres serwera
            <input className="field" name="server" required defaultValue={session.server} placeholder="panel.mojadomena.pl" autoCapitalize="none" inputMode="url" />
          </label>
        )}
        <label className="grid gap-1.5">
          Login
          <input className="field" name="username" required autoComplete="username" autoCapitalize="none" autoFocus={!isApp} />
        </label>
        <label className="grid gap-1.5">
          Hasło
          <input className="field" name="password" type="password" required autoComplete="current-password" />
        </label>
        {error && <ErrorNote>{error}</ErrorNote>}
        <button className="btn btn-primary min-h-10" disabled={busy}>
          {busy ? 'Loguję…' : 'Zaloguj się'}
        </button>
      </form>
    </main>
  )
}
