import { formatMoney, formatPercent } from '../../services/finance'
import type { DeliveryTerms, ShopContent, ShopInfo, ShopTax } from '../../services/shop'

export const ON_REQUEST = 'Preis auf Anfrage'

export const taxNote = (tax: ShopTax) => tax.kleinunternehmer ? 'Endpreise. Gemäß § 19 UStG wird keine Umsatzsteuer berechnet.' : `Alle Preise sind Endpreise inklusive ${formatPercent(tax.vat_rate)} Umsatzsteuer.`

/** Nie mehr als die gewünschte Menge: Der ganze Bestand geht niemanden etwas an. */
export function stockText(available: number, wanted: number): { text: string; state: 'ok' | 'few' | 'none' } {
  if (available >= wanted) return { text: 'verfügbar', state: 'ok' }
  return available > 0 ? { text: `nur noch ${available} verfügbar`, state: 'few' } : { text: 'nicht verfügbar', state: 'none' }
}

export const contents = (items: ShopContent[]) => items.map(item => `${item.quantity} × ${item.name}`).join(', ')
export const daysText = (days: number) => days === 1 ? '1 Tag' : `${days} Tage`

/** Was sich über die Lieferkosten sagen lässt, bevor die Adresse bekannt ist. */
export function deliveryNote({ mode, flat, free_from }: DeliveryTerms): string {
  const cost = mode === 'flat' ? flat ? `Die Lieferung kostet pauschal ${formatMoney(flat)}.` : 'Die Lieferung ist kostenlos.'
    : mode === 'zones' ? 'Die Lieferkosten richten sich nach der Postleitzahl.'
      : mode === 'distance' ? 'Die Lieferkosten richten sich nach der Entfernung.' : 'Die Lieferkosten nennen wir Ihnen vor der Zusage.'
  return free_from && (mode !== 'flat' || flat) ? `${cost} ${`Ab ${formatMoney(free_from)} Warenwert ist die Lieferung im Liefergebiet kostenlos.`}` : cost
}

export const contractNote = (info: Pick<ShopInfo, 'mode' | 'company'>) => info.mode === 'order'
  ? `Mit dem Absenden geben Sie eine Bestellung ab. Der Mietvertrag kommt erst zustande, wenn ${info.company.name} die Bestellung bestätigt. Bezahlt wird nicht hier, sondern erst danach.`
  : `Ihre Anfrage ist unverbindlich und kostet nichts. Ein Mietvertrag kommt erst zustande, wenn ${info.company.name} sich bei Ihnen meldet und beide Seiten einig sind.`
