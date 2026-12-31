import { Trash2 } from 'lucide-react'
import { Link } from 'react-router-dom'
import type { Column } from '../../components/DataTable/DataTable'
import { EquipmentThumb } from '../../components/Photos/EquipmentThumb'
import { StatusBadge } from '../../components/StatusBadge/StatusBadge'
import { formatEuro } from '../../services/finance'
import type { Category, Equipment, EquipmentStatus } from '../../types/equipment'

const conditionLabels: Record<string, string> = {
  operational: 'Einsatzbereit', good: 'Gut', fair: 'Eingeschränkt', damaged: 'Beschädigt', decommissioned: 'Ausgemustert',
}

export function equipmentListColumns(categories: Category[], onDelete: (equipment: Equipment) => void): Column<Equipment>[] {
  return [
    {
      key: 'name', label: 'Name',
      render: (name: unknown, row: Equipment) => <span className="equipment-name">
        <EquipmentThumb equipmentId={row.id} typeId={row.equipment_type_id} />
        <span><Link to={`/equipment/${row.id}`} onClick={event => event.stopPropagation()}>{String(name || 'Unbenanntes Equipment')}</Link>{row.sku && <small className="equipment-sku">{row.sku}</small>}{row.loan && <small className="loan-origin">Leihgerät von {row.loan.partner}</small>}</span>
      </span>,
    },
    { key: 'barcode', label: 'Barcode', from: 'medium', render: (value: unknown, row: Equipment) => String(value || row.loan?.barcode || '—') },
    {
      key: 'category_id', label: 'Kategorie', from: 'medium',
      render: (id: unknown) => categories.find(category => category.id === id)?.name || (id ? 'Unbekannte Kategorie' : '—'),
    },
    {
      key: 'status', label: 'Status',
      render: (status: unknown, row: Equipment) => <>
        <StatusBadge status={status as EquipmentStatus} />
        {!!row.holds?.length && <span title={row.holds.map(hold => hold.reason).join('; ')}> <StatusBadge status="overdue" size="sm" label={`Verleihsperre: ${row.holds.reduce((sum, hold) => sum + hold.quantity, 0)} Stück`} /></span>}
      </>,
    },
    { key: 'condition', label: 'Zustand', from: 'wide', render: (condition: unknown) => conditionLabels[String(condition)] || String(condition || '—') },
    { key: 'rental_price_day', label: 'Tagespreis', from: 'medium', render: (price: unknown) => price ? formatEuro(Number(price)) : '—' },
    {
      key: 'actions', label: '',
      render: (_value: unknown, row: Equipment) => <div className="table-actions">
        {!row.loan && <button className="icon-btn" title="Löschen" aria-label={`${row.name} löschen`} onClick={event => { event.stopPropagation(); onDelete(row) }}><Trash2 size={16} aria-hidden="true" /></button>}
      </div>,
    },
  ]
}
