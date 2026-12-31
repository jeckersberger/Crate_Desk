import { useState } from 'react'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { useNavigate, useSearchParams, Link } from 'react-router-dom'
import { Package, ArrowLeft, Plus } from 'lucide-react'
import { equipmentApi, equipmentTypeApi, categoryApi } from '../../services/api'
import { equipmentMasterdata } from '../../services/equipmentMasterdata'
import { rentalError } from '../../services/projectRental'
import { MasterdataPendingNotice } from './MasterdataPendingNotice'
import { useAuthStore } from '../../stores/authStore'
import { DataTable } from '../../components/DataTable/DataTable'
import { Modal } from '../../components/Modal/Modal'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import EmptyState from '../../components/EmptyState/EmptyState'
import ErrorState from '../../components/ErrorState/ErrorState'
import { SkeletonTable } from '../../components/Skeleton/SkeletonLoader'
import { useNotificationStore } from '../../stores/notificationStore'
import { Equipment, Category } from '../../types/equipment'
import { exportEquipment } from './equipmentCsv'
import { equipmentListColumns } from './equipmentListColumns'
import './Equipment.scss'
import './EquipmentTypes.scss'

const STATUS_OPTIONS: Array<{ value: string; label: string }> = [
  { value: '', label: 'Alle Status' },
  { value: 'available', label: 'Verfügbar' },
  { value: 'reserved', label: 'Reserviert' },
  { value: 'checked_out', label: 'Vermietet' },
  { value: 'in_maintenance', label: 'In Wartung' },
  { value: 'damaged', label: 'Beschädigt' },
  { value: 'retired', label: 'Ausgemustert' },
]

function EquipmentListSession({ sessionId }: { sessionId: string }) {
  const navigate = useNavigate()
  const [searchParams] = useSearchParams()
  const queryClient = useQueryClient()
  const { addNotification } = useNotificationStore()
  const [page, setPage] = useState(1)
  const [searchQuery, setSearchQuery] = useState('')
  const [selectedCategory, setSelectedCategory] = useState('')
  const [selectedStatus, setSelectedStatus] = useState('')
  const [heldOnly, setHeldOnly] = useState(false)
  const [createMessage, setCreateMessage] = useState('')
  const [needsTypeRefresh, setNeedsTypeRefresh] = useState('')
  const [deleteTarget, setDeleteTarget] = useState<Equipment | null>(null)
  const [createItemsCount, setCreateItemsCount] = useState(1)
  const [showCreateItems, setShowCreateItems] = useState(false)
  const limit = 20

  // Type filter from URL params
  const typeId = searchParams.get('type_id') || ''
  const typeName = searchParams.get('type_name') || ''

  const { mutate: createItemsFromType, isPending: isCreatingItems } = useMutation({
    mutationFn: async () => {
      const type = await equipmentTypeApi.getById(typeId)
      const receipt = await equipmentMasterdata.addTypeItems(type.id, type.updated_at, { count: createItemsCount, name_prefix: type.name })
      setCreateMessage(`${receipt.items.length} Geräte gespeichert: ${receipt.items.map(item => item.barcode).join(', ')}`)
      setShowCreateItems(false)
      setNeedsTypeRefresh(typeId)
      await equipmentTypeApi.getById(typeId)
      setNeedsTypeRefresh('')
      return receipt
    },
    onSuccess: receipt => {
      setCreateMessage(`${receipt.items.length} Geräte angelegt: ${receipt.items.map(item => item.barcode).join(', ')}`)
      setShowCreateItems(false)
      setCreateItemsCount(1)
      queryClient.invalidateQueries({ queryKey: ['equipment-list'] })
      queryClient.invalidateQueries({ queryKey: ['equipment-types'] })
    },
    onError: error => setCreateMessage(rentalError(error)),
  })

  const { data: categoriesRaw } = useQuery({
    queryKey: ['categories', sessionId],
    queryFn: () => categoryApi.list(),
    staleTime: 1000 * 60 * 10,
  })

  const categories: Category[] = categoriesRaw || []

  const categoryOptions = categories.map((cat: Category) => ({
    value: cat.id,
    label: cat.name,
  }))

  const filter = { search: searchQuery.trim() || undefined, category_id: selectedCategory || undefined, status: selectedStatus || undefined, type_id: typeId || undefined, held: heldOnly || undefined }
  const exportEquipmentCSV = async () => {
    try {
      addNotification(`${await exportEquipment(filter)} Einträge exportiert`, 'success', { title: 'Export erfolgreich', duration: 3000 })
    } catch (failure) {
      addNotification(rentalError(failure), 'error', { title: 'Export fehlgeschlagen', duration: 5000 })
    }
  }

  const { mutate: deleteEquipment, isPending: isDeleting } = useMutation({
    mutationFn: async (id: string) => {
      return equipmentApi.delete(id)
    },
    onSuccess: () => {
      setDeleteTarget(null)
      addNotification('Gerät gelöscht', 'success', {
        title: 'Erfolg',
        duration: 3000,
      })
      queryClient.invalidateQueries({ queryKey: ['equipment-list'] })
    },
    onError: failure => {
      addNotification(rentalError(failure), 'error', {
        title: 'Löschen fehlgeschlagen',
        duration: 5000,
      })
    },
  })

  const offset = (page - 1) * limit
  const { data: equipmentData, isLoading, error, refetch } = useQuery({
    queryKey: ['equipment-list', sessionId, page, searchQuery, selectedCategory, selectedStatus, typeId, heldOnly],
    queryFn: () => equipmentApi.list({ ...filter, limit, offset }),
    staleTime: 1000 * 60 * 5,
  })

  const items: Equipment[] = equipmentData?.data || []
  const total: number = equipmentData?.total || 0

  const filtered = !!searchQuery.trim() || !!selectedCategory || !!selectedStatus || heldOnly
  const columns = equipmentListColumns(categories, setDeleteTarget)

  return (
    <div className="equipment-list-page">
      {/* Breadcrumb when filtered by type */}
      {typeId && (
        <div className="et-breadcrumb" style={{ marginBottom: 'var(--spacing-2)' }}>
          <Link to="/equipment/types" className="et-breadcrumb__link" style={{ display: 'inline-flex', alignItems: 'center', gap: '4px' }}>
            <ArrowLeft size={14} />
            Typen
          </Link>
          <span className="et-breadcrumb__separator">/</span>
          <span className="et-breadcrumb__current">{typeName || 'Typ'}</span>
          <span className="et-breadcrumb__separator">/</span>
          <span className="et-breadcrumb__current">Geräte</span>
        </div>
      )}

      <div className="page-header">
        <div>
          <h1 className="page-title">
            {typeId ? typeName || 'Geräte dieses Typs' : 'Geräte'}
          </h1>
          <p className="page-subtitle">
            {typeId
              ? 'Alle Geräte dieses Typs'
              : 'Ihr Bestand auf einen Blick'}
          </p>
        </div>
        <div style={{ display: 'flex', gap: 'var(--spacing-3)', flexWrap: 'wrap' }}>
          {typeId && (
            <button
              className="btn btn--secondary"
              onClick={() => navigate('/equipment/types')}
            >
              <ArrowLeft size={14} />
              Zurück
            </button>
          )}
          {typeId && (
            <button
              className="btn btn--primary"
              onClick={() => setShowCreateItems(true)}
              disabled={!!equipmentMasterdata.pending() || !!needsTypeRefresh}
            >
              <Plus size={14} />
              Geräte anlegen
            </button>
          )}
          {!typeId && (
            <>
              <button
                className="btn btn--secondary"
                onClick={() => void exportEquipmentCSV()}
                disabled={items.length === 0}
              >
                Exportieren
              </button>
              <button
                className="btn btn--secondary"
                onClick={() => navigate('/equipment/import')}
              >
                CSV importieren
              </button>
              <button
                className="btn btn--primary"
                onClick={() => navigate('/equipment/new')}
              >
                <Plus size={14} />
                Gerät anlegen
              </button>
            </>
          )}
        </div>
      </div>

      <MasterdataPendingNotice onResolved={async () => {
        await queryClient.invalidateQueries({ queryKey: ['equipment-list'] })
        await queryClient.invalidateQueries({ queryKey: ['equipment-types'] })
        setCreateMessage('Der gespeicherte Vorgang wurde bestätigt. Die Liste wurde aktualisiert.')
      }} />
      {createMessage && <p role="status">{createMessage} <Link to="/equipment/labels">Etiketten drucken</Link></p>}
      {needsTypeRefresh && <button type="button" className="btn btn--secondary" onClick={() => void equipmentTypeApi.getById(needsTypeRefresh).then(() => { setNeedsTypeRefresh(''); queryClient.invalidateQueries({ queryKey: ['equipment-list'] }) }).catch(error => setCreateMessage(rentalError(error)))}>Aktuellen Typ laden</button>}

      <div className="filters-section">
        <Input
          type="text"
          aria-label="Geräte suchen"
          placeholder="Name, Artikelnummer, Barcode oder Seriennummer"
          value={searchQuery}
          onChange={(e) => {
            setSearchQuery(e.target.value)
            setPage(1)
          }}
        />

        <Select
          aria-label="Kategorie"
          options={categoryOptions}
          value={selectedCategory}
          onChange={(e) => {
            setSelectedCategory(e.target.value)
            setPage(1)
          }}
          placeholder="Alle Kategorien"
        />

        <Select
          aria-label="Status"
          options={STATUS_OPTIONS}
          value={selectedStatus}
          onChange={(e) => {
            setSelectedStatus(e.target.value)
            setPage(1)
          }}
        />
        <label className="check-line">
          <input type="checkbox" checked={heldOnly} onChange={event => { setHeldOnly(event.target.checked); setPage(1) }} />
          Nur mit Verleihsperre
        </label>
      </div>

      {error ? (
        <ErrorState
          variant="generic"
          title="Geräte konnten nicht geladen werden"
          description="Die Daten konnten nicht geladen werden. Bitte versuchen Sie es erneut."
          onRetry={() => void refetch()}
          compact
        />
      ) : isLoading ? (
        <SkeletonTable rows={6} columns={6} />
      ) : items.length === 0 ? (
        filtered ? <EmptyState icon={Package} title="Keine Treffer" description="Zu Suche und Filtern wurde kein Gerät gefunden." /> : <EmptyState
          icon={Package}
          title="Noch keine Geräte"
          description="Legen Sie Ihr erstes Gerät an, um loszulegen."
          action={{ label: 'Gerät anlegen', href: '/equipment/new' }}
        />
      ) : (
        <DataTable<Equipment>
          columns={columns}
          data={items}
          rowKey="id"
          loading={false}
          onRowClick={(equipment) => navigate(`/equipment/${equipment.id}`)}
          pagination={{
            page,
            total,
            limit,
            onPageChange: setPage,
          }}
        />
      )}

      {/* Delete Confirmation Modal */}
      <Modal
        isOpen={!!deleteTarget}
        onClose={() => setDeleteTarget(null)}
        title="Gerät löschen"
        size="sm"
        footer={
          <div style={{ display: 'flex', gap: 'var(--spacing-3)' }}>
            <button
              className="btn btn--secondary"
              onClick={() => setDeleteTarget(null)}
            >
              Abbrechen
            </button>
            <button
              className="btn btn--danger"
              onClick={() => {
                if (deleteTarget) {
                  deleteEquipment(deleteTarget.id)
                }
              }}
              disabled={isDeleting}
            >
              {isDeleting ? 'Wird gelöscht...' : 'Löschen'}
            </button>
          </div>
        }
      >
        <p style={{ margin: 0, color: 'var(--color-text-primary)' }}>
          Möchten Sie <strong>{deleteTarget?.name}</strong> wirklich löschen? Diese Aktion kann nicht rückgängig gemacht werden.
        </p>
      </Modal>

      {/* Create Items from Type Modal */}
      <Modal
        isOpen={showCreateItems}
        onClose={() => setShowCreateItems(false)}
        title="Geräte anlegen"
        size="sm"
        footer={
          <div style={{ display: 'flex', gap: 'var(--spacing-3)' }}>
            <button
              className="btn btn--secondary"
              onClick={() => setShowCreateItems(false)}
            >
              Abbrechen
            </button>
            <button
              className="btn btn--primary"
              onClick={() => createItemsFromType()}
              disabled={isCreatingItems || !Number.isSafeInteger(createItemsCount) || createItemsCount < 1 || createItemsCount > 500 || !!equipmentMasterdata.pending() || !!needsTypeRefresh}
            >
              {isCreatingItems ? 'Wird angelegt…' : `${createItemsCount} ${createItemsCount === 1 ? 'Gerät' : 'Geräte'} anlegen`}
            </button>
          </div>
        }
      >
        <div style={{ display: 'flex', flexDirection: 'column', gap: 'var(--spacing-4)' }}>
          <p style={{ margin: 0, color: 'var(--color-text-primary)' }}>
            Wie viele Geräte vom Typ <strong>{typeName}</strong> sollen angelegt werden?
          </p>
          <Input
            label="Anzahl"
            type="number"
            min="1"
            max="500"
            value={String(createItemsCount)}
            onChange={(e) => setCreateItemsCount(Number(e.target.value))}
          />
        </div>
      </Modal>
    </div>
  )
}

function EquipmentListPage() {
  const sessionId = useAuthStore(state => state.sessionId)
  return <EquipmentListSession key={sessionId} sessionId={sessionId} />
}

export default EquipmentListPage
