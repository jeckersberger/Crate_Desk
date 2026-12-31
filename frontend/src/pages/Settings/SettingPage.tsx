import type { ReactNode } from 'react'
import type { UseMutationResult } from '@tanstack/react-query'
import { SkeletonCard } from '../../components/Skeleton/SkeletonLoader'
import { apiErrorMessage } from '../../services/apiError'

interface SettingPageProps { title: string; intro: string; loading: boolean; loadError: unknown; reload: () => void; children: ReactNode }

/** Frame of a settings page with its loading and error state. */
export function SettingPage({ title, intro, loading, loadError, reload, children }: SettingPageProps) {
  return (
    <div className="sp-page">
      <div className="sp-header"><h1>{title}</h1><p>{intro}</p></div>
      {loading ? <SkeletonCard count={2} /> : loadError ? (
        <div className="sp-card" role="alert">
          <p>{apiErrorMessage(loadError, 'Die Einstellung konnte nicht geladen werden.')}</p>
          <button type="button" className="sp-btn sp-btn--secondary" onClick={reload}>Erneut laden</button>
        </div>
      ) : children}
    </div>
  )
}

interface SaveFooterProps<T> { save: UseMutationResult<T, Error, T>; onSave: () => void; problem?: string }

export function SaveFooter<T>({ save, onSave, problem }: SaveFooterProps<T>) {
  return (
    <div className="sp-footer">
      {problem && <span className="sp-msg--error">{problem}</span>}
      {save.isSuccess && <span className="sp-msg--success" role="status">Gespeichert</span>}
      {save.isError && <span className="sp-msg--error" role="alert">{apiErrorMessage(save.error, 'Die Einstellung konnte nicht gespeichert werden.')}</span>}
      <button type="button" className="sp-btn sp-btn--primary" onClick={onSave} disabled={save.isPending || !!problem}>{save.isPending ? 'Wird gespeichert…' : 'Speichern'}</button>
    </div>
  )
}
