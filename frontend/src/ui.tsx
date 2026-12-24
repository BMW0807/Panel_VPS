import { type ReactNode, useEffect, useRef } from 'react'

export function Dialog({ onClose, className = '', children }: { onClose: () => void; className?: string; children: ReactNode }) {
  const ref = useRef<HTMLDialogElement>(null)
  useEffect(() => ref.current?.showModal(), [])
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
