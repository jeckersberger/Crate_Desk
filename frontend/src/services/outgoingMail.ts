// i18n: aus – diese Nachrichten gehen an Crew und Partnerfirmen
import type { Partner, SubRental } from '../types/federation'
import type { CreatedCrewBookingRequest } from './crewBookings'
import { displayCalendarDate } from './projectReads'

const escapeHTML = (value: string) => value.replace(/[&<>"']/g, character => ({
  '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;',
}[character]!))

export const invitationSubject = (request: CreatedCrewBookingRequest) => `Buchungsanfrage: ${request.project_name}`

export function invitationHTML(request: CreatedCrewBookingRequest, link: string) {
  const period = [...new Set([request.start_date, request.end_date])].filter((day): day is string => !!day).map(displayCalendarDate).join(' bis ')
  return `<p>Hallo ${escapeHTML(request.crew_member_name)},</p>
<p>für das Projekt <strong>${escapeHTML(request.project_name)}</strong> liegt eine Buchungsanfrage vor.</p>
<p>${period ? `Zeitraum: ${escapeHTML(period)}<br>` : ''}${request.role ? `Rolle: ${escapeHTML(request.role)}<br>` : ''}${request.location ? `Ort: ${escapeHTML(request.location)}` : ''}</p>
${request.message ? `<p>${escapeHTML(request.message)}</p>` : ''}
<p><a href="${escapeHTML(link)}">Buchungsanfrage beantworten</a></p>
<p>Der Link ist 30 Tage gültig und kann nur für diese Anfrage verwendet werden.</p>`
}

/** Entwurf für das eigene Mailprogramm. CrateDesk versendet diese Nachricht nicht selbst. */
export function requestMailLink(rental: SubRental, partner: Partner, period: string): string {
  const lines = [
    `Hallo${partner.contact_name ? ` ${partner.contact_name}` : ''},`, '',
    'wir möchten folgendes Material bei Ihnen zumieten:', '',
    `Material: ${rental.item_description}`, `Menge: ${rental.quantity}`, `Zeitraum: ${period}`, '',
    'Bitte teilen Sie uns Verfügbarkeit und Preis mit.', '', 'Mit freundlichen Grüßen',
  ]
  return `mailto:${encodeURIComponent(partner.email)}?subject=${encodeURIComponent(`Anfrage Zumietung: ${rental.item_description}`)}&body=${encodeURIComponent(lines.join('\r\n'))}`
}
