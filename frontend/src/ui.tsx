import { type FormEvent, type ReactNode, useEffect, useRef, useState } from 'react'

export function Dialog({ onClose, className = '', children }: { onClose: () => void; className?: string; children: ReactNode }) {
  const ref = useRef<HTMLDialogElement>(null)
  useEffect(() => {
    ref.current?.showModal()
    // showModal focuses the first button, usually Close, and undoes React's autoFocus.
    ref.current?.querySelector<HTMLElement>('[data-autofocus]')?.focus()
  }, [])
  return (
    <dialog ref={ref} onClose={onClose} className={`m-auto rounded-xl border border-line bg-surface text-ink ${className}`}>
      {children}
    </dialog>
  )
}

export type Question = { title: string; body: ReactNode; action: string; run: () => void }

export function Confirm({ question, onClose }: { question: Question; onClose: () => void }) {
  return (
    <Dialog onClose={onClose} className="w-[min(28rem,92vw)] p-5">
      <h2 className="text-base font-semibold">{question.title}</h2>
      <div className="mt-2 text-muted">{question.body}</div>
      <div className="mt-5 flex justify-end gap-2">
        <button className="btn" onClick={onClose}>
          Anuluj
        </button>
        <button
          className="btn btn-danger"
          onClick={() => {
            onClose()
            question.run()
          }}
        >
          {question.action}
        </button>
      </div>
    </Dialog>
  )
}

export function ErrorNote({ children }: { children: ReactNode }) {
  return (
    <p role="alert" className="rounded-md border border-danger/40 bg-danger/10 px-3 py-2">
      {children}
    </p>
  )
}

export function PageTitle({ title, children }: { title: string; children?: ReactNode }) {
  return (
    <header className="mb-5 flex flex-wrap items-center justify-between gap-3">
      <h1 className="text-xl font-semibold">{title}</h1>
      {children}
    </header>
  )
}

/** A form in a dialog: closes after a successful submit, otherwise shows why it failed. */
export function FormDialog({
  title,
  action,
  onSubmit,
  onClose,
  children,
}: {
  title: string
  action: string
  onSubmit: (form: FormData) => Promise<void>
  onClose: () => void
  children: ReactNode
}) {
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const submit = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    setBusy(true)
    setError('')
    try {
      await onSubmit(new FormData(e.currentTarget))
      onClose()
    } catch (e) {
      setError((e as Error).message)
      setBusy(false)
    }
  }
  return (
    <Dialog onClose={onClose} className="w-[min(34rem,94vw)] p-5">
      <h2 className="text-base font-semibold">{title}</h2>
      <form onSubmit={submit} className="mt-4 grid gap-4">
        {children}
        {error && <ErrorNote>{error}</ErrorNote>}
        <div className="flex justify-end gap-2">
          <button type="button" className="btn" onClick={onClose}>
            Anuluj
          </button>
          <button className="btn btn-primary" disabled={busy}>
            {action}
          </button>
        </div>
      </form>
    </Dialog>
  )
}

export function Field({ label, hint, children }: { label: string; hint?: string; children: ReactNode }) {
  return (
    <label className="grid gap-1.5">
      {label}
      {children}
      {hint && <span className="text-muted">{hint}</span>}
    </label>
  )
}
