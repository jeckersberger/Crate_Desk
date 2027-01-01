import './utils/httpFallbacks'
import React from 'react'
import ReactDOM from 'react-dom/client'
import axios from 'axios'
import { language, loadLanguage } from './i18n/runtime'
// Served by CrateDesk itself; license in public/licenses/inter-OFL.txt
import '@fontsource-variable/inter/wght.css'
import './styles/global.scss'
import './styles/buttons.scss'
import './styles/lists.scss'

const selectHasChanged = (field: HTMLSelectElement) => {
  if (field.multiple) {
    return Array.from(field.options).some(option => option.selected !== option.defaultSelected)
  }
  const defaultIndex = Array.from(field.options).findIndex(option => option.defaultSelected)
  return field.selectedIndex !== (defaultIndex === -1 ? 0 : defaultIndex)
}

const hasUnsavedFormInput = () => {
  const fields = document.querySelectorAll<HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement>('input, textarea, select')
  for (const field of fields) {
    if (field.disabled || field.type === 'hidden' || field.type === 'button' || field.type === 'submit') continue
    if (field instanceof HTMLInputElement && (field.type === 'checkbox' || field.type === 'radio')) {
      if (field.checked !== field.defaultChecked) return true
      continue
    }
    if (field instanceof HTMLSelectElement) {
      if (selectHasChanged(field)) return true
      continue
    }
    if (field.dataset.prefilled !== undefined && field.value === field.dataset.prefilled) continue
    if (field.value && field.value !== field.defaultValue) return true
  }
  return false
}

const reloadForNewShell = () => {
  if (document.visibilityState === 'visible' && hasUnsavedFormInput()) {
    sessionStorage.setItem('cratedesk_shell_reload', 'pending')
    return
  }
  sessionStorage.removeItem('cratedesk_shell_reload')
  window.location.reload()
}

// Fällt eine Stildatei beim Laden aus, etwa bei wackeligem WLAN, wäre die Oberfläche bis zum Neuladen verrutscht.
// Browser hinterlassen danach eine leere Stildatei, deren Regeln sich nicht lesen lassen.
const styleMissing = (link: HTMLLinkElement) => { try { return !link.sheet?.cssRules.length } catch { return true } }
const reloadStyles = (attempt = 1) => {
  document.querySelectorAll<HTMLLinkElement>('link[rel="stylesheet"]').forEach(link => {
    if (!styleMissing(link)) return
    const fresh = link.cloneNode() as HTMLLinkElement
    fresh.onerror = () => { if (attempt < 5) window.setTimeout(() => reloadStyles(attempt + 1), attempt * 1000) }
    link.replaceWith(fresh)
  })
}
reloadStyles()

const CHUNK_RELOAD_KEY = 'cratedesk_chunk_reload_at'
window.addEventListener('vite:preloadError', event => {
  event.preventDefault()
  const previous = Number(sessionStorage.getItem(CHUNK_RELOAD_KEY) || 0)
  if (Number.isFinite(previous) && Date.now() - previous < 60_000) return
  sessionStorage.setItem(CHUNK_RELOAD_KEY, String(Date.now()))
  reloadForNewShell()
})
if (sessionStorage.getItem(CHUNK_RELOAD_KEY)) {
  window.setTimeout(() => sessionStorage.removeItem(CHUNK_RELOAD_KEY), 60_000)
}

if (sessionStorage.getItem('cratedesk_shell_reload') === 'pending') {
  window.addEventListener('visibilitychange', () => {
    if (document.visibilityState === 'hidden') reloadForNewShell()
  })
}

// The worker keeps the program files for starts without network. It never forces a reload: online starts
// already come from the server, so a new worker only has to take over once no older tab depends on it.
// Visitors of the public shop only pass by and need none of this.
if (import.meta.env.PROD && 'serviceWorker' in navigator && !/^\/shop(\/|$)/.test(window.location.pathname)) {
  const entry = new URL(import.meta.url).pathname
  const announceStart = (worker: ServiceWorker | null) => worker?.postMessage({ type: 'CRATEDESK_SHELL_STARTED', entry })
  const register = async () => {
    const registration = await navigator.serviceWorker.register('/sw.js', { scope: '/', updateViaCache: 'none' })
    await registration.update()
    return registration
  }
  register()
    .then(registration => {
      announceStart(registration.waiting)
      const installing = registration.installing
      installing?.addEventListener('statechange', () => {
        if (installing.state === 'installed') announceStart(installing)
      })
    })
    .catch(() => { /* Offline startup retains the previously installed shell. */ })
  window.addEventListener('online', () => { register().catch(() => { /* Retried on the next start. */ }) })
}

// Viele Texte werden schon beim Laden der Seiten gelesen, deshalb steht die Sprache vorher fest.
void loadLanguage().then(() => {
  axios.defaults.headers.common['Accept-Language'] = language()
  return import('./App')
}).then(({ default: App }) => {
  ReactDOM.createRoot(document.getElementById('root')!).render(
    <React.StrictMode>
      <App />
    </React.StrictMode>,
  )
})
