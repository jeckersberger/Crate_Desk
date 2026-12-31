package com.rentflow.scanner.ui.equipment

import androidx.compose.foundation.layout.*
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import com.rentflow.scanner.R
import com.rentflow.scanner.ui.components.*

@OptIn(ExperimentalLayoutApi::class)
@Composable
internal fun LocationMovePanel(state: EquipmentDetailUiState, reload: () -> Unit,
    move: (String?, String?, String, Long, String) -> Unit, retry: () -> Unit, dismissRejected: () -> Unit) {
    state.stockError?.let { Text(it, color = MaterialTheme.colorScheme.error) }
    if (state.stockLoading) LinearProgressIndicator(modifier = Modifier.fillMaxWidth())
    val pending = state.pendingMove
    if (pending != null) {
        Text(if (pending.receipt != null) stringResource(R.string.move_confirmed_current_stock_still_being)
            else if (pending.rejected) stringResource(R.string.move_rejected_reload_stock_decide_again)
            else stringResource(R.string.move_saved_result_still_unclear_check))
        Button(modifier = Modifier.mainButton(), onClick = if (pending.rejected) dismissRejected else retry, enabled = !state.stockLoading) {
            Text(if (pending.rejected) stringResource(R.string.close_rejection) else stringResource(R.string.check_saved_move))
        }
    }
    val selection = state.stockSelection
    if (selection == null) {
        OutlinedButton(onClick = reload, enabled = !state.stockLoading, modifier = Modifier.mainButton()) { Text(stringResource(R.string.load_stock_2)) }
        return
    }
    val stock = selection.stock
    val catalog = selection.locations
    if (stock.reconciliation_required) {
        Text(stringResource(R.string.stock_needs_clarified_before_it_can), color = MaterialTheme.colorScheme.error)
        return
    }
    // Looking is the rule, moving the exception: the form opens on demand.
    var open by rememberSaveable { mutableStateOf(false) }
    if (!open) {
        OutlinedButton(onClick = { open = true }, enabled = !state.stockLoading && pending == null, modifier = Modifier.mainButton()) { Text(stringResource(R.string.move_stock)) }
        return
    }
    var kind by remember(stock) { mutableStateOf("available") }
    var from by remember(stock) { mutableStateOf<String?>(null) }
    var fromChosen by remember(stock) { mutableStateOf(false) }
    var to by remember(stock) { mutableStateOf<String?>(null) }
    var toChosen by remember(stock) { mutableStateOf(false) }
    var quantity by remember(stock) { mutableStateOf("1") }
    var reason by remember(stock) { mutableStateOf("") }
    val enabled = !state.stockLoading && pending == null
    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        FilterChip(selected = kind == "available", enabled = enabled, onClick = { kind = "available"; fromChosen = false }, label = { Text(stringResource(R.string.status_available)) })
        FilterChip(selected = kind == "blocked", enabled = enabled, onClick = { kind = "blocked"; fromChosen = false }, label = { Text(stringResource(R.string.blocked)) })
    }
    val sources = (listOf<String?>(null) + stock.locations.map { it.location_id }).filter { stock.quantity(it, kind) > 0 }
        .map { LocationOption(it, "${locationLabel(it, catalog)} (${stock.quantity(it, kind)})") }
    val destinations = listOf(LocationOption(null, stringResource(R.string.not_assigned))) + catalog.filter { it.is_active }.map { LocationOption(it.id, it.code) }
    LocationChoice(stringResource(R.string.from), from, sources, enabled, fromChosen) { from = it; fromChosen = true }
    LocationChoice(stringResource(R.string.to), to, destinations, enabled, toChosen) { to = it; toChosen = true }
    OutlinedTextField(quantity, { quantity = com.rentflow.scanner.ui.components.digitsOnly(it) }, enabled = enabled, singleLine = true, label = { Text(stringResource(R.string.quantity)) }, keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number), modifier = Modifier.fillMaxWidth())
    OutlinedTextField(reason, { reason = it }, enabled = enabled, label = { Text(stringResource(R.string.reason)) }, modifier = Modifier.fillMaxWidth())
    val count = quantity.toLongOrNull()
    Button(onClick = { move(from, to, kind, count!!, reason) }, enabled = enabled && fromChosen && toChosen && from != to &&
        count != null && count > 0 && count <= stock.quantity(from, kind) && reason.isNotBlank(), modifier = Modifier.mainButton()) { Text(stringResource(R.string.move_stock)) }
    Spacer(Modifier.height(8.dp))
    OutlinedButton(onClick = { open = false }, enabled = enabled, modifier = Modifier.mainButton()) { Text(stringResource(R.string.cancel)) }
}
