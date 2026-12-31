package com.rentflow.scanner.ui.transfers

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import com.rentflow.scanner.R
import com.rentflow.scanner.data.api.StockLocation
import com.rentflow.scanner.data.api.TransferLine
import com.rentflow.scanner.data.repository.TransferWorkspace
import com.rentflow.scanner.i18n.text
import com.rentflow.scanner.ui.components.*

internal fun transferStatus(status: String) = when (status) { "planned" -> text(R.string.planned_4); "in_transit" -> text(R.string.in_transit); "completed" -> text(R.string.finished); else -> text(R.string.cancelled) }
private fun actionLabel(action: String) = when (action) {
    "dispatch" -> text(R.string.send); "receive" -> text(R.string.arrived); "return_to_source" -> text(R.string.back_old_place); "resolve_loss" -> text(R.string.report_loss); else -> text(R.string.cancel_transfer)
}
/** Only unusual steps need an explanation from the user. */
private fun suggestedReason(action: String) = when (action) { "dispatch" -> text(R.string.transfer); "receive" -> text(R.string.arrived); else -> "" }
internal fun lineProgress(line: TransferLine): String = listOfNotNull(
    text(R.string.pcs_2, line.quantity) + if (line.stock_class == "blocked") text(R.string.blocked_2) else "",
    line.quantity_in_transit.takeIf { it > 0 }?.let { text(R.string.in_transit_2, it) },
    (line.received_available + line.received_blocked).takeIf { it > 0 }?.let { text(R.string.arrived_2, it) + if (line.received_blocked > 0) text(R.string.them_damaged, line.received_blocked) else "" },
    (line.returned_available + line.returned_blocked).takeIf { it > 0 }?.let { text(R.string.back_at_old_place, it) },
    line.quantity_lost.takeIf { it > 0 }?.let { text(R.string.lost, it) },
).joinToString(" · ")

@Composable
fun TransferScreen(onBack: () -> Unit, vm: TransferViewModel = hiltViewModel()) {
    val state by vm.state.collectAsState(); val w = state.workspace
    var action by remember { mutableStateOf<String?>(null) }
    DisposableEffect(Unit) { onDispose { vm.stop() } }
    // Back leads from a transfer to the list first.
    val inside = w?.pending != true && (state.creating || w?.detail != null)
    val back = { if (inside) vm.overview() else onBack() }
    BackHandler(enabled = inside, onBack = back)
    WorkScreen(stringResource(R.string.home_transfers), back) {
        state.error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
        if (state.busy) LinearProgressIndicator(Modifier.fillMaxWidth())
        when {
            w?.pending == true -> {
                Text(if (w.receipt != null) stringResource(R.string.booked_load_current_state) else stringResource(R.string.server_has_not_confirmed_yet_do))
                Button(onClick = vm::retry, enabled = !state.busy && !w.rejected, modifier = Modifier.mainButton()) { Text(if (w.receipt != null) stringResource(R.string.load_state) else stringResource(R.string.send_once_more)) }
                if (w.rejected) TextButton(onClick = vm::dismissRejected) { Text(stringResource(R.string.close_rejected_request)) }
            }
            state.creating -> NewTransfer(state, vm)
            w?.detail != null -> TransferDetails(w, state, vm) { action = it }
            else -> {
                if (state.canManage) Button(onClick = vm::begin, enabled = !state.busy, modifier = Modifier.mainButton()) { Text(stringResource(R.string.new_transfer)) }
                state.transfers.forEach { item ->
                    OutlinedButton(onClick = { vm.open(item.id) }, enabled = !state.busy, modifier = Modifier.mainButton()) {
                        Text("${transferStatus(item.status)} · ${pluralStringResource(R.plurals.items_count, item.line_count, item.line_count)} · ${displayMoment(item.created_at)}")
                    }
                }
                if (state.loaded && state.transfers.isEmpty()) Text(stringResource(R.string.no_transfers_yet))
                TextButton(onClick = vm::list, enabled = !state.busy) { Text(stringResource(R.string.refresh)) }
            }
        }
    }
    val line = w?.detail?.lines?.find { it.id == state.selectedLine }
    action?.let { a -> TransferAction(a, w, line, state.busy, { action = null }) { available, blocked, quantity, reason -> vm.act(a, available, blocked, quantity, reason); action = null } }
}

@Composable private fun NewTransfer(state: TransferUiState, vm: TransferViewModel) {
    var identifier by remember { mutableStateOf("") }
    TextButton(onClick = vm::overview, enabled = !state.busy) { Text(stringResource(R.string.overview)) }
    val selection = state.selection
    if (selection == null) {
        Text(if (state.plans.isEmpty()) stringResource(R.string.which_item_do_you_want_move) else stringResource(R.string.scan_another_item_or_save))
        Button(onClick = vm::barcode, enabled = !state.busy, modifier = Modifier.mainButton()) { Text(stringResource(R.string.scan_barcode)) }
        Row(verticalAlignment = Alignment.CenterVertically) {
            OutlinedTextField(identifier, { identifier = it }, singleLine = true, label = { Text(stringResource(R.string.type_in_barcode)) }, modifier = Modifier.weight(1f))
            TextButton(onClick = { vm.scan(identifier); identifier = "" }, enabled = identifier.isNotBlank() && !state.busy) { Text(stringResource(R.string.open)) }
        }
    } else {
        var kind by remember(selection) { mutableStateOf("available") }; var quantity by remember(selection) { mutableStateOf("") }
        val sources = selection.locations.filter { selection.stock.quantity(it.id, kind) > 0 }
        var from by remember(selection, kind) { mutableStateOf(sources.singleOrNull()?.id) }; var to by remember(selection) { mutableStateOf<String?>(null) }
        Text(state.selected?.title.orEmpty(), style = MaterialTheme.typography.titleLarge)
        if (selection.stock.quantity_blocked > 0) ButtonRow {
            FilterChip(kind == "available", { kind = "available" }, { Text(stringResource(R.string.usable_pieces)) })
            FilterChip(kind == "blocked", { kind = "blocked" }, { Text(stringResource(R.string.blocked_pieces)) })
        }
        if (sources.isEmpty()) Text(stringResource(R.string.item_has_no_storage_location_assign), color = MaterialTheme.colorScheme.error)
        else {
            LocationChoice(stringResource(R.string.from), from, sources.map { LocationOption(it.id, stringResource(R.string.pcs_3, it.code, selection.stock.quantity(it.id, kind))) }, selectedKnown = from != null) { from = it; if (to == it) to = null }
            LocationChoice(stringResource(R.string.to), to, selection.locations.filter { it.is_active && it.id != from }.map { LocationOption(it.id, it.code) }, selectedKnown = to != null) { to = it }
            OutlinedTextField(quantity, { quantity = digitsOnly(it) }, singleLine = true, label = { Text(stringResource(R.string.quantity)) }, modifier = Modifier.fillMaxWidth(),
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number))
            Button(onClick = { vm.add(from, to, kind, quantity) }, enabled = !state.busy && from != null && to != null && quantity.isNotBlank(), modifier = Modifier.mainButton()) { Text(stringResource(R.string.add_2)) }
        }
        TextButton(onClick = vm::dropSelection, enabled = !state.busy) { Text(stringResource(R.string.choose_another_item)) }
    }
    if (state.plans.isNotEmpty()) {
        HorizontalDivider()
        state.plans.forEachIndexed { i, plan ->
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(stringResource(R.string.pcs_4, state.names[plan.equipment_id].orEmpty(), plan.quantity, place(plan.from_location_id, state.places), place(plan.to_location_id, state.places)), Modifier.weight(1f))
                TextButton(onClick = { vm.remove(i) }, enabled = !state.busy) { Text(stringResource(R.string.remove)) }
            }
        }
        if (selection == null) Button(onClick = vm::create, enabled = !state.busy, modifier = Modifier.mainButton()) { Text(stringResource(R.string.save_transfer)) }
    }
}
private fun place(id: String, places: List<StockLocation>) = locationLabel(id, places)

@Composable private fun TransferDetails(w: TransferWorkspace, state: TransferUiState, vm: TransferViewModel, choose: (String) -> Unit) {
    val detail = w.detail ?: return; val status = detail.transfer.status
    TextButton(onClick = vm::overview, enabled = !state.busy) { Text(stringResource(R.string.overview)) }
    Text(transferStatus(status), style = MaterialTheme.typography.titleLarge)
    if (status == "in_transit" && detail.lines.size > 1) Text(stringResource(R.string.scan_or_tap_item_that_has))
    detail.lines.forEach { line ->
        val text = "${line.equipment_name}\n${locationLabel(line.from_location_id, w.catalog)} → ${locationLabel(line.to_location_id, w.catalog)}\n${lineProgress(line)}"
        if (status == "in_transit" && detail.lines.size > 1) FilterChip(state.selectedLine == line.id, { vm.selectLine(line.id) }, { Text(text, Modifier.padding(vertical = 8.dp)) }, modifier = Modifier.fillMaxWidth())
        else Text(text)
    }
    if (!state.canOperate) return
    val line = detail.lines.find { it.id == state.selectedLine }
    val actions = when {
        status == "planned" -> listOf("dispatch") + if (state.canManage) listOf("cancel") else emptyList()
        status == "in_transit" && line != null && line.quantity_in_transit > 0 -> listOf("receive", "return_to_source") + if (state.canManage) listOf("resolve_loss") else emptyList()
        else -> emptyList()
    }
    actions.forEachIndexed { i, a ->
        if (i == 0) Button(onClick = { choose(a) }, enabled = !state.busy, modifier = Modifier.mainButton()) { Text(actionLabel(a)) }
        else OutlinedButton(onClick = { choose(a) }, enabled = !state.busy, modifier = Modifier.mainButton()) { Text(actionLabel(a)) }
    }
}

@Composable private fun TransferAction(action: String, w: TransferWorkspace?, line: TransferLine?, busy: Boolean, close: () -> Unit, confirm: (String, String, String, String) -> Unit) {
    val open = line?.quantity_in_transit ?: 0
    var available by remember(action) { mutableStateOf(if (line?.stock_class == "blocked") "0" else "$open") }
    var blocked by remember(action) { mutableStateOf(if (line?.stock_class == "blocked") "$open" else "0") }
    var quantity by remember(action) { mutableStateOf("") }; var reason by remember(action) { mutableStateOf(suggestedReason(action)) }
    val counted = (available.toLongOrNull() ?: 0) + (blocked.toLongOrNull() ?: 0); val moves = action in listOf("receive", "return_to_source")
    val valid = when { moves -> counted in 1..open; action == "resolve_loss" -> (quantity.toLongOrNull() ?: 0) in 1..open; else -> true }
    val number = KeyboardOptions(keyboardType = KeyboardType.Number)
    AlertDialog(onDismissRequest = close, title = { Text(actionLabel(action)) }, text = {
        Column(Modifier.heightIn(max = 400.dp).verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            if (action in listOf("dispatch", "cancel")) w?.detail?.lines?.forEach { Text(stringResource(R.string.pcs_4, it.equipment_name, it.quantity, locationLabel(it.from_location_id, w.catalog), locationLabel(it.to_location_id, w.catalog))) }
            else line?.let { Text(stringResource(R.string.in_transit_3, it.equipment_name, open)) }
            if (moves) {
                OutlinedTextField(available, { available = digitsOnly(it) }, singleLine = true, keyboardOptions = number, label = { Text(stringResource(R.string.ok)) })
                OutlinedTextField(blocked, { blocked = digitsOnly(it) }, singleLine = true, keyboardOptions = number, label = { Text(stringResource(R.string.status_damaged)) })
                if (counted > open) Text(stringResource(R.string.only_in_transit, open), color = MaterialTheme.colorScheme.error)
            }
            if (action == "resolve_loss") OutlinedTextField(quantity, { quantity = digitsOnly(it) }, singleLine = true, keyboardOptions = number, label = { Text(stringResource(R.string.lost_quantity)) })
            OutlinedTextField(reason, { reason = it }, label = { Text(stringResource(R.string.reason)) })
        }
    }, confirmButton = { Button(enabled = reason.isNotBlank() && valid && !busy, onClick = { confirm(available, blocked, quantity, reason) }) { Text(stringResource(R.string.book)) } },
        dismissButton = { TextButton(onClick = close) { Text(stringResource(R.string.back)) } })
}
