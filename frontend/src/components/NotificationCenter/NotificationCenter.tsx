import { useState, useEffect, useRef, useCallback } from 'react'
import { Link } from 'react-router-dom'
import { Bell, CheckCircle, XCircle, AlertTriangle, Info, Check } from 'lucide-react'
import { useNotifications } from '../../hooks/useNotifications'
import { notificationTarget } from '../../services/notification'
import type { Notification, NotificationType } from '../../stores/notificationStore'
import styles from './NotificationCenter.module.scss'

function formatRelativeTime(timestamp: number): string {
  const now = Date.now()
  const diff = now - timestamp
  const minutes = Math.floor(diff / 60000)
  const hours = Math.floor(minutes / 60)
  const days = Math.floor(hours / 24)

  if (minutes < 1) return 'gerade eben'
  if (minutes < 60) return `vor ${minutes} Min.`
  if (hours < 24) return `vor ${hours} ${hours === 1 ? 'Stunde' : 'Stunden'}`
  if (days < 7) return `vor ${days} ${days === 1 ? 'Tag' : 'Tagen'}`
  return new Date(timestamp).toLocaleDateString('de-DE')
}

function getNotificationIcon(type: NotificationType) {
  const size = 18
  switch (type) {
    case 'success':
      return <CheckCircle size={size} />
    case 'error':
      return <XCircle size={size} />
    case 'warning':
      return <AlertTriangle size={size} />
    case 'info':
      return <Info size={size} />
  }
}

interface NotificationItemProps {
  notification: Notification
  onMarkRead: (id: string) => void
  onOpen: () => void
}

function NotificationItem({ notification, onMarkRead, onOpen }: NotificationItemProps) {
  const target = notificationTarget(notification.referenceType, notification.referenceId)
  return (
    <div
      className={`${styles.item} ${!notification.read ? styles['item--unread'] : ''}`}
      onClick={() => !notification.read && onMarkRead(notification.id)}
    >
      <div className={`${styles.item__icon} ${styles[`item__icon--${notification.type}`]}`}>
        {getNotificationIcon(notification.type)}
      </div>
      <div className={styles.item__content}>
        <div className={styles.item__title}>{target ? <Link to={target} onClick={onOpen}>{notification.title}</Link> : notification.title}</div>
        <div className={styles.item__message}>{notification.message}</div>
        <div className={styles.item__time}>{formatRelativeTime(notification.timestamp)}</div>
      </div>
      {!notification.read && <div className={styles.item__dot} />}
    </div>
  )
}

export function NotificationCenter() {
  const [isOpen, setIsOpen] = useState(false)
  const panelRef = useRef<HTMLDivElement>(null)
  const buttonRef = useRef<HTMLButtonElement>(null)

  const { notifications, unreadCount, markRead, markAllRead } = useNotifications()

  // Close on outside click
  useEffect(() => {
    if (!isOpen) return

    const handleClick = (e: MouseEvent) => {
      if (
        panelRef.current &&
        !panelRef.current.contains(e.target as Node) &&
        buttonRef.current &&
        !buttonRef.current.contains(e.target as Node)
      ) {
        setIsOpen(false)
      }
    }

    // Use setTimeout so the opening click doesn't immediately close it
    const timer = setTimeout(() => {
      document.addEventListener('click', handleClick)
    }, 0)

    return () => {
      clearTimeout(timer)
      document.removeEventListener('click', handleClick)
    }
  }, [isOpen])

  // Close on Escape
  useEffect(() => {
    if (!isOpen) return

    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setIsOpen(false)
    }

    document.addEventListener('keydown', handleKeyDown)
    return () => document.removeEventListener('keydown', handleKeyDown)
  }, [isOpen])

  const handleToggle = useCallback(() => {
    setIsOpen((prev) => !prev)
  }, [])

  // Only show persistent notifications (duration === null) in the center, sorted newest first.
  // Transient toasts (duration > 0) are handled by the ToastContainer and should not appear here.
  const centerNotifications = notifications
    .filter((n) => n.duration === null || n.duration === undefined)
    .sort((a, b) => b.timestamp - a.timestamp)

  return (
    <div className={styles.wrapper}>
      <button
        ref={buttonRef}
        className={styles.bellButton}
        onClick={handleToggle}
        aria-label="Benachrichtigungen"
        aria-expanded={isOpen}
      >
        <Bell size={20} />
        {unreadCount > 0 && (
          <span className={styles.badge}>
            {unreadCount > 9 ? '9+' : unreadCount}
          </span>
        )}
      </button>

      {isOpen && (
        <div ref={panelRef} className={styles.panel}>
          <div className={styles.panel__header}>
            <h3 className={styles.panel__title}>Benachrichtigungen</h3>
            {unreadCount > 0 && (
              <button className={styles.panel__markAll} onClick={markAllRead}>
                <Check size={14} />
                Alle als gelesen markieren
              </button>
            )}
          </div>

          <div className={styles.panel__list}>
            {centerNotifications.length === 0 ? (
              <div className={styles.panel__empty}>
                <Bell size={32} />
                <p>Keine Benachrichtigungen</p>
              </div>
            ) : (
              centerNotifications.map((n) => (
                <NotificationItem
                  key={n.id}
                  notification={n}
                  onMarkRead={markRead}
                  onOpen={() => setIsOpen(false)}
                />
              ))
            )}
          </div>

          <div className={styles.panel__footer}>
            <Link to="/notifications" className={styles.panel__link} onClick={() => setIsOpen(false)}>
              Alle Benachrichtigungen
            </Link>
          </div>
        </div>
      )}
    </div>
  )
}
