package com.rentflow.scanner.ui.inventory

import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.rememberScrollState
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
import com.rentflow.scanner.ui.components.locationLabel

@Composable
fun CountActions(state: InventoryUiState, vm: InventoryViewModel) {
    var action by remember { mutableStateOf<String?>(null) }
    var reason by remember { mutableStateOf("") }
    CountStartDialog(state, vm)
    val workspace = state.workspace
    val ready = !state.isLoading && workspace?.pending.orEmpty().isEmpty() && !state.pendingStart
    if (state.pendingStart) {
        if (!state.rejectedStart && !state.resolvingStart) Button(onClick = vm::retryStart, enabled = !state.isLoading, modifier = Modifier.mainButton()) { Text(stringResource(R.string.send_same_start_again)) }
        Button(onClick = vm::discardStart, enabled = !state.isLoading, modifier = Modifier.mainButton()) { Text(if (state.resolvingStart) stringResource(R.string.continue_clarification) else stringResource(R.string.ask_server)) }
    }
    if (!state.canManage) {
        Text(stringResource(R.string.starting_approving_need_warehouse_manager, if (state.canMeasure) stringResource(R.string.staff_can_count) else stringResource(R.string.read_only)), style = MaterialTheme.typography.bodySmall)
    } else {
        ButtonRow {
            TextButton(onClick = vm::beginStart, enabled = ready) { Text(stringResource(R.string.new_entry)) }
            if (workspace?.detail?.check?.status == "in_progress") {
                TextButton(onClick = { action = "complete"; reason = "" }, enabled = ready && workspace.detail.lines.all { it.measured_available != null }) { Text(stringResource(R.string.finish)) }
                TextButton(onClick = { action = "cancel"; reason = "" }, enabled = ready) { Text(stringResource(R.string.cancel)) }
            }
        }
        if (workspace?.detail?.check?.status == "in_progress") ButtonRow {
            if (state.discovered != null) TextButton(onClick = { action = "include_equipment" }, enabled = ready) { Text(stringResource(R.string.add_scanned_item)) }
            if (state.selectedKey != null) TextButton(onClick = { action = "recount_equipment" }, enabled = ready) { Text(stringResource(R.string.recount_item)) }
        }
    }
    if (workspace?.pending?.isNotEmpty() == true) TextButton(onClick = { action = "discard" }) { Text(stringResource(R.string.ask_server_about_unclear_count)) }
    action?.let { selected ->
        AlertDialog(onDismissRequest = { action = null }, title = { Text(when (selected) {
            "create" -> stringResource(R.string.start_count); "complete" -> stringResource(R.string.apply_counted_stock); "cancel" -> stringResource(R.string.cancel_count)
            "recount_equipment" -> stringResource(R.string.recount_item); "discard" -> stringResource(R.string.clarify_unclear_count); else -> stringResource(R.string.add_item)
        }) }, text = {
            Column(Modifier.heightIn(max = 400.dp).verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                when (selected) {
                    "complete" -> {
                        Text(pluralStringResource(R.plurals.count_lines_become_stock, workspace?.detail?.lines.orEmpty().size, workspace?.detail?.lines.orEmpty().size))
                        LazyColumn(Modifier.heightIn(max = 200.dp)) {
                            items(workspace?.detail?.lines.orEmpty().filter { it.expected_available != it.measured_available || it.expected_blocked != it.measured_blocked }, key = { it.key }) { line ->
                                Text(stringResource(R.string.available_blocked_3, workspace?.detail?.equipment?.find { it.equipment_id == line.equipment_id }?.name.orEmpty(), locationLabel(line.location_id, workspace?.locations.orEmpty()), line.expected_available, line.expected_blocked, line.measured_available ?: 0, line.measured_blocked ?: 0))
                            }
                        }
                    }
                    "recount_equipment" -> Text(stringResource(R.string.all_counts_item_deleted_current_stock))
                    "discard" -> Text(stringResource(R.string.server_confirms_first_request_or_blocks))
                    "cancel" -> Text(stringResource(R.string.count_ends_without_changing_any_stock))
                    else -> Text(stringResource(R.string.scanned_item_added_count_then_count, state.discovered.orEmpty()))
                }
                if (selected in listOf("complete", "cancel")) OutlinedTextField(reason, { reason = it }, label = { Text(stringResource(R.string.reason_required)) })
            }
        }, confirmButton = {
            TextButton(enabled = !state.isLoading && (selected !in listOf("complete", "cancel") || reason.isNotBlank()), onClick = {
                when (selected) { "discard" -> vm.discardRejected(); else -> vm.manage(selected, reason) }
                action = null
            }) { Text(stringResource(R.string.confirm)) }
        }, dismissButton = { TextButton(onClick = { action = null }) { Text(stringResource(R.string.back)) } })
    }
}
