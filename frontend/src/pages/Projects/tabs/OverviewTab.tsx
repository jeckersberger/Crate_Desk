import { PROJECT_STATUS_LABELS, type Project } from '../../../types/project'
import { firstDay, weekdayText } from '../projectDates'
import { isNoteJournal } from '../projectNotes'
import { ProjectState } from '../ProjectState'
import { ProjectChecklist } from './ProjectChecklist'
import '../ProjectDetail.scss'

const mapsUrl = (address: string) => `https://www.google.com/maps/search/?api=1&query=${encodeURIComponent(address)}`
// Der Ablauf eines Auftrags; Stornierung steht außerhalb und wird nur als Status gezeigt.
const steps: { label: string; from: Project['status'] }[] = [
  { label: 'Anfrage', from: 'inquiry' }, { label: 'Angebot', from: 'offer_sent' }, { label: 'Bestätigt', from: 'confirmed' }, { label: 'Vorbereitung', from: 'in_preparation' },
  { label: 'Durchführung', from: 'active' }, { label: 'Abgeschlossen', from: 'completed' }, { label: 'Abgerechnet', from: 'invoiced' },
]
const order: Project['status'][] = [...steps.map(step => step.from), 'archived']

function Progress({ status }: { status: Project['status'] }) {
  const reached = order.indexOf(status)
  if (reached < 0) return <p className="projectStopped">{PROJECT_STATUS_LABELS[status] || status}</p>
  return (
    <ol className="projectSteps" aria-label="Fortschritt">
      {steps.map((step, index) => (
        <li key={step.label} className={index < reached ? 'isDone' : index === reached ? 'isCurrent' : ''} aria-current={index === reached ? 'step' : undefined}>{step.label}</li>
      ))}
    </ol>
  )
}

function Row({ label, children }: { label: string; children: React.ReactNode }) {
  return <div className="infoRow"><span className="infoLabel">{label}</span><span className="infoValue">{children}</span></div>
}

export function OverviewTab({ project }: { project: Project }) {
  const address = [project.venue_name, project.venue_address].filter(Boolean).join(', '), email = project.contact_email || project.client_email
  return (
    <div className="projectOverview">
      <Progress status={project.status} />
      <ProjectState projectId={project.id} />

      <div className="overviewColumns">
        <div className="overviewMain">
          <section className="glassCard" aria-label="Checkliste">
            <h2 className="glassCardTitle">Checkliste</h2>
            <ProjectChecklist key={project.id} projectId={project.id} />
          </section>
          {project.description && <section className="glassCard" aria-label="Beschreibung"><h2 className="glassCardTitle">Beschreibung</h2><p className="notesText">{project.description}</p></section>}
          {project.notes && <section className="glassCard" aria-label="Notizen">
            <h2 className="glassCardTitle">Notizen</h2>
            <p className="notesText">{isNoteJournal(project.notes) ? 'Die Notizen dieses Projekts stehen im Reiter „Kommunikation“.' : project.notes}</p>
          </section>}
        </div>

        <aside className="overviewSide">
          <section className="glassCard" aria-label="Termine und Ort">
            <h2 className="glassCardTitle">Termine und Ort</h2>
            {project.setup_date && <Row label="Aufbau">{weekdayText(project.setup_date, project.setup_at)}</Row>}
            {firstDay(project) ? <>
              <Row label="Beginn">{weekdayText(project.start_date, project.start_at)}</Row>
              <Row label="Ende">{weekdayText(project.end_date, project.end_at)}</Row>
            </> : <p className="overviewEmpty">Noch kein Termin.</p>}
            {project.teardown_date && <Row label="Abbau">{weekdayText(project.teardown_date, project.teardown_at)}</Row>}
            {address
              ? <Row label="Ort">{address}<br /><a href={mapsUrl(address)} target="_blank" rel="noopener noreferrer" className="infoLink">In Google Maps öffnen</a></Row>
              : <p className="overviewEmpty">Kein Veranstaltungsort angegeben.</p>}
          </section>
          <section className="glassCard" aria-label="Auftraggeber">
            <h2 className="glassCardTitle">Auftraggeber</h2>
            {project.client_name ? <>
              <Row label="Name">{project.client_name}</Row>
              {project.contact_name && project.contact_name !== project.client_name && <Row label="Ansprechpartner">{project.contact_name}</Row>}
              {project.contact_phone && <Row label="Telefon"><a href={`tel:${project.contact_phone}`} className="infoLink">{project.contact_phone}</a></Row>}
              {email && <Row label="E-Mail"><a href={`mailto:${email}`} className="infoLink">{email}</a></Row>}
            </> : <p className="overviewEmpty">Kein Auftraggeber zugewiesen.</p>}
            {!!project.budget && <Row label="Budget">{project.budget.toLocaleString('de-DE', { style: 'currency', currency: project.currency || 'EUR' })}</Row>}
          </section>
        </aside>
      </div>
    </div>
  )
}
