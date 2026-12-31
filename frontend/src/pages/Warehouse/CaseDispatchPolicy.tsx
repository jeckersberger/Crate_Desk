import { record } from '../../types/equipmentStock'
import { parseCasePolicy, requirementLabels, type RequirementLevel } from '../../types/caseDispatch'
import { parseCaseSnapshot } from '../../types/flightcases'
import type { DispatchOwner } from '../../services/caseDispatchStorage'
import type { DispatchCase } from '../../services/caseDispatches'
import { caseDispatchCommands } from '../../services/caseDispatchCommands'
import { useDispatchDraft } from './useDispatchDraft'
export function CaseDispatchPolicy({ scope, data, disabled, run }: { scope: DispatchOwner; data: DispatchCase; disabled: boolean; run: (work: () => ReturnType<typeof caseDispatchCommands.send>) => Promise<void> }) {
  const initial = { snapshot: data.snapshot, policy: data.policy, case_type: data.policy.case_type, items: data.policy.items }
  const parse = (v: unknown): typeof initial => {
    if (!record(v) || typeof v.case_type !== 'string') throw new Error('Regelentwurf ist ungültig.')
    const snapshot = parseCaseSnapshot(v.snapshot, scope.tenantId!), policy = parseCasePolicy(v.policy, scope.tenantId!, data.snapshot.case.id), next = parseCasePolicy({ ...policy, case_type: v.case_type, items: v.items }, scope.tenantId!)
    if (snapshot.case.id !== data.snapshot.case.id) throw new Error('Regelentwurf gehört zu einem anderen Case.')
    return { snapshot, policy, case_type: next.case_type, items: next.items }
  }
  const { draft, change, saving, error, restart, guard } = useDispatchDraft(scope, `draft:policy:${data.snapshot.case.id}`, initial, parse)
  const stale = draft.policy.revision !== data.policy.revision || draft.snapshot.case.revision !== data.snapshot.case.revision
  return <section className="countPanel"><h2>Ausgaberegeln</h2><p>Pflichtinhalt blockiert bei Fehlmenge. Empfohlener Inhalt benötigt eine bestätigte Warnung. Optionaler Inhalt wird als Hinweis angezeigt.</p>{error && <p role="alert">{error}</p>}{stale && <p role="alert"><button disabled={disabled} onClick={() => void restart()}>Mit aktuellem Stand neu beginnen</button> Die Vorlage wurde geändert. Gespeicherter Entwurf bezieht sich auf einen älteren Stand.</p>}
    <label>Case-Typ<input disabled={disabled || !!error} value={draft.case_type} maxLength={255} onChange={e => change({ ...draft, case_type: e.target.value })} /></label>
    <table><thead><tr><th>Artikel</th><th>Soll</th><th>Regel</th></tr></thead><tbody>{draft.snapshot.items.map(item => <tr key={item.equipment_id}><td>{item.name}</td><td>{item.quantity}</td><td><select aria-label={`Regel ${item.name}`} disabled={disabled || !!error} value={draft.items.find(i => i.equipment_id === item.equipment_id)?.requirement_level || 'mandatory'} onChange={e => change({ ...draft, items: draft.snapshot.items.map(i => ({ equipment_id: i.equipment_id, requirement_level: i.equipment_id === item.equipment_id ? e.target.value as RequirementLevel : draft.items.find(p => p.equipment_id === i.equipment_id)?.requirement_level || 'mandatory' })) })}>{Object.entries(requirementLabels).map(([key, text]) => <option key={key} value={key}>{text}</option>)}</select></td></tr>)}</tbody></table>
    <button disabled={disabled || !!error || saving > 0 || stale || !draft.case_type.trim()} onClick={() => void run(() => caseDispatchCommands.send(scope, { action: 'policy', target: draft.policy.case_id, before: null, snapshot: draft.snapshot, policy: draft.policy, stocks: [], draft: guard() }, { expected_revision: draft.policy.revision, expected_case_revision: draft.snapshot.case.revision, case_type: draft.case_type.trim(), items: draft.items }))}>Ausgaberegeln speichern</button>
  </section>
}
