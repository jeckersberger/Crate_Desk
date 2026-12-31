import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Package } from 'lucide-react'
import { equipmentBundleApi } from '../../services/api'
import { Modal } from '../../components/Modal/Modal'
import { Input } from '../../components/Form/Input'
import { useNotificationStore } from '../../stores/notificationStore'
import { rentalError } from '../../services/projectRental'
import { loadEquipmentTypes } from './loadEquipmentTypes'

const shown = 20

/** Fügt einem Bundle einen Equipment-Typ hinzu. */
export function AddBundleItem({ bundleId, onClose }: { bundleId: string; onClose: () => void }) {
  const client = useQueryClient()
  const { addNotification } = useNotificationStore()
  const [search, setSearch] = useState('')
  const [quantity, setQuantity] = useState('1')
  const [typeId, setTypeId] = useState('')
  const types = useQuery({ queryKey: ['equipment-types-for-bundle'], queryFn: loadEquipmentTypes, staleTime: 1000 * 60 * 10 })
  const add = useMutation({
    mutationFn: () => equipmentBundleApi.addItem(bundleId, { equipment_type_id: typeId, quantity: Number(quantity) }),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: ['equipment-bundle', bundleId] })
      addNotification('Artikel zum Set hinzugefügt.', 'success', { title: 'Erfolg' })
      onClose()
    },
    onError: (error: unknown) => { addNotification(`Fehler: ${rentalError(error)}`, 'error', { title: 'Fehler' }) },
  })
  const term = search.trim().toLowerCase()
  const matches = (types.data ?? []).filter(type => [type.name, type.manufacturer, type.model].some(text => text?.toLowerCase().includes(term)))
  const valid = !!typeId && /^\d{1,6}$/.test(quantity) && Number(quantity) > 0
  const hint = { color: 'var(--color-text-secondary)', fontSize: 'var(--font-size-sm)', padding: 'var(--spacing-3)', margin: 0 }

  return (
    <Modal isOpen onClose={onClose} title="Artikel zum Set hinzufügen" size="md" footer={
      <div style={{ display: 'flex', gap: 'var(--spacing-3)', justifyContent: 'flex-end' }}>
        <button className="btn btn--secondary" onClick={onClose}>Abbrechen</button>
        <button className="btn btn--primary" onClick={() => add.mutate()} disabled={!valid || add.isPending}>{add.isPending ? 'Wird hinzugefügt…' : 'Hinzufügen'}</button>
      </div>
    }>
      <div style={{ display: 'flex', flexDirection: 'column', gap: 'var(--spacing-4)' }}>
        <Input id="bundle-type-search" label="Equipment-Typ suchen" value={search} onChange={event => setSearch(event.target.value)} placeholder="Nach Name, Hersteller oder Modell suchen..." />
        <div className="add-item-type-list">
          {types.error ? <div role="alert">
            <p style={{ color: 'var(--color-danger-text)', fontSize: 'var(--font-size-sm)' }}>Equipment-Typen konnten nicht geladen werden.</p>
            <button className="btn btn--secondary btn--sm" onClick={() => void types.refetch()}>Erneut versuchen</button>
          </div> : types.isLoading ? <p style={hint}>Equipment-Typen werden geladen…</p> : matches.slice(0, shown).map(type => (
            <div key={type.id} role="button" tabIndex={0} aria-pressed={typeId === type.id} className={`add-item-type-option ${typeId === type.id ? 'add-item-type-option--selected' : ''}`}
              onClick={() => setTypeId(type.id)} onKeyDown={event => { if (event.key === 'Enter' || event.key === ' ') { event.preventDefault(); setTypeId(type.id) } }}>
              <Package size={16} />
              <span className="add-item-type-option__name">{type.name}</span>
              {type.manufacturer && <span className="add-item-type-option__mfg">{type.manufacturer}</span>}
            </div>
          ))}
          {matches.length > shown && <p style={hint}>{shown} von {matches.length} Treffern. Suche verfeinern, um weitere zu sehen.</p>}
          {types.data && matches.length === 0 && <p style={hint}>Keine Equipment-Typen gefunden.</p>}
        </div>
        <Input id="bundle-type-quantity" label="Menge" type="number" value={quantity} onChange={event => setQuantity(event.target.value)} min="1" max="999999" />
      </div>
    </Modal>
  )
}
