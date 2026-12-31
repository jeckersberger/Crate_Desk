package com.rentflow.scanner.ui.equipment

import com.rentflow.scanner.ui.components.ScreenTitle
import androidx.compose.ui.res.stringResource
import com.rentflow.scanner.R
import com.rentflow.scanner.ui.components.JobListState
import com.rentflow.scanner.ui.components.displayMoment
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.rentflow.scanner.domain.model.ScanType
import androidx.hilt.navigation.compose.hiltViewModel
import com.rentflow.scanner.ui.components.BackButton
import com.rentflow.scanner.ui.components.EquipmentCard
import com.rentflow.scanner.ui.components.mainButton
import com.rentflow.scanner.ui.components.LoadingScreen
import com.rentflow.scanner.data.repository.ReadingScope
import com.rentflow.scanner.ui.readings.ReadingsPanel
import com.rentflow.scanner.ui.theme.Success

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun EquipmentDetailScreen(
    onBack: () -> Unit,
    onAssignRfid: () -> Unit,
    viewModel: EquipmentDetailViewModel = hiltViewModel(),
) {
    val state by viewModel.uiState.collectAsState()

    val lifecycle = LocalLifecycleOwner.current.lifecycle
    DisposableEffect(viewModel, lifecycle) {
        viewModel.enter()
        val observer = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_STOP) viewModel.stopHardware()
            else if (event == Lifecycle.Event.ON_START) viewModel.enter()
        }
        lifecycle.addObserver(observer)
        onDispose { lifecycle.removeObserver(observer); viewModel.stopHardware() }
    }

    Scaffold(
        topBar = {
            TopAppBar(
                title = { ScreenTitle(stringResource(R.string.equipment_detail_title)) },
                navigationIcon = {
                    BackButton { viewModel.stopHardware(); onBack() }
                },
            )
        },
    ) { padding ->
        Column(modifier = Modifier.fillMaxSize().padding(padding).padding(16.dp).verticalScroll(rememberScrollState())) {
            // A reload in the background keeps what is on the screen.
            if (state.isLoading && state.equipment == null) {
                LoadingScreen()
            } else if (state.equipment != null) {
                EquipmentCard(state.equipment!!)
                state.error?.let { JobListState(false, false, it, "", viewModel::reload) }

                Spacer(Modifier.height(8.dp))
                DeviceFactsCard(state)
                // The meters of a borrowed device are kept by its owner.
                if (state.equipment!!.loan == null) ReadingsPanel(ReadingScope.Device(state.equipment!!.id), Modifier.padding(top = 8.dp))
                Spacer(Modifier.height(16.dp))

                LocationMovePanel(state, viewModel::loadStock, viewModel::moveStock,
                    viewModel::retryMove, viewModel::dismissRejectedMove)

                state.locationSaved?.let {
                    Spacer(Modifier.height(8.dp))
                    Text(it, color = Success)
                }

                Spacer(Modifier.height(16.dp))

                // RFID section
                state.equipment!!.tag?.let {
                    Text(stringResource(R.string.equipment_rfid_label, it), style = MaterialTheme.typography.bodyLarge)
                    Spacer(Modifier.height(16.dp))
                }

                // The tag of a borrowed device belongs to the partner.
                if (state.equipment!!.loan == null) Button(onClick = { viewModel.stopHardware(); onAssignRfid() }, modifier = Modifier.mainButton()) {
                    Icon(Icons.Default.Nfc, contentDescription = null, modifier = Modifier.padding(end = 8.dp))
                    Text(stringResource(R.string.open_rfid_assignment))
                }

                // RSSI Equipment Locator
                Spacer(Modifier.height(24.dp))
                state.locatorError?.let { Text(it, color = MaterialTheme.colorScheme.error) }
                if (state.isLocating) {
                    Card(
                        modifier = Modifier.fillMaxWidth(),
                        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceContainerHighest),
                    ) {
                        Column(modifier = Modifier.padding(16.dp)) {
                            Text(
                                stringResource(R.string.equipment_locating),
                                style = MaterialTheme.typography.titleSmall,
                                fontWeight = FontWeight.Bold,
                            )
                            Spacer(Modifier.height(8.dp))
                            Text(if (state.rssiValue == null) stringResource(R.string.no_recent_signal_from_tag) else stringResource(R.string.tag_found),
                                style = MaterialTheme.typography.bodyMedium)
                            state.rssiValue?.let { signal ->
                                Text(stringResource(R.string.signal_raw_value, signal), style = MaterialTheme.typography.bodySmall,
                                    fontFamily = FontFamily.Monospace)
                            }
                            Text(stringResource(R.string.only_assigned_tag_counts_display_cleared),
                                style = MaterialTheme.typography.bodySmall)
                            Spacer(Modifier.height(12.dp))
                            Button(
                                onClick = viewModel::stopLocating,
                                modifier = Modifier.mainButton(),
                                colors = ButtonDefaults.buttonColors(containerColor = MaterialTheme.colorScheme.error),
                            ) {
                                Icon(Icons.Default.Stop, contentDescription = null, modifier = Modifier.padding(end = 8.dp))
                                Text(stringResource(R.string.cancel))
                            }
                        }
                    }
                } else {
                    Button(
                        onClick = viewModel::startLocating,
                        modifier = Modifier.mainButton(),
                    ) {
                        Icon(Icons.Default.TrackChanges, contentDescription = null, modifier = Modifier.padding(end = 8.dp))
                        Text(stringResource(R.string.equipment_locate))
                    }
                }

                // Scan History
                Spacer(Modifier.height(24.dp))
                Text(
                    stringResource(R.string.equipment_history),
                    style = MaterialTheme.typography.titleMedium,
                    fontWeight = FontWeight.Bold,
                )
                Spacer(Modifier.height(8.dp))
                if (state.historyLoading || state.historyError != null || state.history.isEmpty()) {
                    JobListState(state.history.isEmpty(), state.historyLoading, state.historyError,
                        stringResource(R.string.equipment_no_history), viewModel::loadHistory)
                } else {
                    state.history.forEach { entry ->
                        Card(
                            modifier = Modifier.fillMaxWidth().padding(vertical = 4.dp),
                            colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceContainerHighest),
                        ) {
                            Row(
                                modifier = Modifier.padding(12.dp),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                Icon(
                                    when (entry.scanType) {
                                        ScanType.OUT -> Icons.Default.Output
                                        ScanType.IN -> Icons.Default.Login
                                        ScanType.INVENTORY -> Icons.Default.Inventory
                                        ScanType.LOOKUP -> Icons.Default.Search
                                    },
                                    contentDescription = null,
                                    tint = MaterialTheme.colorScheme.primary,
                                    modifier = Modifier.size(20.dp),
                                )
                                Spacer(Modifier.width(12.dp))
                                Column(modifier = Modifier.weight(1f)) {
                                    Text(
                                        when (entry.scanType) {
                                            ScanType.OUT -> stringResource(R.string.issue)
                                            ScanType.IN -> stringResource(R.string.return_2)
                                            ScanType.INVENTORY -> stringResource(R.string.nav_inventory)
                                            ScanType.LOOKUP -> stringResource(R.string.scan)
                                        },
                                        style = MaterialTheme.typography.bodyMedium,
                                        fontWeight = FontWeight.Bold,
                                    )
                                    Text(
                                        displayMoment(entry.timestamp),
                                        style = MaterialTheme.typography.bodySmall,
                                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    )
                                }
                            }
                        }
                    }
                }
            } else {
                JobListState(false, false, state.error ?: stringResource(R.string.request_failed), "", viewModel::reload)
            }
        }
    }
}
