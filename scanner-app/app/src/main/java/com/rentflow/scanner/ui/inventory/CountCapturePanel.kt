package com.rentflow.scanner.ui.inventory

import com.rentflow.scanner.ui.components.ButtonRow
import com.rentflow.scanner.ui.components.mainButton
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.rentflow.scanner.R
import com.rentflow.scanner.data.repository.captureState

@Composable
fun CountCapturePanel(state: InventoryUiState, vm: InventoryViewModel) {
    val w = state.workspace ?: return
    val capture = w.captureState
    var history by remember { mutableStateOf(false) }
    var expanded by remember { mutableStateOf(false) }
    var locationMenu by remember { mutableStateOf(false) }
    var exclude by remember { mutableStateOf<String?>(null) }
    var reason by remember { mutableStateOf("") }
    TextButton(onClick = { expanded = !expanded }) { val codes = capture.observations.count { it.status != "excluded" }; Text(pluralStringResource(R.plurals.rfid_codes_count, codes, codes)) }
    if (expanded) {
        Box {
            TextButton(onClick = { locationMenu = true }, enabled = !state.capturing && !state.isLoading) {
                Text(if (!capture.locationChosen) stringResource(R.string.choose_location) else w.locations.find { it.id == capture.locationId }?.code ?: capture.locationId ?: stringResource(R.string.not_assigned))
            }
            DropdownMenu(locationMenu, { locationMenu = false }) {
                w.detail.check.location_ids.forEach { id -> DropdownMenuItem(text = { Text(w.locations.find { it.id == id }?.code ?: id ?: stringResource(R.string.not_assigned)) }, onClick = { locationMenu = false; vm.captureLocation(id) }) }
            }
        }
        ButtonRow {
            listOf("available" to stringResource(R.string.status_available), "blocked" to stringResource(R.string.blocked)).forEach { (value, label) ->
                FilterChip(selected = capture.stockClass == value, onClick = { vm.captureClass(value) }, label = { Text(label) }, enabled = !state.capturing && !state.isLoading)
            }
        }
        if (state.capturing) Button(onClick = vm::stopCapture, modifier = Modifier.mainButton()) { Text(stringResource(R.string.stop_rfid_reading)) }
        else Button(onClick = vm::startCapture, enabled = !state.isLoading && state.canMeasure && capture.locationChosen && capture.stockClass != null && w.detail.check.status == "in_progress", modifier = Modifier.mainButton()) { Text(stringResource(R.string.start_rfid_reading)) }
        Text(stringResource(R.string.reading_tag_again_does_not_count), style = MaterialTheme.typography.bodySmall)
        LazyColumn(Modifier.heightIn(max = 280.dp)) {
            items(capture.observations.filter { it.status != "excluded" }, key = { it.key }) { row ->
                val name = w.detail.equipment.find { it.equipment_id == row.equipmentId }?.name ?: stringResource(R.string.unknown_item)
                Text("${name} · ${row.epc} · ${w.locations.find { it.id == row.locationId }?.code ?: row.locationId ?: stringResource(R.string.not_assigned)} · ${if (row.stockClass == "blocked") stringResource(R.string.blocked_lower) else stringResource(R.string.available_2)}")
                Text(row.message, color = if (row.status == "identified") MaterialTheme.colorScheme.onSurface else MaterialTheme.colorScheme.error)
                ButtonRow {
                    if (row.status == "identified") TextButton(onClick = { vm.chooseObservation(row.key) }) { Text(stringResource(R.string.enter_quantity)) }
                    else TextButton(onClick = { vm.inspectObservation(row.key) }, enabled = !state.isLoading) { Text(stringResource(R.string.check_online)) }
                    TextButton(onClick = { exclude = row.key; reason = "" }, enabled = !state.isLoading) { Text(stringResource(R.string.exclude)) }
                }
            }
        }
    }
    val excluded = capture.observations.filter { it.status == "excluded" }
    if (expanded && excluded.isNotEmpty()) {
        TextButton(onClick = { history = !history }) { Text(pluralStringResource(R.plurals.excluded_scans_count, excluded.size, excluded.size, if (history) stringResource(R.string.hide_lower) else stringResource(R.string.show_lower))) }
        if (history) LazyColumn(Modifier.heightIn(max = 160.dp)) { items(excluded, key = { it.key }) { row -> Text("${row.epc} · ${row.exclusionReason ?: row.message}") } }
    }
    exclude?.let { key -> AlertDialog(onDismissRequest = { exclude = null }, title = { Text(stringResource(R.string.exclude_scan)) }, text = {
        Column { Text(stringResource(R.string.scan_stays_saved_with_reason_does)); OutlinedTextField(reason, { reason = it }, label = { Text(stringResource(R.string.reason_2)) }) }
    }, confirmButton = { TextButton(enabled = reason.isNotBlank(), onClick = { vm.excludeObservation(key, reason); exclude = null }) { Text(stringResource(R.string.confirm)) } }, dismissButton = { TextButton(onClick = { exclude = null }) { Text(stringResource(R.string.back)) } }) }
}
