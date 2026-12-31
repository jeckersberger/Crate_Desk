import { equipmentChoiceLimit } from '../services/projectRental'

/** Hinweis unter Auswahlfeldern, deren Trefferliste nach equipmentChoiceLimit Einträgen endet. */
export function EquipmentChoiceHint({ count }: { count?: number }) {
  if (!count || count < equipmentChoiceLimit) return null
  return <p role="status">Es werden höchstens {equipmentChoiceLimit} Treffer angezeigt. Bitte die Suche verfeinern, falls das Gerät fehlt.</p>
}
