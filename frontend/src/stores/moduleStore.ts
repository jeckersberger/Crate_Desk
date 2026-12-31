import { create } from 'zustand'
import { MODULES, type ModuleId } from '../config/modules'

interface ModuleStore {
  /** null: never configured or not readable, so only opt-in modules are hidden. */
  enabledModules: string[] | null
  setEnabledModules: (modules: string[] | null) => void
}

export const useModuleStore = create<ModuleStore>(set => ({
  enabledModules: null,
  setEnabledModules: modules => set({ enabledModules: modules }),
}))

const visible = (enabled: string[] | null, moduleId: ModuleId | undefined) =>
  !moduleId || (enabled ? enabled.includes(moduleId) : !MODULES.some(module => module.id === moduleId && module.optIn))

export const moduleVisible = (moduleId: ModuleId) => visible(useModuleStore.getState().enabledModules, moduleId)

export function useModuleVisible(): (moduleId: ModuleId | undefined) => boolean {
  const enabled = useModuleStore(state => state.enabledModules)
  return moduleId => visible(enabled, moduleId)
}
