import { QRCodeSVG } from 'qrcode.react'
import { useEffect, useState } from 'react'
import { request } from './api'
import { Field, FormDialog } from './ui'

type Secret = { secret: string; user: string }

function CodeField() {
  return (
    <Field label="Kod z aplikacji">
      <input className="field tabular-nums" name="code" required inputMode="numeric" autoComplete="one-time-code" pattern="[0-9 ]{6,7}" title="6 cyfr" data-autofocus />
    </Field>
  )
}

/** Turns two-factor login on or off; both need a current code. */
export function TwoFactorDialog({ enabled, onClose, onDone }: { enabled: boolean; onClose: () => void; onDone: () => void }) {
  const [made, setMade] = useState<Secret>()
  const [error, setError] = useState('')
  useEffect(() => {
    if (!enabled) request<Secret>('/api/2fa/secret', 'POST').then(setMade, (e) => setError(e.message))
  }, [enabled])

  const submit = async (form: FormData) => {
    const { token } = await request<{ token: string }>(`/api/2fa/${enabled ? 'disable' : 'enable'}`, 'POST', {
      secret: made?.secret,
      code: form.get('code'),
    })
    localStorage.setItem('token', token) // every older session has just ended, this one's too
    onDone()
  }

  if (enabled)
    return (
      <FormDialog title="Wyłączyć logowanie dwuetapowe?" action="Wyłącz" onSubmit={submit} onClose={onClose}>
        <p className="text-muted">Do panelu wystarczy wtedy samo hasło. Pozostałe urządzenia zostaną wylogowane.</p>
        <CodeField />
      </FormDialog>
    )
  const uri = made && `otpauth://totp/${encodeURIComponent(`Panel VPS:${made.user}`)}?secret=${made.secret}&issuer=Panel%20VPS`
  return (
    <FormDialog title="Włącz logowanie dwuetapowe" action="Włącz" onSubmit={submit} onClose={onClose}>
      <p className="text-muted">Zeskanuj kod w Proton Authenticator lub podobnej aplikacji, a potem przepisz z niej 6 cyfr.</p>
      {error && <p role="alert">{error}</p>}
      {made && uri && (
        <>
          <QRCodeSVG value={uri} size={208} marginSize={4} title="Kod QR do aplikacji uwierzytelniającej" className="justify-self-center rounded-md" />
          <p>
            Nie możesz zeskanować? Wpisz w aplikacji ten klucz:
            <code className="mt-1 block break-all select-all">{made.secret}</code>
          </p>
        </>
      )}
      <CodeField />
      <p className="text-muted">Pozostałe urządzenia zostaną wylogowane.</p>
    </FormDialog>
  )
}
