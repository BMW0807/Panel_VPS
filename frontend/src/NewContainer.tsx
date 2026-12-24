import { useJobs } from './Job'
import { Field, FormDialog } from './ui'

const lines = (value: FormDataEntryValue | null) =>
  String(value ?? '')
    .split('\n')
    .map((l) => l.trim())
    .filter(Boolean)

export function NewContainer({ onClose }: { onClose: () => void }) {
  const { start } = useJobs()
  return (
    <FormDialog
      title="Nowy kontener"
      action="Utwórz i uruchom"
      onClose={onClose}
      onSubmit={(form) =>
        start('/api/containers', {
          name: String(form.get('name')).trim(),
          image: String(form.get('image')).trim(),
          ports: lines(form.get('ports')),
          env: lines(form.get('env')),
          volumes: lines(form.get('volumes')),
          memoryMB: Number(form.get('memory')),
        })
      }
    >
      <Field label="Obraz">
        <input className="field" name="image" required placeholder="nginx:alpine" autoCapitalize="none" data-autofocus />
      </Field>
      <Field label="Nazwa">
        <input className="field" name="name" required minLength={2} placeholder="moja-strona" autoCapitalize="none" />
      </Field>
      <Field label="Porty, po jednym w wierszu" hint="Port serwera, dwukropek, port kontenera. Domyślnie widoczne z internetu; z przedrostkiem 127.0.0.1: tylko z serwera.">
        <textarea className="field py-2" name="ports" rows={2} placeholder={'8080:80\n127.0.0.1:5432:5432'} autoCapitalize="none" />
      </Field>
      <Field label="Zmienne środowiskowe, po jednej w wierszu">
        <textarea className="field py-2" name="env" rows={2} placeholder="TZ=Europe/Warsaw" autoCapitalize="none" />
      </Field>
      <Field label="Wolumeny, po jednym w wierszu" hint="Dane poza wolumenami przepadną po usunięciu kontenera.">
        <textarea className="field py-2" name="volumes" rows={2} placeholder="moje-dane:/data" autoCapitalize="none" />
      </Field>
      <Field label="Limit pamięci w MB (0 to brak limitu)">
        <input className="field" name="memory" type="number" min={0} defaultValue={0} />
      </Field>
    </FormDialog>
  )
}
