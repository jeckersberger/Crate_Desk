package com.rentflow.scanner.ui.inventory

import com.rentflow.scanner.ui.components.SideBySide
import com.rentflow.scanner.ui.components.WorkScreen
import com.rentflow.scanner.ui.components.mainButton
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.foundation.text.KeyboardOptions
import com.rentflow.scanner.R
import com.rentflow.scanner.ui.theme.Warning
import androidx.compose.foundation.layout.*
import com.rentflow.scanner.data.repository.captureState
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel

@Composable
fun InventoryScreen(onBack: () -> Unit, onCompleted: () -> Unit, viewModel: InventoryViewModel = hiltViewModel()) {
    val state by viewModel.uiState.collectAsState()
    DisposableEffect(Unit) { onDispose { viewModel.stopHardware() } }
    WorkScreen(stringResource(R.string.stock_count), onBack) {
        state.error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
        if (state.isLoading) LinearProgressIndicator(Modifier.fillMaxWidth())
        CountActions(state, viewModel)
        val workspace = state.workspace
        if (workspace == null) {
            Text(stringResource(R.string.open_existing_count_or_create_new))
            Button(onClick = viewModel::refreshList, modifier = Modifier.mainButton()) { Text(stringResource(R.string.load_counts)) }
            if (state.countsLoaded && state.counts.isEmpty()) Text(stringResource(R.string.no_counts_yet))
            LazyColumn(Modifier.heightIn(max = 480.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) { items(state.counts, key = { it.id }) { count ->
                CountCard(count, !state.isLoading) { viewModel.open(count.id) }
            } }
        } else {
            val count = workspace.detail.check
            val running = count.status == "in_progress"
            Text("${countStatusLabel(count.status)} · ${stringResource(R.string.count_progress, count.measured_line_count, count.line_count)}", style = MaterialTheme.typography.titleLarge)
            if (workspace.pending.isNotEmpty()) {
                Text(stringResource(R.string.saved_on_device_not_confirmed_yet, workspace.pending.size), color = Warning)
                Button(onClick = viewModel::sync, enabled = !state.isLoading, modifier = Modifier.mainButton()) { Text(stringResource(R.string.synchronise_check_again)) }
            } else if (running) OutlinedButton(onClick = viewModel::sync, enabled = !state.isLoading, modifier = Modifier.mainButton()) { Text(stringResource(R.string.synchronise_check_again)) }
            if (running) {
                CountCapturePanel(state, viewModel)
                Text(stringResource(R.string.rfid_only_recognises_item_not_number), style = MaterialTheme.typography.bodySmall)
            }
            val selected = workspace.projectedLines().find { it.key == state.selectedKey }
            if (selected != null && running) {
                Text(workspace.detail.equipment.find { it.equipment_id == selected.equipment_id }?.name ?: selected.equipment_id)
                Text(stringResource(R.string.expected_available_blocked, workspace.locations.find { it.id == selected.location_id }?.code ?: selected.location_id ?: stringResource(R.string.not_assigned), selected.expected_available, selected.expected_blocked))
                SideBySide(
                    { OutlinedTextField(state.available, { typed -> viewModel.available(com.rentflow.scanner.ui.components.digitsOnly(typed)) }, singleLine = true, keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number), label = { Text(stringResource(R.string.counted_available)) }, modifier = it) },
                    { OutlinedTextField(state.blocked, { typed -> viewModel.blocked(com.rentflow.scanner.ui.components.digitsOnly(typed)) }, singleLine = true, keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number), label = { Text(stringResource(R.string.counted_blocked)) }, modifier = it) },
                )
                Button(onClick = viewModel::save, enabled = !state.isLoading && state.canMeasure, modifier = Modifier.mainButton()) { Text(stringResource(R.string.save_count_on_device)) }
                workspace.detail.equipment.find { it.equipment_id == selected.equipment_id }?.let { equipment ->
                    if (equipment.current_stock_revision != equipment.baseline.stock_revision) Text(stringResource(R.string.stock_has_changed_since_start_count), color = MaterialTheme.colorScheme.error)
                }
            }
            LazyColumn(Modifier.heightIn(max = 480.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) { items(workspace.projectedLines(), key = { it.key }) { line ->
                val name = workspace.detail.equipment.find { it.equipment_id == line.equipment_id }?.name ?: line.equipment_id
                val location = workspace.locations.find { it.id == line.location_id }?.code ?: line.location_id ?: stringResource(R.string.not_assigned)
                val entered = workspace.captureState.drafts[line.key]?.takeIf { running }?.let { it.available to it.blocked }
                    ?.takeIf { it != (line.measured_available?.toString().orEmpty() to line.measured_blocked?.toString().orEmpty()) }
                CountLineCard(name, location, line, entered, running && line.key == state.selectedKey) { viewModel.select(line.key) }
            } }
            if (workspace.pending.isEmpty()) {
                TextButton(onClick = viewModel::refreshList) { Text(stringResource(R.string.load_more_counts)) }
                LazyColumn(Modifier.heightIn(max = 480.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) { items(state.counts.filter { it.id != count.id }, key = { it.id }) { other ->
                    CountCard(other, !state.isLoading) { viewModel.open(other.id) }
                } }
            }
        }
    }
}
