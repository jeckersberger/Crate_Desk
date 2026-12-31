import { wireList, wireReader, wireRequest } from './moduleWire'
import {
  addressModes, connectionStateLabels, disconnectedByLabels,
  type CheckResult, type Connection, type Invitation, type InvitationPreview, type NewInvitation, type OwnProfile, type ProfileInput,
} from '../types/federationConnection'

const BASE = '/api/v1/federation-connections'
const parseId = (raw: unknown) => wireReader(raw, 'Verbindung').id('id')

function parseConnection(raw: unknown): Connection {
  const r = wireReader(raw, 'Verbindung')
  return {
    id: r.id('id'), state: r.oneOf('state', connectionStateLabels), since: r.time('since'), check_code: r.text('check_code'),
    peer_name: r.text('peer_name'), peer_address: r.text('peer_address'), disconnected_by: r.oneOf('disconnected_by', disconnectedByLabels),
    waiting: r.number('waiting'), last_error: r.text('last_error'),
  }
}
function parseProfile(raw: unknown): OwnProfile {
  const r = wireReader(raw, 'Eigene Angaben')
  return {
    name: r.text('name'), address: r.text('address'), address_mode: r.oneOf('address_mode', addressModes),
    default_address: r.text('default_address'), problem: r.text('problem'), can_reset: r.flag('can_reset'),
  }
}
function parseInvitation(raw: unknown): Invitation {
  const r = wireReader(raw, 'Einladung')
  return { id: r.id('id'), partner_id: r.optional('partner_id', r.id), partner_name: r.text('partner_name'), created_at: r.time('created_at'), expires_at: r.time('expires_at') }
}
const parseNewInvitation = (raw: unknown): NewInvitation => ({ ...parseInvitation(raw), code: wireReader(raw, 'Einladung').text('code') })
function parsePreview(raw: unknown): InvitationPreview {
  const r = wireReader(raw, 'Einladung')
  return { name: r.text('name'), address: r.text('address') }
}
function parseCheck(raw: unknown): CheckResult {
  const r = wireReader(raw, 'Prüfung')
  return { ok: r.flag('ok'), message: r.text('message') }
}

export const federationConnections = {
  list: () => wireList(BASE, 'Verbindungen', parseConnection),
  test: (partnerId: string) => wireRequest('post', `${BASE}/${partnerId}/test`, parseCheck, {}),
  disconnect: (partnerId: string) => wireRequest('post', `${BASE}/${partnerId}/disconnect`, parseId, {}),

  profile: () => wireRequest('get', `${BASE}/profile`, parseProfile),
  saveProfile: (input: ProfileInput) => wireRequest('put', `${BASE}/profile`, parseProfile, input),
  resetProfile: () => wireRequest('post', `${BASE}/profile/reset`, parseProfile, {}),

  invitations: () => wireList(`${BASE}/invitations`, 'Einladungen', parseInvitation),
  invite: (partnerId: string | null) => wireRequest('post', `${BASE}/invitations`, parseNewInvitation, { partner_id: partnerId }),
  revoke: (id: string) => wireRequest('post', `${BASE}/invitations/${id}/revoke`, parseId, {}),
  preview: (code: string) => wireRequest('post', `${BASE}/preview`, parsePreview, { code }),
  /** Liefert die Kennung der verbundenen Partnerfirma. */
  connect: (code: string, partnerId: string | null) => wireRequest('post', `${BASE}/connect`, parseId, { code, partner_id: partnerId }),
}

export const connectionKeys = {
  list: ['federation', 'connections'],
  invitations: ['federation', 'invitations'],
  profile: ['federation', 'profile'],
}
