package com.rentflow.scanner.ui.warehouse

import androidx.activity.compose.BackHandler
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import com.rentflow.scanner.R
import com.rentflow.scanner.i18n.text
import com.rentflow.scanner.ui.components.displayMoment
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import com.rentflow.scanner.data.api.*
import com.rentflow.scanner.data.repository.WarehouseDraft
import com.rentflow.scanner.ui.components.*

private fun conditionLabel(value: String) = when (value) {
    "operational" -> text(R.string.working); "good" -> text(R.string.good); "fair" -> text(R.string.used)
    "damaged" -> text(R.string.status_damaged); "decommissioned" -> text(R.string.condition_defective); else -> value
}
private fun actionLabel(value: String) = if (value == "receive_stock") text(R.string.goods_receipt) else text(R.string.damage)
private fun draftCommand(draft: WarehouseDraft): WarehouseCommand {
    require(draft.locationChosen) { text(R.string.choose_location_2) }
    return WarehouseCommand("00000000-0000-0000-0000-000000000001", draft.action,
    draft.selection.stock.stock_revision, draft.location, draft.quantity.trim().toLongOrNull() ?: error(text(R.string.enter_quantity_2)),
    draft.condition, draft.reason.trim(), draft.reference.trim())
}

@Composable
fun WarehouseBookingScreen(onBack: () -> Unit, vm: WarehouseBookingViewModel = hiltViewModel()) {
    val state by vm.state.collectAsState(); val lifecycle = LocalLifecycleOwner.current.lifecycle
    DisposableEffect(vm, lifecycle) {
        vm.enter(); val observer = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_STOP) vm.leave() else if (event == Lifecycle.Event.ON_START) vm.enter()
        }; lifecycle.addObserver(observer)
        onDispose { lifecycle.removeObserver(observer); vm.leave() }
    }
    var review by remember { mutableStateOf(false) }
    LaunchedEffect(state.owner) { review = false }
    val draft = state.selected
    // Back leads from the article to the choice first; the draft stays saved.
    val back = { if (draft != null) vm.close() else { vm.leave(); onBack() } }
    BackHandler(onBack = back)
    WorkScreen(stringResource(R.string.home_warehouse), back) {
        if (!state.canBook) Text(stringResource(R.string.read_only_you_need_staff_account))
        state.error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
        if (state.busy) LinearProgressIndicator(Modifier.fillMaxWidth())
        if (draft == null) ArticleChoice(state, vm) else {
            OutlinedButton(onClick = vm::close, enabled = !state.busy, modifier = Modifier.mainButton()) { Text(stringResource(R.string.choose_another_item)) }
            Text(draft.equipment.title, style = MaterialTheme.typography.titleLarge)
            Text(draft.equipment.barcode.orEmpty(), style = MaterialTheme.typography.bodySmall)
            BookingForm(draft, state, vm) { vm.stop(); review = true }
            TextButton(onClick = { vm.history() }, enabled = !state.busy) { Text(stringResource(R.string.show_earlier_bookings)) }
            state.history?.let { page ->
                if (page.items.isEmpty()) Text(stringResource(R.string.no_bookings_yet))
                page.items.forEach { receipt ->
                    TextButton(onClick = { vm.report(receipt) }) { Text(stringResource(R.string.pcs_5, actionLabel(receipt.action), receipt.quantity, displayMoment(receipt.accepted_at))) }
                }
                Pager(page.page, page.page * 50L < page.total, !state.busy, vm::history)
            }
        }
    }
    if (review && draft != null) AlertDialog(onDismissRequest = { review = false }, title = { Text(stringResource(R.string.confirm_2, actionLabel(draft.action))) }, text = {
        Column(Modifier.heightIn(max = 360.dp).verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(stringResource(R.string.pcs_5, draft.equipment.title, draft.quantity, conditionLabel(draft.condition)))
            Text(if (draft.location == null) stringResource(R.string.no_location) else locationLabel(draft.location, draft.selection.locations)); Text(stringResource(R.string.reason_4, draft.reason)); if (draft.reference.isNotBlank()) Text(stringResource(R.string.delivery_note, draft.reference))
            runCatching { warehousePreview(draft.selection.stock, draftCommand(draft)) }.getOrNull()?.let { WarehouseDelta(draft.selection.stock, it) }
            if (draft.action == "block_stock") Text(stringResource(R.string.blocked_pieces_may_missing_planned_projects))
        }
    }, confirmButton = { TextButton(onClick = { review = false; vm.submit() }, enabled = !state.busy) { Text(stringResource(R.string.book)) } },
        dismissButton = { TextButton(onClick = { review = false }) { Text(stringResource(R.string.back)) } })
    state.report?.let { receipt -> AlertDialog(onDismissRequest = { vm.report(null) }, title = { Text(stringResource(R.string.confirmed_stock_receipt)) }, text = {
        Column(Modifier.heightIn(max = 400.dp).verticalScroll(rememberScrollState())) {
            Text(stringResource(R.string.pcs_5, actionLabel(receipt.action), receipt.quantity, conditionLabel(receipt.condition)))
            Text(displayMoment(receipt.accepted_at)); Text(receipt.reason); if (receipt.reference.isNotBlank()) Text(stringResource(R.string.delivery_note, receipt.reference))
            WarehouseDelta(receipt.before, receipt.after)
        }
    }, confirmButton = { TextButton(onClick = { vm.report(null) }) { Text(stringResource(R.string.close)) } }) }
}

@Composable private fun ArticleChoice(state: WarehouseUiState, vm: WarehouseBookingViewModel) {
    var identifier by remember(state.owner) { mutableStateOf("") }
    Text(stringResource(R.string.scan_or_search_item))
    Button(onClick = vm::barcode, enabled = !state.busy, modifier = Modifier.mainButton()) { Text(stringResource(R.string.scan_barcode)) }
    OutlinedButton(onClick = { if (state.capturing) vm.stop() else vm.start() }, enabled = !state.busy, modifier = Modifier.mainButton()) {
        Text(if (state.capturing) stringResource(R.string.stop_rfid) else stringResource(R.string.read_rfid))
    }
    state.candidates.forEach { item ->
        Button(onClick = { vm.select(item) }, enabled = !state.busy, modifier = Modifier.mainButton()) { Text(stringResource(R.string.read, item.title, item.barcode.ifBlank { item.loan?.barcode.orEmpty() })) }
        if (item.id in state.cachedCandidates) Text(stringResource(R.string.recognised_offline_check_item), style = MaterialTheme.typography.bodySmall)
    }
    state.scanErrors.forEach { (code, error) -> Text("${code.substringAfter(':')}: $error", color = MaterialTheme.colorScheme.error) }
    if (state.scanErrors.isNotEmpty()) TextButton(onClick = vm::retryIdentifiers) { Text(stringResource(R.string.read_again)) }
    Row(verticalAlignment = androidx.compose.ui.Alignment.CenterVertically) {
        OutlinedTextField(identifier, { identifier = it }, singleLine = true, label = { Text(stringResource(R.string.type_in_barcode)) }, modifier = Modifier.weight(1f))
        TextButton(onClick = { vm.scan(identifier); identifier = "" }, enabled = identifier.isNotBlank() && !state.busy) { Text(stringResource(R.string.open)) }
    }
    val open = state.drafts.filter { it.receipt == null && it.resolution?.outcome != "cancelled" }
    if (open.isNotEmpty()) {
        Text(stringResource(R.string.not_finished_yet), style = MaterialTheme.typography.titleMedium)
        open.asReversed().forEach { row ->
            TextButton(onClick = { vm.open(row.id) }, enabled = !state.busy) {
                Text("${row.equipment.title} · ${actionLabel(row.action)} · ${if (row.command != null) stringResource(R.string.confirmation_open) else stringResource(R.string.draft)}")
            }
        }
    }
    OutlinedTextField(state.query, { vm.search(it) }, label = { Text(stringResource(R.string.search_item)) }, singleLine = true, modifier = Modifier.fillMaxWidth())
    state.articles?.let { page ->
        page.items.forEach { item -> TextButton(onClick = { vm.select(item) }, enabled = !state.busy) { Text("${item.title} · ${item.barcode.ifBlank { item.loan?.barcode.orEmpty() }}") } }
        Pager(page.page, page.page * 50L < page.total, !state.busy) { vm.search(page = it) }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable private fun BookingForm(current: WarehouseDraft, state: WarehouseUiState, vm: WarehouseBookingViewModel, review: () -> Unit) {
    if (current.id in state.unsavedDrafts) Text(stringResource(R.string.saving_your_input), style = MaterialTheme.typography.bodySmall)
    current.error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
    when {
        current.command == null -> {
            val enabled = !state.busy && state.canBook; val stock = current.selection.stock; val damage = current.action == "block_stock"
            Text(stringResource(R.string.stock_available_blocked, stock.quantity_total, stock.quantity_available, stock.quantity_blocked))
            ButtonRow {
                FilterChip(!damage, { vm.action("receive_stock") }, label = { Text(stringResource(R.string.new_goods)) }, enabled = enabled)
                FilterChip(damage, { vm.action("block_stock") }, label = { Text(stringResource(R.string.report_damage)) }, enabled = enabled)
            }
            OutlinedTextField(current.quantity, { vm.quantity(digitsOnly(it)) }, label = { Text(stringResource(R.string.quantity)) }, enabled = enabled, singleLine = true,
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number), modifier = Modifier.fillMaxWidth())
            LocationChoice(if (damage) stringResource(R.string.where_it) else stringResource(R.string.where), current.location,
                listOf(LocationOption(null, stringResource(R.string.no_location))) + current.selection.locations.filter { damage || it.is_active }.map { LocationOption(it.id, locationLabel(it.id, current.selection.locations)) },
                enabled = enabled, selectedKnown = current.locationChosen, onSelect = vm::location)
            if (current.locationChosen) Text(stringResource(R.string.there_available_blocked, stock.quantity(current.location, "available"), stock.quantity(current.location, "blocked")), style = MaterialTheme.typography.bodySmall)
            Text(stringResource(R.string.condition), style = MaterialTheme.typography.titleSmall)
            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                (if (damage) listOf("damaged", "decommissioned") else warehouseConditions.filter { it != "operational" || current.condition == it }).forEach { condition ->
                    FilterChip(current.condition == condition, { vm.condition(condition) }, label = { Text(conditionLabel(condition)) }, enabled = enabled)
                }
            }
            OutlinedTextField(current.reason, vm::reason, label = { Text(if (damage) stringResource(R.string.what_broken) else stringResource(R.string.reason)) }, enabled = enabled, modifier = Modifier.fillMaxWidth())
            if (!damage) OutlinedTextField(current.reference, vm::reference, singleLine = true, label = { Text(stringResource(R.string.delivery_note_no_optional)) }, enabled = enabled, modifier = Modifier.fillMaxWidth())
            val preview = runCatching { warehousePreview(stock, draftCommand(current)) }
            if (preview.isFailure && current.quantity.isNotBlank()) Text(preview.exceptionOrNull()?.message.orEmpty(), color = MaterialTheme.colorScheme.error)
            Button(onClick = review, enabled = enabled && preview.isSuccess, modifier = Modifier.mainButton()) { Text(if (damage) stringResource(R.string.block) else stringResource(R.string.receive)) }
            TextButton(onClick = vm::refresh, enabled = !state.busy) { Text(stringResource(R.string.reload_stock)) }
        }
        current.receipt != null -> {
            Text(stringResource(R.string.booked), color = MaterialTheme.colorScheme.primary, style = MaterialTheme.typography.titleMedium)
            WarehouseDelta(current.receipt.before, current.receipt.after)
            if (current.receipt.after.conflicts.size() > 0) Text(pluralStringResource(R.plurals.stock_short_for_projects, current.receipt.after.conflicts.size(), current.receipt.after.conflicts.size()), color = MaterialTheme.colorScheme.error)
            Button(onClick = vm::close, enabled = !state.busy, modifier = Modifier.mainButton()) { Text(stringResource(R.string.next_item)) }
            OutlinedButton(onClick = vm::fresh, enabled = !state.busy, modifier = Modifier.mainButton()) { Text(stringResource(R.string.book_item_once_more)) }
            TextButton(onClick = { vm.report(current.receipt) }) { Text(stringResource(R.string.show_receipt)) }
        }
        current.resolution?.outcome == "cancelled" -> {
            Text(stringResource(R.string.booking_cancelled_not_carried_out))
            Button(onClick = vm::fresh, enabled = !state.busy, modifier = Modifier.mainButton()) { Text(stringResource(R.string.start_again)) }
        }
        else -> {
            Text(stringResource(R.string.server_has_not_confirmed_yet_do_not))
            if (!current.resolving) Button(onClick = vm::submit, enabled = !state.busy && state.canBook, modifier = Modifier.mainButton()) { Text(stringResource(R.string.send_same_request_again)) }
            OutlinedButton(onClick = vm::resolve, enabled = !state.busy && state.canBook, modifier = Modifier.mainButton()) { Text(if (current.resolving) stringResource(R.string.continue_clarification) else stringResource(R.string.ask_server)) }
        }
    }
}

@Composable private fun WarehouseDelta(before: LocationStock, after: LocationStock) {
    Text(stringResource(R.string.before_after), style = MaterialTheme.typography.titleSmall)
    Text(stringResource(R.string.total_available_blocked, before.quantity_total, after.quantity_total, before.quantity_available, after.quantity_available, before.quantity_blocked, after.quantity_blocked))
}
