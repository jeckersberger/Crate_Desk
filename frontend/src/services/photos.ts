import { api } from './api'
import { assertAuthSession, captureAuthSession } from './authSession'
import { wireReader, wireRequest } from './moduleWire'

export type PhotoOwner = 'equipment' | 'equipment_type'
export interface Photo { id: string; position: number; shop_visible: boolean; width: number; height: number }

/** Der Dienst nimmt höchstens zwanzig Megabyte an und prüft den Inhalt selbst. */
export const MAX_PHOTO_BYTES = 20 * 1024 * 1024
export const MAX_PHOTOS = 20
export const PHOTO_TYPES = ['image/jpeg', 'image/png', 'image/webp']
export const photoKey = ['photos'] as const

const PHOTOS = '/api/v1/photos'
const what = 'Fotos'

function parsePhoto(value: unknown): Photo {
  const r = wireReader(value, what)
  return { id: r.id('id'), position: r.number('position'), shop_visible: r.flag('shop_visible'), width: r.number('width'), height: r.number('height') }
}
const parsePhotos = (value: unknown): Photo[] => {
  if (!Array.isArray(value)) throw new Error('Die Fotos konnten nicht gelesen werden. Bitte neu laden.')
  return value.map(parsePhoto)
}

export function photoProblem(file: File): string {
  if (!PHOTO_TYPES.includes(file.type)) return 'Bitte ein Foto im Format JPEG, PNG oder WebP auswählen.'
  if (file.size > MAX_PHOTO_BYTES) return 'Das Foto ist größer als 20 MB.'
  return ''
}

export const photoApi = {
  list: async (owner: PhotoOwner, id: string) => parsePhotos((await api.get<unknown>(PHOTOS, { params: { reference_type: owner, reference_id: id } })).data),
  async upload(owner: PhotoOwner, id: string, file: File): Promise<Photo> {
    const form = new FormData()
    form.append('reference_type', owner)
    form.append('reference_id', id)
    form.append('file', file)
    return parsePhoto((await api.post<unknown>(PHOTOS, form, { headers: { 'Content-Type': 'multipart/form-data' } })).data)
  },
  image: async (id: string, version: 'large' | 'thumbnail', signal?: AbortSignal): Promise<Blob> => {
    const { data } = await api.get<unknown>(`${PHOTOS}/${id}/${version}`, { responseType: 'blob', signal })
    if (!(data instanceof Blob) || data.type !== 'image/jpeg') throw new Error('Das Foto konnte nicht geladen werden.')
    return data
  },
  /** Das erste Foto ist das Titelbild. */
  reorder: (owner: PhotoOwner, id: string, photos: string[]) => wireRequest('put', `${PHOTOS}/order`, parsePhotos, { reference_type: owner, reference_id: id, photo_ids: photos }),
  showInShop: (id: string, visible: boolean) => wireRequest('patch', `${PHOTOS}/${id}`, parsePhoto, { shop_visible: visible }),
  remove: async (id: string) => { await api.delete(`${PHOTOS}/${id}`) },
}

// --- Titelbilder: Alle Zeilen einer Liste fragen einzeln, gesendet wird eine Anfrage. ---

interface Waiting { owner: PhotoOwner; id: string; resolve: (photo: string | null) => void; reject: (error: unknown) => void }
const BATCH = 100
let waiting: Waiting[] = []

async function loadCovers(batch: Waiting[]) {
  const ids = (owner: PhotoOwner) => [...new Set(batch.filter(item => item.owner === owner).map(item => item.id))].join(',') || undefined
  try {
    const session = captureAuthSession()
    const { data } = await api.get<unknown>(`${PHOTOS}/covers`, { params: { equipment: ids('equipment'), types: ids('equipment_type') }, authSession: session })
    assertAuthSession(session)
    if (!Array.isArray(data)) throw new Error('Die Titelbilder konnten nicht gelesen werden.')
    const covers = new Map(data.map((row: unknown) => {
      const r = wireReader(row, what)
      return [`${r.text('reference_type')}:${r.id('reference_id')}`, r.id('photo_id')]
    }))
    batch.forEach(item => item.resolve(covers.get(`${item.owner}:${item.id}`) ?? null))
  } catch (error) { batch.forEach(item => item.reject(error)) }
}

function flush() {
  const all = waiting
  waiting = []
  for (let start = 0; start < all.length; start += BATCH) void loadCovers(all.slice(start, start + BATCH))
}

function cover(owner: PhotoOwner, id: string): Promise<string | null> {
  return new Promise((resolve, reject) => {
    if (!waiting.length) setTimeout(flush, 20)
    waiting.push({ owner, id, resolve, reject })
  })
}

/** Kennung des Titelbilds; ohne eigenes Foto gilt das des Gerätetyps. */
export async function coverPhoto(equipmentId?: string, typeId?: string): Promise<string | null> {
  const [own, type] = await Promise.all([equipmentId ? cover('equipment', equipmentId) : null, typeId ? cover('equipment_type', typeId) : null])
  return own ?? type
}
