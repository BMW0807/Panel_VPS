import { useEffect, useState } from 'react'

export const isApp = '__TAURI_INTERNALS__' in window

export const session = {
  get server() {
    return localStorage.getItem('server') ?? (isApp ? '' : location.origin)
  },
  get token() {
    return localStorage.getItem('token')
  },
  logout() {
    localStorage.removeItem('token')
    window.dispatchEvent(new Event('logout'))
  },
}

export async function request<T>(path: string, method = 'GET', body?: unknown): Promise<T> {
  const file = body instanceof Blob
  const token = session.token
  let res: Response
  try {
    res = await fetch(session.server + path, {
      method,
      headers: { Authorization: `Bearer ${token}`, 'Content-Type': file ? 'application/octet-stream' : 'application/json' },
      body: file || body === undefined ? (body as Blob | undefined) : JSON.stringify(body),
    })
  } catch {
    throw new Error('Brak połączenia z serwerem. Sprawdź adres i czy panel działa.')
  }
  const data = res.status === 204 ? undefined : await res.json().catch(() => undefined)
  if (res.ok) return data as T
  // A late answer to an older token must not end a newer session.
  if (res.status === 401 && path !== '/api/login' && token === session.token) session.logout()
  throw Object.assign(new Error(data?.error ?? `Serwer zwrócił błąd ${res.status}.`), { codeNeeded: !!data?.codeNeeded })
}

export function openSocket(path: string) {
  // The token travels as a subprotocol: browsers cannot set WebSocket headers,
  // and a token in the URL would end up in proxy logs.
  const ws = new WebSocket(session.server.replace(/^http/, 'ws') + path, ['panel', session.token ?? ''])
  ws.binaryType = 'arraybuffer'
  return ws
}

export type Sample = {
  time: number
  host: string
  os: string
  uptime: number
  load: number[] | null
  cpu: number
  cores: number[] | null
  memUsed: number
  memTotal: number
  swapUsed: number
  swapTotal: number
  mounts: { path: string; used: number; total: number }[]
  diskRead: number
  diskWrite: number
  netDown: number
  netUp: number
}

export const HISTORY = 60 // samples, one every 2 s

export function useMetrics() {
  const [samples, setSamples] = useState<Sample[]>([])
  const [online, setOnline] = useState(false)
  useEffect(() => {
    let ws: WebSocket
    let retry: number
    let stopped = false
    const connect = () => {
      ws = openSocket('/ws/metrics')
      ws.onmessage = (e) => {
        const sample: Sample = JSON.parse(new TextDecoder().decode(e.data))
        setOnline(true)
        setSamples((old) => [...old, sample].slice(-HISTORY))
      }
      ws.onclose = () => {
        if (stopped) return
        setOnline(false)
        // Browsers hide why a socket was refused; this call logs out on 401.
        request('/api/job').catch(() => {})
        retry = window.setTimeout(connect, 3000)
      }
    }
    connect()
    return () => {
      stopped = true
      clearTimeout(retry)
      ws.close()
    }
  }, [])
  return { samples, online }
}

const units = ['B', 'KB', 'MB', 'GB', 'TB', 'PB']

export function bytes(n: number) {
  const i = n < 1 ? 0 : Math.min(Math.floor(Math.log(n) / Math.log(1024)), units.length - 1)
  const v = n / 1024 ** i
  return `${v.toLocaleString('pl', { maximumFractionDigits: v < 10 && i > 0 ? 1 : 0 })} ${units[i]}`
}

export const percent = (n: number) => `${Math.round(n)}%`
