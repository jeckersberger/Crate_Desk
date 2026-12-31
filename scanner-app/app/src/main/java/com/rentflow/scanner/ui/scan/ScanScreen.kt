package com.rentflow.scanner.ui.scan

import androidx.compose.ui.text.style.TextAlign
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.rememberScrollState
import com.rentflow.scanner.ui.components.SideBySide
import com.rentflow.scanner.ui.components.mainButton
import com.rentflow.scanner.ui.components.ScreenTitle
import com.rentflow.scanner.ui.components.BackButton
import com.rentflow.scanner.ui.components.ButtonRow
import androidx.compose.foundation.layout.*
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowForward
import androidx.compose.material.icons.filled.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import com.rentflow.scanner.R
import com.rentflow.scanner.data.preferences.SettingsDataStore
import com.rentflow.scanner.domain.model.EquipmentStatus
import com.rentflow.scanner.ui.components.EquipmentCard

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ScanScreen(
    onBack: () -> Unit,
    onAssignRfid: (String?) -> Unit,
    onCheckOut: () -> Unit,
    onCheckIn: () -> Unit,
    onEquipmentDetail: (String) -> Unit,
    onNavigateToJob: ((String) -> Unit)? = null,
    viewModel: ScanViewModel = hiltViewModel(),
) {
    val state by viewModel.uiState.collectAsState()
    val lifecycle = androidx.lifecycle.compose.LocalLifecycleOwner.current.lifecycle
    DisposableEffect(lifecycle) {
        viewModel.enter()
        val observer = androidx.lifecycle.LifecycleEventObserver { _, event ->
            if (event == androidx.lifecycle.Lifecycle.Event.ON_STOP) viewModel.leave()
            else if (event == androidx.lifecycle.Lifecycle.Event.ON_START) viewModel.enter()
        }
        lifecycle.addObserver(observer)
        onDispose { lifecycle.removeObserver(observer); viewModel.leave() }
    }
    val isRfidMode = state.scanMode == SettingsDataStore.SCAN_MODE_RFID

    Scaffold(
        topBar = {
            TopAppBar(
                title = { ScreenTitle(stringResource(R.string.nav_scan)) },
                navigationIcon = {
                    BackButton(onBack)
                },
                actions = {
                    // Show current scan mode indicator
                    Icon(
                        if (isRfidMode) Icons.Default.Sensors else Icons.Default.QrCodeScanner,
                        contentDescription = stringResource(if (isRfidMode) R.string.scan_mode_rfid else R.string.scan_mode_barcode),
                        tint = MaterialTheme.colorScheme.primary,
                        modifier = Modifier.padding(end = 16.dp),
                    )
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
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            if (isRfidMode) Button(onClick = viewModel::toggleRfidScan, modifier = Modifier.mainButton()) {
                Text(if (state.isScanning) stringResource(R.string.stop_rfid) else stringResource(R.string.start_rfid))
            }
            if (state.isLoading) {
                CircularProgressIndicator(modifier = Modifier.padding(32.dp))
            } else if (state.equipment != null) {
                // Barcode scan result
                val eq = state.equipment!!
                EquipmentCard(eq, onClick = { viewModel.leave(); onEquipmentDetail(eq.id) })

                if (eq.status == EquipmentStatus.CHECKED_OUT && eq.projectName != null) {
                    Spacer(Modifier.height(12.dp))
                    Card(
                        modifier = Modifier.fillMaxWidth(),
                        colors = CardDefaults.cardColors(
                            containerColor = MaterialTheme.colorScheme.primaryContainer,
                        ),
                    ) {
                        Row(
                            modifier = Modifier.fillMaxWidth().padding(16.dp),
                            horizontalArrangement = Arrangement.SpaceBetween,
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Column(modifier = Modifier.weight(1f)) {
                                Text(
                                    stringResource(R.string.scan_on_job, eq.projectName),
                                    style = MaterialTheme.typography.bodyLarge,
                                    fontWeight = FontWeight.Bold,
                                    color = MaterialTheme.colorScheme.onPrimaryContainer,
                                )
                            }
                            if (eq.projectId != null && onNavigateToJob != null) {
                                FilledTonalButton(onClick = { onNavigateToJob(eq.projectId) }) {
                                    Text(stringResource(R.string.scan_go_to_job))
                                    Spacer(Modifier.width(4.dp))
                                    Icon(Icons.AutoMirrored.Filled.ArrowForward, contentDescription = null, modifier = Modifier.size(18.dp))
                                }
                            }
                        }
                    }
                }

                Spacer(Modifier.height(24.dp))
                SideBySide({ half ->
                    Button(onClick = onCheckOut, contentPadding = PaddingValues(horizontal = 12.dp), modifier = half.heightIn(min = 56.dp)) {
                        Icon(Icons.Default.Output, contentDescription = null, modifier = Modifier.padding(end = 8.dp))
                        Text(stringResource(R.string.nav_checkout))
                    }
                }, { half ->
                    Button(onClick = onCheckIn, contentPadding = PaddingValues(horizontal = 12.dp), modifier = half.heightIn(min = 56.dp)) {
                        Icon(Icons.Default.Input, contentDescription = null, modifier = Modifier.padding(end = 8.dp))
                        Text(stringResource(R.string.nav_checkin))
                    }
                })
                Spacer(Modifier.height(16.dp))
                OutlinedButton(onClick = { viewModel.clearResult() }, modifier = Modifier.mainButton()) {
                    Text(stringResource(R.string.scan_ready))
                }
            } else {
                // Waiting for scan
                Spacer(Modifier.height(48.dp))
                Icon(
                    if (isRfidMode) Icons.Default.Sensors else Icons.Default.QrCodeScanner,
                    contentDescription = null,
                    modifier = Modifier.size(96.dp),
                    tint = if (state.isScanning) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.primary.copy(alpha = 0.5f),
                )
                Spacer(Modifier.height(16.dp))

                Text(
                    if (isRfidMode) {
                        if (state.isScanning) stringResource(R.string.scan_rfid_reading) else stringResource(R.string.scan_rfid_trigger)
                    } else {
                        stringResource(R.string.scan_barcode_trigger)
                    },
                    style = MaterialTheme.typography.headlineSmall,
                    textAlign = TextAlign.Center,
                    color = if (state.isScanning) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurface,
                )

                Spacer(Modifier.height(16.dp))
                ButtonRow {
                    listOf(SettingsDataStore.SCAN_MODE_BARCODE to stringResource(R.string.barcode), SettingsDataStore.SCAN_MODE_RFID to "RFID").forEach { (mode, label) ->
                        FilterChip(selected = state.scanMode == mode, onClick = { viewModel.changeMode(mode) }, label = { Text(label) })
                    }
                }

                state.error?.let {
                    Spacer(Modifier.height(16.dp))
                    Text(it, color = MaterialTheme.colorScheme.error)
                    if (state.pendingRfidTag != null) {
                        Spacer(Modifier.height(12.dp))
                        Button(
                            onClick = { viewModel.leave(); onAssignRfid(state.pendingRfidTag) },
                            modifier = Modifier.mainButton(),
                        ) {
                            Icon(Icons.Default.Link, contentDescription = null, modifier = Modifier.padding(end = 8.dp))
                            Text(stringResource(R.string.scan_assign_rfid))
                        }
                        Text(
                            stringResource(R.string.scan_assign_rfid_hint),
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            modifier = Modifier.padding(top = 4.dp),
                        )
                    }
                }

                // Show RFID tags if in RFID mode
                if (isRfidMode && state.rfidTags.isNotEmpty()) {
                    Spacer(Modifier.height(24.dp))
                    Text(
                        pluralStringResource(R.plurals.scan_tags_found, state.rfidTags.size, state.rfidTags.size),
                        style = MaterialTheme.typography.titleMedium,
                        color = MaterialTheme.colorScheme.primary,
                    )
                    Spacer(Modifier.height(8.dp))
                    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        state.rfidTags.forEach { tag ->
                            val identifier = tag.epc
                            Card(
                                onClick = { viewModel.onRfidTagTapped(identifier) },
                                modifier = Modifier.fillMaxWidth(),
                            ) {
                                Row(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .padding(12.dp),
                                    horizontalArrangement = Arrangement.SpaceBetween,
                                    verticalAlignment = Alignment.CenterVertically,
                                ) {
                                    Column(modifier = Modifier.weight(1f)) {
                                        Text(
                                            tag.epc,
                                            style = MaterialTheme.typography.bodyLarge,
                                            fontFamily = FontFamily.Monospace,
                                            fontWeight = FontWeight.Bold,
                                        )
                                        if (tag.tid.isNotBlank()) {
                                            Text(
                                                stringResource(R.string.tid, tag.tid),
                                                style = MaterialTheme.typography.bodySmall,
                                                fontFamily = FontFamily.Monospace,
                                                color = MaterialTheme.colorScheme.primary.copy(alpha = 0.7f),
                                            )
                                        }
                                    }
                                    Column(horizontalAlignment = Alignment.End) {
                                        Text(
                                            stringResource(R.string.signal_2, tag.rssi),
                                            style = MaterialTheme.typography.bodySmall,
                                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                                        )
                                        Icon(
                                            Icons.Default.TouchApp,
                                            contentDescription = null,
                                            tint = MaterialTheme.colorScheme.primary.copy(alpha = 0.5f),
                                            modifier = Modifier.size(16.dp),
                                        )
                                    }
                                }
                            }
                        }
                    }
                    Spacer(Modifier.height(8.dp))
                    OutlinedButton(onClick = { viewModel.clearResult() }, modifier = Modifier.mainButton()) {
                        Text(stringResource(R.string.scan_tags_clear))
                    }
                }
            }
        }
    }
}
