import { useRef, useState } from 'react'
import { caseCanonical } from '../../types/flightcases'
import { rentalError } from '../../services/projectRental'
import { pendingDispatch } from '../../services/caseDispatchCommands'
import { readDispatchLocal, saveDispatchLocal, withDispatchLock, type DispatchOwner } from '../../services/caseDispatchStorage'
export function useDispatchDraft<T>(scope: DispatchOwner, slot: string, initial: T, parse: (v: unknown) => T) {
  const [loaded] = useState(() => { try { return { value: readDispatchLocal(scope, slot, parse), error: '' } } catch (e) { return { value: null, error: rentalError(e) } } })
  const [draft, setDraft] = useState(loaded.value || initial), [error, setError] = useState(loaded.error), [saving, setSaving] = useState(0)
  const saved = useRef(loaded.value), current = useRef(draft)
  function change(next: T) {
    current.current = next; setDraft(next); setSaving(n => n + 1)
    return withDispatchLock(scope, async () => {
      if (pendingDispatch(scope)) throw new Error('Zuerst den offenen Case-Auftrag klären.')
      const existing = readDispatchLocal(scope, slot, parse)
      if (caseCanonical(existing) !== caseCanonical(saved.current)) throw new Error('Der Entwurf wurde in einem anderen Fenster geändert. Erneut öffnen; fremde Änderungen werden nicht überschrieben.')
      parse(next); saveDispatchLocal(scope, slot, next); saved.current = next; window.dispatchEvent(new Event('case-dispatch-draft'))
    return true
    }).catch(e => { setError(rentalError(e)); return false }).finally(() => setSaving(n => n - 1))
  }
  async function restart() {
    try { await withDispatchLock(scope, async () => { if (pendingDispatch(scope)) throw new Error('Zuerst den offenen Auftrag klären.'); const old = readDispatchLocal(scope, slot, parse); if (old) saveDispatchLocal(scope, `superseded:${slot}:${crypto.randomUUID()}`, old); parse(initial); saveDispatchLocal(scope, slot, initial); saved.current = initial; current.current = initial; setDraft(initial); setError('') }) } catch (e) { setError(rentalError(e)) }
  }
  return { draft, current, change, saving, error, restart, guard: () => ({ slot, value: saved.current }) }
}
