import type { Page } from '@playwright/test'
import { equipment, equipmentRow, project, projectRow, serve, tenant, type Reply, type Row } from './core.fixture'

export { equipment, project }
export const type = '11111111-1111-4111-8111-111111111111'
export const cable = '22222222-2222-4222-8222-222222222222'
export const stand = '44444444-4444-4444-8444-444444444444'
export const photoId = (n: number) => `aaaaaaaa-aaaa-4aaa-8aaa-${String(n).padStart(12, '0')}`
export const accessory = (id: string, name: string, over: Row = {}): Row => ({ equipment_id: id, name, sku: '', kind: 'device', unit: 'Stück', is_active: true, quantity: 1, required: true, ...over })

interface Options {
  role?: string; modules?: string[] | null; photos?: Row[]; typePhotos?: boolean; accessories?: Row[]
  /** Antwortet auf Zuweisungen zu einem Projekt; ohne Angabe gelingt jede. */
  allocate?: (equipmentId: string) => { status: number; message: string } | undefined
  rows?: Row[]
}
export const photoRow = (n: number, over: Row = {}): Row => ({ id: photoId(n), position: n - 1, shop_visible: false, width: 1600, height: 1200, created_at: '2026-12-01T12:00:00Z', ...over })

/** Dienstantworten für Fotos, Dateien, Zubehör und Zuweisungen; Änderungen bleiben für die Seite bestehen. */
export async function photoFixture(page: Page, options: Options = {}) {
  let photos = options.photos ?? []
  let accessories = options.accessories ?? []
  const files: Row[] = [], covers: URLSearchParams[] = [], images: string[] = [], uploads: string[] = []
  const rows = options.rows ?? [equipmentRow({ equipment_type_id: type }), equipmentRow({ id: cable, name: 'Netzkabel 5 m', sku: 'KABEL' }), equipmentRow({ id: stand, name: 'Stativ', sku: 'STATIV' })]
  const jpeg = Buffer.from(await colourful(page), 'base64')
  const writes = await serve(page, ({ method, path, query, body }, reply: Reply) => {
    const post = reply.route.request().postData() ?? ''
    if (path === '/api/v1/config/modules.enabled' && options.modules !== undefined) return reply.ok({ key: 'modules.enabled', value: options.modules ?? {} })
    if (path === '/api/v1/photos/covers') {
      covers.push(query)
      const own = photos.length && query.get('equipment')?.split(',').includes(equipment) ? [{ reference_type: 'equipment', reference_id: equipment, photo_id: photos[0].id }] : []
      const typed = options.typePhotos && query.get('types')?.split(',').includes(type) ? [{ reference_type: 'equipment_type', reference_id: type, photo_id: photoId(99) }] : []
      return reply.ok([...own, ...typed])
    }
    const image = path.match(/^\/api\/v1\/photos\/([^/]+)\/(large|thumbnail)$/)
    if (image) { images.push(`${image[1]}/${image[2]}`); return reply.route.fulfill({ body: jpeg, headers: { 'Content-Type': 'image/jpeg' } }) }
    if (path === '/api/v1/photos/order') { photos = (body!.photo_ids as string[]).map((id, position) => ({ ...photos.find(photo => photo.id === id)!, position })); return reply.ok(photos) }
    if (path === '/api/v1/photos' && method === 'GET') return reply.ok(query.get('reference_type') === 'equipment' ? photos : options.typePhotos ? [photoRow(99, { position: 0 })] : [])
    if (path === '/api/v1/photos') {
      uploads.push(post)
      if (post.includes('kaputt.jpg')) return reply.fail(400, 'Die Datei ist kein lesbares Bild.')
      const row = photoRow(photos.length + 1); photos = [...photos, row]; return reply.ok(row, 201)
    }
    if (path.startsWith('/api/v1/photos/')) {
      const id = path.split('/').pop()
      if (method === 'DELETE') { photos = photos.filter(photo => photo.id !== id); return reply.route.fulfill({ status: 204 }) }
      photos = photos.map(photo => photo.id === id ? { ...photo, ...body } : photo)
      return reply.ok(photos.find(photo => photo.id === id))
    }
    if (path === '/api/v1/attachments' && method === 'POST') {
      uploads.push(post)
      const label = post.match(/name="label"\r\n\r\n(.*)\r\n/)?.[1], file_name = post.match(/filename="(.*?)"/)?.[1]
      const row = { id: photoId(500 + files.length), tenant_id: tenant, reference_type: 'equipment', reference_id: equipment, file_name, file_size: 2048, mime_type: 'application/pdf', has_content: true, created_at: '2026-12-01T12:00:00Z', ...(label ? { label } : {}) }
      files.push(row); return reply.ok(row, 201)
    }
    if (path === '/api/v1/attachments') return reply.ok(files)
    if (path.endsWith('/accessories/offer')) return reply.ok(path.includes(equipment) ? accessories : [])
    if (path.endsWith('/accessories')) return reply.ok(accessories)
    const link = path.match(/\/accessories\/([^/]+)$/)
    if (link) {
      if (link[1] === stand && method === 'PUT') return reply.fail(409, 'Das geht nicht: „Stativ“ hat dieses Gerät selbst als Zubehör.')
      accessories = accessories.filter(row => row.equipment_id !== link[1])
      if (method === 'PUT') accessories = [...accessories, accessory(link[1], String(rows.find(row => row.id === link[1])?.name), body!)]
      return reply.ok(accessories)
    }
    if (path === '/api/v1/equipment' && method === 'GET') { const search = (query.get('search') ?? '').toLowerCase(); return reply.page(rows.filter(row => String(row.name).toLowerCase().includes(search))) }
    if (path === '/api/v1/equipment-types') return reply.page([{ id: type, tenant_id: tenant, name: 'LED PAR', manufacturer: 'Muster', model: 'P1', default_daily_rate: 0, created_at: '2026-12-01T12:00:00Z', updated_at: '2026-12-01T12:00:00Z' }])
    const item = rows.find(row => path === `/api/v1/equipment/${row.id}`)
    if (item && method === 'GET') return reply.ok(item)
    if (path === `/api/v1/projects/${project}`) return reply.ok(projectRow())
    if (path === `/api/v1/projects/${project}/equipment` && method === 'POST') {
      const id = String(body!.equipment_id), problem = options.allocate?.(id)
      if (problem) return reply.fail(problem.status, problem.message)
      return reply.ok({ id: photoId(900), project_id: project, equipment_id: id, quantity: body!.quantity, checked_out: 0, returned: 0, returned_damaged: 0, outstanding: 0, status: 'planned' }, 201)
    }
    return undefined
  }, options.role)
  return { writes, covers, images, uploads, photos: () => photos }
}

/** Ein echtes JPEG aus dem Browser, damit die Seite es wirklich zeichnet. */
const colourful = (page: Page) => page.evaluate(() => {
  const canvas = document.createElement('canvas'); canvas.width = 320; canvas.height = 240
  const pen = canvas.getContext('2d')!, light = pen.createLinearGradient(0, 0, 320, 240)
  light.addColorStop(0, '#2563eb'); light.addColorStop(1, '#f59e0b')
  pen.fillStyle = light; pen.fillRect(0, 0, 320, 240); pen.fillStyle = '#111'; pen.fillRect(110, 60, 100, 130)
  return canvas.toDataURL('image/jpeg', 0.9).split(',')[1]
})
