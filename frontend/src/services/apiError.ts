import axios from 'axios'

/** Reads the German message of the backend error envelope, else the fallback. */
export function apiErrorMessage(error: unknown, fallback: string): string {
  if (axios.isAxiosError(error)) {
    const body: unknown = error.response?.data
    if (body && typeof body === 'object' && 'error' in body) {
      const detail = (body as { error: unknown }).error
      if (detail && typeof detail === 'object' && 'message' in detail && typeof detail.message === 'string' && detail.message) return detail.message
    }
    if (error.response?.status === 403) return 'Dafür fehlt Ihnen die Berechtigung.'
    if (!error.response) return `${fallback} Der Server ist nicht erreichbar.`
    return fallback
  }
  return error instanceof Error && error.message ? error.message : fallback
}
