import { useMutation, useQueryClient } from '@tanstack/react-query'
import { toast } from '../../utils/toasts'

/** Führt eine Änderung an Crew-Daten aus und lädt sie danach neu, auch nach einem Fehler. */
export function useCrewMutation<Input = void, Result = unknown>(mutationFn: (input: Input) => Promise<Result>, message: string, onDone?: (result: Result) => void) {
  const client = useQueryClient()
  return useMutation<Result, Error, Input>({
    mutationFn,
    onSuccess: result => { toast.success(message); onDone?.(result) },
    onSettled: () => client.invalidateQueries({ queryKey: ['crew'] }),
  })
}
