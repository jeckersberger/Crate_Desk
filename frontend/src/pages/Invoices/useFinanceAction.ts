import type { AxiosResponse } from 'axios'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { saveBlobResponse } from '../../services/download'
import { isConflict, wireError } from '../../services/moduleWire'
import { toast } from '../../utils/toasts'

interface FinanceAction<T, V> {
  run: (value: V) => Promise<T>
  /** Erfolgsmeldung; erscheint erst nach bestätigter Serverantwort. */
  done: string | ((result: T) => string)
  failed: string
  after?: (result: T) => void
  /** Weitere Daten, die sich durch die Aktion ändern. */
  refresh?: string[]
}

/** Schreibende Aktion: meldet das Ergebnis und lädt alle Finanzdaten neu. */
export function useFinanceAction<T, V = void>({ run, done, failed, after, refresh = [] }: FinanceAction<T, V>) {
  const client = useQueryClient()
  const reload = () => Promise.all(['finance', ...refresh].map(key => client.invalidateQueries({ queryKey: [key] })))
  return useMutation({
    mutationFn: run,
    onSuccess: async result => {
      toast.success(typeof done === 'string' ? done : done(result))
      after?.(result)
      await reload()
    },
    onError: error => {
      toast.error(failed, wireError(error))
      if (isConflict(error) || refresh.length > 0) void reload()
    },
  })
}

export function useDownload(failed = 'Datei konnte nicht geladen werden') {
  return useMutation({
    mutationFn: async ({ load, name }: { load: () => Promise<AxiosResponse<Blob>>; name: string }) => saveBlobResponse(await load(), name),
    onError: error => { toast.error(failed, wireError(error)) },
  })
}
