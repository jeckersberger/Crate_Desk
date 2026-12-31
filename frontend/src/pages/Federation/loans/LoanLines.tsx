import { isStaff, linesTotal, refKey, sameItem } from '../../../services/loans'
import { usePermissions } from '../../../services/roles'
import { refKinds, type LoanTerms, type OfferedItem } from '../../../types/loan'
import { spanText } from '../../../utils/berlinTime'
import { piecesText, priceText, quantityText } from './loanText'
import { loanWords } from './loanWords'

interface LoanLinesProps {
  title: string
  terms: LoanTerms
  /** Bisheriger Stand, um Änderungen zu zeigen. */
  before?: LoanTerms | null
  /** Freie Menge je Position beim Verleiher; null = nicht mehr freigegeben. */
  free?: (OfferedItem | null)[]
}

/** Zeitraum, Positionen und Preise eines Standes, eines Wunsches oder eines Vorschlags. */
export function LoanLines({ title, terms, before, free }: LoanLinesProps) {
  const { manage } = usePermissions(), words = loanWords(isStaff(terms))
  const total = linesTotal(terms), moved = before && (before.from !== terms.from || before.until !== terms.until)
  const gone = before?.lines.filter(line => !terms.lines.some(sameItem(line))) ?? []
  return (
    <section className="loan-lines" aria-label={title}>
      <h3>{title}</h3>
      <p>{spanText(terms.from, terms.until)}{moved && <small className="loan-before">bisher {spanText(before.from, before.until)}</small>}</p>
      {(terms.place || before?.place) && <p>Ort: {terms.place || 'nicht angegeben'}{before && (before.place ?? '') !== (terms.place ?? '') && <small className="loan-before">bisher {before.place || 'nicht angegeben'}</small>}</p>}
      <div className="module-table-wrap">
        <table className="module-table loan-table">
          <thead><tr><th>{words.item}</th><th className="is-number">Menge</th>{free && <th className="is-number">Frei</th>}{manage && <><th className="is-number">{words.unitPrice}</th><th className="is-number">Netto</th></>}</tr></thead>
          <tbody>
            {terms.lines.map((line, index) => {
              const old = before?.lines.find(sameItem(line)), item = free?.[index]
              return (
                <tr key={refKey(line)}>
                  <td>{line.name}<small>{[line.kind !== 'type' && line.kind !== 'staff' && refKinds[line.kind], piecesText(line)].filter(Boolean).join(' · ')}</small></td>
                  <td className="is-number" data-label="Menge">{quantityText(line)}{old && old.quantity !== line.quantity && <small>bisher {old.quantity}</small>}{before && !old && <small>neu</small>}</td>
                  {free && <td className="is-number" data-label="Frei">{item ? <span className={item.available < line.quantity ? 'is-warning' : undefined}>{item.available < line.quantity ? `nur ${item.available}` : 'ja'}</span> : <span className="is-warning">nicht freigegeben</span>}</td>}
                  {manage && <><td className="is-number" data-label={words.unitPrice}>{priceText(line.price)}{old && old.price !== line.price && <small>bisher {priceText(old.price)}</small>}</td>
                    <td className="is-number" data-label="Netto">{line.price === null ? '—' : priceText(line.price * line.quantity)}</td></>}
                </tr>
              )
            })}
            {gone.map(line => <tr key={refKey(line)}><td><s>{line.name}</s><small>entfällt</small></td><td className="is-number" data-label="Menge">0<small>bisher {line.quantity}</small></td>{free && <td />}{manage && <><td /><td /></>}</tr>)}
          </tbody>
        </table>
      </div>
      {manage && <p className="loan-total">{total === null ? 'Der Gesamtpreis steht noch nicht fest.' : <>Zusammen <strong>{priceText(total)}</strong> netto für den ganzen Zeitraum</>}</p>}
    </section>
  )
}
