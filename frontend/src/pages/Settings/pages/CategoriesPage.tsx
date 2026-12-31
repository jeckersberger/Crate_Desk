import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Plus, Tags, Trash2 } from 'lucide-react'
import EmptyState from '../../../components/EmptyState/EmptyState'
import { INDUSTRY_PROFILES, type CategoryProposal, type ReadingKind } from '../../../config/industryProfiles'
import { original } from '../../../i18n/runtime'
import { categoryApi } from '../../../services/api'
import { apiErrorMessage } from '../../../services/apiError'
import { configValues } from '../../../services/configValues'
import { READING_KINDS } from '../../../services/condition'
import { INDUSTRY_KEY, readIndustry } from '../../../services/industry'
import { usePermissions } from '../../../services/roles'
import type { Category } from '../../../types/equipment'
import { SettingPage } from '../SettingPage'
import '../Settings.scss'

const NEW_CATEGORY = { name: '', icon: '', color: '#6366f1' }

export default function CategoriesPage() {
  const queryClient = useQueryClient()
  const { admin, manage } = usePermissions()
  const [form, setForm] = useState<typeof NEW_CATEGORY | null>(null)
  const list = useQuery<Category[]>({ queryKey: ['categories'], queryFn: () => categoryApi.list() })
  const industry = useQuery({ queryKey: ['config', INDUSTRY_KEY], queryFn: () => configValues.get(INDUSTRY_KEY) })
  const categories = Array.isArray(list.data) ? list.data : []
  const refresh = () => queryClient.invalidateQueries({ queryKey: ['categories'] })

  const profile = INDUSTRY_PROFILES[readIndustry(industry.data).id]
  const known = new Set(categories.map(category => category.name.toLowerCase()))
  const suggestions = (profile?.categories ?? []).filter(({ name }) => !known.has(name.toLowerCase()) && !known.has(original(name).toLowerCase()))

  const create = useMutation({ mutationFn: (input: typeof NEW_CATEGORY) => categoryApi.create({ name: input.name.trim(), icon: input.icon.trim(), color: input.color }), onSuccess: () => setForm(null), onSettled: refresh })
  const createSuggested = useMutation({
    mutationFn: async (proposals: CategoryProposal[]) => {
      for (const { name, readings, clean } of proposals) await categoryApi.create({ name, icon: '', color: NEW_CATEGORY.color, reading_kinds: readings, clean_after_return: clean })
    },
    onSettled: refresh,
  })
  const remove = useMutation({ mutationFn: (category: Category) => categoryApi.delete(category.id), onSettled: refresh })
  const rules = useMutation({
    mutationFn: ({ id, ...input }: { id: string; reading_kinds?: string[]; clean_after_return?: boolean }) => categoryApi.update(id, input),
    onSettled: async () => { await Promise.all([refresh(), queryClient.invalidateQueries({ queryKey: ['readings'] }), queryClient.invalidateQueries({ queryKey: ['project-readings'] })]) },
  })
  const toggle = (category: Category, kind: string) => {
    const known = category.reading_kinds ?? []
    rules.mutate({ id: category.id, reading_kinds: known.includes(kind) ? known.filter(entry => entry !== kind) : [...known, kind] })
  }
  const failure = rules.error ?? create.error ?? createSuggested.error ?? remove.error

  return (
    <SettingPage title="Kategorien" intro="Kategorien ordnen das Equipment." loading={list.isLoading} loadError={list.data ? null : list.error} reload={() => void list.refetch()}>
      {failure && <p className="sp-msg--error" role="alert">{apiErrorMessage(failure, 'Die Änderung wurde nicht gespeichert.')}</p>}
      {manage && !form && <div style={{ marginBottom: 'var(--spacing-4)' }}><button type="button" className="sp-btn sp-btn--primary" onClick={() => setForm(NEW_CATEGORY)}><Plus size={16} />Neue Kategorie</button></div>}
      {form && (
        <form className="sp-card" onSubmit={event => { event.preventDefault(); if (form.name.trim()) create.mutate(form) }}>
          <h3 className="sp-card__title">Neue Kategorie</h3>
          <div className="sp-grid" style={{ gridTemplateColumns: '1fr 100px 60px' }}>
            <div className="sp-field"><label className="sp-label" htmlFor="category-name">Name</label><input id="category-name" className="sp-input" value={form.name} onChange={event => setForm({ ...form, name: event.target.value })} placeholder="z. B. Beleuchtung" /></div>
            <div className="sp-field"><label className="sp-label" htmlFor="category-icon">Symbol</label><input id="category-icon" className="sp-input" value={form.icon} onChange={event => setForm({ ...form, icon: event.target.value })} /></div>
            <div className="sp-field"><label className="sp-label" htmlFor="category-color">Farbe</label><input id="category-color" type="color" value={form.color} onChange={event => setForm({ ...form, color: event.target.value })} style={{ width: '100%', height: 38, border: 'none', borderRadius: 'var(--radius-md)', cursor: 'pointer' }} /></div>
          </div>
          <div className="sp-footer" style={{ marginTop: 'var(--spacing-3)' }}>
            <button type="button" className="sp-btn sp-btn--secondary" onClick={() => setForm(null)}>Abbrechen</button>
            <button type="submit" className="sp-btn sp-btn--primary" disabled={create.isPending || !form.name.trim()}>{create.isPending ? 'Wird angelegt…' : 'Anlegen'}</button>
          </div>
        </form>
      )}
      {manage && suggestions.length > 0 && (
        <div className="sp-card">
          <h3 className="sp-card__title">Vorschläge für {profile.label}</h3>
          <p>{suggestions.map(category => category.name).join(', ')}. Sinnvolle Zählerstände und die Reinigung sind gleich mit eingestellt.</p>
          <button type="button" className="sp-btn sp-btn--secondary" onClick={() => createSuggested.mutate(suggestions)} disabled={createSuggested.isPending}>{createSuggested.isPending ? 'Wird angelegt…' : `${suggestions.length} Kategorien anlegen`}</button>
        </div>
      )}
      <p>Zählerstände werden bei Ausgabe und Rückgabe abgefragt, zum Beispiel für Bagger oder Fahrzeuge. Mit „Reinigen“ bleibt zurückgegebenes Material gesperrt, bis es unter „Lager → Reinigung“ als sauber gemeldet ist.</p>
      <div className="sp-card" style={{ padding: 0, overflowX: 'auto' }}>
        {categories.length === 0 ? (
          <EmptyState icon={Tags} title="Keine Kategorien vorhanden" description="Mit Kategorien lässt sich das Equipment ordnen und filtern." compact />
        ) : (
          <table className="sp-table">
            <thead><tr><th>Name</th><th>Zählerstände</th><th>Nach Rückgabe</th><th style={{ width: 60 }} aria-label="Aktionen"></th></tr></thead>
            <tbody>{categories.map(category => (
              <tr key={category.id}>
                <td>{category.color && <span style={{ display: 'inline-block', width: 12, height: 12, marginRight: 8, borderRadius: '50%', backgroundColor: category.color }} />}{category.icon} {category.name}</td>
                <td><div className="sp-checks">{(Object.keys(READING_KINDS) as ReadingKind[]).map(kind => (
                  <label key={kind}><input type="checkbox" aria-label={`${READING_KINDS[kind]} für ${category.name}`} checked={category.reading_kinds?.includes(kind) ?? false} disabled={!manage || rules.isPending} onChange={() => toggle(category, kind)} />{READING_KINDS[kind]}</label>
                ))}</div></td>
                <td><div className="sp-checks"><label><input type="checkbox" aria-label={`Reinigen nach Rückgabe für ${category.name}`} checked={category.clean_after_return ?? false} disabled={!manage || rules.isPending} onChange={() => rules.mutate({ id: category.id, clean_after_return: !category.clean_after_return })} />Reinigen</label></div></td>
                <td>{admin && (
                  <button type="button" onClick={() => { if (window.confirm(`Kategorie „${category.name}“ wirklich löschen?`)) remove.mutate(category) }} disabled={remove.isPending} aria-label={`Kategorie ${category.name} löschen`} style={{ background: 'none', border: 'none', cursor: 'pointer', color: 'var(--color-danger, #ef4444)', padding: 4 }}><Trash2 size={14} /></button>
                )}</td>
              </tr>
            ))}</tbody>
          </table>
        )}
      </div>
    </SettingPage>
  )
}
