import { useNavigate } from 'react-router-dom'
import { crewApi } from '../../services/crew'
import { usePermissions } from '../../services/roles'
import type { CrewMemberInput } from '../../types/crew'
import { MemberForm } from './MemberForm'
import { useCrewMutation } from './useCrew'
import '../../styles/modulePage.scss'

function NewCrewMemberPage() {
  const navigate = useNavigate()
  const { manage } = usePermissions()
  const save = useCrewMutation((input: CrewMemberInput) => crewApi.createMember(input), 'Mitarbeiter angelegt', () => navigate('/crew'))
  return (
    <div className="module-ui">
      <header className="module-head">
        <div>
          <h1>Neuer Mitarbeiter</h1>
          <p className="module-hint">Mitarbeiter oder Freelancer mit Kontaktdaten und Rolle anlegen</p>
        </div>
      </header>
      {manage ? (
        <section className="module-card" aria-label="Persönliche Daten">
          <h2>Persönliche Daten</h2>
          <MemberForm busy={save.isPending} error={save.error} submitLabel="Mitarbeiter anlegen" onCancel={() => navigate('/crew')}
            onSubmit={({ is_active: _active, ...input }) => save.mutate(input)} />
        </section>
      ) : <p role="alert" className="module-alert">Nur Administratoren und Manager können Mitarbeiter anlegen.</p>}
    </div>
  )
}

export default NewCrewMemberPage
