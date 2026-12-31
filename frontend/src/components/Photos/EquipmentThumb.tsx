import { useEffect, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Package } from 'lucide-react'
import { useBlobUrl } from '../../hooks/useBlobUrl'
import { coverPhoto, photoApi, photoKey } from '../../services/photos'
import { useAuthStore } from '../../stores/authStore'
import './Photos.scss'

/** Die Bytes hinter einer Fotokennung ändern sich nie, daher wird jedes Bild nur einmal geladen. */
export function usePhoto(id: string | null | undefined, version: 'large' | 'thumbnail', enabled = true) {
  const tenant = useAuthStore(state => state.tenantId)
  const image = useQuery({
    queryKey: [...photoKey, 'image', tenant, id, version], queryFn: ({ signal }) => photoApi.image(id!, version, signal),
    enabled: enabled && !!id, staleTime: Infinity, retry: false,
  })
  return { url: useBlobUrl(image.data), error: image.error, retry: () => void image.refetch() }
}

/** Erst Bilder nahe am sichtbaren Bereich laden. */
function useSeen<T extends Element>() {
  const ref = useRef<T>(null)
  const [seen, setSeen] = useState(false)
  useEffect(() => {
    if (seen || !ref.current) return
    if (!('IntersectionObserver' in window)) { setSeen(true); return }
    const observer = new IntersectionObserver(entries => { if (entries.some(entry => entry.isIntersecting)) setSeen(true) }, { rootMargin: '200px' })
    observer.observe(ref.current)
    return () => observer.disconnect()
  }, [seen])
  return { ref, seen }
}

interface EquipmentThumbProps { equipmentId?: string; typeId?: string; size?: 'sm' | 'md' | 'card' }

/** Kleines Titelbild neben dem Namen. Ohne Foto, beim Laden und bei Fehlern steht dort ein Symbol. */
export function EquipmentThumb({ equipmentId, typeId, size = 'sm' }: EquipmentThumbProps) {
  const tenant = useAuthStore(state => state.tenantId)
  const { ref, seen } = useSeen<HTMLSpanElement>()
  const cover = useQuery({ queryKey: [...photoKey, 'cover', tenant, equipmentId ?? '', typeId ?? ''], queryFn: () => coverPhoto(equipmentId, typeId), enabled: seen, retry: false })
  const { url } = usePhoto(cover.data, 'thumbnail', seen)
  return <span ref={ref} className={`equipment-thumb equipment-thumb--${size}`} aria-hidden>{url ? <img src={url} alt="" /> : <Package />}</span>
}
