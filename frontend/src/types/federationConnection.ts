export const connectionStateLabels = { connected: 'Verbunden', unreachable: 'Nicht erreichbar', disconnected: 'Getrennt', paused: 'Pausiert' }
export type ConnectionState = keyof typeof connectionStateLabels
export const disconnectedByLabels = { '': '', us: 'von uns', partner: 'vom Partner' }

/** Verbindung einer Partnerfirma mit deren CrateDesk; die Kennung ist die der Partnerfirma. */
export interface Connection {
  id: string
  state: ConnectionState
  /** Beginn des Zustands. */
  since: string
  check_code: string
  peer_name: string
  peer_address: string
  disconnected_by: keyof typeof disconnectedByLabels
  waiting: number
  last_error: string
}

export const addressModes = { default: 'Adresse dieses Servers', custom: 'Andere Adresse', none: 'Nicht von außen erreichbar' }
export type AddressMode = keyof typeof addressModes

export interface ProfileInput { name: string; address_mode: AddressMode; address: string }

/** Wie sich das eigene CrateDesk bei Partnern vorstellt. */
export interface OwnProfile extends ProfileInput {
  /** Leer, wenn der Server keine brauchbare eigene Adresse kennt. */
  default_address: string
  /** Warum Verbindungen gerade nicht möglich sind. */
  problem: string
  can_reset: boolean
}

export interface Invitation {
  id: string
  partner_id: string | null
  partner_name: string
  created_at: string
  expires_at: string
}
export interface NewInvitation extends Invitation { code: string }
export interface InvitationPreview { name: string; address: string }
export interface CheckResult { ok: boolean; message: string }
