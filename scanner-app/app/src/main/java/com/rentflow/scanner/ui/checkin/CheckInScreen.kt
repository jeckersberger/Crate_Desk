package com.rentflow.scanner.ui.checkin

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.AssignmentReturn
import androidx.compose.material.icons.filled.Sensors
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import com.rentflow.scanner.R
import com.rentflow.scanner.ui.components.*
import com.rentflow.scanner.ui.theme.Warning
import com.rentflow.scanner.ui.theme.Success

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun CheckInScreen(
    onBack: () -> Unit,
    onCompleted: () -> Unit,
    viewModel: CheckInViewModel = hiltViewModel(),
) {
    val state by viewModel.uiState.collectAsState()

    LaunchedEffect(state.completed) {
        if (state.completed) onCompleted()
    }

    DisposableEffect(Unit) {
        onDispose(viewModel::stopRfidBulk)
    }

    PhotoCamera(state.photoCapture, viewModel::onPhotoTaken)

    // Signature dialog
    if (state.showSignature) {
        AlertDialog(
            onDismissRequest = viewModel::dismissSignature,
            title = { Text(stringResource(R.string.signature_title)) },
            text = {
                SignatureCanvas(
                    onSignatureComplete = { bitmap -> viewModel.completeWithSignature(bitmap) },
                )
            },
            confirmButton = {},
            dismissButton = {
                OutlinedButton(onClick = viewModel::dismissSignature) {
                    Text(stringResource(R.string.cancel))
                }
            },
        )
    }

    // Auto-detection dialog
    state.autoDetectedProject?.let { project ->
        AlertDialog(
            onDismissRequest = viewModel::dismissAutoDetectedProject,
            icon = {
                Icon(
                    Icons.AutoMirrored.Filled.AssignmentReturn,
                    contentDescription = null,
                    tint = MaterialTheme.colorScheme.primary,
                    modifier = Modifier.size(32.dp),
                )
            },
            title = { Text(stringResource(R.string.checkin_auto_detected, project.name)) },
            confirmButton = {
                Button(onClick = viewModel::confirmAutoDetectedProject) {
                    Text(stringResource(R.string.confirm))
                }
            },
            dismissButton = {
                OutlinedButton(onClick = viewModel::dismissAutoDetectedProject) {
                    Text(stringResource(R.string.cancel))
                }
            },
        )
    }

    // Without anything scanned, back leads to the choice of projects; a started list stays saved as a draft.
    val back = {
        if (state.showSummary) viewModel.dismissSummary()
        else if (state.selectedProject != null && state.scannedItems.isEmpty() && !state.bookingStarted && !state.isLoading) viewModel.discardDraft()
        else { viewModel.stopRfidBulk(); onBack() }
    }
    BackHandler(onBack = back)

    Scaffold(
        topBar = {
            TopAppBar(
                title = { ScreenTitle(stringResource(R.string.checkin_title)) },
                navigationIcon = { BackButton(back) },
                actions = {
                    if (state.selectedProject != null && !state.bookingStarted && !state.showSummary) IconButton(onClick = viewModel::toggleRfidBulk) {
                        Icon(Icons.Default.Sensors, contentDescription = stringResource(R.string.rfid_bulk),
                            tint = if (state.isRfidBulkActive) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                },
            )
        },
    ) { padding ->
        Box(modifier = Modifier.fillMaxSize().padding(padding).padding(16.dp)) {
            when {
                state.showSummary -> CheckInSummary(state, viewModel::dismissSummary) { ReturnStatus(state, viewModel) }
                state.selectedProject == null -> ReturnChoice(state, viewModel)
                else -> ReturnScanning(state, viewModel)
            }
        }
    }
}

/** Saved booking, photos and messages; the same on every step of the return. */
@Composable
private fun ReturnStatus(state: CheckInUiState, viewModel: CheckInViewModel) = Column {
    if (!state.showSummary) BookingRecoveryPanel(state.sessionId, state.restored, state.bookingStarted,
        state.bookingConfirmed, state.isLoading, viewModel::discardDraft, { viewModel.completeWithSignature(null) },
        photos = false, protocolConfirmed = state.protocolConfirmed,
        release = if (state.canRelease && !state.bookingConfirmed) viewModel::releaseRejected else null,
        park = if (state.canPark && !state.bookingConfirmed) viewModel::parkBooking else null)
    state.notice?.let { Text(it, color = Warning) }
    if (!state.bookingStarted && state.scannedItems.any { it.photos.isNotEmpty() }) Text(stringResource(R.string.photos_saved_on_device_they_uploaded))
    ReturnPhotoPanel(state.photoUploads.orEmpty().filter { it.session == state.sessionId }, state.photoBusy, viewModel::retryPhotos)
    state.error?.let { Text(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(vertical = 4.dp)) }
}

@Composable
private fun ReturnChoice(state: CheckInUiState, viewModel: CheckInViewModel) {
    val jobs = if (state.showAllJobs) state.allCheckedOut else state.returningToday
    LazyColumn(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        item {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                ReturnStatus(state, viewModel)
                Text(stringResource(if (state.showAllJobs) R.string.checkin_open_returns else R.string.checkin_returning_today), style = MaterialTheme.typography.titleLarge)
                Text(stringResource(R.string.checkin_scan_hint), color = MaterialTheme.colorScheme.onSurfaceVariant)
                FilledTonalButton(onClick = viewModel::toggleShowAll, modifier = Modifier.mainButton()) {
                    Text(stringResource(if (state.showAllJobs) R.string.checkin_today_only else R.string.checkin_all_jobs))
                }
                CachedNotice(state.jobsSavedAt, viewModel::loadJobs)
                JobListState(jobs.isEmpty(), state.jobsLoading || state.isLoading, state.jobsError,
                    stringResource(if (state.showAllJobs) R.string.checkin_no_open_returns else R.string.checkin_no_returns_today),
                    viewModel::loadJobs)
            }
        }
        items(jobs, key = { it.id }) { project -> JobCard(project = project, onClick = { viewModel.selectProject(project) }) }
    }
}

@Composable
private fun ReturnScanning(state: CheckInUiState, viewModel: CheckInViewModel) {
    val editable = !state.bookingStarted && !state.isLoading
    val scanned = state.scannedItems.sumOf { it.quantity }
    Column(Modifier.fillMaxSize()) {
        LazyColumn(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            item {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    ReturnStatus(state, viewModel)
                    Text(state.selectedProject?.name.orEmpty(), style = MaterialTheme.typography.titleLarge)
                    if (!state.canPark) CachedNotice(state.listSavedAt, null)
                    if (state.equipmentLoadFailed) Button(onClick = { state.selectedProject?.let(viewModel::selectProject) }, modifier = Modifier.mainButton()) {
                        Text(stringResource(R.string.reload_project_items))
                    }
                    if (state.isLoading) LinearProgressIndicator(Modifier.fillMaxWidth())
                    if (state.expectedReturnCount > 0) {
                        val done = scanned >= state.expectedReturnCount
                        Text(stringResource(R.string.checkin_progress, scanned, state.expectedReturnCount), fontWeight = FontWeight.Bold,
                            color = if (done) Success else MaterialTheme.colorScheme.onSurface)
                        LinearProgressIndicator(
                            progress = { (scanned.toFloat() / state.expectedReturnCount).coerceIn(0f, 1f) },
                            modifier = Modifier.fillMaxWidth().height(8.dp).clip(RoundedCornerShape(4.dp)),
                            color = if (done) Success else MaterialTheme.colorScheme.primary,
                            trackColor = MaterialTheme.colorScheme.outlineVariant,
                        )
                    } else if (!state.isLoading && !state.equipmentLoadFailed) Text(stringResource(R.string.checkin_nothing_open))
                    if (state.scannedItems.isEmpty() && state.expectedReturnCount > 0) Text(stringResource(R.string.checkout_nothing_scanned))
                }
            }
            itemsIndexed(state.scannedItems, key = { _, item -> item.equipment.id }) { index, item ->
                CheckInItemCard(
                    item = item,
                    enabled = editable,
                    onConditionChange = { viewModel.updateCondition(index, it) },
                    onNotesChange = { viewModel.updateNotes(index, it) },
                    onPhoto = { viewModel.requestPhoto(index) },
                    onRemovePhoto = { photoIndex -> viewModel.removePhoto(index, photoIndex) },
                    onRemove = { viewModel.removeItem(index) },
                ) {
                    val locations = state.locations
                    if (locations == null) OutlinedButton(onClick = viewModel::loadLocations, enabled = !state.bookingStarted, modifier = Modifier.mainButton()) {
                        Text(stringResource(R.string.load_target_locations))
                    } else LocationChoice(stringResource(R.string.return_entry), item.locationId, listOf(LocationOption(null, stringResource(R.string.not_assigned))) +
                        locations.filter { it.is_active }.map { LocationOption(it.id, it.code) }, editable) { viewModel.selectDestination(index, it) }
                    BookingQuantity(item.quantity, state.expectedItems.find { it.equipment.id == item.equipment.id }?.outstanding ?: 0, editable) {
                        viewModel.updateQuantity(index, it)
                    }
                }
            }
            val open = state.stillOpen()
            if (open.isNotEmpty()) item {
                Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    Text(stringResource(R.string.checkin_still_open), style = MaterialTheme.typography.titleMedium)
                    open.forEach { (title, count) -> Text(stringResource(R.string.tour_load_row, count, title)) }
                }
            }
        }
        if (state.scannedItems.isNotEmpty() && !state.bookingStarted) OutlinedButton(onClick = { viewModel.completeCheckIn(signed = true) },
            enabled = !state.isLoading, modifier = Modifier.padding(top = 8.dp).mainButton()) { Text(stringResource(R.string.checkout_confirm_signed)) }
        if (state.scannedItems.isNotEmpty() && !state.canPark) Button(onClick = { viewModel.completeCheckIn() }, enabled = !state.isLoading,
            modifier = Modifier.padding(top = 8.dp).mainButton()) {
            if (state.isLoading) CircularProgressIndicator(modifier = Modifier.size(24.dp), color = MaterialTheme.colorScheme.onPrimary)
            else Text("${stringResource(if (state.bookingStarted) R.string.check_original_booking_handover else R.string.checkin_confirm)} ($scanned)")
        }
    }
}
