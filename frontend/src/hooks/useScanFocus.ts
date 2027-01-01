import { useCallback, useLayoutEffect, useRef, useState, type RefObject } from 'react'

/**
 * Gibt dem Scanfeld nach jeder Erfassung den Cursor zurück, sobald es wieder frei ist. Solange die Erfassung
 * läuft, ist das Feld gesperrt und nähme den Cursor nicht an; der nächste Scan ginge ins Leere.
 * Eine abgewiesene Kennung bleibt markiert stehen, damit der nächste Scan sie ersetzt.
 */
export function useScanFocus(input: RefObject<HTMLInputElement | null>, busy: boolean) {
  const [asked, setAsked] = useState(0), answered = useRef(0)
  useLayoutEffect(() => {
    if (busy || answered.current === asked) return
    answered.current = asked
    input.current?.focus()
    input.current?.select()
  }, [asked, busy, input])
  return useCallback(() => setAsked(count => count + 1), [])
}
