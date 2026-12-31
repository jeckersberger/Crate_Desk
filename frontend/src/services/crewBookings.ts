import axios from 'axios'
import { api } from './api'
import { wireReader } from './moduleWire'
import { displayCalendarDate } from './projectReads'
import { invitationHTML, invitationSubject } from './outgoingMail'

export type BookingStatus = 'pending' | 'accepted' | 'declined' | 'alternative' | 'expired' | 'withdrawn'
export type BookingAnswer = 'accepted' | 'declined' | 'alternative'

export const BOOKING_STATUS: Record<BookingStatus, string> = {
  pending: 'Anfrage offen', accepted: 'Zugesagt', declined: 'Abgesagt', alternative: 'Alternative vorgeschlagen', expired: 'Abgelaufen', withdrawn: 'Zurückgezogen',
}

/** Angaben für die angefragte Person; der Zeitraum ist bereits deutsch formatiert. */
export interface BookingDetails {
  project_name: string
  project_dates: string
  role: string
  location: string
  message: string
  freelancer_name: string
  status: BookingStatus
}

export interface CrewBookingRequest {
  id: string
  assignment_id: string
  crew_member_id: string
  project_id: string
  crew_member_name: string
  crew_member_email?: string
  project_name: string
  start_date?: string
  end_date?: string
  role?: string
  location?: string
  message?: string
  status: BookingStatus
  response_message?: string
  responded_at?: string
  created_at: string
  expires_at: string
}

export interface CreatedCrewBookingRequest extends CrewBookingRequest {
  response_token: string
}

function responseLink(token: string) {
  if (!/^[A-Za-z0-9_-]{43}$/.test(token)) throw new Error('Ungültiger Antwortschlüssel.')
  return `${window.location.origin}/booking/${token}`
}

function parseDetails(value: unknown): BookingDetails {
  const body = value && typeof value === 'object' && 'data' in value ? value.data : value
  const r = wireReader(body, 'Buchungsanfrage'), text = (key: string) => r.optional(key, r.text) ?? ''
  return {
    project_name: r.text('project_name'), project_dates: text('project_dates').replace(/\d{4}-\d{2}-\d{2}/g, displayCalendarDate), role: text('role'),
    location: text('location'), message: text('message'), freelancer_name: r.text('freelancer_name'), status: r.oneOf('status', BOOKING_STATUS),
  }
}

const publicPath = (token: string, action: string) => `${api.defaults.baseURL || ''}/api/v1/crew-booking-requests/${encodeURIComponent(token)}/${action}`

export const bookingApi = {
  create: (data: { assignment_id: string; project_name: string; location?: string; message?: string }) =>
    api.post<CreatedCrewBookingRequest>('/api/v1/crew-booking-requests', data).then(response => response.data),

  list: () =>
    api.get<CrewBookingRequest[]>('/api/v1/crew-booking-requests').then(response => response.data),

  // Ohne Anmeldung erreichbar, deshalb nicht über den angemeldeten Client.
  getDetails: async (token: string) => parseDetails((await axios.get<unknown>(publicPath(token, 'details'))).data),

  respond: async (token: string, data: { status: BookingAnswer; message: string }) => { await axios.post(publicPath(token, 'respond'), data) },

  responseLink: (request: CreatedCrewBookingRequest) => responseLink(request.response_token),

  sendInvitation: async (request: CreatedCrewBookingRequest) => {
    if (!request.crew_member_email) throw new Error('Beim Crew-Mitglied fehlt eine E-Mail-Adresse.')
    const link = responseLink(request.response_token)
    await api.post('/api/v1/email/send', {
      to: request.crew_member_email,
      subject: invitationSubject(request),
      html_body: invitationHTML(request, link),
    })
    return { link, recipient: request.crew_member_email }
  },
}
