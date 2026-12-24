import { useCallback, useEffect, useState } from 'react'
import { bytes, request, session } from './api'
import { ContainerList, type Container } from './Containers'
import { type Game, type GameField, games } from './catalog'
import { useJobs } from './Job'
import { Mods } from './Mods'
import { Confirm, ErrorNote, Field, FormDialog, PageTitle, type Question } from './ui'

const isMinecraft = (game: string) => game.startsWith('minecraft-')
const gameOf = (c: Container) => games.find((g) => g.id === c.game)

/** The address players type in; through an SSH tunnel the panel cannot know it. */
function address(c: Container) {
  const port = c.ports.find((p) => String(p.private) === gameOf(c)?.connect)?.public
  const host = new URL(session.server).hostname
  if (!port) return ''
  return /^(localhost|127\.)/.test(host) ? `Adres: IP serwera, port ${port}` : `Adres: ${host}:${port}`
}

function Setting({ field }: { field: GameField }) {
  const common = { className: 'field', name: field.env, defaultValue: field.default, required: field.required }
  return (
    <Field label={field.label} hint={field.hint}>
      {field.options ? (
        <select {...common}>
          {Object.entries(field.options).map(([value, label]) => (
            <option key={value} value={value}>
              {label}
            </option>
          ))}
        </select>
      ) : (
        <input {...common} type={field.type ?? 'text'} min={field.type === 'number' ? 1 : undefined} minLength={field.minLength} autoComplete="off" />
      )}
    </Field>
  )
}

function NewGame({ game, onClose }: { game: Game; onClose: () => void }) {
  const { start } = useJobs()
  const submit = (form: FormData) => {
    const name = String(form.get('name')).trim()
    const env = game.fields.map((f) => `${f.env}=${form.get(f.env)}`)
    return start('/api/containers', {
      name,
      image: game.image,
      game: game.id,
      env: [...env, ...(game.env ?? []), 'TZ=Europe/Warsaw', ...(game.eula ? ['EULA=TRUE'] : [])],
      ports: game.ports(Number(form.get('port'))),
      volumes: [`gra-${game.id}-${name}:${game.data}`],
      command: game.command,
      stopTimeout: game.stopTimeout,
    })
  }
  return (
    <FormDialog title={`Nowy serwer: ${game.name}`} action="Utwórz serwer" onSubmit={submit} onClose={onClose}>
      <Field label="Nazwa w panelu" hint="Litery bez polskich znaków, cyfry, _ i -">
        <input className="field" name="name" required pattern="[a-zA-Z0-9][a-zA-Z0-9_\-]{1,39}" defaultValue={game.id} autoCapitalize="none" />
      </Field>
      {game.fields.map((f) => (
        <Setting key={f.env} field={f} />
      ))}
      {game.port && (
        <Field label="Port">
          <input className="field" name="port" type="number" min={1024} max={65535} required defaultValue={game.port} />
        </Field>
      )}
      <p className="text-muted">
        Wymagania: {game.needs}. Jeśli dostawca VPS ma własną zaporę, otwórz w niej porty: {game.ports(game.port ?? 0).map((p) => p.replace(/:.*?(\/|$)/, '$1')).join(', ')}
        {game.port ? ' (lub wybrany wyżej)' : ''}.
      </p>
      {game.eula && (
        <label className="flex items-start gap-2.5">
          <input type="checkbox" required className="mt-1 size-4" />
          <span>
            Akceptuję{' '}
            <a className="underline" href={game.eula} target="_blank" rel="noreferrer">
              licencję Minecrafta (minecraft.net/eula)
            </a>
          </span>
        </label>
      )}
    </FormDialog>
  )
}

type Backup = { file: string; server: string; size: number; time: string }

function Backups({ onAsk }: { onAsk: (q: Question) => void }) {
  const { busy, finished, start } = useJobs()
  const [list, setList] = useState<Backup[]>([])
  const [error, setError] = useState('')
  const load = useCallback(() => request<Backup[]>('/api/backups').then(setList, (e) => setError(e.message)), [])
  useEffect(() => void load(), [load, finished])
  const attempt = (work: Promise<unknown>) => {
    setError('')
    work.then(load, (e) => setError(e.message))
  }
  if (!list.length && !error) return null
  return (
    <section className="mt-8">
      <h2 className="font-semibold">Kopie zapasowe</h2>
      <p className="mt-1 mb-2 text-muted">Leżą na tym samym serwerze, w /var/backups/vps-panel. Ważne kopie przenieś też w inne miejsce.</p>
      {error && <ErrorNote>{error}</ErrorNote>}
      <ul className="divide-y divide-line">
        {list.map((b) => (
          <li key={b.file} className="flex flex-wrap items-center justify-between gap-3 py-2.5">
            <span className="tabular-nums">
              <strong className="font-semibold">{b.server}</strong>
              <span className="ml-3 text-muted">
                {new Date(b.time).toLocaleString('pl', { dateStyle: 'medium', timeStyle: 'short' })}, {bytes(b.size)}
              </span>
            </span>
            <span className="flex gap-2">
              <button
                className="btn"
                disabled={busy}
                onClick={() =>
                  onAsk({
                    title: `Przywrócić serwer ${b.server}?`,
                    body: 'Obecny świat i ustawienia tego serwera zostaną usunięte i zastąpione kopią. Jeśli ich potrzebujesz, najpierw zrób nową kopię.',
                    action: 'Przywróć',
                    run: () => attempt(start(`/api/backups/${b.file}/restore`)),
                  })
                }
              >
                Przywróć
              </button>
              <button
                className="btn btn-danger"
                disabled={busy}
                onClick={() =>
                  onAsk({
                    title: 'Usunąć kopię zapasową?',
                    body: `${b.file} zniknie bezpowrotnie.`,
                    action: 'Usuń',
                    run: () => attempt(request(`/api/backups/${b.file}`, 'DELETE')),
                  })
                }
              >
                Usuń
              </button>
            </span>
          </li>
        ))}
      </ul>
    </section>
  )
}

function MinecraftMods({ servers }: { servers: Container[] }) {
  // By name: switching to Paper gives the server a new container id.
  const [name, setName] = useState('')
  const server = servers.find((s) => s.name === name) ?? servers[0]
  return (
    <section className="mt-8 rounded-lg bg-surface p-4 md:p-5">
      <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
        <h2 className="font-semibold">Wtyczki i mody</h2>
        {servers.length > 1 && (
          <select className="field w-auto" aria-label="Serwer" value={server.name} onChange={(e) => setName(e.target.value)}>
            {servers.map((s) => (
              <option key={s.id}>{s.name}</option>
            ))}
          </select>
        )}
      </div>
      <Mods key={server.id} id={server.id} running={server.state === 'running'} />
    </section>
  )
}

/** Minecraft has a view of its own; `minecraft` picks which of the two this is. */
export function Games({ minecraft = false }: { minecraft?: boolean }) {
  const { busy } = useJobs()
  const [creating, setCreating] = useState<Game>()
  const [question, setQuestion] = useState<Question>()
  return (
    <>
      <PageTitle title={minecraft ? 'Minecraft' : 'Serwery gier'} />
      <ContainerList
        filter={(c) => c.game !== '' && isMinecraft(c.game) === minecraft}
        empty={minecraft ? 'Nie masz jeszcze serwera Minecrafta. Postaw pierwszy poniżej.' : 'Nie masz jeszcze serwera. Wybierz grę poniżej.'}
        details={(c) => (
          <>
            <span>{gameOf(c)?.name ?? c.game}</span>
            <span className="select-all">{address(c)}</span>
          </>
        )}
        console={(c) => gameOf(c) && { commands: gameOf(c)!.commands, hint: gameOf(c)!.hint }}
        mods={(c) => !minecraft && (gameOf(c)?.mods ?? false)}
        backups
      >
        {(shown) => {
          const servers = shown.filter((c) => c.game === 'minecraft-java')
          return servers.length > 0 && <MinecraftMods servers={servers} />
        }}
      </ContainerList>
      <section className="mt-8">
        <h2 className="mb-3 font-semibold">Postaw nowy serwer</h2>
        <ul className="grid gap-2 sm:grid-cols-2 xl:grid-cols-3">
          {games.filter((g) => isMinecraft(g.id) === minecraft).map((g) => (
            <li key={g.id} className="flex items-center justify-between gap-3 rounded-lg bg-surface py-3 pr-3 pl-4">
              <span>
                <span className="block font-medium">{g.name}</span>
                <span className="text-muted">{g.needs}</span>
              </span>
              <button className="btn" disabled={busy} onClick={() => setCreating(g)} aria-label={`Postaw serwer ${g.name}`}>
                Postaw
              </button>
            </li>
          ))}
        </ul>
      </section>
      <Backups onAsk={setQuestion} />
      {creating && <NewGame game={creating} onClose={() => setCreating(undefined)} />}
      {question && <Confirm question={question} onClose={() => setQuestion(undefined)} />}
    </>
  )
}
