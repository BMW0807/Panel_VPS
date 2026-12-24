import { type ReactNode, useEffect, useRef } from 'react'
import { CartesianGrid, Line, LineChart, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts'
import { HISTORY, type Sample, bytes, percent } from './api'
import { PageTitle } from './ui'

type Series = { key: keyof Sample; name: string; color: string }

const speed = (n: number) => `${bytes(n)}/s`

function Chart({ samples, series, format, max }: { samples: Sample[]; series: Series[]; format: (n: number) => string; max?: number }) {
  const last = samples[samples.length - 1]
  return (
    <>
      {series.length > 1 && (
        <dl className="mb-2 flex flex-wrap gap-x-5 gap-y-1">
          {series.map((s) => (
            <div key={s.key} className="flex items-center gap-2">
              <span className="h-0.5 w-3.5 rounded" style={{ background: s.color }} />
              <dt className="text-muted">{s.name}</dt>
              <dd className="font-medium tabular-nums">{format(last[s.key] as number)}</dd>
            </div>
          ))}
        </dl>
      )}
      <div className="h-40">
        <ResponsiveContainer>
          <LineChart data={samples} margin={{ top: 6, right: 18, bottom: 0, left: 0 }}>
            <CartesianGrid vertical={false} stroke="var(--color-line)" />
            {/* A fixed 2-minute window: the line grows in from the right */}
            <XAxis
              dataKey="time"
              type="number"
              domain={[last.time - HISTORY * 2000, last.time]}
              ticks={[last.time - 120_000, last.time - 60_000, last.time]}
              tickFormatter={(t) => (t === last.time ? 'teraz' : `${Math.round((t - last.time) / 60_000)} min`)}
              interval={0}
              allowDataOverflow
              tickLine={false}
              axisLine={false}
              tick={{ fill: 'var(--color-muted)', fontSize: 12 }}
            />
            <YAxis
              width={72}
              domain={[0, max ?? 'auto']}
              ticks={max ? [0, max / 2, max] : undefined}
              tickCount={3}
              tickFormatter={format}
              tickLine={false}
              axisLine={false}
              tick={{ fill: 'var(--color-muted)', fontSize: 12 }}
            />
            <Tooltip
              isAnimationActive={false}
              labelFormatter={(t) => new Date(Number(t)).toLocaleTimeString('pl')}
              formatter={(v) => format(Number(v))}
              cursor={{ stroke: 'var(--color-muted)' }}
              contentStyle={{ background: 'var(--color-raised)', border: '1px solid var(--color-line)', borderRadius: 6 }}
              itemStyle={{ color: 'var(--color-ink)' }}
            />
            {series.map((s) => (
              <Line key={s.key} dataKey={s.key} name={s.name} stroke={s.color} strokeWidth={2} dot={false} isAnimationActive={false} />
            ))}
          </LineChart>
        </ResponsiveContainer>
      </div>
    </>
  )
}

/** One core's last two minutes as a heat strip: the brighter, the busier. */
function CoreStrip({ index, history }: { index: number; history: number[] }) {
  const canvas = useRef<HTMLCanvasElement>(null)
  useEffect(() => {
    const ctx = canvas.current!.getContext('2d')!
    ctx.clearRect(0, 0, HISTORY, 1)
    history.forEach((v, i) => {
      ctx.fillStyle = `rgb(51 140 237 / ${0.1 + (0.9 * v) / 100})`
      ctx.fillRect(HISTORY - history.length + i, 0, 1, 1)
    })
  }, [history])
  return (
    <li className="grid grid-cols-[1.5rem_1fr_2.75rem] items-center gap-2 tabular-nums">
      <span className="text-muted">{index}</span>
      <canvas ref={canvas} width={HISTORY} height={1} aria-hidden className="h-3.5 w-full rounded-sm bg-canvas [image-rendering:pixelated]" />
      <span className="text-right">{percent(history[history.length - 1])}</span>
    </li>
  )
}

function Meter({ label, used, total }: { label: string; used: number; total: number }) {
  const share = total ? (100 * used) / total : 0
  return (
    <div>
      <div className="flex justify-between gap-3">
        <span className="truncate" title={label}>
          {label}
        </span>
        <span className="shrink-0 text-muted tabular-nums">
          {bytes(used)} z {bytes(total)}
          {share >= 90 && <strong className="ml-2 text-danger">prawie pełny</strong>}
        </span>
      </div>
      <div className="mt-1.5 h-1.5 overflow-hidden rounded-full bg-raised">
        <div className={`h-full rounded-full ${share >= 90 ? 'bg-danger' : 'bg-series-1'}`} style={{ width: `${share}%` }} />
      </div>
    </div>
  )
}

function Panel({ title, value, className = '', children }: { title: string; value?: string; className?: string; children: ReactNode }) {
  return (
    <section className={`min-w-0 rounded-xl bg-surface p-4 ${className}`}>
      <div className="mb-3 flex items-baseline justify-between gap-3">
        <h2 className="font-semibold">{title}</h2>
        {value && <span className="text-lg font-semibold tabular-nums">{value}</span>}
      </div>
      {children}
    </section>
  )
}

function uptime(seconds: number) {
  const d = Math.floor(seconds / 86400)
  const h = Math.floor((seconds % 86400) / 3600)
  return d ? `${d} d ${h} godz.` : `${h} godz. ${Math.floor((seconds % 3600) / 60)} min`
}

export function Dashboard({ samples }: { samples: Sample[] }) {
  const last = samples[samples.length - 1]
  if (!last) return <p className="text-muted">Zbieram pierwsze pomiary…</p>
  const cores = last.cores ?? []
  const one = 'var(--color-series-1)'
  const two = 'var(--color-series-2)'
  return (
    <>
      <PageTitle title={last.host || 'Serwer'}>
        <p className="flex flex-wrap gap-x-5 text-muted tabular-nums">
          <span>{last.os}</span>
          <span>Działa od {uptime(last.uptime)}</span>
          {last.load && <span title="Średnie obciążenie z 1, 5 i 15 minut">Obciążenie {last.load.map((l) => l.toFixed(2)).join(' ')}</span>}
        </p>
      </PageTitle>
      <div className="grid gap-4 lg:grid-cols-3">
        <Panel title="Procesor" value={percent(last.cpu)} className="lg:col-span-2">
          <Chart samples={samples} series={[{ key: 'cpu', name: 'Procesor', color: one }]} format={percent} max={100} />
          <h3 className="mt-5 mb-2 text-muted">Rdzenie, ostatnie 2 minuty</h3>
          <ul className="grid gap-x-6 gap-y-1.5 sm:grid-cols-2">
            {cores.map((_, i) => (
              <CoreStrip key={i} index={i} history={samples.map((s) => s.cores?.[i] ?? 0)} />
            ))}
          </ul>
        </Panel>
        <div className="grid content-start gap-4">
          <Panel title="Pamięć RAM" value={percent((100 * last.memUsed) / last.memTotal)}>
            <Chart samples={samples} series={[{ key: 'memUsed', name: 'Zajęte', color: one }]} format={bytes} max={last.memTotal} />
            <div className="mt-3 grid gap-3">
              <Meter label="RAM" used={last.memUsed} total={last.memTotal} />
              {last.swapTotal > 0 && <Meter label="Swap" used={last.swapUsed} total={last.swapTotal} />}
            </div>
          </Panel>
          <Panel title="Miejsce na dyskach">
            <div className="grid gap-3">
              {last.mounts.map((m) => (
                <Meter key={m.path} label={m.path} used={m.used} total={m.total} />
              ))}
            </div>
          </Panel>
        </div>
      </div>
      <div className="mt-4 grid gap-4 lg:grid-cols-2">
        <Panel title="Sieć">
          <Chart
            samples={samples}
            series={[
              { key: 'netDown', name: 'Pobieranie', color: one },
              { key: 'netUp', name: 'Wysyłanie', color: two },
            ]}
            format={speed}
          />
        </Panel>
        <Panel title="Operacje dyskowe">
          <Chart
            samples={samples}
            series={[
              { key: 'diskRead', name: 'Odczyt', color: one },
              { key: 'diskWrite', name: 'Zapis', color: two },
            ]}
            format={speed}
          />
        </Panel>
      </div>
    </>
  )
}
