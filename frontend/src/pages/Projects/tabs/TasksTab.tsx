import type { Project } from '../../../types/project'
import { TaskBoard } from '../../Tasks/TaskBoard'
import '../../../styles/modulePage.scss'

export function TasksTab({ project }: { project: Project }) {
  return <div className="module-ui finance-ui"><TaskBoard project={{ id: project.id, name: project.name }} /></div>
}
