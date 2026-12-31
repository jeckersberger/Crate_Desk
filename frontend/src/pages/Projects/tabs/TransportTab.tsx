import { Link } from 'react-router-dom'
import { Project } from '../../../types/project'
import { TourList } from '../../Transport/TourList'
import { useCanManageTransport } from '../../Transport/useTransport'
import '../../Transport/Transport.scss'
import '../ProjectDetail.scss'

export function TransportTab({ project }: { project: Project }) {
  const canManage = useCanManageTransport()
  return (
    <div className="transport-module">
      <div className="sectionHeader">
        <h3 className="sectionTitle">Transport</h3>
        {canManage && <Link className="btn btn--primary" to={`/transport/new-tour?project_id=${project.id}`}>Tour planen</Link>}
      </div>
      <TourList id="project-tours" projectId={project.id} initialStatus="" emptyText="Für dieses Projekt wurde noch keine Tour geplant." />
    </div>
  )
}
