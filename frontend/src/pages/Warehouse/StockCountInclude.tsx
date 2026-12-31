import { EquipmentChoiceHint } from '../../components/EquipmentChoiceHint'
import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { projectRental, rentalError } from '../../services/projectRental'
import { useAuthStore } from '../../stores/authStore'
export function StockCountInclude({ existing, disabled, include }: { existing: string[]; disabled: boolean; include: (id: string) => void }) {
  const session = useAuthStore(s => s.sessionId), [search, setSearch] = useState(''), [selected, setSelected] = useState('')
  const choices = useQuery({ queryKey: ['count-include', session, search], queryFn: () => projectRental.choices(search), retry: false })
  return <details className="countNoPrint"><summary>Weiteres Equipment in den Zählumfang aufnehmen</summary><fieldset disabled={disabled || !!choices.error || choices.isFetching}><label>Weiteres Equipment suchen<input value={search} onChange={e => setSearch(e.target.value)} /></label><label>Aufzunehmendes Equipment<select aria-label="Aufzunehmendes Equipment" value={selected} onChange={e => setSelected(e.target.value)}><option value="">Bitte auswählen</option>{choices.data?.filter(e => !existing.includes(e.id)).map(e => <option value={e.id} key={e.id}>{e.name}</option>)}</select></label><p>Für dieses Equipment wird ein neuer Sollstand an allen ausgewählten Lagerorten aufgenommen. Mengen anschließend ausdrücklich zählen.</p><button disabled={!selected || existing.includes(selected)} onClick={() => include(selected)}>Ausgewähltes Equipment aufnehmen</button></fieldset><EquipmentChoiceHint count={choices.data?.length} />{choices.error && <p role="alert">{rentalError(choices.error)}</p>}</details>
}
