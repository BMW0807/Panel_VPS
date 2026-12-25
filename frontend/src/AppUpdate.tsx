import { invoke } from '@tauri-apps/api/core'
import { useEffect, useState } from 'react'
import { version } from '../package.json'
import { isApp, request, session } from './api'

declare global {
  interface Window {
    /** Android only, from AppUpdate.kt. */
    AppUpdate?: { install: (url: string, token: string) => void }
  }
}

export const appVersion = version
export const appDownloads = 'https://github.com/BMW0807/Panel_VPS/releases/latest'

type Release = { version: string; platforms: Record<string, { url: string }> }
type Check = { release?: Release; newer: boolean; error: string }

/** Asks the panel for the newest app: at start, then twice a day. */
export function useAppRelease(): Check {
  const [check, setCheck] = useState<Check>({ newer: false, error: '' })
  useEffect(() => {
    if (!isApp) return
    const load = () =>
      request<Release>('/api/app/latest.json').then(
        (release) => setCheck({ release, newer: release.version.localeCompare(appVersion, 'en', { numeric: true }) > 0, error: '' }),
        (e) => setCheck((old) => ({ ...old, error: e.message })),
      )
    load()
    const timer = setInterval(load, 12 * 3600 * 1000)
    return () => clearInterval(timer)
  }, [])
  return check
}

/** On a computer the app restarts by itself; on Android this ends when the system installer opens. */
export async function installApp(release: Release) {
  const token = session.token ?? ''
  if (!window.AppUpdate) return invoke<void>('update_app', { server: session.server, token })
  const file = release.platforms['android-aarch64']?.url.split('/').pop()
  if (!file) throw 'To wydanie nie ma wersji na Androida.'
  await new Promise<void>((resolve, reject) => {
    window.addEventListener('app-update', (e) => ((e as CustomEvent<string>).detail ? reject((e as CustomEvent<string>).detail) : resolve()), { once: true })
    window.AppUpdate!.install(`${session.server}/api/app/${file}`, token)
  })
}
