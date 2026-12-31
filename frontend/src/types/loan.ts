// Leihe zwischen zwei verbundenen Firmen. Der Verleiher bestimmt den Stand,
// der Leihende äußert Wünsche dazu.

export type LoanRole = 'lender' | 'borrower'
const goodsKinds = { device: 'Gerät', type: 'Gerätetyp', set: 'Set' }
/** Bei Personal ist die Kennung frei gewählt, angefragt wird nur eine Tätigkeit. */
export const refKinds = { ...goodsKinds, staff: 'Personal' }
export type RefKind = keyof typeof refKinds
export interface LoanRef { kind: RefKind; id: string }

export const loanStatusLabels = {
  requested: 'Angefragt', confirmed: 'Zugesagt', out: 'Ausgegeben', returning: 'Teilweise zurück', closed: 'Abgeschlossen', declined: 'Abgelehnt', withdrawn: 'Zurückgezogen',
}
export type LoanStatus = keyof typeof loanStatusLabels

export interface LoanLine extends LoanRef {
  name: string
  unit: string
  quantity: number
  /** Stücke je Einheit; mehr als 1 bei Sets und Geräten mit festem Zubehör. */
  pieces: number
  /** Netto in Cent für ein Stück und den ganzen Zeitraum; null = auf Anfrage oder für diese Rolle nicht sichtbar. */
  price: number | null
  /** Preis, den der Leihende kennt; nur beim Verleiher gefüllt. */
  seen: number | null
}
export interface LoanTerms { from: string; until: string; lines: LoanLine[]; /** Einsatzort, nur bei Personal. */ place?: string }
/** Eigene Person auf einem Platz einer Tätigkeit. Der Partner erfährt davon nichts. */
export interface Placed { line_id: string; member_id: string; assignment_id?: string }

export interface LoanDevice {
  id: string; name: string; unit: string; quantity: number; barcode: string; rfid_tag: string; serial_number: string
  out: number
  /** Enthält auch beschädigt zurückgekommene Stücke. */
  back: number
  damaged: number
}
export interface LoanEvent { actor_name: string; text: string; note: string; created_at: string }

export interface Loan {
  id: string; role: LoanRole; partner_id: string; partner_name: string; status: LoanStatus
  terms: LoanTerms
  wish: LoanTerms | null
  proposal: LoanTerms | null
  devices: LoanDevice[]
  /** Nur beim Verleiher: wer hingeht. */
  crew: Placed[]
  /** Was im eigenen Bestand noch zu klären ist. */
  notes: string[]
  message: string; answer: string
  project_id: string | null; project_name: string; quote_id: string | null
  revision: number
  /** Letzter Wunsch, den der Partner noch nicht bestätigt hat. */
  pending: string
  undelivered: boolean; connected: boolean
  brought_back_at: string | null
  events: LoanEvent[]
}

/** Zeile der gemeinsamen Liste: Leihe oder von Hand geführte Zumietung. */
export interface LoanEntry {
  source: 'loan' | 'manual'
  /** Es geht um Personal, nicht um Geräte. */
  staff: boolean
  id: string; role: LoanRole; partner_name: string; title: string; status: string
  from: string | null; until: string | null; total: number | null; project_id: string | null; project_name: string
  wish_open: boolean; proposal: boolean; undelivered: boolean; noted: boolean; brought_back: boolean
}

export interface OfferQuery { from: string; until: string; search: string; quantity: number; page: number }
export interface OfferedItem extends LoanRef {
  name: string; unit: string; quantity: number
  /** Höchstens die gefragte Menge, nie der ganze Bestand. */
  available: number
  pieces: number; price: number | null; contents: { name: string; quantity: number }[]
}
export interface OfferPage { items: OfferedItem[]; total: number }
export interface PartnerOffer extends OfferPage { partner_id: string; partner_name: string; error: string }

export const shareKinds = { category: 'Kategorie', ...goodsKinds }
export type ShareKind = keyof typeof shareKinds
export interface ShareInput {
  /** null gilt für alle verbundenen Partner. */
  partner_id: string | null
  kind: ShareKind; ref_id: string; label: string; excluded: boolean
  /** Netto in Cent je Stück und Tag; null = üblicher Mietpreis. */
  day_price: number | null
}
export interface Share extends ShareInput { id: string }
export interface PartnerTerms { discount_bp: number; price_on_request: boolean; customer_id: string | null }
