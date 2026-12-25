import { type FormEvent, useState } from 'react'
import { isApp, request, session } from './api'
import { ErrorNote } from './ui'

export function Login({ onLogin }: { onLogin: () => void }) {
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [codeNeeded, setCodeNeeded] = useState(false)

  const submit = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    const form = new FormData(e.currentTarget)
    setBusy(true)
    setError('')
    try {
      if (isApp) {
        const typed = String(form.get('server')).trim()
        const url = new URL(/^https?:\/\//.test(typed) ? typed : `https://${typed}`)
        if (url.protocol === 'http:' && !['localhost', '127.0.0.1', '[::1]'].includes(url.hostname))
          throw new Error('Adres http:// wysłałby hasło bez szyfrowania. Użyj https:// albo tunelu SSH i adresu http://localhost:8080.')
        localStorage.setItem('server', url.origin)
      }
      const { token } = await request<{ token: string }>('/api/login', 'POST', {
        username: form.get('username'),
        password: form.get('password'),
        code: form.get('code') ?? '',
      })
      localStorage.setItem('token', token)
      onLogin()
    } catch (e) {
      const needed = (e as { codeNeeded?: boolean }).codeNeeded ?? false
      setCodeNeeded((before) => before || needed)
      // The first time this is the next step, not a mistake.
      if (needed && !codeNeeded) setError('')
      else setError(e instanceof TypeError ? 'Adres serwera jest nieprawidłowy, przykład: panel.mojadomena.pl' : (e as Error).message)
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
        {codeNeeded && (
          <label className="grid gap-1.5">
            Kod z aplikacji uwierzytelniającej
            <input className="field tabular-nums" name="code" required inputMode="numeric" autoComplete="one-time-code" pattern="[0-9 ]{6,7}" title="6 cyfr" autoFocus />
          </label>
        )}
        {error && <ErrorNote>{error}</ErrorNote>}
        <button className="btn btn-primary min-h-10" disabled={busy}>
          {busy ? 'Loguję…' : 'Zaloguj się'}
        </button>
      </form>
    </main>
  )
}
