/** Prüfzahl, die beide Firmen am Telefon vergleichen. */
export function CheckNumber({ value, large = false }: { value: string; large?: boolean }) {
  return (
    <div className={`partner-check ${large ? 'partner-check--large' : ''}`}>
      <span className="module-hint">Prüfzahl</span>
      <strong>{value}</strong>
      <span className="module-hint">Am Telefon vergleichen: Beide Firmen müssen dieselbe Zahl sehen. Ist sie verschieden, sofort trennen.</span>
    </div>
  )
}
