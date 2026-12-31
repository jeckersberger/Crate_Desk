import { useCallback, useEffect, useState } from 'react'
import { useNavigate } from 'react-router-dom'

let intercept: ((path: string) => void) | null = null

/** Für Auswahllisten, die ohne Link die Seite wechseln: fragt nach, falls die offene Seite ungespeichert ist. */
export function leaveTo(path: string, go: (path: string) => void) {
  if (intercept) intercept(path)
  else go(path)
}

/** Hält Seitenwechsel über Links an, solange etwas ungespeichert ist, und warnt vor dem Schließen des Fensters. */
export function useLeaveGuard(dirty: boolean) {
  const navigate = useNavigate()
  const [target, setTarget] = useState<string | null>(null)
  useEffect(() => {
    if (!dirty) return
    const warn = (event: BeforeUnloadEvent) => event.preventDefault()
    const hold = (event: MouseEvent) => {
      if (event.defaultPrevented || event.button !== 0 || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return
      const link = event.target instanceof Element ? event.target.closest('a[href]') : null
      if (!(link instanceof HTMLAnchorElement) || link.target === '_blank' || link.hasAttribute('download') || link.origin !== window.location.origin) return
      const path = link.pathname + link.search + link.hash
      if (path === window.location.pathname) return
      event.preventDefault()
      event.stopPropagation()
      setTarget(path)
    }
    intercept = setTarget
    window.addEventListener('beforeunload', warn)
    document.addEventListener('click', hold, true)
    return () => {
      intercept = null
      window.removeEventListener('beforeunload', warn)
      document.removeEventListener('click', hold, true)
    }
  }, [dirty])
  const leave = useCallback(() => { if (target) navigate(target) }, [navigate, target])
  return { asking: target !== null, stay: () => setTarget(null), leave }
}
