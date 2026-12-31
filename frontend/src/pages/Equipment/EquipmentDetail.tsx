import { EquipmentPriceCalculator } from './EquipmentPriceCalculator'
import { EquipmentPriceRule } from './EquipmentPriceRule'
import { EquipmentQrCode } from './EquipmentQrCode'
import { AvailabilityCalendar } from './EquipmentAvailabilityCalendar'
import { AccessoryPanel } from './AccessoryPanel'
import { AttachmentsCard } from '../../components/Attachments/AttachmentsCard'
import { EquipmentThumb } from '../../components/Photos/EquipmentThumb'
import { PhotoGallery } from '../../components/Photos/PhotoGallery'
import { ReturnPhotoGallery } from './ReturnPhotoGallery'
import { useState, useRef, useCallback } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { equipmentApi, categoryApi } from '../../services/api'
import { maintenanceApi } from '../../services/maintenance'
import { ECheckTable } from '../Maintenance/ECheckTable'
import '../../styles/modulePage.scss'
import { toast } from '../../utils/toasts'
import { EQUIPMENT_FILE_ACCEPT } from '../../services/document'
import { formatEuro } from '../../services/finance'
import { StatusBadge } from '../../components/StatusBadge/StatusBadge'
import { Category } from '../../types/equipment'
import { extraFields } from './extraFields'
import { CleaningCard } from './CleaningCard'
import { ReadingsCard } from './ReadingsCard'
import { translated } from '../../i18n/runtime'
import { useIndustry } from '../../services/industry'
import { displayCalendarDate, validCalendarDate } from '../../services/projectReads'
import './Equipment.scss'
import './EquipmentDetail.scss'
import { EquipmentHoldPanel } from './EquipmentHoldPanel'
import { EquipmentStockPanel } from './EquipmentStockPanel'
import { kindLabels } from '../../services/stockList'
import { LocationStockPanel } from '../Warehouse/LocationStockPanel'
import { LoanedDeviceCard } from './LoanedDeviceCard'
import { EquipmentRfidPanel } from './EquipmentRfidPanel'
const CONDITION_LABELS: Record<string, string> = {
  operational: 'Betriebsbereit',
  damaged: 'Beschädigt',
  decommissioned: 'Ausgemustert',
  new: 'Neu',
  excellent: 'Sehr gut',
  good: 'Gut',
  fair: 'Befriedigend',
  poor: 'Mangelhaft',
  defective: 'Defekt',
}

function EquipmentDetailPage() {
  const navigate = useNavigate()
  const { id } = useParams<{ id: string }>()
  const queryClient = useQueryClient()
  const ownFields = useIndustry().fields
  const [isDeleting, setIsDeleting] = useState(false)
  const deleteTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null)

  const {
    data: equipment,
    isLoading,
    error,
  } = useQuery({
    queryKey: ['equipment', id],
    queryFn: () => equipmentApi.getById(id!),
    enabled: !!id,
  })

  const { data: categories } = useQuery({
    queryKey: ['categories'],
    queryFn: () => categoryApi.list() as Promise<Category[]>,
    staleTime: 1000 * 60 * 10,
  })

  // Neueste Prüfung zuerst.
  const { data: electricalTests = [], error: electricalTestsError } = useQuery({
    queryKey: ['maintenance', 'equipment-tests', id],
    queryFn: () => maintenanceApi.listEquipmentTests(id!),
    enabled: !!id,
  })

  const { mutate: performDelete } = useMutation({
    mutationFn: async () => {
      return equipmentApi.delete(id!)
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['equipment-list'] })
      navigate('/equipment')
    },
    onError: () => {
      setIsDeleting(false)
      toast.error('Löschen fehlgeschlagen', 'Equipment konnte nicht gelöscht werden. Bitte erneut versuchen.')
    },
  })

  const handleDeleteWithUndo = useCallback(() => {
    setIsDeleting(true)

    toast.undo(
      `${equipment?.name || 'Equipment'} wird gelöscht...`,
      () => {
        if (deleteTimerRef.current) {
          clearTimeout(deleteTimerRef.current)
          deleteTimerRef.current = null
        }
        setIsDeleting(false)
        toast.info('Löschen abgebrochen', 'Equipment wurde wiederhergestellt.')
      },
      5000,
    )

    deleteTimerRef.current = setTimeout(() => {
      deleteTimerRef.current = null
      performDelete()
    }, 5000)
  }, [equipment?.name, performDelete])

  const getCategoryName = (categoryId: string) => {
    const cat = categories?.find((c: Category) => c.id === categoryId)
    return cat?.name || '—'
  }

  if (isLoading) {
    return (
      <div className="equipment-detail-page">
        <div className="detail-grid">
          <div className="detail-card">
            <div className="detail-card__content">
              {[1, 2, 3, 4, 5].map((i) => (
                <div key={i} className="detail-card__row">
                  <span className="detail-card__row-label" style={{ background: 'var(--color-bg-tertiary)', borderRadius: 'var(--radius-sm)', height: '1rem', width: '80px' }}>&nbsp;</span>
                  <span className="detail-card__row-value" style={{ background: 'var(--color-bg-tertiary)', borderRadius: 'var(--radius-sm)', height: '1rem', width: '150px' }}>&nbsp;</span>
                </div>
              ))}
            </div>
          </div>
        </div>
      </div>
    )
  }

  if (error) {
    return (
      <div className="equipment-detail-page">
        <div className="error-message" role="alert">
          Gerät konnte nicht geladen werden. Bitte versuchen Sie es später erneut.
        </div>
        <button className="btn btn--secondary" onClick={() => navigate('/equipment')}>
          Zurück zur Liste
        </button>
      </div>
    )
  }

  if (!equipment) {
    return (
      <div className="equipment-detail-page">
        <div className="error-message" role="alert">
          Gerät nicht gefunden
        </div>
        <button className="btn btn--secondary" onClick={() => navigate('/equipment')}>
          Zurück zur Liste
        </button>
      </div>
    )
  }
  // DGUV V3 inspection date logic
  const nextInspectionDate = electricalTests[0]?.next_check_date ?? null

  const inspectionStatus: 'ok' | 'warning' | 'overdue' | null = (() => {
    if (!nextInspectionDate) return null
    const now = new Date()
    const due = new Date(nextInspectionDate)
    if (isNaN(due.getTime())) return null
    const diffMs = due.getTime() - now.getTime()
    const diffDays = Math.ceil(diffMs / (1000 * 60 * 60 * 24))
    if (diffDays < 0) return 'overdue'
    if (diffDays <= 30) return 'warning'
    return 'ok'
  })()

  const inspectionColor = inspectionStatus === 'overdue'
    ? 'var(--color-danger)'
    : inspectionStatus === 'warning'
      ? 'var(--color-warning)'
      : 'var(--color-success)'

  const inspectionBg = inspectionStatus === 'overdue'
    ? 'rgba(255, 59, 92, 0.12)'
    : inspectionStatus === 'warning'
      ? 'rgba(245, 166, 35, 0.12)'
      : 'rgba(0, 200, 83, 0.12)'

  return (
    <div className="equipment-detail-page">
      {/* DGUV overdue warning banner */}
      {inspectionStatus === 'overdue' && (
        <div style={{
          display: 'flex',
          alignItems: 'center',
          gap: 'var(--spacing-3)',
          padding: 'var(--spacing-4) var(--spacing-5)',
          background: 'rgba(255, 59, 92, 0.12)',
          border: '1px solid rgba(255, 59, 92, 0.35)',
          borderRadius: 'var(--radius-lg)',
          color: 'var(--color-danger-light, #FF6B81)',
          fontWeight: 600,
          fontSize: 'var(--font-size-sm)',
        }}>
          <span style={{ fontSize: 'var(--font-size-xl)' }}>{'\u26A0\uFE0F'}</span>
          <span>
            DGUV-Prüfung überfällig! Gerät sollte nicht eingesetzt werden.
            <span style={{ fontWeight: 400, marginLeft: 'var(--spacing-2)', color: 'var(--color-text-secondary)' }}>
              Fällig seit {new Date(nextInspectionDate!).toLocaleDateString('de-DE')}
            </span>
          </span>
        </div>
      )}

      <div className="page-header">
        <div className="equipment-name">
          <EquipmentThumb equipmentId={equipment.id} typeId={equipment.equipment_type_id} size="md" />
          <div>
            <h1 className="page-title">{equipment.name}</h1>
            {equipment.sku && <p className="page-subtitle">Artikelnummer: {equipment.sku}</p>}
          </div>
        </div>
        {!equipment.loan && <div style={{ display: 'flex', gap: 'var(--spacing-3)', flexWrap: 'wrap' }}>
          <EquipmentQrCode id={equipment.id} name={equipment.name} barcode={equipment.barcode} />
          <button
            className="btn btn--secondary"
            onClick={() => navigate(`/equipment/${id}/edit`)}
          >
            Bearbeiten
          </button>
          <button
            className="btn btn--danger"
            onClick={handleDeleteWithUndo}
            disabled={isDeleting}
          >
            {isDeleting ? 'Wird gelöscht...' : 'Löschen'}
          </button>
        </div>}
      </div>

      <div className="detail-grid">
        <div className="detail-stack">
        {equipment.loan && <LoanedDeviceCard loan={equipment.loan} />}
        <div className="detail-card">
          <h2 className="detail-card__title">Stammdaten</h2>

          {/* Equipment Image */}
          {equipment.image_url && (
            <div style={{ marginBottom: 'var(--spacing-4)' }}>
              <img
                src={equipment.image_url}
                alt={equipment.name}
                style={{
                  width: '100%',
                  maxHeight: '300px',
                  objectFit: 'cover',
                  borderRadius: 'var(--radius-lg)',
                  border: '1px solid var(--color-border)',
                }}
              />
            </div>
          )}

          <div className="detail-card__content">
            <div className="detail-card__row">
              <span className="detail-card__row-label">Status</span>
              <span className="detail-card__row-value">
                <StatusBadge status={equipment.status} />
              </span>
            </div>
            <div className="detail-card__row">
              <span className="detail-card__row-label">Zustand</span>
              <span className="detail-card__row-value">
                {CONDITION_LABELS[equipment.condition] || equipment.condition || '—'}
              </span>
            </div>

            {nextInspectionDate && (
              <div className="detail-card__row">
                <span className="detail-card__row-label">Nächste Prüfung</span>
                <span className="detail-card__row-value">
                  <span style={{
                    display: 'inline-flex',
                    alignItems: 'center',
                    gap: 'var(--spacing-2)',
                    padding: '2px 10px',
                    borderRadius: '9999px',
                    fontSize: 'var(--font-size-xs)',
                    fontWeight: 600,
                    color: inspectionColor,
                    background: inspectionBg,
                  }}>
                    <span style={{
                      width: '8px',
                      height: '8px',
                      borderRadius: '50%',
                      background: inspectionColor,
                      boxShadow: `0 0 6px ${inspectionColor}`,
                      flexShrink: 0,
                    }} />
                    {new Date(nextInspectionDate).toLocaleDateString('de-DE')}
                    {inspectionStatus === 'overdue' && ' (überfällig)'}
                    {inspectionStatus === 'warning' && ' (bald fällig)'}
                  </span>
                </span>
              </div>
            )}

            <div className="detail-card__row">
              <span className="detail-card__row-label">Kategorie</span>
              <span className="detail-card__row-value">{getCategoryName(equipment.category_id)}</span>
            </div>
            <div className="detail-card__row">
              <span className="detail-card__row-label">Barcode</span>
              <span className="detail-card__row-value">
                {equipment.barcode || '—'}
              </span>
            </div>
            <div className="detail-card__row">
              <span className="detail-card__row-label">Seriennummer</span>
              <span className="detail-card__row-value">
                {equipment.serial_number || '—'}
              </span>
            </div>
            <div className="detail-card__row">
              <span className="detail-card__row-label">Art</span>
              <span className="detail-card__row-value">{kindLabels[equipment.kind ?? 'device']} ({equipment.unit || 'Stück'})</span>
            </div>
            <div className="detail-card__row">
              <span className="detail-card__row-label">Mindestbestand</span>
              <span className="detail-card__row-value">{equipment.minimum_stock || '—'}</span>
            </div>
            <div className="detail-card__row">
              <span className="detail-card__row-label">Beschreibung</span>
              <span className="detail-card__row-value">
                {equipment.description || '—'}
              </span>
            </div>

            {equipment.dimensions && (equipment.dimensions.length || equipment.dimensions.width || equipment.dimensions.height) && (
              <div className="detail-card__row">
                <span className="detail-card__row-label">Abmessungen</span>
                <span className="detail-card__row-value">
                  {[equipment.dimensions.length, equipment.dimensions.width, equipment.dimensions.height]
                    .filter(Boolean)
                    .join(' x ')}{' '}
                  {equipment.dimensions.unit || 'cm'}
                </span>
              </div>
            )}

            {extraFields(equipment.custom_fields).map(({ key, value }) => {
              const own = ownFields.find(field => field.name === key)
              return (
                <div key={key} className="detail-card__row">
                  <span className="detail-card__row-label">{own ? translated(key) : key}</span>
                  <span className="detail-card__row-value">{own?.kind === 'date' && validCalendarDate(value) ? displayCalendarDate(value) : value}</span>
                </div>
              )
            })}

            {equipment.purchase_price != null && equipment.purchase_price > 0 && (
              <div className="detail-card__row">
                <span className="detail-card__row-label">Einkaufspreis</span>
                <span className="detail-card__row-value">
                  {formatEuro(equipment.purchase_price)}
                </span>
              </div>
            )}
          </div>
        </div>
        {!equipment.loan && <>
        <CleaningCard equipmentId={equipment.id} />
        <ReadingsCard key={`readings-${equipment.id}`} equipmentId={equipment.id} />
        <PhotoGallery key={`photos-${equipment.id}`} owner="equipment" id={equipment.id} name={equipment.name} />
        <AttachmentsCard referenceType="equipment" referenceId={equipment.id} title="Anleitungen und Prüfprotokolle" labels={['Anleitung', 'Prüfprotokoll', 'Datenblatt']} accept={EQUIPMENT_FILE_ACCEPT} types="PDF und Bilder" />
        <AccessoryPanel key={`accessories-${equipment.id}`} equipmentId={equipment.id} />
        </>}
        </div>
        <div>
          {!equipment.loan && <><div className="detail-card">
            <h2 className="detail-card__title">Preisgestaltung</h2>
            <div className="detail-card__content">
              <div className="status-box">
                <p className="status-box__label">Tagespreis</p>
                <p className="status-box__value">
                  {equipment.rental_price_day ? formatEuro(equipment.rental_price_day) : '—'}
                </p>
              </div>
              <div className="status-box">
                <p className="status-box__label">Wochenpreis</p>
                <p className="status-box__value">
                  {equipment.rental_price_week ? formatEuro(equipment.rental_price_week) : '—'}
                </p>
              </div>
            </div>
          </div>
          <EquipmentPriceRule key={`rule-${equipment.id}`} id={equipment.id} name={equipment.name} dayPrice={equipment.rental_price_day} weekPrice={equipment.rental_price_week} />
          <EquipmentPriceCalculator key={equipment.id} equipmentId={equipment.id} /></>}
          <div className="detail-card" style={{ marginTop: 'var(--spacing-4)' }}>
            <h2 className="detail-card__title">Sonstiges</h2>
            <div className="detail-card__content">
              {equipment.weight != null && equipment.weight > 0 && (
                <div className="detail-card__row">
                  <span className="detail-card__row-label">Gewicht</span>
                  <span className="detail-card__row-value">
                    {equipment.weight} kg
                  </span>
                </div>
              )}

              {equipment.tags && equipment.tags.length > 0 && (
                <div className="detail-card__row">
                  <span className="detail-card__row-label">Schlagwörter</span>
                  <span className="detail-card__row-value" style={{ display: 'flex', gap: 'var(--spacing-2)', flexWrap: 'wrap' }}>
                    {equipment.tags.map((tag: string) => (
                      <span
                        key={tag}
                        style={{
                          padding: '0.15rem 0.5rem',
                          backgroundColor: 'rgba(0, 212, 255, 0.1)',
                          border: '1px solid rgba(0, 212, 255, 0.2)',
                          borderRadius: 'var(--radius-full)',
                          fontSize: 'var(--font-size-xs)',
                          color: 'var(--color-primary-text)',
                        }}
                      >
                        {tag}
                      </span>
                    ))}
                  </span>
                </div>
              )}

              <div className="detail-card__row">
                <span className="detail-card__row-label">Erstellt am</span>
                <span className="detail-card__row-value">
                  {new Date(equipment.created_at).toLocaleDateString('de-DE')}
                </span>
              </div>
              <div className="detail-card__row">
                <span className="detail-card__row-label">Aktualisiert am</span>
                <span className="detail-card__row-value">
                  {new Date(equipment.updated_at).toLocaleDateString('de-DE')}
                </span>
              </div>
            </div>
          </div>

        </div>
      </div>

      {id && <>{!equipment.loan && <><p><Link to={`/warehouse/bookings?equipment=${id}`}>Wareneingang oder Schadenssperre buchen</Link></p><EquipmentStockPanel equipmentId={id} /></>}<EquipmentHoldPanel key={id} equipmentId={id} /><LocationStockPanel equipmentId={id} /></>}
      {id && !equipment.loan && <EquipmentRfidPanel equipmentId={id} equipmentName={equipment.name} />}

      {id && <AvailabilityCalendar equipmentId={id} />}
      {id && <ReturnPhotoGallery equipmentId={id} />}

      {/* E-Check-Historie */}
      {(electricalTests.length > 0 || electricalTestsError) && (
        <div className="detail-card module-ui" style={{ marginTop: 'var(--spacing-4)' }}>
          <h2 className="detail-card__title">E-Check-Historie</h2>
          {electricalTestsError && <div role="alert" className="module-alert">Die E-Checks konnten nicht geladen werden. Der Prüfstatus ist unbekannt.</div>}
          {electricalTests[0]?.result === 'failed' && <div role="alert" className="module-alert">Der letzte E-Check wurde nicht bestanden. Dieses Gerät darf nicht verliehen werden.</div>}
          {electricalTests[0]?.result === 'conditional' && <div role="alert" className="module-alert">Der letzte E-Check wurde nur bedingt bestanden. Auflagen: {electricalTests[0].notes || 'nicht erfasst'}</div>}
          {electricalTests.length > 0 && <ECheckTable tests={electricalTests} name={() => equipment.name} showEquipment={false} />}
        </div>
      )}

    </div>
  )
}
export default EquipmentDetailPage
