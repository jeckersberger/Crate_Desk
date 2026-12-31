import { useSearchParams } from 'react-router-dom'

/**
 * Filter in der Adresse. Gelesen wird beim Ändern die Adresse selbst: Der Router reicht auch der
 * Funktionsform nur den Stand der letzten Darstellung, und zwei schnelle Änderungen würden sich überschreiben.
 */
export function useAddressFilters(pageKey = 'page') {
  const [params, setParams] = useSearchParams()
  const change = (values: Record<string, string>, replace = true) => {
    const next = new URLSearchParams(window.location.search)
    for (const [key, value] of Object.entries({ [pageKey]: '', ...values })) { if (value) next.set(key, value); else next.delete(key) }
    setParams(next, { replace })
  }
  return [params, change, setParams] as const
}
