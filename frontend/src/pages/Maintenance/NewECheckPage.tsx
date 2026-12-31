import { useNavigate, useSearchParams } from 'react-router-dom'
import { ECheckFlow } from './ECheckFlow'
import { PageHead } from './maintenanceViews'
import '../../styles/modulePage.scss'
import './Maintenance.scss'

export default function NewECheckPage() {
  const navigate = useNavigate()
  const [params] = useSearchParams()
  return (
    <div className="module-ui">
      <PageHead title="E-Check erfassen" back={{ to: '/maintenance', label: 'Wartung' }} hint="Elektrische Prüfung eines Geräts protokollieren" />
      <div className="module-card"><ECheckFlow equipmentId={params.get('equipment') ?? ''} onClose={() => navigate('/maintenance')} /></div>
    </div>
  )
}
