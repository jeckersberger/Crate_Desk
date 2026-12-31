import { useMutation, useQueries, useQuery, useQueryClient } from '@tanstack/react-query'
import { configValues } from '../../services/configValues'
import { usePermissions } from '../../services/roles'
import { useAuthStore } from '../../stores/authStore'
import { useModuleVisible } from '../../stores/moduleStore'
import { asObject } from '../Settings/configObject'
import { SETUP_STEPS, type SetupStep } from './setupSteps'

const KEY = 'setup.guide'
/** skipped: Schritte, die diese Firma nicht braucht. hidden: kein Hinweis mehr auf der Startseite. */
export interface GuideChoice { skipped: string[]; hidden: boolean }
export type StepState = 'done' | 'open' | 'skipped' | 'checking' | 'unknown'
export interface GuideStep extends SetupStep { state: StepState }

const read = (raw: Parameters<typeof asObject>[0]): GuideChoice => {
  const value = asObject(raw)
  return { skipped: Array.isArray(value.skipped) ? value.skipped.filter((id): id is string => typeof id === 'string') : [], hidden: value.hidden === true }
}

/** Stand der Einrichtung. Mit notice wird nur geprüft, solange der Hinweis nicht ausgeblendet ist. */
export function useSetupGuide(notice = false) {
  const client = useQueryClient(), session = useAuthStore(state => state.sessionId)
  const permissions = usePermissions(), visible = useModuleVisible()
  const wanted = notice ? permissions.admin : permissions.manage
  const choice = useQuery({ queryKey: ['config', KEY, session], queryFn: async () => read(await configValues.get(KEY)), enabled: wanted, retry: false })
  const steps = SETUP_STEPS.filter(step => visible(step.module) && (!step.visible || step.visible(permissions)) && !(notice && step.group === 'extra'))
  const active = wanted && !!choice.data && !(notice && choice.data.hidden)
  const checks = useQueries({ queries: steps.map(step => ({
    queryKey: ['setup-guide', session, step.id], queryFn: step.check, enabled: active && !choice.data!.skipped.includes(step.id), staleTime: notice ? 5 * 60_000 : 0, retry: false,
  })) })
  const save = useMutation({
    mutationFn: async (change: Partial<GuideChoice>) => { const next = { ...choice.data!, ...change }; await configValues.set(KEY, next); return next },
    onSuccess: next => client.setQueryData(['config', KEY, session], next),
  })
  const rows: GuideStep[] = steps.map((step, index) => ({
    ...step, state: choice.data?.skipped.includes(step.id) ? 'skipped' : checks[index].error ? 'unknown' : checks[index].data === undefined ? 'checking' : checks[index].data ? 'done' : 'open',
  }))
  const counted = rows.filter(step => step.group !== 'extra' && step.state !== 'skipped')
  return {
    rows, save, choice: choice.data, error: choice.error, canSkip: permissions.admin, allowed: wanted,
    ready: active && rows.every(step => step.state !== 'checking'),
    done: counted.filter(step => step.state === 'done').length, total: counted.length,
    next: rows.find(step => step.group !== 'extra' && step.state === 'open'),
    recheck: () => { void choice.refetch(); void client.invalidateQueries({ queryKey: ['setup-guide', session] }) },
  }
}
