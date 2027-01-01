import { useState } from 'react'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { Package, Plus, Trash2, Pencil, Search } from 'lucide-react'
import { equipmentBundleApi } from '../../services/api'
import { Modal } from '../../components/Modal/Modal'
import { Input } from '../../components/Form/Input'
import { useNotificationStore } from '../../stores/notificationStore'
import { SkeletonTable } from '../../components/Skeleton/SkeletonLoader'
import type { EquipmentBundle as Bundle, EquipmentBundleItem as BundleItem } from '../../services/equipmentWire'
import { canAdministerStock, canManageStock } from '../../services/equipmentStock'
import { useAuthStore } from '../../stores/authStore'
import { AddBundleItem } from './AddBundleItem'
import './Bundles.scss'

interface BundleForm {
  name: string
  description: string
}

const emptyForm: BundleForm = {
  name: '',
  description: '',
}

function BundlesPage() {
  const queryClient = useQueryClient()
  const { addNotification } = useNotificationStore()
  const token = useAuthStore(state => state.token)
  const canEdit = canManageStock(token)
  const canDelete = canAdministerStock(token)

  const [searchQuery, setSearchQuery] = useState('')
  const [selectedBundle, setSelectedBundle] = useState<Bundle | null>(null)
  const [showBundleModal, setShowBundleModal] = useState(false)
  const [editingBundle, setEditingBundle] = useState<Bundle | null>(null)
  const [bundleForm, setBundleForm] = useState<BundleForm>(emptyForm)
  const [showAddItemModal, setShowAddItemModal] = useState(false)
  const [deleteTarget, setDeleteTarget] = useState<Bundle | null>(null)

  // Fetch bundles
  const { data: bundles = [], isLoading, error, refetch, isFetching } = useQuery({
    queryKey: ['equipment-bundles'],
    queryFn: () => equipmentBundleApi.list(),
    staleTime: 1000 * 60 * 5,
    retry: 1,
  })

  // Fetch selected bundle details
  const { data: bundleDetail, error: detailError, refetch: refetchDetail, isFetching: detailLoading } = useQuery({
    queryKey: ['equipment-bundle', selectedBundle?.id],
    queryFn: () => selectedBundle ? equipmentBundleApi.getById(selectedBundle.id) : null,
    enabled: !!selectedBundle,
    staleTime: 1000 * 60 * 2,
  })

  // Mutations
  const createMutation = useMutation({
    mutationFn: (data: { name: string; description?: string }) =>
      equipmentBundleApi.create(data),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['equipment-bundles'] })
      setShowBundleModal(false)
      setBundleForm(emptyForm)
      setEditingBundle(null)
      addNotification('Set wurde erfolgreich erstellt.', 'success', { title: 'Erfolg' })
    },
    onError: (err: unknown) => {
      addNotification(`Fehler: ${err instanceof Error ? err.message : 'Set konnte nicht erstellt werden.'}`, 'error', { title: 'Fehler' })
    },
  })

  const updateMutation = useMutation({
    mutationFn: ({ id, data }: { id: string; data: { name?: string; description?: string } }) =>
      equipmentBundleApi.update(id, data),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['equipment-bundles'] })
      queryClient.invalidateQueries({ queryKey: ['equipment-bundle'] })
      setShowBundleModal(false)
      setBundleForm(emptyForm)
      setEditingBundle(null)
      addNotification('Set wurde aktualisiert.', 'success', { title: 'Erfolg' })
    },
    onError: (err: unknown) => {
      addNotification(`Fehler: ${err instanceof Error ? err.message : 'Set konnte nicht aktualisiert werden.'}`, 'error', { title: 'Fehler' })
    },
  })

  const deleteMutation = useMutation({
    mutationFn: (id: string) => equipmentBundleApi.delete(id),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['equipment-bundles'] })
      setDeleteTarget(null)
      if (selectedBundle?.id === deleteTarget?.id) setSelectedBundle(null)
      addNotification('Set wurde gelöscht.', 'success', { title: 'Erfolg' })
    },
    onError: (err: unknown) => {
      addNotification(`Fehler: ${err instanceof Error ? err.message : 'Set konnte nicht gelöscht werden.'}`, 'error', { title: 'Fehler' })
    },
  })

  const removeItemMutation = useMutation({
    mutationFn: ({ bundleId, itemId }: { bundleId: string; itemId: string }) =>
      equipmentBundleApi.removeItem(bundleId, itemId),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['equipment-bundle', selectedBundle?.id] })
      queryClient.invalidateQueries({ queryKey: ['equipment-bundles'] })
      addNotification('Artikel aus Set entfernt.', 'success', { title: 'Erfolg' })
    },
    onError: (err: unknown) => {
      addNotification(`Fehler: ${err instanceof Error ? err.message : 'Artikel konnte nicht entfernt werden.'}`, 'error', { title: 'Fehler' })
    },
  })

  // Filter bundles by search
  const filteredBundles = searchQuery
    ? bundles.filter(b =>
        b.name.toLowerCase().includes(searchQuery.toLowerCase()) ||
        (b.description || '').toLowerCase().includes(searchQuery.toLowerCase())
      )
    : bundles

  const handleOpenCreate = () => {
    setEditingBundle(null)
    setBundleForm(emptyForm)
    setShowBundleModal(true)
  }

  const handleOpenEdit = (e: React.MouseEvent, bundle: Bundle) => {
    e.stopPropagation()
    setEditingBundle(bundle)
    setBundleForm({ name: bundle.name, description: bundle.description || '' })
    setShowBundleModal(true)
  }

  const handleSubmitBundle = () => {
    if (!bundleForm.name.trim()) {
      addNotification('Name ist ein Pflichtfeld.', 'error', { title: 'Fehler' })
      return
    }
    if (editingBundle) {
      updateMutation.mutate({ id: editingBundle.id, data: { name: bundleForm.name, description: bundleForm.description || undefined } })
    } else {
      createMutation.mutate({ name: bundleForm.name, description: bundleForm.description || undefined })
    }
  }

  const detail = bundleDetail || selectedBundle
  const detailItems: BundleItem[] = detail?.items || []

  if (isLoading) {
    return (
      <div className="bundles-page">
        <div className="page-header">
          <div>
            <h1 className="page-title">Sets</h1>
          </div>
        </div>
        <SkeletonTable rows={5} columns={4} />
      </div>
    )
  }

  if (error) {
    return (
      <div className="bundles-page">
        <div className="page-header">
          <div>
            <h1 className="page-title">Sets</h1>
            <p className="page-subtitle">Fehler beim Laden der Daten</p>
          </div>
        </div>
        <div className="empty-state" role="alert">
          <div className="empty-state__icon">&#x26A0;</div>
          <h3 className="empty-state__title">Daten konnten nicht geladen werden</h3>
          <p className="empty-state__description">{error instanceof Error ? error.message : 'Unbekannter Fehler'}</p>
          <button className="btn btn--secondary" onClick={() => refetch()} disabled={isFetching}>
            {isFetching ? 'Wird erneut geladen...' : 'Erneut versuchen'}
          </button>
        </div>
      </div>
    )
  }

  return (
    <div className="bundles-page">
      <div className="page-header">
        <div>
          <h1 className="page-title">Sets</h1>
          <p className="page-subtitle">
            {bundles.length} Bundle{bundles.length !== 1 ? 's' : ''} – vordefinierte Equipment-Sets für schnelle Angebotserstellung
          </p>
        </div>
        {canEdit && (
          <button className="btn btn--primary" onClick={handleOpenCreate}>
            <Plus size={16} />
            Neues Set
          </button>
        )}
      </div>

      {/* Master-Detail Layout */}
      <div className="bundles-layout">
        {/* Left: Bundle list */}
        <div className="bundles-list-panel">
          <div className="bundles-list-panel__search">
            <Search size={16} className="bundles-list-panel__search-icon" />
            <input
              type="text"
              className="filter-select"
              aria-label="Sets suchen" placeholder="Sets suchen…"
              value={searchQuery}
              onChange={(e) => setSearchQuery(e.target.value)}
              style={{ width: '100%', paddingLeft: 'var(--spacing-8)' }}
            />
          </div>

          {filteredBundles.length === 0 ? (
            <div className="bundles-list-panel__empty">
              {bundles.length === 0
                ? 'Noch keine Sets angelegt.'
                : 'Keine Sets gefunden.'}
            </div>
          ) : (
            <div className="bundles-list">
              {filteredBundles.map((bundle) => (
                <div
                  key={bundle.id}
                  className={`bundle-list-item ${selectedBundle?.id === bundle.id ? 'bundle-list-item--active' : ''}`}
                  onClick={() => setSelectedBundle(bundle)}
                >
                  <div className="bundle-list-item__icon">
                    <Package size={18} />
                  </div>
                  <div className="bundle-list-item__content">
                    <div className="bundle-list-item__name">{bundle.name}</div>
                    {bundle.description && (
                      <div className="bundle-list-item__desc">{bundle.description}</div>
                    )}
                  </div>
                  <div className="bundle-list-item__actions">
                    {canEdit && (
                      <button
                        className="bundle-list-item__action-btn"
                        title="Bearbeiten"
                        onClick={(e) => handleOpenEdit(e, bundle)}
                      >
                        <Pencil size={14} />
                      </button>
                    )}
                    {canDelete && (
                      <button
                        className="bundle-list-item__action-btn bundle-list-item__action-btn--danger"
                        title="Löschen"
                        onClick={(e) => { e.stopPropagation(); setDeleteTarget(bundle) }}
                      >
                        <Trash2 size={14} />
                      </button>
                    )}
                  </div>
                </div>
              ))}
            </div>
          )}
        </div>

        {/* Right: Bundle detail */}
        <div className="bundle-detail-panel">
          {!selectedBundle ? (
            <div className="bundle-detail-panel__empty">
              <Package size={48} />
              <p>Wählen Sie ein Set aus der Liste, um Details anzuzeigen.</p>
            </div>
          ) : detailError ? (
            <div className="bundle-detail-panel__empty" role="alert">
              <Package size={48} />
              <p>Die Angaben zum Set konnten nicht geladen werden.</p>
              <button className="btn btn--secondary btn--sm" onClick={() => refetchDetail()} disabled={detailLoading}>
                {detailLoading ? 'Wird erneut geladen...' : 'Erneut versuchen'}
              </button>
            </div>
          ) : (
            <>
              <div className="bundle-detail-panel__header">
                <div>
                  <h2 className="bundle-detail-panel__title">{detail?.name || selectedBundle.name}</h2>
                  {detail?.description && (
                    <p className="bundle-detail-panel__desc">{detail.description}</p>
                  )}
                </div>
                {canEdit && (
                  <button
                    className="btn btn--primary btn--sm"
                    onClick={() => setShowAddItemModal(true)}
                  >
                    <Plus size={14} />
                    Artikel hinzufügen
                  </button>
                )}
              </div>

              {!bundleDetail ? (
                <p role="status">Wird geladen…</p>
              ) : detailItems.length === 0 ? (
                <div className="bundle-detail-panel__no-items">
                  <p>Dieses Set enthält noch keine Artikel.</p>
                  {canEdit && (
                    <button
                      className="btn btn--secondary btn--sm"
                      onClick={() => setShowAddItemModal(true)}
                    >
                      Ersten Artikel hinzufügen
                    </button>
                  )}
                </div>
              ) : (
                <div className="bundle-items-table-wrapper">
                  <table className="bundle-items-table">
                    <thead>
                      <tr>
                        <th>Equipment-Typ</th>
                        <th>Menge</th>
                        <th style={{ width: 60 }}></th>
                      </tr>
                    </thead>
                    <tbody>
                      {detailItems.map((item) => (
                        <tr key={item.id}>
                          <td>
                            <span className="bundle-items-table__name">
                              {item.equipment_type_name || item.equipment_type_id}
                            </span>
                          </td>
                          <td>
                            <span className="bundle-items-table__qty">{item.quantity}x</span>
                          </td>
                          <td>
                            {canDelete && (
                              <button
                                className="bundle-list-item__action-btn bundle-list-item__action-btn--danger"
                                title="Entfernen"
                                onClick={() => removeItemMutation.mutate({ bundleId: selectedBundle.id, itemId: item.id })}
                                disabled={removeItemMutation.isPending}
                              >
                                <Trash2 size={14} />
                              </button>
                            )}
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </>
          )}
        </div>
      </div>

      {/* Create/Edit Bundle Modal */}
      <Modal
        isOpen={showBundleModal}
        onClose={() => { setShowBundleModal(false); setBundleForm(emptyForm); setEditingBundle(null) }}
        title={editingBundle ? 'Set bearbeiten' : 'Neues Set'}
        size="md"
        footer={
          <div style={{ display: 'flex', gap: 'var(--spacing-3)', justifyContent: 'flex-end' }}>
            <button
              className="btn btn--secondary"
              onClick={() => { setShowBundleModal(false); setBundleForm(emptyForm); setEditingBundle(null) }}
            >
              Abbrechen
            </button>
            <button
              className="btn btn--primary"
              onClick={handleSubmitBundle}
              disabled={createMutation.isPending || updateMutation.isPending}
            >
              {(createMutation.isPending || updateMutation.isPending) ? 'Speichern...' : editingBundle ? 'Aktualisieren' : 'Erstellen'}
            </button>
          </div>
        }
      >
        <div className="form-grid" style={{ gridTemplateColumns: '1fr' }}>
          <Input
            label="Name *"
            value={bundleForm.name}
            onChange={(e) => setBundleForm(prev => ({ ...prev, name: e.target.value }))}
            placeholder="z.B. PA-System Komplett"
          />
          <div className="form-group">
            <label className="form-label">Beschreibung</label>
            <textarea
              className="form-input"
              value={bundleForm.description}
              onChange={(e) => setBundleForm(prev => ({ ...prev, description: e.target.value }))}
              placeholder="Optionale Beschreibung des Sets..."
              rows={3}
              style={{ resize: 'vertical' }}
            />
          </div>
        </div>
      </Modal>

      {showAddItemModal && selectedBundle && <AddBundleItem bundleId={selectedBundle.id} onClose={() => setShowAddItemModal(false)} />}

      {/* Delete Confirmation Modal */}
      <Modal
        isOpen={!!deleteTarget}
        onClose={() => setDeleteTarget(null)}
        title="Set löschen"
        size="sm"
        footer={
          <div style={{ display: 'flex', gap: 'var(--spacing-3)' }}>
            <button className="btn btn--secondary" onClick={() => setDeleteTarget(null)}>
              Abbrechen
            </button>
            <button
              className="btn btn--danger"
              onClick={() => { if (deleteTarget) deleteMutation.mutate(deleteTarget.id) }}
              disabled={deleteMutation.isPending}
            >
              {deleteMutation.isPending ? 'Wird gelöscht...' : 'Löschen'}
            </button>
          </div>
        }
      >
        <p style={{ margin: 0, color: 'var(--color-text-primary)' }}>
          Möchten Sie das Set <strong>{deleteTarget?.name}</strong> wirklich löschen?
          Diese Aktion kann nicht rückgängig gemacht werden.
        </p>
      </Modal>
    </div>
  )
}

export default BundlesPage
