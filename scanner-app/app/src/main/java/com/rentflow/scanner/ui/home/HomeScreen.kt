package com.rentflow.scanner.ui.home

import com.rentflow.scanner.ui.components.SideBySide
import com.rentflow.scanner.ui.components.mainButton
import com.rentflow.scanner.ui.components.ScreenTitle
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.Logout
import androidx.compose.material.icons.filled.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import com.rentflow.scanner.R
import com.rentflow.scanner.data.service.DownloadState
import com.rentflow.scanner.ui.components.BookingProtocolPanel
import com.rentflow.scanner.ui.components.ReturnPhotoPanel
import com.rentflow.scanner.ui.components.UpdateBanner

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun HomeScreen(
    onNavigateToScan: () -> Unit,
    onNavigateToCheckOut: () -> Unit,
    onNavigateToCheckIn: () -> Unit,
    onNavigateToInventory: () -> Unit,
    onNavigateToTransfers: () -> Unit,
    onNavigateToCaseDispatch: () -> Unit,
    onNavigateToFlightcases: () -> Unit,
    onNavigateToWarehouse: () -> Unit,
    onNavigateToRfidAssign: () -> Unit,
    onNavigateToCreateProject: () -> Unit,
    onNavigateToMyDay: () -> Unit,
    onNavigateToCleaning: () -> Unit,
    onNavigateToSettings: () -> Unit,
    onNavigateToQueue: () -> Unit,
    viewModel: HomeViewModel = hiltViewModel(),
) {
    val state by viewModel.uiState.collectAsState()
    Scaffold(
        topBar = {
            TopAppBar(
                title = { ScreenTitle(stringResource(R.string.home_title)) },
                actions = {
                    IconButton(onClick = onNavigateToQueue) {
                        BadgedBox(
                            badge = {
                                if (state.pendingScanCount > 0) {
                                    Badge(containerColor = MaterialTheme.colorScheme.error) {
                                        Text("${state.pendingScanCount}")
                                    }
                                }
                            }
                        ) {
                            Icon(Icons.Default.CloudQueue, contentDescription = stringResource(R.string.offline_queue))
                        }
                    }
                    IconButton(onClick = onNavigateToSettings) {
                        Icon(Icons.Default.Settings, contentDescription = stringResource(R.string.nav_settings))
                    }
                    IconButton(onClick = viewModel::logout) {
                        Icon(Icons.AutoMirrored.Filled.Logout, contentDescription = stringResource(R.string.sign_out))
                    }
                },
            )
        },
    ) { padding ->
        Column(
            modifier = Modifier
                .fillMaxSize()
                .padding(padding)
                .verticalScroll(rememberScrollState())
                .padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(16.dp),
        ) {
            state.updateInfo?.let { info ->
                UpdateBanner(
                    updateInfo = info,
                    onUpdate = { viewModel.downloadUpdate() },
                    modifier = Modifier.padding(bottom = 8.dp),
                )
            }
            when (state.updateState) {
                DownloadState.DOWNLOADING -> Text(stringResource(R.string.update_downloading))
                DownloadState.INSTALLING -> Text(stringResource(R.string.update_installing))
                DownloadState.FAILED -> Text(state.updateError ?: stringResource(R.string.update_failed), color = MaterialTheme.colorScheme.error)
                DownloadState.IDLE -> {}
            }

            if (state.userName.isNotBlank()) {
                Text(stringResource(R.string.hello_user, state.userName), style = MaterialTheme.typography.headlineMedium)
            }

            // Unterbrochene Arbeit zuerst, dann die täglichen Aufgaben ohne Blättern, danach alles Seltenere.
            state.recoveryError?.let { Text(it, color = MaterialTheme.colorScheme.error) }
            if ("checkout" in state.resumableBookings) Button(onClick = onNavigateToCheckOut, modifier = Modifier.mainButton()) { Text(stringResource(R.string.continue_saved_issue)) }
            if ("checkin" in state.resumableBookings) Button(onClick = onNavigateToCheckIn, modifier = Modifier.mainButton()) { Text(stringResource(R.string.continue_saved_return)) }
            state.savedCount?.let { Text(it); Button(onClick = onNavigateToInventory, modifier = Modifier.mainButton()) { Text(stringResource(R.string.continue_saved_count_also_offline)) } }
            val unfinished = state.protocols.any { it.receipt == null } || state.photoUploads.any { it.receipt == null }
            if (unfinished) RecordPanels(state, viewModel)

            SideBySide(
                { MainTile(Icons.Default.Output, stringResource(R.string.nav_checkout), it, onNavigateToCheckOut) },
                { MainTile(Icons.Default.Input, stringResource(R.string.nav_checkin), it, onNavigateToCheckIn) },
            )
            SideBySide(
                { MainTile(Icons.Default.QrCodeScanner, stringResource(R.string.nav_scan), it, onNavigateToScan) },
                { MainTile(Icons.Default.Inventory, stringResource(R.string.nav_inventory), it, onNavigateToInventory) },
            )
            WorkflowCard(Icons.Default.Today, stringResource(R.string.home_my_day), stringResource(R.string.home_my_day_hint), onNavigateToMyDay)
            WorkflowCard(Icons.Default.Inventory2, stringResource(R.string.home_case_dispatch), stringResource(R.string.home_continue_saved), onNavigateToCaseDispatch)
            WorkflowCard(Icons.Default.FactCheck, stringResource(R.string.home_flightcases), stringResource(R.string.home_continue_saved), onNavigateToFlightcases)
            WorkflowCard(Icons.Default.MoveToInbox, stringResource(R.string.home_warehouse), stringResource(R.string.home_continue_saved), onNavigateToWarehouse)
            WorkflowCard(Icons.Default.CleaningServices, stringResource(R.string.home_cleaning), stringResource(R.string.home_cleaning_hint), onNavigateToCleaning)
            WorkflowCard(Icons.Default.LocalShipping, stringResource(R.string.home_transfers), null, onNavigateToTransfers)
            WorkflowCard(Icons.Default.Nfc, stringResource(R.string.rfid_assign_title), null, onNavigateToRfidAssign)
            WorkflowCard(Icons.Default.CreateNewFolder, stringResource(R.string.create_project_title), null, onNavigateToCreateProject)
            if (!unfinished) RecordPanels(state, viewModel)
        }
    }
}

@Composable
private fun RecordPanels(state: HomeUiState, viewModel: HomeViewModel) {
    BookingProtocolPanel(state.protocols, state.protocolBusy, viewModel::retryProtocols)
    ReturnPhotoPanel(state.photoUploads, state.photoBusy, viewModel::retryPhotos)
}

@Composable
private fun MainTile(icon: ImageVector, label: String, modifier: Modifier, onClick: () -> Unit) {
    Card(onClick = onClick, modifier = modifier) {
        Column(
            modifier = Modifier.fillMaxWidth().heightIn(min = 128.dp).padding(12.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp, Alignment.CenterVertically),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            Icon(icon, contentDescription = null, modifier = Modifier.size(40.dp), tint = MaterialTheme.colorScheme.primary)
            Text(label, style = MaterialTheme.typography.titleLarge)
        }
    }
}

@Composable
private fun WorkflowCard(icon: ImageVector, label: String, hint: String?, onClick: () -> Unit) {
    Card(onClick = onClick, modifier = Modifier.fillMaxWidth()) {
        Row(
            modifier = Modifier.fillMaxWidth().heightIn(min = 72.dp).padding(horizontal = 24.dp, vertical = 12.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(16.dp),
        ) {
            Icon(icon, contentDescription = null, modifier = Modifier.size(32.dp), tint = MaterialTheme.colorScheme.primary)
            Column {
                Text(label, style = MaterialTheme.typography.titleMedium)
                hint?.let { Text(it, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant) }
            }
        }
    }
}
