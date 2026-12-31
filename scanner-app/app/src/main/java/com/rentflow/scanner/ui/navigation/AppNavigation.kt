package com.rentflow.scanner.ui.navigation

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.navigation.compose.NavHost
import androidx.navigation.compose.composable
import androidx.navigation.compose.rememberNavController
import com.rentflow.scanner.ui.checkin.CheckInScreen
import com.rentflow.scanner.ui.checkout.CheckOutScreen
import com.rentflow.scanner.ui.equipment.EquipmentDetailScreen
import com.rentflow.scanner.ui.home.HomeScreen
import com.rentflow.scanner.ui.inventory.InventoryScreen
import com.rentflow.scanner.ui.login.LoginScreen
import com.rentflow.scanner.ui.queue.PendingQueueScreen
import com.rentflow.scanner.ui.createproject.CreateProjectScreen
import com.rentflow.scanner.ui.rfidassign.RfidAssignScreen
import com.rentflow.scanner.ui.scan.ScanScreen
import com.rentflow.scanner.ui.settings.SettingsScreen

object Routes {
    const val LOGIN = "login"
    const val HOME = "home"
    const val SCAN = "scan"
    const val CHECKOUT = "checkout"
    const val CHECKOUT_PROJECT = "checkout/{projectId}"
    const val CHECKIN = "checkin"
    const val INVENTORY = "inventory"
    const val TRANSFERS = "transfers"
    const val CASE_DISPATCH = "case_dispatch"
    const val FLIGHTCASES = "flightcases"
    const val WAREHOUSE = "warehouse_bookings"
    const val EQUIPMENT_DETAIL = "equipment/{equipmentId}"
    const val RFID_ASSIGN = "rfid_assign"
    fun rfidAssign(epc: String?) = if (epc == null) RFID_ASSIGN else "$RFID_ASSIGN?epc=${android.net.Uri.encode(epc)}"
    const val CREATE_PROJECT = "create_project"
    const val SETTINGS = "settings"
    const val QUEUE = "queue"
    const val MY_DAY = "my_day"
    const val TOUR = "tour/{tourId}"
    const val CLEANING = "cleaning"

    fun equipmentDetail(equipmentId: String) = "equipment/$equipmentId"
    fun tour(tourId: String) = "tour/$tourId"
    fun checkoutProject(projectId: String) = "checkout/$projectId"
}

/** The login screen is only forced when the account is gone; a signed-in user keeps the open screen. */
internal fun needsLogin(loggedIn: Boolean, currentRoute: String?): Boolean =
    !loggedIn && currentRoute != null && currentRoute != Routes.LOGIN

@Composable
fun AppNavigation(loggedIn: Boolean) {
    val navController = rememberNavController()
    // Fixed for the lifetime of the graph: changing it later would discard the back stack.
    val startDestination = rememberSaveable { if (loggedIn) Routes.HOME else Routes.LOGIN }

    LaunchedEffect(loggedIn) {
        if (needsLogin(loggedIn, navController.currentDestination?.route)) {
            navController.navigate(Routes.LOGIN) { popUpTo(0) { inclusive = true } }
        }
    }

    NavHost(navController = navController, startDestination = startDestination) {
        composable(Routes.LOGIN) {
            LoginScreen(onLoginSuccess = {
                navController.navigate(Routes.HOME) {
                    popUpTo(Routes.LOGIN) { inclusive = true }
                }
            })
        }
        composable(Routes.HOME) {
            HomeScreen(
                onNavigateToScan = { navController.navigate(Routes.SCAN) },
                onNavigateToCheckOut = { navController.navigate(Routes.CHECKOUT) },
                onNavigateToCheckIn = { navController.navigate(Routes.CHECKIN) },
                onNavigateToInventory = { navController.navigate(Routes.INVENTORY) },
                onNavigateToTransfers = { navController.navigate(Routes.TRANSFERS) },
                onNavigateToWarehouse = { navController.navigate(Routes.WAREHOUSE) },
                onNavigateToCaseDispatch = { navController.navigate(Routes.CASE_DISPATCH) },
                onNavigateToFlightcases = { navController.navigate(Routes.FLIGHTCASES) },
                onNavigateToRfidAssign = { navController.navigate(Routes.RFID_ASSIGN) },
                onNavigateToCreateProject = { navController.navigate(Routes.CREATE_PROJECT) },
                onNavigateToMyDay = { navController.navigate(Routes.MY_DAY) },
                onNavigateToCleaning = { navController.navigate(Routes.CLEANING) },
                onNavigateToSettings = { navController.navigate(Routes.SETTINGS) },
                onNavigateToQueue = { navController.navigate(Routes.QUEUE) },
            )
        }
        composable(Routes.SCAN) {
            ScanScreen(
                onBack = { navController.popBackStack() },
                onAssignRfid = { epc -> navController.navigate(Routes.rfidAssign(epc)) },
                onCheckOut = { navController.navigate(Routes.CHECKOUT) },
                onCheckIn = { navController.navigate(Routes.CHECKIN) },
                onEquipmentDetail = { barcode -> navController.navigate(Routes.equipmentDetail(barcode)) },
                onNavigateToJob = { projectId -> navController.navigate(Routes.checkoutProject(projectId)) },
            )
        }
        composable(Routes.CHECKOUT) {
            CheckOutScreen(
                onBack = { navController.popBackStack() },
                onCompleted = {
                    navController.navigate(Routes.HOME) {
                        popUpTo(Routes.HOME) { inclusive = true }
                    }
                },
            )
        }
        composable(Routes.CHECKOUT_PROJECT) {
            CheckOutScreen(
                onBack = { navController.popBackStack() },
                onCompleted = {
                    navController.navigate(Routes.HOME) {
                        popUpTo(Routes.HOME) { inclusive = true }
                    }
                },
            )
        }
        composable(Routes.CHECKIN) {
            CheckInScreen(
                onBack = { navController.popBackStack() },
                onCompleted = {
                    navController.navigate(Routes.HOME) {
                        popUpTo(Routes.HOME) { inclusive = true }
                    }
                },
            )
        }
        composable(Routes.INVENTORY) {
            InventoryScreen(
                onBack = { navController.popBackStack() },
                onCompleted = {
                    navController.navigate(Routes.HOME) {
                        popUpTo(Routes.HOME) { inclusive = true }
                    }
                },
            )
        }
        composable("${Routes.RFID_ASSIGN}?epc={epc}", listOf(androidx.navigation.navArgument("epc") { nullable = true })) { entry ->
            RfidAssignScreen(onBack = { navController.popBackStack() }, epc = entry.arguments?.getString("epc"))
        }
        composable(Routes.WAREHOUSE) {
            com.rentflow.scanner.ui.warehouse.WarehouseBookingScreen(onBack = { navController.popBackStack() })
        }
        composable(Routes.CASE_DISPATCH) {
            com.rentflow.scanner.ui.casedispatch.CaseDispatchScreen(onBack = { navController.popBackStack() })
        }
        composable(Routes.FLIGHTCASES) {
            com.rentflow.scanner.ui.flightcases.FlightcaseScreen(onBack = { navController.popBackStack() })
        }
        composable(Routes.TRANSFERS) {
            com.rentflow.scanner.ui.transfers.TransferScreen(onBack = { navController.popBackStack() })
        }
        composable(Routes.CREATE_PROJECT) {
            CreateProjectScreen(onBack = { navController.popBackStack() })
        }
        composable(Routes.EQUIPMENT_DETAIL) {
            EquipmentDetailScreen(onBack = { navController.popBackStack() }, onAssignRfid = { navController.navigate(Routes.RFID_ASSIGN) })
        }
        composable(Routes.MY_DAY) {
            com.rentflow.scanner.ui.myday.MyDayScreen(onBack = { navController.popBackStack() }, onTour = { navController.navigate(Routes.tour(it)) })
        }
        composable(Routes.TOUR) {
            com.rentflow.scanner.ui.myday.TourScreen(onBack = { navController.popBackStack() })
        }
        composable(Routes.CLEANING) {
            com.rentflow.scanner.ui.cleaning.CleaningScreen(onBack = { navController.popBackStack() })
        }
        composable(Routes.SETTINGS) {
            SettingsScreen(onBack = { navController.popBackStack() })
        }
        composable(Routes.QUEUE) {
            PendingQueueScreen(onBack = { navController.popBackStack() })
        }
    }
}
