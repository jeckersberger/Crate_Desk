import { useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { locationCatalog, locationStock, type LocatedStock, type MoveInput } from '../../services/locationStock'
import { rentalError } from '../../services/projectRental'

/**
 * Stand und Umlagerung eines Artikels für Gerätedetail und Lagerliste. Eine
 * unbestätigte Umlagerung bleibt gespeichert und wird nur unverändert erneut gesendet.
 */
export function useStockMove(equipmentId: string, session: string) {
  const client = useQueryClient(), lock = useRef(false)
  const [busy, setBusy] = useState(false), [error, setError] = useState(''), [success, setSuccess] = useState('')
  const data = useQuery({ queryKey: ['located-stock', session, equipmentId], queryFn: async () => {
    const [stock, history, catalog] = await Promise.all([locationStock.snapshot(equipmentId), locationStock.history(equipmentId), locationCatalog()])
    if (stock.locations.some(r => !catalog.some(l => l.id === r.location_id))) throw new Error('Ein belegter Lagerort fehlt im Katalog. Bitte erneut laden.')
    return { stock, history, catalog }
  }, retry: false })
  let pending = false, storageError = ''
  try { pending = !!locationStock.pending(equipmentId) } catch (e) { storageError = rentalError(e) }

  async function reload() { const result = await data.refetch(); if (result.error) throw result.error }
  async function run(action: () => Promise<void>) {
    if (lock.current) return
    lock.current = true; setBusy(true); setError(''); setSuccess('')
    try {
      await action(); setSuccess('Umlagerung bestätigt.')
      void client.invalidateQueries({ queryKey: ['stock-list'] })
      void client.invalidateQueries({ queryKey: ['stock-movements'] })
      await reload()
      await client.invalidateQueries({ queryKey: ['equipment-stock'] })
    } catch (e) { setError(rentalError(e)) } finally { lock.current = false; setBusy(false) }
  }
  return {
    data, busy, pending, success, storageError, error: error || storageError || (data.error ? rentalError(data.error) : ''),
    refresh: () => void reload().catch(e => setError(rentalError(e))),
    move: (stock: LocatedStock, input: MoveInput) => void run(() => locationStock.move(stock, input)),
    retry: () => void run(() => locationStock.retry(equipmentId)),
  }
}
