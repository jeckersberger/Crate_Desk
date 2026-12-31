import { useState } from 'react'
import { Input } from '../../components/Form/Input'
import { UNIT_NAMES } from '../../services/eInvoice'
import { documentTotals, parsePercent } from '../../services/finance'
import { useModuleVisible } from '../../stores/moduleStore'
import type { FieldsProps } from './DocumentFields'
import { emptyLine, isBlank, previewItems, withSection, type DraftLine } from './documentDraft'
import { Card, TotalsList } from './financeViews'
import { LineFields } from './LineFields'
import { RentalLinePicker } from './RentalLinePicker'
import { TripLinePicker } from './TripLinePicker'

const MAX_LINES = 500

function moved(lines: DraftLine[], key: string, step: 1 | -1): DraftLine[] {
  const from = lines.findIndex(line => line.key === key), to = from + step
  if (from < 0 || to < 0 || to >= lines.length) return lines
  const next = [...lines]
  ;[next[from], next[to]] = [next[to], next[from]]
  return next
}

/** Trägt denselben Rabatt bei allen Mietgeräten ein; auf dem Beleg steht er dann einmal unten. */
function RentalDiscount({ onApply }: { onApply: (discount: string) => void }) {
  const [value, setValue] = useState('')
  return (
    <div className="finance-inline">
      <Input id="rental-discount" label="Rabatt auf alle Mietgeräte (%)" inputMode="decimal" value={value} onChange={event => setValue(event.target.value)} />
      <button type="button" className="btn btn--secondary btn--sm" disabled={parsePercent(value) === null} onClick={() => onApply(value.trim())}>Übernehmen</button>
    </div>
  )
}

export function LinesEditor({ draft, onChange, reverseCharge = false }: FieldsProps & { reverseCharge?: boolean }) {
  const [picking, setPicking] = useState<'' | 'rental' | 'trip'>('')
  const trips = useModuleVisible()('team')
  const setLines = (update: (lines: DraftLine[]) => DraftLine[]) => onChange(current => ({ ...current, lines: update(current.lines) }))
  // Eine leere Zeile am Ende macht der neuen Platz.
  const append = (line: DraftLine) => setLines(lines => [...lines.filter((entry, index) => !(index === lines.length - 1 && isBlank(entry))), line])
  const discount = parsePercent(draft.discount) ?? 0
  const full = draft.lines.length >= MAX_LINES
  const rentals = draft.lines.filter(line => line.section === 'rental')
  const categories = [...new Set(rentals.map(line => line.category.trim()).filter(Boolean))]
  return (
    <Card title="Positionen">
      <datalist id="document-units">{Object.values(UNIT_NAMES).map(unit => <option key={unit} value={unit} />)}</datalist>
      <datalist id="document-categories">{categories.map(name => <option key={name} value={name} />)}</datalist>
      {draft.lines.map((line, index) => (
        <LineFields key={line.key} line={line} position={index + 1} last={index === draft.lines.length - 1} taxFree={draft.taxFree || reverseCharge} customerId={draft.customer_id}
          onChange={next => setLines(lines => lines.map(entry => entry.key === next.key ? next : entry))}
          onMove={step => setLines(lines => moved(lines, line.key, step))}
          onRemove={draft.lines.length > 1 ? () => setLines(lines => lines.filter(entry => entry.key !== line.key)) : undefined} />
      ))}
      {picking === 'rental' && <RentalLinePicker draft={draft} disabled={full} onClose={() => setPicking('')} onAdd={append} />}
      {picking === 'trip' && <TripLinePicker draft={draft} disabled={full} onClose={() => setPicking('')} onAdd={append} />}
      <div className="module-actions">
        {!picking && <button type="button" className="btn btn--secondary btn--sm" disabled={full} onClick={() => setPicking('rental')}>+ Gerät oder Set hinzufügen</button>}
        {!picking && trips && <button type="button" className="btn btn--secondary btn--sm" disabled={full} onClick={() => setPicking('trip')}>+ Fahrt hinzufügen</button>}
        <button type="button" className="btn btn--secondary btn--sm" disabled={full} onClick={() => append(withSection(emptyLine(draft.vat), 'consumable'))}>+ Verbrauchsmaterial hinzufügen</button>
        <button type="button" className="btn btn--secondary btn--sm" disabled={full} onClick={() => append(withSection(emptyLine(draft.vat), 'staff'))}>+ Personal hinzufügen</button>
        <button type="button" className="btn btn--secondary btn--sm" disabled={full} onClick={() => setLines(lines => [...lines, emptyLine(draft.vat)])}>+ Position hinzufügen</button>
      </div>
      {new Set(draft.lines.map(line => line.section + line.category)).size > 1 && <p className="module-hint">Auf dem Beleg stehen zuerst die Mietgeräte nach Bereich, dann Verbrauchsmaterial, Personal, Transport und weitere Leistungen.</p>}
      {rentals.length > 1 && <RentalDiscount onApply={value => setLines(lines => lines.map(line => line.section === 'rental' ? { ...line, discount: parsePercent(value) ? value : '' } : line))} />}
      <TotalsList totals={documentTotals(previewItems(draft.lines), discount, draft.taxFree || reverseCharge)} discount={discount} />
    </Card>
  )
}
