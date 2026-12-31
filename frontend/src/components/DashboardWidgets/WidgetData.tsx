import type { ReactNode } from 'react'
import type { UseQueryResult } from '@tanstack/react-query'
import { wireError } from '../../services/moduleWire'

interface WidgetDataProps<T> {
  query: UseQueryResult<T>
  failed: string
  /** Liefert den Hinweistext, wenn es nichts anzuzeigen gibt. */
  empty?: (data: T) => string | false
  children: (data: T) => ReactNode
}

/** Einheitliches Laden, Fehler und Leer der Kacheln; ein Fehler darf nie wie "0" aussehen. */
export function WidgetData<T>({ query, failed, empty, children }: WidgetDataProps<T>) {
  if (query.isPending) return <p className="widget-empty__text" role="status">Wird geladen…</p>
  if (query.isError) {
    return (
      <div className="widget-empty" role="alert">
        <p className="widget-empty__text">{failed}. {wireError(query.error)}</p>
        <button type="button" className="widget-link" onClick={() => void query.refetch()}>Erneut laden</button>
      </div>
    )
  }
  const hint = empty?.(query.data)
  return hint ? <div className="widget-empty"><p className="widget-empty__text">{hint}</p></div> : <>{children(query.data)}</>
}
