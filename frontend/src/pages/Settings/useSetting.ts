import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { configValues, type ConfigValue } from '../../services/configValues'

/**
 * Loads one company setting into a form. Saving stays impossible until the
 * stored value is known, so a failed read can never overwrite it with blanks.
 */
export function useSetting<T>(key: string, read: (value: ConfigValue) => T, write: (form: T) => ConfigValue) {
  const queryClient = useQueryClient()
  const queryKey = ['config', key]
  const [draft, setDraft] = useState<T | null>(null)
  const stored = useQuery({ queryKey, queryFn: () => configValues.get(key) })
  const form = draft ?? (stored.data === undefined ? null : read(stored.data))
  const save = useMutation({
    mutationFn: async (next: T) => { await configValues.set(key, write(next)); return next },
    onSuccess: next => { queryClient.setQueryData(queryKey, write(next)); setDraft(null) },
  })
  const change = (next: T) => { save.reset(); setDraft(next) }
  return { form, change, save, loading: stored.isLoading, loadError: stored.data === undefined ? stored.error : null, reload: () => void stored.refetch() }
}
