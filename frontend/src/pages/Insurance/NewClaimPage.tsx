import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate, useSearchParams } from 'react-router-dom'
import EmptyState from '../../components/EmptyState/EmptyState'
import ErrorState from '../../components/ErrorState/ErrorState'
import { canManageInsurance, insuranceApi, insuranceError } from '../../services/insurance'
import { useAuthStore } from '../../stores/authStore'
import { toast } from '../../utils/toasts'
import { ClaimForm, type ClaimFormValues } from './ClaimForm'
import { claimTitle } from './insuranceViews'
import './Insurance.scss'

function NewClaimPage() {
  const navigate = useNavigate()
  const client = useQueryClient()
  const [params] = useSearchParams()
  const canEdit = canManageInsurance(useAuthStore(state => state.token))
  const policies = useQuery({ queryKey: ['insurance', 'policies'], queryFn: insuranceApi.listPolicies })
  const create = useMutation({
    mutationFn: ({ policyId, values }: { policyId: string; values: ClaimFormValues }) => insuranceApi.createClaim(policyId, { notes: '', ...values }),
    onSuccess: async claim => {
      toast.success('Schadensfall gemeldet', claimTitle(claim))
      await client.invalidateQueries({ queryKey: ['insurance'] })
      navigate(`/insurance/claims/${claim.id}`, { replace: true })
    },
  })

  return (
    <div className="insurance-page">
      <div className="page-header">
        <div>
          <h1 className="page-title">Schadensfall melden</h1>
          <p className="page-subtitle">Schaden erfassen und der passenden Police zuordnen</p>
        </div>
      </div>
      {!canEdit ? <ErrorState variant="permission" description="Schadensfälle können nur Administratoren und Manager melden." />
        : policies.isLoading ? <p role="status">Policen werden geladen…</p>
          : policies.error ? <ErrorState title="Policen konnten nicht geladen werden" description={insuranceError(policies.error)} onRetry={() => void policies.refetch()} />
            : !policies.data?.length ? <EmptyState title="Noch keine Police vorhanden" description="Ein Schadensfall gehört immer zu einer Police." actionLabel="Zu den Policen" onAction={() => navigate('/insurance')} />
              : (
                <section className="detail-card">
                  <ClaimForm policies={policies.data} initialPolicyId={params.get('policy') ?? ''} busy={create.isPending} serverError={create.error ? insuranceError(create.error) : undefined}
                    submitLabel="Schadensfall melden" onSubmit={(policyId, values) => create.mutate({ policyId, values })} onCancel={() => navigate(-1)} />
                </section>
              )}
    </div>
  )
}

export default NewClaimPage
