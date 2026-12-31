import { DEFAULT_MODULES, MODULES } from '../../../config/modules'
import type { ConfigValue } from '../../../services/configValues'
import { useModuleStore } from '../../../stores/moduleStore'
import { SaveFooter, SettingPage } from '../SettingPage'
import { useSetting } from '../useSetting'
import '../Settings.scss'

/** Never configured means that only opt-in modules are hidden. */
const readModules = (raw: ConfigValue): string[] => Array.isArray(raw) ? raw.filter((id): id is string => typeof id === 'string') : DEFAULT_MODULES

export default function ModulesPage() {
  const setVisible = useModuleStore(state => state.setEnabledModules)
  const { form: enabled, change, save, loading, loadError, reload } = useSetting<string[]>('modules.enabled', readModules, ids => ids)
  return (
    <SettingPage title="Module" intro="Blendet Bereiche in der Navigation für alle Benutzer ein oder aus." loading={loading} loadError={loadError} reload={reload}>
      {enabled && <>
        <div className="sp-card">
          {MODULES.map(({ id, name, description }) => (
            <label key={id} className="sp-toggle">
              <div className="sp-toggle__label"><strong>{name}</strong><span>{description}</span></div>
              <input type="checkbox" checked={enabled.includes(id)} onChange={event => change(event.target.checked ? [...enabled, id] : enabled.filter(item => item !== id))} />
            </label>
          ))}
          {!enabled.includes('webshop') && <p>Webshop: Ausblenden schließt einen geöffneten Shop nicht. Das geht unter Webshop → Einstellungen.</p>}
          <p>Daten bleiben beim Ausblenden erhalten, und die Seiten sind über ihre Adresse weiter erreichbar. Was jemand darf, regeln die Rollen.</p>
        </div>
        <SaveFooter save={save} onSave={() => save.mutate(enabled, { onSuccess: setVisible })} />
      </>}
    </SettingPage>
  )
}
