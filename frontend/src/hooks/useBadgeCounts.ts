import { useQuery } from '@tanstack/react-query'
import { invoicesApi } from '../services/invoices'
import { mailApi } from '../services/mail'
import { usePermissions } from '../services/roles'
import { stockListService } from '../services/stockList'
import { useAuthStore } from '../stores/authStore'
import { useModuleVisible } from '../stores/moduleStore'

export interface BadgeCounts { invoicesOverdue: number; mailUnread: number; stockLow: number }

const NONE: BadgeCounts = { invoicesOverdue: 0, mailUnread: 0, stockLow: 0 }

/** Zahlen neben den Menüpunkten: nur, was jemand erledigen muss. Nicht erreichbare Dienste lassen ihre Zahl weg. */
export function useBadgeCounts(): BadgeCounts {
  const tenant = useAuthStore(state => state.tenantId) ?? '', user = useAuthStore(state => state.user?.id) ?? ''
  const { manage } = usePermissions(), warehouse = useModuleVisible()('warehouse') && manage
  const { data } = useQuery({
    queryKey: ['badge-counts', tenant, user, manage, warehouse],
    queryFn: async (): Promise<BadgeCounts> => {
      const [stats, mail, stock] = await Promise.allSettled([manage ? invoicesApi.stats() : null, mailApi.unreadCounts(), warehouse ? stockListService.list({ low: true, page: 1, per_page: 1 }) : null])
      return {
        invoicesOverdue: stats.status === 'fulfilled' ? stats.value?.overdue_count ?? 0 : 0,
        mailUnread: mail.status === 'fulfilled' ? mail.value.total : 0,
        stockLow: stock.status === 'fulfilled' ? stock.value?.total ?? 0 : 0,
      }
    },
    enabled: !!user,
    staleTime: 60_000,
    // Ausgaben und Wareneingänge anderer sollen ohne Neuladen sichtbar werden.
    refetchInterval: 120_000,
    retry: false,
    refetchOnWindowFocus: false,
  })
  return data ?? NONE
}
