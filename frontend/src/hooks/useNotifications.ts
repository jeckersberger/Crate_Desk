import { useEffect, useRef, useCallback } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { notificationApi, parseNotification, type BackendNotification } from '../services/notification'
import { useNotificationStore, type Notification, type NotificationType } from '../stores/notificationStore'
import { useAuthStore } from '../stores/authStore'

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

/** Map backend notification type string to our local NotificationType. */
function mapType(backendType: string): NotificationType {
  switch (backendType) {
    case 'success': return 'success'
    case 'error': return 'error'
    case 'warning':
    case 'low_stock': return 'warning'
    default: return 'info'
  }
}

/** Convert a BackendNotification to the store's Notification shape. */
function toStoreNotification(bn: BackendNotification): Notification {
  return {
    id: bn.id,
    type: mapType(bn.type),
    title: bn.title,
    message: bn.message,
    timestamp: new Date(bn.created_at).getTime(),
    read: bn.is_read,
    duration: null, // Backend notifications are persistent (no auto-remove)
    referenceId: bn.reference_id,
    referenceType: bn.reference_type,
  }
}

// ---------------------------------------------------------------------------
// WebSocket reconnection config
// ---------------------------------------------------------------------------
const WS_INITIAL_DELAY = 1000
const WS_MAX_DELAY = 30000

// ---------------------------------------------------------------------------
// Hook
// ---------------------------------------------------------------------------

/**
 * useNotifications — connects the NotificationCenter to the backend.
 *
 * 1. Fetches the initial notification list via REST on mount.
 * 2. Opens a WebSocket to `/api/v1/notifications/ws` for real-time push.
 * 3. Falls back to polling every 30s when the WebSocket is unavailable.
 * 4. Exposes markRead / markAllRead that call the API and update local state.
 */
export function useNotifications() {
  const token = useAuthStore((s) => s.token)
  const isAuthenticated = useAuthStore((s) => s.isAuthenticated)
  const queryClient = useQueryClient()
  const wsRef = useRef<WebSocket | null>(null)
  const reconnectTimer = useRef<ReturnType<typeof setTimeout> | null>(null)
  const reconnectDelay = useRef(WS_INITIAL_DELAY)

  const {
    notifications,
    setNotifications,
    addBackendNotification,
    addNotification,
    markAsRead: storeMarkAsRead,
    markAllRead: storeMarkAllRead,
  } = useNotificationStore()

  // -----------------------------------------------------------------------
  // REST: initial fetch
  // -----------------------------------------------------------------------
  const { data: initialData } = useQuery({
    queryKey: ['notifications', 'list'],
    queryFn: () => notificationApi.list({ page: 1, per_page: 50 }),
    enabled: isAuthenticated,
    staleTime: 60_000,
  })

  // Seed store with backend data on first successful fetch
  useEffect(() => {
    if (!initialData) return
    const mapped = initialData.map(toStoreNotification)
    setNotifications(mapped)
  }, [initialData, setNotifications])

  // -----------------------------------------------------------------------
  // REST: unread count (polled as fallback, also keeps badge accurate)
  // -----------------------------------------------------------------------
  const { data: unreadCountData } = useQuery({
    queryKey: ['notifications', 'unread-count'],
    queryFn: () => notificationApi.unreadCount(),
    enabled: isAuthenticated,
    refetchInterval: 30_000,
  })

  // -----------------------------------------------------------------------
  // WebSocket: real-time push
  // -----------------------------------------------------------------------
  const connectWs = useCallback(() => {
    if (!token || !isAuthenticated) return

    // Clean up previous connection
    if (wsRef.current) {
      wsRef.current.onclose = null
      wsRef.current.close()
      wsRef.current = null
    }

    try {
      const ws = notificationApi.connect(token)
      wsRef.current = ws

      ws.onopen = () => {
        reconnectDelay.current = WS_INITIAL_DELAY
      }

      ws.onmessage = (event) => {
        try {
          const notification = toStoreNotification(parseNotification(JSON.parse(event.data)))
          addBackendNotification(notification)

          // Also show a transient toast for the new notification
          addNotification(notification.message, notification.type, {
            title: notification.title,
            duration: 5000,
          })

          // Invalidate unread count so badge updates immediately
          queryClient.invalidateQueries({ queryKey: ['notifications', 'unread-count'] })
          if (notification.referenceType === 'quote') queryClient.invalidateQueries({ queryKey: ['finance'] })
          if (notification.type === 'info' && notification.referenceType?.startsWith('mail')) {
            queryClient.invalidateQueries({ queryKey: ['mail'] })
            queryClient.invalidateQueries({ queryKey: ['badge-counts'] })
          }
          if (notification.referenceType === 'equipment' || notification.referenceType === 'low_stock') {
            queryClient.invalidateQueries({ queryKey: ['stock-list'] })
            queryClient.invalidateQueries({ queryKey: ['badge-counts'] })
          }
        } catch {
          // Ignore unparseable messages (e.g. pong frames)
        }
      }

      ws.onerror = () => {
        // onerror is always followed by onclose, so reconnect logic lives there.
      }

      ws.onclose = () => {
        wsRef.current = null
        // Reconnect with exponential backoff
        if (isAuthenticated) {
          reconnectTimer.current = setTimeout(() => {
            reconnectDelay.current = Math.min(reconnectDelay.current * 2, WS_MAX_DELAY)
            connectWs()
          }, reconnectDelay.current)
        }
      }
    } catch {
      // WebSocket construction can throw in restrictive environments
    }
  }, [token, isAuthenticated, addBackendNotification, addNotification, queryClient])

  useEffect(() => {
    connectWs()

    return () => {
      if (reconnectTimer.current) clearTimeout(reconnectTimer.current)
      if (wsRef.current) {
        // Without this, closing on logout or token change would reconnect with the old token.
        wsRef.current.onclose = null
        wsRef.current.close()
        wsRef.current = null
      }
    }
  }, [connectWs])

  // -----------------------------------------------------------------------
  // Actions: mark-read calls API then updates local store
  // -----------------------------------------------------------------------
  const markRead = useCallback(async (id: string) => {
    storeMarkAsRead(id)
    try {
      await notificationApi.markRead(id)
      queryClient.invalidateQueries({ queryKey: ['notifications', 'unread-count'] })
    } catch {
      // Optimistic update — if API fails the local state stays marked
    }
  }, [storeMarkAsRead, queryClient])

  const markAllRead = useCallback(async () => {
    storeMarkAllRead()
    try {
      await notificationApi.markAllRead()
      queryClient.invalidateQueries({ queryKey: ['notifications', 'unread-count'] })
    } catch {
      // Optimistic update
    }
  }, [storeMarkAllRead, queryClient])

  return {
    notifications,
    unreadCount: unreadCountData ?? notifications.filter((n) => !n.read).length,
    markRead,
    markAllRead,
  }
}
