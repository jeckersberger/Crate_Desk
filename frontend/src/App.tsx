import { lazy, Suspense, useEffect, useMemo, useState } from 'react'
import { BrowserRouter, Routes, Route, Navigate, useNavigate, useLocation } from 'react-router-dom'
import { QueryClientProvider, QueryClient } from '@tanstack/react-query'
import ErrorBoundary from './components/ErrorBoundary/ErrorBoundary'
import InstallPrompt from './components/InstallPrompt/InstallPrompt'
import OfflineIndicator from './components/OfflineIndicator/OfflineIndicator'
import { useAuthStore } from './stores/authStore'
import { useModuleStore } from './stores/moduleStore'
import { initializeTheme } from './stores/themeStore'
import { configValues } from './services/configValues'
import { loadIndustry } from './services/industry'
import { rememberTerms } from './i18n/runtime'
import { setupApi } from './services/setup'
import ManagerArea from './components/ManagerArea'
import MainLayout from './components/Layout/MainLayout'
import { ToastContainer } from './components/Toast/Toast'
import { CommandPalette } from './components/CommandPalette/CommandPalette'
import { ShortcutsHelp } from './components/ShortcutsHelp/ShortcutsHelp'
import { KeyboardShortcutsProvider } from './components/KeyboardShortcutsProvider'

// Eagerly loaded pages (first pages users see — no lazy loading)
import LoginPage from './pages/Login'
import ForgotPasswordPage from './pages/ForgotPassword'
import ResetPasswordPage from './pages/ResetPassword'
import StartPasswordPage from './pages/StartPassword'
import BookingResponsePage from './pages/BookingResponse'
import PublicQuoteView from './pages/Portal/PublicQuoteView'
import SetupWizard from './pages/Setup/SetupWizard'
import ImpressumPage from './pages/Legal/ImpressumPage'
import DatenschutzPage from './pages/Legal/DatenschutzPage'

// Lazy-loaded pages (code-split for faster initial load)
const ShopApp = lazy(() => import('./pages/Shop/ShopApp'))
const DashboardPage = lazy(() => import('./pages/Dashboard'))

// Equipment Pages
const EquipmentListPage = lazy(() => import('./pages/Equipment/EquipmentList'))
const EquipmentDetailPage = lazy(() => import('./pages/Equipment/EquipmentDetail'))
const EquipmentFormPage = lazy(() => import('./pages/Equipment/EquipmentForm'))
const EquipmentLabelsPage = lazy(() => import('./pages/Equipment/EquipmentLabels'))
const EquipmentImportPage = lazy(() => import('./pages/Equipment/EquipmentImport'))
const EquipmentTimelinePage = lazy(() => import('./pages/Equipment/EquipmentTimeline'))
const EquipmentArea = lazy(() => import('./pages/Equipment/EquipmentArea'))
const EquipmentTypesPage = lazy(() => import('./pages/Equipment/EquipmentTypes'))
const BundlesPage = lazy(() => import('./pages/Equipment/BundlesPage'))
const PricesPage = lazy(() => import('./pages/Equipment/PricesPage'))

// Project Pages
const ProjectListPage = lazy(() => import('./pages/Projects/ProjectList'))
const ProjectDetailPage = lazy(() => import('./pages/Projects/ProjectDetail'))
const ProjectFormPage = lazy(() => import('./pages/Projects/ProjectForm'))

// Invoice Pages
const InvoiceListPage = lazy(() => import('./pages/Invoices/InvoiceList'))
const InvoiceDetailPage = lazy(() => import('./pages/Invoices/InvoiceDetail'))
const InvoiceEditor = lazy(() => import('./pages/Invoices/InvoiceEditor'))
const DepositsPage = lazy(() => import('./pages/Deposits/DepositsPage'))
const DunningPage = lazy(() => import('./pages/Invoices/DunningPage'))

// Scanner Page
const ScannerPage = lazy(() => import('./pages/Scanner/ScannerPage'))

// Warehouse Page
const WarehouseArea = lazy(() => import('./pages/Warehouse/WarehouseArea'))
const PlacesPage = lazy(() => import('./pages/Warehouse/PlacesPage'))
const WarehouseViewPage = lazy(() => import('./pages/Warehouse/WarehousePage'))
const InventoryPage = lazy(() => import('./pages/Warehouse/InventoryPage'))
const TransfersPage = lazy(() => import('./pages/Warehouse/TransfersPage'))
const CaseDispatchesPage = lazy(() => import('./pages/Warehouse/CaseDispatchesPage'))
const CleaningPage = lazy(() => import('./pages/Warehouse/CleaningPage'))
const FlightcasesPage = lazy(() => import('./pages/Warehouse/FlightcasesPage'))
const WarehouseBookingsPage = lazy(() => import('./pages/Warehouse/WarehouseBookingsPage'))

// Settings Pages
const SettingsLayout = lazy(() => import('./pages/Settings/SettingsLayout'))
const CompanyPage = lazy(() => import('./pages/Settings/pages/CompanyPage'))
const RoutePlanningPage = lazy(() => import('./pages/Settings/pages/RoutePlanningPage'))
const IndustryPage = lazy(() => import('./pages/Settings/pages/IndustryPage'))
const LayoutEditorPage = lazy(() => import('./pages/Settings/layout/LayoutEditorPage'))
const UsersPage = lazy(() => import('./pages/Settings/pages/UsersPage'))
const RolesPage = lazy(() => import('./pages/Settings/pages/RolesPage'))
const BackupsPage = lazy(() => import('./pages/Settings/pages/BackupsPage'))
const UpdatePage = lazy(() => import('./pages/Settings/pages/UpdatePage'))
const LocalePage = lazy(() => import('./pages/Settings/pages/LocalePage'))
const CategoriesPage = lazy(() => import('./pages/Settings/pages/CategoriesPage'))
const EmailSettingsPage = lazy(() => import('./pages/Settings/pages/EmailSettingsPage'))
const TaxExemptionPage = lazy(() => import('./pages/Settings/pages/TaxExemptionPage'))
const PaymentTermsPage = lazy(() => import('./pages/Settings/pages/PaymentTermsPage'))
const BankDetailsPage = lazy(() => import('./pages/Settings/pages/BankDetailsPage'))
const TermsConditionsPage = lazy(() => import('./pages/Settings/pages/TermsConditionsPage'))
const ModulesPage = lazy(() => import('./pages/Settings/pages/ModulesPage'))
const EmailAccountsPage = lazy(() => import('./pages/Settings/pages/EmailAccountsPage'))
const NotificationsPage = lazy(() => import('./pages/Notifications/NotificationsPage'))
const NotificationSettingsPage = lazy(() => import('./pages/Settings/pages/NotificationSettingsPage'))
const ScannerDevicesPage = lazy(() => import('./pages/Settings/pages/ScannerDevicesPage'))

// Transport Pages
const TransportPage = lazy(() => import('./pages/Transport/TransportPage'))
const TransportDetailPage = lazy(() => import('./pages/Transport/TransportDetail'))

// Maintenance Pages
const MaintenancePage = lazy(() => import('./pages/Maintenance/MaintenancePage'))
const MaintenanceDetailPage = lazy(() => import('./pages/Maintenance/MaintenanceDetail'))

// Crew Pages
const CrewPage = lazy(() => import('./pages/Crew/CrewPage'))
const CrewDetail = lazy(() => import('./pages/Crew/CrewDetail'))
const MyAssignments = lazy(() => import('./pages/Crew/MyAssignments'))
const AvailabilityCalendarPage = lazy(() => import('./pages/Crew/AvailabilityCalendarPage'))

// Documents Pages
const DocumentsPage = lazy(() => import('./pages/Documents/DocumentsPage'))

// Insurance Pages
const InsurancePage = lazy(() => import('./pages/Insurance/InsurancePage'))
const InsuranceDetail = lazy(() => import('./pages/Insurance/InsuranceDetail'))

// Reports Pages
const ReportsPage = lazy(() => import('./pages/Reports/ReportsPage'))

// Contacts Pages
const ContactsPage = lazy(() => import('./pages/Contacts/ContactsPage'))
const ContactDetailPage = lazy(() => import('./pages/Contacts/ContactDetailPage'))

// Expenses Pages
const ExpensesPage = lazy(() => import('./pages/Expenses/ExpensesPage'))

// Quotes Pages
const QuotesPage = lazy(() => import('./pages/Quotes/QuotesPage'))
const QuoteEditor = lazy(() => import('./pages/Quotes/QuoteEditor'))
const QuoteDetailPage = lazy(() => import('./pages/Quotes/QuoteDetail'))

// Disposition Page
const DispositionPage = lazy(() => import('./pages/Disposition/DispositionPage'))

// Real Pages (formerly placeholders)
const CalendarPage = lazy(() => import('./pages/Calendar/CalendarPage'))
const ShortagesPage = lazy(() => import('./pages/Shortages/ShortagesPage'))
const WorkshopPage = lazy(() => import('./pages/Workshop/WorkshopPage'))
const TimeTrackingPage = lazy(() => import('./pages/TimeTracking/TimeTrackingPage'))
const MailInboxPage = lazy(() => import('./pages/Mail/MailInboxPage'))
const MailSentPage = lazy(() => import('./pages/Mail/MailSentPage'))
const MailComposePage = lazy(() => import('./pages/Mail/MailComposePage'))

// Banking Page
const BankingPage = lazy(() => import('./pages/Banking/BankingPage'))

// Remaining Placeholder Pages — lazy-loaded as a single chunk
const NewTourPage = lazy(() => import('./pages/Transport/NewTourPage'))
const NewVehiclePage = lazy(() => import('./pages/Transport/NewVehiclePage'))
const VehicleDetailPage = lazy(() => import('./pages/Transport/VehicleDetailPage'))
const NewMaintenanceTaskPage = lazy(() => import('./pages/Maintenance/NewMaintenanceTaskPage'))
const ECheckImportPage = lazy(() => import('./pages/Maintenance/ECheckImportPage'))
const NewECheckPage = lazy(() => import('./pages/Maintenance/NewECheckPage'))
const MaintenancePlanDetailPage = lazy(() => import('./pages/Maintenance/MaintenancePlanDetailPage'))
const NewCrewMemberPage = lazy(() => import('./pages/Crew/NewCrewMemberPage'))
const DocumentDetailPage = lazy(() => import('./pages/Documents/DocumentDetailPage'))
const NewDocumentPage = lazy(() => import('./pages/Documents/NewDocumentPage'))
const NewClaimPage = lazy(() => import('./pages/Insurance/NewClaimPage'))

// Phase 4 Pages
const AIPage = lazy(() => import('./pages/AI/AIPage'))
const WorkflowsPage = lazy(() => import('./pages/Workflows/WorkflowsPage'))
const TasksPage = lazy(() => import('./pages/Tasks/TasksPage'))
const FederationPage = lazy(() => import('./pages/Federation/FederationPage'))
const WebshopArea = lazy(() => import('./pages/Webshop/WebshopArea'))
const ShopOrdersPage = lazy(() => import('./pages/Webshop/ShopOrdersPage'))
const ShopOrderPage = lazy(() => import('./pages/Webshop/ShopOrderPage'))
const ShopOfferPage = lazy(() => import('./pages/Webshop/ShopOfferPage'))
const ShopSettingsPage = lazy(() => import('./pages/Webshop/ShopSettingsPage'))
const AuditPage = lazy(() => import('./pages/Audit/AuditPage'))
const SetupGuidePage = lazy(() => import('./pages/Guide/SetupGuidePage'))
const AdminPage = lazy(() => import('./pages/Admin/AdminPage'))
const NotFoundPage = lazy(() => import('./pages/NotFound/NotFoundPage'))
const ProfilePage = lazy(() => import('./pages/Profile/ProfilePage'))

const createQueryClient = () => new QueryClient({
  defaultOptions: {
    queries: {
      staleTime: 1000 * 60 * 5, // 5 minutes
      gcTime: 1000 * 60 * 10, // 10 minutes (formerly cacheTime)
      refetchOnWindowFocus: false,
      retry: 1,
    },
  },
})

const isShopPath = (path: string) => path === '/shop' || path.startsWith('/shop/')

function SetupCheck({ children }: { children: React.ReactNode }) {
  const navigate = useNavigate()
  const location = useLocation()
  const [checked, setChecked] = useState(false)

  useEffect(() => {
    // Customers of the public shop have nothing to do with the setup.
    if (isShopPath(location.pathname)) return setChecked(true)
    setupApi.status()
      .then((status) => {
        if (status.is_completed && location.pathname === '/setup') {
          navigate('/login', { replace: true })
        } else if (!status.is_completed && location.pathname !== '/setup') {
          navigate('/setup', { replace: true })
        }
        setChecked(true)
      })
      .catch(() => {
        setChecked(true)
      })
  }, [navigate, location.pathname])

  if (!checked) return null
  return <>{children}</>
}

function PrivateRoute({ children }: { children: React.ReactNode }) {
  const isAuthenticated = useAuthStore((state) => state.isAuthenticated)
  const startPassword = useAuthStore((state) => state.user?.mustChangePassword === true)

  if (!isAuthenticated) {
    return <Navigate to="/login" replace />
  }
  if (startPassword) return <StartPasswordPage />

  return <>{children}</>
}

function App() {
  const setEnabledModules = useModuleStore((s) => s.setEnabledModules)
  const isAuthenticated = useAuthStore((s) => s.isAuthenticated)
  const sessionKey = useAuthStore((s) => `${s.sessionId}:${s.tenantId}:${s.user?.id}:${s.isAuthenticated}`)
  const queryClient = useMemo(createQueryClient, [sessionKey])

  useEffect(() => () => queryClient.clear(), [queryClient])

  useEffect(() => {
    initializeTheme()
  }, [])

  // Load module config when authenticated
  useEffect(() => {
    let current = true
    if (isAuthenticated) {
      configValues.get('modules.enabled')
        .then((data) => {
          if (current) setEnabledModules(Array.isArray(data) ? data.filter((id): id is string => typeof id === 'string') : null)
        })
        .catch(() => {
          // Without a readable selection nothing is hidden.
          if (current) setEnabledModules(null)
        })
      // Ohne lesbare Antwort bleiben die zuletzt gültigen Begriffe stehen.
      loadIndustry().then(settings => { if (current && rememberTerms(settings.terms)) window.location.reload() }).catch(() => undefined)
    }
    return () => { current = false }
  }, [isAuthenticated, sessionKey, setEnabledModules])

  return (
    <ErrorBoundary>
    <QueryClientProvider key={sessionKey} client={queryClient}>
        <BrowserRouter>
          <SetupCheck>
          <Suspense fallback={<div style={{ display: 'flex', alignItems: 'center', justifyContent: 'center', height: '100vh', color: 'var(--color-text-secondary)' }}>Laden...</div>}>
          <Routes>
          <Route path="/setup" element={<SetupWizard />} />
          <Route path="/login" element={<LoginPage />} />
          <Route path="/forgot-password" element={<ForgotPasswordPage />} />
          <Route path="/reset-password" element={<ResetPasswordPage />} />
          <Route path="/reset-password/:token" element={<ResetPasswordPage />} />
          <Route path="/booking/:token" element={<BookingResponsePage />} />
          <Route path="/portal/quote/:token" element={<PublicQuoteView />} />
          <Route path="/shop/*" element={<ShopApp />} />
          <Route path="/impressum" element={<ImpressumPage />} />
          <Route path="/datenschutz" element={<DatenschutzPage />} />

          <Route
            path="/*"
            element={
              <PrivateRoute>
                <MainLayout />
              </PrivateRoute>
            }
          >
            {/* Dashboard */}
            <Route index element={<DashboardPage />} />
            <Route path="dashboard" element={<DashboardPage />} />

            {/* Calendar & Disposition */}
            <Route path="calendar" element={<CalendarPage />} />
            <Route path="disposition" element={<DispositionPage />} />
            <Route path="tasks" element={<TasksPage />} />

            {/* Equipment: Katalog ist die Startseite */}
            <Route element={<EquipmentArea />}>
              <Route path="equipment" element={<EquipmentListPage />} />
              <Route path="equipment/items" element={<EquipmentListPage />} />
              <Route path="equipment/types" element={<EquipmentTypesPage />} />
              <Route path="equipment/bundles" element={<BundlesPage />} />
              <Route path="equipment/prices" element={<PricesPage />} />
              <Route path="equipment/labels" element={<EquipmentLabelsPage />} />
              <Route path="equipment/timeline" element={<EquipmentTimelinePage />} />
              <Route path="shortages" element={<ShortagesPage />} />
            </Route>
            <Route path="equipment-types" element={<Navigate to="/equipment/types" replace />} />
            <Route path="equipment/import" element={<EquipmentImportPage />} />
            <Route path="equipment/new" element={<EquipmentFormPage />} />
            <Route path="equipment/:id" element={<EquipmentDetailPage />} />
            <Route path="equipment/:id/edit" element={<EquipmentFormPage />} />

            {/* Project Routes */}
            <Route path="projects" element={<ProjectListPage />} />
            <Route path="projects/new" element={<ProjectFormPage />} />
            <Route path="projects/:id" element={<ProjectDetailPage />} />
            <Route path="projects/:id/edit" element={<ProjectFormPage />} />

            {/* Shortages */}

            {/* Finance */}
            <Route element={<ManagerArea />}>
              <Route path="invoices" element={<InvoiceListPage />} />
              <Route path="invoices/new" element={<InvoiceEditor />} />
              <Route path="invoices/dunning" element={<DunningPage />} />
              <Route path="invoices/deposits" element={<DepositsPage />} />
              <Route path="invoices/:id" element={<InvoiceDetailPage />} />
              <Route path="invoices/:id/edit" element={<InvoiceEditor />} />

              {/* Quotes */}
              <Route path="quotes" element={<QuotesPage />} />
              <Route path="quotes/new" element={<QuoteEditor />} />
              <Route path="quotes/:id" element={<QuoteDetailPage />} />
              <Route path="quotes/:id/edit" element={<QuoteEditor />} />

              {/* Banking */}
              <Route path="banking" element={<BankingPage />} />
              <Route path="expenses" element={<ExpensesPage />} />
            </Route>

            {/* Staff only sees the reports without money */}
            <Route path="reports" element={<ReportsPage />} />

            {/* Contacts */}
            <Route path="contacts" element={<ContactsPage />} />
            <Route path="contacts/:id" element={<ContactDetailPage />} />

            {/* Transport Routes */}
            <Route path="transport" element={<TransportPage />} />
            <Route path="transport/tours/:id" element={<TransportDetailPage />} />
            <Route path="transport/new-tour" element={<NewTourPage />} />
            <Route path="transport/new-vehicle" element={<NewVehiclePage />} />
            <Route path="transport/vehicles/:id" element={<VehicleDetailPage />} />

            {/* Maintenance Routes */}
            <Route path="maintenance" element={<MaintenancePage />} />
            <Route path="maintenance/tasks/:id" element={<MaintenanceDetailPage />} />
            <Route path="maintenance/new-task" element={<NewMaintenanceTaskPage />} />
            <Route path="maintenance/new-echeck" element={<NewECheckPage />} />
            <Route path="maintenance/import-echeck" element={<ECheckImportPage />} />
            <Route path="maintenance/plans/:id" element={<MaintenancePlanDetailPage />} />

            {/* Workshop */}
            <Route path="workshop" element={<WorkshopPage />} />

            {/* Crew Routes */}
            <Route path="crew" element={<CrewPage />} />
            <Route path="crew/:id" element={<CrewDetail />} />
            <Route path="crew/new" element={<NewCrewMemberPage />} />
            <Route path="crew/availability" element={<AvailabilityCalendarPage />} />
            <Route path="my-assignments" element={<MyAssignments />} />

            {/* Time Tracking */}
            <Route path="time-tracking" element={<TimeTrackingPage />} />

            {/* Documents Routes */}
            <Route path="documents" element={<DocumentsPage />} />
            <Route path="documents/:id" element={<DocumentDetailPage />} />
            <Route path="documents/new" element={<NewDocumentPage />} />

            {/* Insurance Routes */}
            <Route path="insurance" element={<InsurancePage />} />
            <Route path="insurance/claims/:id" element={<InsuranceDetail />} />
            <Route path="insurance/new-claim" element={<NewClaimPage />} />

            {/* Mail */}
            <Route path="mail/inbox" element={<MailInboxPage />} />
            <Route path="mail/sent" element={<MailSentPage />} />
            <Route path="mail/compose" element={<MailComposePage />} />

            {/* Scanner & Warehouse */}
            <Route path="scanner" element={<ScannerPage />} />
            <Route element={<WarehouseArea />}>
              <Route path="warehouse" element={<WarehouseViewPage />} />
              <Route path="warehouse/places" element={<PlacesPage />} />
              <Route path="warehouse/transfers" element={<TransfersPage />} />
              <Route path="warehouse/flightcases/dispatches" element={<CaseDispatchesPage />} />
              <Route path="warehouse/flightcases" element={<FlightcasesPage />} />
              <Route path="warehouse/cleaning" element={<CleaningPage />} />
              <Route path="warehouse/bookings" element={<WarehouseBookingsPage />} />
              <Route path="inventory" element={<InventoryPage />} />
            </Route>

            {/* Settings - Nested Routes */}
            <Route path="settings" element={<SettingsLayout />}>
              <Route index element={<CompanyPage />} />
              <Route path="company" element={<CompanyPage />} />
              <Route path="industry" element={<IndustryPage />} />
              <Route path="route-planning" element={<RoutePlanningPage />} />
              <Route path="document-layouts" element={<LayoutEditorPage />} />
              <Route path="users" element={<UsersPage />} />
              <Route path="roles" element={<RolesPage />} />
              <Route path="backups" element={<BackupsPage />} />
              <Route path="update" element={<UpdatePage />} />
              <Route path="locale" element={<LocalePage />} />
              <Route path="categories" element={<CategoriesPage />} />
              <Route path="email" element={<EmailSettingsPage />} />
              <Route path="tax-exemption" element={<TaxExemptionPage />} />
              <Route path="payment-terms" element={<PaymentTermsPage />} />
              <Route path="bank-details" element={<BankDetailsPage />} />
              <Route path="terms-conditions" element={<TermsConditionsPage />} />
              <Route path="modules" element={<ModulesPage />} />
              <Route path="email-accounts" element={<EmailAccountsPage />} />
              <Route path="notifications" element={<NotificationSettingsPage />} />
              <Route path="scanner-devices" element={<ScannerDevicesPage />} />
            </Route>

            {/* Phase 4 Routes */}
            <Route path="ai" element={<AIPage />} />
            <Route path="workflows" element={<WorkflowsPage />} />
            <Route path="federation" element={<FederationPage />} />
            <Route path="audit" element={<AuditPage />} />
            <Route path="setup-guide" element={<SetupGuidePage />} />
            <Route element={<ManagerArea what="Den Webshop" />}>
              <Route path="webshop" element={<WebshopArea />}>
                <Route index element={<ShopOrdersPage />} />
                <Route path="bestellungen/:id" element={<ShopOrderPage />} />
                <Route path="angebot" element={<ShopOfferPage />} />
                <Route path="einstellungen" element={<ShopSettingsPage />} />
              </Route>
            </Route>
            <Route path="admin" element={<AdminPage />} />

            <Route path="notifications" element={<NotificationsPage />} />

            {/* Profile */}
            <Route path="profile" element={<ProfilePage />} />

            {/* 404 Catch-all */}
            <Route path="*" element={<NotFoundPage />} />
          </Route>
        </Routes>
          </Suspense>
          </SetupCheck>
        <ToastContainer />
        <CommandPalette />
        <KeyboardShortcutsProvider />
        <ShortcutsHelp />
      </BrowserRouter>
      <OfflineIndicator />
      <InstallPrompt />
    </QueryClientProvider>
    </ErrorBoundary>
  )
}

export default App
