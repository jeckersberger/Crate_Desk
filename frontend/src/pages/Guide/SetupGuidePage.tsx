import { Check, CircleDashed, CircleHelp, Minus } from 'lucide-react'
import { Link } from 'react-router-dom'
import ErrorState from '../../components/ErrorState/ErrorState'
import { wireError } from '../../services/moduleWire'
import { GuideHelp } from './GuideHelp'
import { STEP_GROUP_LABELS, type StepGroup } from './setupSteps'
import { useSetupGuide, type GuideStep, type StepState } from './useSetupGuide'
import '../../styles/modulePage.scss'
import './Guide.scss'

const STATE: Record<StepState, { label: string; icon: typeof Check }> = {
  done: { label: 'Erledigt', icon: Check }, open: { label: 'Offen', icon: CircleDashed }, skipped: { label: 'Nicht benötigt', icon: Minus },
  checking: { label: 'Wird geprüft…', icon: CircleDashed }, unknown: { label: 'Konnte nicht geprüft werden', icon: CircleHelp },
}

function StepRow({ step, next, onSkip, busy }: { step: GuideStep; next: boolean; onSkip?: (skip: boolean) => void; busy: boolean }) {
  const { label, icon: Icon } = STATE[step.state]
  return (
    <li className={`guideStep guideStep--${step.state}${next ? ' isNext' : ''}`}>
      <span className="guideStep__state" title={label}><Icon size={16} aria-hidden="true" /><span className="sr-only">{label}</span></span>
      <div className="guideStep__text"><strong>{step.title}</strong>{step.state !== 'done' && <span>{step.state === 'unknown' ? label : step.why}</span>}</div>
      <div className="guideStep__actions">
        {step.state === 'done' ? <Link to={step.href.replace(/\/new$/, '')}>Ansehen</Link> : step.state !== 'skipped' && <Link className={`btn btn--sm ${next ? 'btn--primary' : 'btn--secondary'}`} to={step.href}>{step.action}</Link>}
        {onSkip && step.state === 'open' && <button type="button" className="guideLink" disabled={busy} aria-label={`${step.title}: brauche ich nicht`} onClick={() => onSkip(true)}>Brauche ich nicht</button>}
        {onSkip && step.state === 'skipped' && <button type="button" className="guideLink" disabled={busy} aria-label={`${step.title}: doch einrichten`} onClick={() => onSkip(false)}>Doch einrichten</button>}
      </div>
    </li>
  )
}

export default function SetupGuidePage() {
  const guide = useSetupGuide()
  const groups = (Object.keys(STEP_GROUP_LABELS) as StepGroup[]).map(id => ({ id, rows: guide.rows.filter(step => step.group === id) })).filter(group => group.rows.length > 0)
  const skip = (id: string, on: boolean) => guide.save.mutate({ skipped: on ? [...guide.choice!.skipped, id] : guide.choice!.skipped.filter(entry => entry !== id) })
  const complete = guide.ready && guide.total > 0 && guide.done === guide.total
  return (
    <div className="module-ui guidePage">
      <header className="module-head">
        <div><h1 className="page-title">Einrichtung und Hilfe</h1><p className="module-hint">{guide.allowed ? 'CrateDesk erkennt selbst, was schon eingerichtet ist, und führt Sie zum nächsten Schritt.' : 'Kurze Anleitungen für die tägliche Arbeit.'}</p></div>
        {guide.allowed && <div className="module-actions"><button type="button" className="btn btn--secondary" onClick={guide.recheck}>Erneut prüfen</button></div>}
      </header>

      {guide.allowed && (guide.error ? <ErrorState compact title="Der Stand der Einrichtung konnte nicht geladen werden" description={wireError(guide.error)} onRetry={guide.recheck} /> : (
        <section className="module-card" aria-label="Einrichtung">
          <h2>{complete ? 'Alles Wichtige ist eingerichtet' : 'Einrichtung'}</h2>
          <div className="guideBar"><progress max={Math.max(1, guide.total)} value={guide.done} aria-label="Fortschritt der Einrichtung" /><span>{`${guide.done} von ${guide.total} erledigt`}</span></div>
          {guide.save.isError && <p className="module-alert" role="alert">{wireError(guide.save.error)}</p>}
          {groups.map(group => (
            <div key={group.id} className="guideGroup">
              <h3>{STEP_GROUP_LABELS[group.id]}</h3>
              <ul>{group.rows.map(step => <StepRow key={step.id} step={step} next={guide.next?.id === step.id} busy={guide.save.isPending} onSkip={guide.canSkip ? on => skip(step.id, on) : undefined} />)}</ul>
            </div>
          ))}
        </section>
      ))}
      <GuideHelp openSteps={guide.rows.filter(step => step.state === 'open').map(step => step.title)} />
    </div>
  )
}
