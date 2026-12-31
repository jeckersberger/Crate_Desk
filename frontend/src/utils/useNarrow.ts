import { useSyncExternalStore } from 'react'

const query = '(max-width: 768px)'

function subscribe(changed: () => void) {
  const media = window.matchMedia(query)
  media.addEventListener('change', changed)
  return () => media.removeEventListener('change', changed)
}

/** Schmaler Bildschirm, also Handy oder hochkant gehaltenes Tablet. */
export const useNarrow = () => useSyncExternalStore(subscribe, () => window.matchMedia(query).matches)
