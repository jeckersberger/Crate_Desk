import { Link } from 'react-router-dom'
import { ROLES, ROLE_LABELS, permissionsFor, usePermissions, type Permissions } from '../../../services/roles'
import '../Settings.scss'

const LEVELS = {
  full: ['Alles', 'badge badge--success'], edit: ['Bearbeiten', 'badge badge--primary'], view: ['Ansehen', 'badge badge--secondary'], none: ['Kein Zugriff', 'badge badge--danger'],
}
type Level = keyof typeof LEVELS
interface Area { name: string; note?: string; level: (role: Permissions) => Level }

const fullForAdmin = ({ admin, manage }: Permissions): Level => admin ? 'full' : manage ? 'edit' : 'view'
const fullForManagers = ({ manage, write }: Permissions): Level => manage ? 'full' : write ? 'edit' : 'view'
const managersOnly = ({ manage }: Permissions): Level => manage ? 'full' : 'view'
const managersAlone = ({ manage }: Permissions): Level => manage ? 'full' : 'none'
const adminOnly = ({ admin }: Permissions): Level => admin ? 'full' : 'none'

/** Mirrors the role checks of the services; there is no other source of rights. */
const AREAS: Area[] = [
  { name: 'Projekte, Equipment, Wartungsaufträge, Fahrzeuge', note: 'Löschen nur durch Administratoren, Einkaufspreise nur für Administratoren und Manager', level: ({ admin, manage }) => admin ? 'full' : manage ? 'edit' : 'view' },
  { name: 'Rechnungen, Angebote, Mahnungen, Bank, Ausgaben, Auswertungen', level: managersAlone },
  { name: 'Lager, Transporte, Versicherungen, Abläufe', level: managersOnly },
  { name: 'Crew und Zeiterfassung', note: 'Crew-Mitglieder löschen nur durch Administratoren', level: fullForAdmin },
  { name: 'Kontakte und Dokumente', note: 'Mitarbeiter legen an und ändern, löschen aber nicht', level: fullForManagers },
  { name: 'Scanner, KI-Assistent, Benachrichtigungen', level: ({ write }) => write ? 'edit' : 'view' },
  { name: 'Protokoll', level: ({ manage }) => manage ? 'view' : 'none' },
  { name: 'Benutzerliste', note: 'Anlegen, sperren und Rollen ändern nur durch Administratoren', level: ({ admin, manage }) => admin ? 'full' : manage ? 'view' : 'none' },
  { name: 'Partnerfirmen', level: ({ admin }) => admin ? 'full' : 'view' },
  { name: 'Firmeneinstellungen, SMTP und Sicherungen', level: adminOnly },
]

export default function RolesPage() {
  const { admin, role: own } = usePermissions()
  return (
    <div className="sp-page">
      <div className="sp-header">
        <h1>Rollen</h1>
        <p>CrateDesk kennt vier feste Rollen. Jeder Dienst prüft sie bei jedem Aufruf; die Rechte lassen sich nicht einzeln ändern.</p>
      </div>
      <div className="sp-card" style={{ overflowX: 'auto' }}>
        <table className="sp-table">
          <thead><tr><th>Bereich</th>{ROLES.map(role => <th key={role}>{ROLE_LABELS[role]}{role === own && ' (Sie)'}</th>)}</tr></thead>
          <tbody>
            {AREAS.map(area => (
              <tr key={area.name}>
                <td>{area.name}{area.note && <><br /><small>{area.note}</small></>}</td>
                {ROLES.map(role => { const [level, badge] = LEVELS[area.level(permissionsFor(role))]; return <td key={role}><span className={badge}>{level}</span></td> })}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <div className="sp-card">
        <p>Der letzte aktive Administrator kann weder gesperrt noch herabgestuft werden. Nach einer Änderung der Rolle muss sich die Person neu anmelden.</p>
        {admin && <Link className="sp-btn sp-btn--secondary" to="/settings/users">Rollen von Benutzern ändern</Link>}
      </div>
    </div>
  )
}
