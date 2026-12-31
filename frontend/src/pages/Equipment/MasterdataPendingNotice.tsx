import { useState } from 'react'
import { useAuthStore } from '../../stores/authStore'
import { equipmentMasterdata, type MasterdataReceipt } from '../../services/equipmentMasterdata'
import { rentalError } from '../../services/projectRental'

export function MasterdataPendingNotice({ onResolved }: { onResolved?: (receipt: MasterdataReceipt) => Promise<void> | void }) {
  useAuthStore(state => state.sessionId)
  const [busy, setBusy] = useState(false)
  const [message, setMessage] = useState('')
  let pending: ReturnType<typeof equipmentMasterdata.pending> = null
  try { pending = equipmentMasterdata.pending() } catch (error) { return <p role="alert">{rentalError(error)}</p> }
  if (!pending) return message ? <p role="status">{message}</p> : null

  async function retry() {
    if (busy) return
    setBusy(true); setMessage('')
    try {
      const receipt = await equipmentMasterdata.retry()
      if (receipt) {
        await onResolved?.(receipt)
        setMessage('Serverbestätigung erhalten. Die aktuellen Daten wurden erneut geladen.')
      }
    } catch (error) { setMessage(rentalError(error)) }
    finally { setBusy(false) }
  }

  return <div role="alert" className="error-message">
    <p>Ein Stammdatenvorgang ist noch unbestätigt ({pending.kind}, Kennung {pending.operationId}). Vor einer weiteren Änderung muss derselbe Befehl erneut geprüft werden.</p>
    <button type="button" className="btn btn--secondary" disabled={busy} onClick={() => void retry()}>{busy ? 'Wird geprüft…' : 'Gespeicherten Befehl erneut prüfen'}</button>
    {message && <p>{message}</p>}
  </div>
}
