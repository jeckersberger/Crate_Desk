import { useId } from 'react'
import { useMutation } from '@tanstack/react-query'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { TextArea } from '../../components/Form/TextArea'
import { formatMoney, lineNet, parseQuantity } from '../../services/finance'
import { wireError } from '../../services/moduleWire'
import { priceRentals } from '../../services/rentalPrices'
import { LINE_SECTIONS, type LineSection } from '../../types/invoice'
import { hasDuration, readLine, withSection, type DraftLine } from './documentDraft'
import { durationText, perUnit } from './lineSections'
import { explainPrice, rentalPriceFields, type LineRental } from './rentalLines'

const SECTIONS = Object.entries(LINE_SECTIONS).map(([value, label]) => ({ value, label }))

/** Zeigt, wie ein Mietpreis zustande kam, und rechnet ihn auf Wunsch für die geänderte Menge neu. */
function RentalNote({ line, rental, position, customerId, onChange }: { line: DraftLine; rental: LineRental; position: number; customerId: string | null; onChange: (line: DraftLine) => void }) {
  const quantity = parseQuantity(line.quantity)
  const whole = quantity !== null && Number.isInteger(quantity) && quantity > 0
  const refresh = useMutation({
    mutationFn: async () => (await priceRentals([{ ...rental, quantity: quantity ?? 1 }], customerId)).lines[0],
    onSuccess: priced => onChange({ ...line, ...(priced.price ? rentalPriceFields(priced) : {}), rental: { ...rental, explanation: explainPrice(priced) } }),
  })
  return (
    <div className="finance-line__rental">
      <p className="module-hint">{rental.explanation.join(' · ')}</p>
      <button type="button" className="btn btn--secondary btn--sm" disabled={!whole || refresh.isPending} onClick={() => refresh.mutate()} aria-label={`Preis für Position ${position} neu berechnen`}>{refresh.isPending ? 'Wird berechnet…' : 'Preis neu berechnen'}</button>
      {refresh.error && <p role="alert">{wireError(refresh.error)}</p>}
    </div>
  )
}

type TextField = 'description' | 'quantity' | 'unit' | 'price' | 'vat' | 'discount' | 'category' | 'contents' | 'duration'
interface LineProps { line: DraftLine; position: number; last: boolean; taxFree: boolean; customerId: string | null; onChange: (line: DraftLine) => void; onMove: (step: 1 | -1) => void; onRemove?: () => void }

export function LineFields({ line, position, last, taxFree, customerId, onChange, onMove, onRemove }: LineProps) {
  const unitChoices = useId()
  const field = (name: TextField) => ({ id: `line-${position}-${name}`, value: line[name], onChange: (event: { target: { value: string } }) => onChange({ ...line, [name]: event.target.value }) })
  const item = readLine(line, position)
  const timed = hasDuration(line.section), rental = line.section === 'rental', lasting = timed && line.duration.trim() !== ''
  return (
    <fieldset className="finance-line">
      <legend>Position {position}</legend>
      <div className="finance-line__what">
        <Select id={`line-${position}-section`} label="Art" options={SECTIONS} value={line.section} onChange={event => onChange(withSection(line, event.target.value as LineSection))} />
        <Input label="Beschreibung" maxLength={2000} {...field('description')} />
        {rental && <Input label="Bereich" maxLength={100} list="document-categories" placeholder="z. B. Tontechnik" {...field('category')} />}
      </div>
      <div className="finance-line__numbers">
        <Input label="Menge" inputMode="decimal" {...field('quantity')} />
        <Input label="Einheit" maxLength={30} list="document-units" {...field('unit')} />
        {timed && <Input label="Dauer" inputMode="decimal" placeholder="Optional" {...field('duration')} />}
        {timed && <><Input id={`line-${position}-duration-unit`} label="Dauer in" maxLength={30} list={unitChoices} value={line.durationUnit} onChange={event => onChange({ ...line, durationUnit: event.target.value })} />
          <datalist id={unitChoices}>{['Tage', 'Stunden', 'Wochen', 'Monate'].map(unit => <option key={unit} value={unit} />)}</datalist></>}
        <Input label="Einzelpreis netto (€)" inputMode="decimal" {...field('price')} />
        {lasting && <Select id={`line-${position}-price-for`} label="Preis gilt" options={[{ value: 'unit', label: perUnit(line.durationUnit) }, { value: 'total', label: 'für die ganze Dauer' }]} value={line.priceFor} onChange={event => onChange({ ...line, priceFor: event.target.value as DraftLine['priceFor'] })} />}
        <Input label="USt. %" inputMode="decimal" disabled={taxFree} {...field('vat')} />
        <Input label="Rabatt %" inputMode="decimal" {...field('discount')} />
      </div>
      {(rental || line.contents) && (
        <details className="finance-line__contents" open={line.contents ? true : undefined}>
          <summary>Inhalt eines Sets</summary>
          <TextArea label="Inhalt je Einheit" helperText="Eine Zeile je Teil, zum Beispiel „2 × XLR-Kabel“. Steht klein unter der Position." rows={3} maxLength={5000} {...field('contents')} />
        </details>
      )}
      {line.rental && <RentalNote line={line} rental={line.rental} position={position} customerId={customerId} onChange={onChange} />}
      <div className="finance-line__foot">
        <div className="finance-line__buttons">
          <button type="button" className="btn btn--secondary btn--sm" onClick={() => onMove(-1)} disabled={position === 1} aria-label={`Position ${position} nach oben`} title="Nach oben">↑</button>
          <button type="button" className="btn btn--secondary btn--sm" onClick={() => onMove(1)} disabled={last} aria-label={`Position ${position} nach unten`} title="Nach unten">↓</button>
          <button type="button" className="btn btn--secondary btn--sm" onClick={onRemove} disabled={!onRemove} aria-label={`Position ${position} entfernen`}>Entfernen</button>
        </div>
        <span className="finance-line__sum">{typeof item !== 'string' && item.duration_rate > 0 && `${durationText(item)} = ${formatMoney(item.unit_price)} · `}Netto {typeof item === 'string' ? '—' : formatMoney(lineNet(item))}</span>
      </div>
    </fieldset>
  )
}
