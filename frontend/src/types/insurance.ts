/** Alle Beträge sind ganze Cent, alle Datumsfelder YYYY-MM-DD. Umgerechnet wird nur in services/insurance.ts. */
export const claimSteps = ['reported', 'assessed', 'documented', 'repair_approved', 'claim_submitted', 'claim_approved', 'closed'] as const
export type ClaimStatus = typeof claimSteps[number] | 'rejected'

export const coverageTypes: Record<string, string> = {
  all_risk: 'Allgefahren',
  equipment: 'Geräte / Elektronik',
  liability: 'Haftpflicht',
  transport: 'Transport',
  vehicle: 'Fahrzeuge',
  workers_comp: 'Unfallversicherung',
  other: 'Sonstige',
}

export const damageTypes: Record<string, string> = {
  damage: 'Beschädigung',
  theft: 'Diebstahl',
  loss: 'Verlust',
  accident: 'Unfall',
  water_damage: 'Wasserschaden',
  fire: 'Brandschaden',
  other: 'Sonstiges',
}

export const claimStatusLabels: Record<ClaimStatus, string> = {
  reported: 'Gemeldet',
  assessed: 'Begutachtet',
  documented: 'Dokumentiert',
  repair_approved: 'Reparatur freigegeben',
  claim_submitted: 'Bei Versicherung eingereicht',
  claim_approved: 'Bewilligt',
  closed: 'Abgeschlossen',
  rejected: 'Abgelehnt',
}

export interface InsurancePolicy {
  id: string
  name: string
  provider: string
  policy_number: string
  coverage_type: string
  coverage_amount: number
  deductible: number
  premium: number
  start_date?: string
  end_date?: string
  is_active: boolean
  notes: string
}

export type PolicyInput = Omit<InsurancePolicy, 'id' | 'start_date' | 'end_date'> & { start_date: string; end_date: string }

export interface InsuredEquipment {
  id: string
  policy_id: string
  equipment_id: string
  equipment_name: string
  insured_value: number
  added_at: string
}

export interface InsuranceClaim {
  id: string
  policy_id: string
  equipment_id?: string
  equipment_name: string
  project_id?: string
  project_name: string
  claim_number: string
  description: string
  damage_type: string
  damage_amount: number
  claim_amount: number
  approved_amount?: number
  paid_amount?: number
  status: ClaimStatus
  incident_date?: string
  filed_at: string
  resolved_at?: string
  notes: string
  insurer_notes: string
  rejection_reason: string
}

/** Leere equipment_id oder project_id bedeutet: ohne Zuordnung. */
export interface ClaimInput {
  equipment_id: string
  project_id: string
  claim_number: string
  description: string
  damage_type: string
  damage_amount: number
  claim_amount: number
  incident_date: string
  notes: string
}

export interface ClaimTransition {
  status: ClaimStatus
  amount?: number
  notes?: string
}

export interface ClaimEvent {
  id: string
  from_status: ClaimStatus | ''
  to_status: ClaimStatus
  amount?: number
  notes: string
  changed_by_email: string
  changed_at: string
}

export interface InsuranceSummary {
  policies_total: number
  policies_active: number
  policies_expiring: number
  policies_expired: number
  annual_premium: number
  insured_equipment: number
  claims_open: number
  claims_reported: number
  claims_this_year: number
  damage_this_year: number
  approved_outstanding: number
  paid_this_year: number
}

export const isFinished = (status: ClaimStatus) => status === 'closed' || status === 'rejected'
