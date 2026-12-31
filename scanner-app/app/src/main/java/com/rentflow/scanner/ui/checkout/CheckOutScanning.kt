package com.rentflow.scanner.ui.checkout

import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Sensors
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.rentflow.scanner.R
import com.rentflow.scanner.domain.model.Equipment
import com.rentflow.scanner.ui.components.*
import com.rentflow.scanner.ui.theme.Warning
import com.rentflow.scanner.ui.theme.Success

/** Walk with the packing list, scan, and finish from the list of scanned devices. */
@Composable
internal fun CheckOutScanning(state: CheckOutUiState, viewModel: CheckOutViewModel, header: @Composable () -> Unit) {
    var showScanned by rememberSaveable { mutableStateOf(state.bookingStarted) }
    val rows = remember(state.expectedItems, state.issuedItems, state.scannedItems, state.quantities, state.shelves, state.locationNames) { state.packingRows() }
    val groups = remember(rows, state.packingSort, state.onlyOpen) { rows.grouped(state.packingSort, state.onlyOpen) }
    Column(Modifier.fillMaxSize()) {
        LazyColumn(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            item { header() }
            item { ScanningHead(state, viewModel) }
            item {
                TabRow(selectedTabIndex = if (showScanned) 1 else 0) {
                    Tab(selected = !showScanned, onClick = { showScanned = false }, text = { Text(stringResource(R.string.checkout_packing_list)) })
                    Tab(selected = showScanned, onClick = { showScanned = true }, text = { Text(stringResource(R.string.checkout_scanned_tab, state.scannedCount)) })
                }
            }
            if (showScanned) {
                if (state.scannedItems.isEmpty()) item { Text(stringResource(R.string.checkout_nothing_scanned), style = MaterialTheme.typography.bodyLarge) }
                items(state.scannedItems, key = { "scanned:${it.id}" }) { ScannedItem(state, it, viewModel) }
            } else if (!state.equipmentLoadFailed) {
                if (rows.isNotEmpty()) item { PackingListOptions(state.packingSort, state.onlyOpen, viewModel::sortPackingList, viewModel::showOnlyOpen) }
                if (rows.isNotEmpty() || !state.isLoading) packingList(groups, state.packingSort, planned = rows.isNotEmpty())
            }
        }
        if (state.scannedItems.isNotEmpty()) {
            if (state.canPark) Unit // Already stored; the way on is at the top.
            else if (showScanned) FinishButtons(state, viewModel)
            else OutlinedButton(onClick = { showScanned = true }, modifier = Modifier.mainButton().padding(top = 8.dp)) {
                Text(stringResource(R.string.checkout_go_to_scanned, state.scannedCount))
            }
        }
    }
}

@Composable
private fun ScanningHead(state: CheckOutUiState, viewModel: CheckOutViewModel) {
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Text(state.selectedProject?.name.orEmpty(), style = MaterialTheme.typography.titleLarge)
        if (!state.canPark) CachedNotice(state.listSavedAt, if (state.bookingStarted || state.isLoading) null else viewModel::refreshList)
        state.error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
        if (!state.bookingStarted && state.photos.isNotEmpty()) Text(stringResource(R.string.photos_saved_on_device_they_uploaded))
        IssuePhotoPanel(state, viewModel::retryPhotos)
        if (state.equipmentLoadFailed) Button(onClick = { state.selectedProject?.let(viewModel::selectProject) }, modifier = Modifier.mainButton()) {
            Text(stringResource(R.string.reload_project_items))
        }
        if (state.isLoading) LinearProgressIndicator(Modifier.fillMaxWidth())
        if (state.expectedItems.isNotEmpty()) {
            val done = state.scannedCount >= state.expectedCount
            val color = if (done) Success else MaterialTheme.colorScheme.primary
            Text(stringResource(R.string.checkout_progress, state.scannedCount, state.expectedCount), fontWeight = FontWeight.Bold,
                color = if (done) Success else MaterialTheme.colorScheme.onSurface)
            LinearProgressIndicator(progress = { (state.scannedCount.toFloat() / state.expectedCount.coerceAtLeast(1)).coerceIn(0f, 1f) },
                modifier = Modifier.fillMaxWidth().height(8.dp).clip(RoundedCornerShape(4.dp)), color = color,
                trackColor = MaterialTheme.colorScheme.outlineVariant)
        }
        if (state.isRfidBulkActive) RfidBulkCard(state.rfidResolving.isNotEmpty())
    }
}

/** What became of the pictures of this booking. */
@Composable
internal fun IssuePhotoPanel(state: CheckOutUiState, retry: () -> Unit) =
    ReturnPhotoPanel(state.photoUploads.orEmpty().filter { it.session == state.sessionId }, state.photoBusy, retry)

@Composable
private fun RfidBulkCard(resolving: Boolean) {
    Card(colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.primary.copy(alpha = 0.15f)), modifier = Modifier.fillMaxWidth()) {
        Row(Modifier.padding(12.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Icon(Icons.Default.Sensors, contentDescription = null, tint = MaterialTheme.colorScheme.primary)
            Column(Modifier.weight(1f)) {
                Text(stringResource(R.string.checkout_rfid_bulk), fontWeight = FontWeight.Bold, color = MaterialTheme.colorScheme.primary)
                Text(stringResource(R.string.checkout_rfid_auto_hint), style = MaterialTheme.typography.bodySmall)
            }
            if (resolving) CircularProgressIndicator(modifier = Modifier.size(20.dp), strokeWidth = 2.dp)
        }
    }
}

@Composable
private fun ScannedItem(state: CheckOutUiState, item: Equipment, viewModel: CheckOutViewModel) {
    val editable = !state.bookingStarted && !state.isLoading
    EquipmentCard(item, onRemove = if (state.bookingStarted) null else { { viewModel.removeItem(item) } }) {
        Spacer(Modifier.height(8.dp))
        val selection = state.locationSelections[item.id]
        if (selection == null) {
            OutlinedButton(onClick = { viewModel.loadLocations(item.id) }, enabled = !state.bookingStarted, modifier = Modifier.mainButton()) {
                Text(stringResource(R.string.load_source_stock))
            }
        } else {
            val options = state.issueSources(item.id).map { LocationOption(it, "${locationLabel(it, selection.locations)} (${selection.stock.quantity(it, "available")})") }
            if (options.isEmpty()) Text(stringResource(R.string.no_stock_to_issue), color = Warning)
            else LocationChoice(stringResource(R.string.issue_from), state.sources[item.id], options, editable, state.sources.containsKey(item.id)) {
                viewModel.selectSource(item.id, it)
            }
        }
        BookingQuantity(state.quantities[item.id] ?: 1, state.expectedItems.find { it.equipment.id == item.id }?.unissued ?: 0, editable) {
            viewModel.updateQuantity(item.id, it)
        }
        PhotoRow(state.photosOf(item.id), editable, onAdd = { viewModel.requestPhoto(item) }, onRemove = { viewModel.removePhoto(item, it) })
    }
}

@Composable
private fun FinishButtons(state: CheckOutUiState, viewModel: CheckOutViewModel) {
    val missing = state.scannedItems.count { !state.sources.containsKey(it.id) }
    Column(Modifier.padding(top = 8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        if (missing > 0 && !state.bookingStarted) Text(stringResource(R.string.checkout_sources_missing, missing), color = Warning)
        if (!state.bookingStarted) OutlinedButton(onClick = viewModel::requestSignature, enabled = !state.isLoading, modifier = Modifier.mainButton()) {
            Text(stringResource(R.string.checkout_confirm_signed))
        }
        Button(onClick = viewModel::completeCheckOutDirect, enabled = !state.isLoading, modifier = Modifier.mainButton()) {
            if (state.isLoading) CircularProgressIndicator(modifier = Modifier.size(24.dp), color = MaterialTheme.colorScheme.onPrimary)
            else Text("${stringResource(if (state.bookingStarted) R.string.check_original_booking_handover else R.string.checkout_confirm)} (${state.scannedCount})")
        }
    }
}
