import type { PaymentMethod } from './invoice'

// Beträge sind Cent. Der Stand ergibt sich im Dienst immer aus den Buchungen.

export const DEPOSIT_STATUS_LABELS = { open: 'Noch nicht erhalten', partial: 'Teilweise erhalten', held: 'Verwahrt', settled: 'Abgeschlossen' } as const
export type DepositStatus = keyof typeof DEPOSIT_STATUS_LABELS

export const DEPOSIT_KIND_LABELS = { received: 'Eingang', returned: 'Rückzahlung', retained: 'Einbehalt', offset: 'Verrechnung' } as const
export type DepositKind = keyof typeof DEPOSIT_KIND_LABELS

export interface DepositMovement {
  id: string
  kind: DepositKind
  /** Gegenbuchungen sind negativ. */
  amount: number
  date: string
  method: PaymentMethod | null
  reason: string
  invoice_id: string | null
  invoice_number: string
  reverses_movement_id: string | null
  reversed: boolean
}
export interface Deposit {
  id: string
  project_id: string
  project_name: string
  customer_id: string | null
  customer_name: string
  /** Vereinbarter Betrag. */
  amount: number
  note: string
  received: number
  returned: number
  retained: number
  offset: number
  /** Was gerade noch für den Kunden verwahrt wird. */
  held: number
  status: DepositStatus
  movements: DepositMovement[]
}
export interface DepositMovementInput { kind: DepositKind; amount: number; date: string; method?: PaymentMethod; reason: string; invoice_id?: string }
/** state 'active': noch nicht abgerechnet. */
export interface DepositFilter { state?: DepositStatus | 'active'; q?: string; project_id?: string; customer_id?: string }
export interface DepositSummary { held: number; held_count: number; expected: number; expected_count: number }
/** Einbehaltener Betrag; er zählt am Tag des Einbehalts als Einnahme. */
export interface RetainedDeposit { date: string; amount: number; customer_name: string; project_name: string; reason: string }
