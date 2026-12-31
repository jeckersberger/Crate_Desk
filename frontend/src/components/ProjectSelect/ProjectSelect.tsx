import { projectApi } from '../../services/api'
import { SearchPicker } from '../SearchPicker/SearchPicker'

export interface ProjectChoice { id: string; name: string; start_date?: string; end_date?: string; start_at?: string | null; end_at?: string | null; venue_name?: string; venue_address?: string }

interface ProjectSelectProps {
  id: string
  label: string
  value: ProjectChoice | null
  onChange: (project: ProjectChoice | null) => void
  /** Text der leeren Auswahl, etwa in Filtern „Alle Projekte“. */
  placeholder?: string
}

const findProjects = (search: string, signal: AbortSignal): Promise<{ items: ProjectChoice[]; total: number }> => projectApi.list(1, 50, { search, signal })

export function ProjectSelect({ placeholder = 'Kein Projekt – tippen zum Suchen', ...props }: ProjectSelectProps) {
  return <SearchPicker {...props} placeholder={placeholder} source={['project-select']} search={findProjects} />
}
