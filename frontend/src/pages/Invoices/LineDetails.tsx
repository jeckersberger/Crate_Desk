import type { LineUsage } from '../../types/invoice'
import { durationText } from './lineSections'

/** Dauer und Inhalt klein unter der Beschreibung einer Position. */
export function LineDetails({ line }: { line: LineUsage }) {
  const duration = durationText(line)
  if (!duration && !line.contents) return null
  return (
    <small className="line-details">
      {duration && <span>Dauer: {duration}</span>}
      {line.contents && <span>{line.contents}</span>}
    </small>
  )
}
