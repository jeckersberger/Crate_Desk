import { useNotificationStore } from '../stores/notificationStore'

/**
 * Convenience toast helpers that wrap the notification store
 * with descriptive title + message pattern.
 */
export const toast = {
  success: (title: string, description?: string) => {
    return useNotificationStore.getState().addNotification(
      description || '',
      'success',
      { title, duration: 4000 }
    )
  },

  warning: (title: string, description?: string) => {
    return useNotificationStore.getState().addNotification(
      description || '',
      'warning',
      { title, duration: 5000 }
    )
  },

  error: (title: string, description?: string) => {
    return useNotificationStore.getState().addNotification(
      description || '',
      'error',
      { title, duration: 6000 }
    )
  },

  info: (title: string, description?: string) => {
    return useNotificationStore.getState().addNotification(
      description || '',
      'info',
      { title, duration: 4000 }
    )
  },

  /**
   * Show a toast with an undo action button.
   * Executes immediately — if the user clicks "Undo" within `timeout` ms,
   * the `undoFn` callback is invoked (e.g. to restore a deleted item).
   */
  undo: (title: string, undoFn: () => void, timeout = 5000) => {
    return useNotificationStore.getState().addNotification(
      '',
      'info',
      {
        title,
        duration: timeout,
        action: {
          label: 'Rückgängig',
          onClick: undoFn,
        },
      }
    )
  },
}
