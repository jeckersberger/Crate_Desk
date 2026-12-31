package com.rentflow.scanner.ui.flightcases

import com.rentflow.scanner.ui.components.WorkScreen
import com.rentflow.scanner.ui.components.mainButton
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import com.rentflow.scanner.R
import com.rentflow.scanner.ui.components.displayMoment
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import com.rentflow.scanner.data.api.FlightcaseReport

@Composable
fun FlightcaseScreen(onBack: () -> Unit, vm: FlightcaseViewModel = hiltViewModel()) {
    val state by vm.state.collectAsState()
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    DisposableEffect(lifecycle) {
        vm.enter()
        val observer = LifecycleEventObserver { _, event -> if (event == Lifecycle.Event.ON_STOP) vm.leave() else if (event == Lifecycle.Event.ON_START) vm.enter() }
        lifecycle.addObserver(observer)
        onDispose { lifecycle.removeObserver(observer); vm.leave() }
    }
    var barcode by remember { mutableStateOf("") }
    var identifier by remember { mutableStateOf("") }
    var picker by remember { mutableStateOf(false) }
    var review by remember { mutableStateOf(false) }
    val draft = state.draft
    WorkScreen(stringResource(R.string.flightcase_check), onBack) {
        Text(stringResource(R.string.scan_items_enter_counted_quantity_rfid), style = MaterialTheme.typography.bodySmall)
        state.error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
        draft?.error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
        if (state.busy) LinearProgressIndicator(Modifier.fillMaxWidth())
        if (!state.canCheck) Text(stringResource(R.string.read_only_use_staff_account_check))
        TextButton(onClick = { picker = !picker }) { Text(if (draft == null) stringResource(R.string.choose_flightcase) else stringResource(R.string.choose_another_flightcase)) }
        if (draft == null || picker) {
            OutlinedTextField(state.query, { vm.refresh(it) }, label = { Text(stringResource(R.string.search_name_barcode)) }, singleLine = true, modifier = Modifier.fillMaxWidth())
            Row {
                OutlinedTextField(barcode, { barcode = it }, singleLine = true, label = { Text(stringResource(R.string.flightcase_barcode)) }, modifier = Modifier.weight(1f))
                TextButton(onClick = { vm.caseBarcode(barcode); picker = false }, enabled = !state.busy && barcode.isNotBlank()) { Text(stringResource(R.string.open)) }
            }
            Button(onClick = { vm.barcode(true) }, enabled = !state.busy, modifier = Modifier.mainButton()) { Text(stringResource(R.string.read_barcode)) }
            state.list?.let { page ->
                LazyColumn(Modifier.heightIn(max = 280.dp)) { items(page.items, key = { it.id }) { row ->
                    TextButton(onClick = { vm.open(row.id); picker = false }, enabled = !state.busy && row.is_active) { Text("${row.name} · ${row.barcode}${if (!row.is_active) stringResource(R.string.archived) else ""}") }
                } }
                com.rentflow.scanner.ui.components.Pager(page.page, page.page.toLong() * 50 < page.total, !state.busy) { vm.refresh(page = it) }
            }
        }
        draft?.let { current ->
            Text(current.snapshot.`case`.name, style = MaterialTheme.typography.titleLarge)
            Text(pluralStringResource(R.plurals.flightcase_items_inside, current.snapshot.items.size, current.snapshot.items.size, current.snapshot.`case`.barcode))
            if (current.command == null) {
                Column {
                    if (state.capturing) Button(onClick = vm::stopCapture, modifier = Modifier.mainButton()) { Text(stringResource(R.string.stop_rfid)) }
                    else Button(onClick = vm::startCapture, enabled = !state.busy && state.canCheck, modifier = Modifier.mainButton()) { Text(stringResource(R.string.start_rfid)) }
                    TextButton(onClick = { vm.barcode() }, enabled = !state.busy) { Text(stringResource(R.string.read_barcode)) }
                }
                Text(stringResource(R.string.hold_scan_button_read_rfid_tags), style = MaterialTheme.typography.bodySmall)
                Row {
                    OutlinedTextField(identifier, { identifier = it }, singleLine = true, label = { Text(stringResource(R.string.enter_item_barcode_2)) }, modifier = Modifier.weight(1f))
                    TextButton(onClick = { vm.scan(identifier); identifier = "" }, enabled = identifier.isNotBlank() && state.canCheck) { Text(stringResource(R.string.add)) }
                }
                FlightcaseContents(current, state.selected, state.canCheck && !state.busy, vm::quantity, vm::dismissArticle)
                FlightcaseScans(current, !state.busy, vm::identify, vm::dismissScan)
                OutlinedTextField(current.notes, vm::notes, label = { Text(stringResource(R.string.check_note)) }, enabled = state.canCheck && !state.busy, modifier = Modifier.fillMaxWidth())
                Button(onClick = { vm.stopCapture(); review = true }, enabled = state.canCheck && !state.busy, modifier = Modifier.mainButton()) { Text(stringResource(R.string.review_send_check_report)) }
            } else if (current.resolution?.outcome == "cancelled") {
                Text(stringResource(R.string.check_cancelled_reload_check_once_more))
                Button(onClick = vm::fresh, enabled = !state.busy && state.canCheck, modifier = Modifier.mainButton()) { Text(stringResource(R.string.reload)) }
            } else if (current.receipt == null) {
                Text(stringResource(R.string.report_saved_but_has_not_reached))
                if (!current.resolving) Button(onClick = vm::submit, enabled = !state.busy && state.canCheck, modifier = Modifier.mainButton()) { Text(stringResource(R.string.send_again)) }
                Button(onClick = vm::resolvePending, enabled = !state.busy && state.canCheck, modifier = Modifier.mainButton()) { Text(if (current.resolving) stringResource(R.string.continue_clarification) else stringResource(R.string.ask_server)) }
            } else {
                Text(if (current.receipt.status == "complete") stringResource(R.string.report_saved_contents_complete) else stringResource(R.string.report_saved_contents_incomplete))
                Button(onClick = { vm.barcode(true) }, enabled = !state.busy, modifier = Modifier.mainButton()) { Text(stringResource(R.string.scan_next_flightcase)) }
                OutlinedButton(onClick = vm::fresh, enabled = !state.busy && state.canCheck, modifier = Modifier.mainButton()) { Text(stringResource(R.string.check_one_again)) }
                TextButton(onClick = { vm.report(current.receipt) }) { Text(stringResource(R.string.show_check_report)) }
            }
            TextButton(onClick = vm::archives, enabled = !state.busy) { Text(stringResource(R.string.earlier_checks_on_device)) }
            LazyColumn(Modifier.heightIn(max = 240.dp)) { items(state.archives, key = { it.id }) { prior ->
                TextButton(onClick = { vm.archived(prior) }) { Text(stringResource(R.string.quantities_scans, prior.snapshot.`case`.name, prior.quantities.size, prior.seen.size)) }
            } }
            TextButton(onClick = { vm.history() }, enabled = !state.busy) { Text(stringResource(R.string.show_earlier_reports)) }
            state.history?.let { page ->
                LazyColumn(Modifier.heightIn(max = 240.dp)) { items(page.items, key = { it.id }) { report ->
                    TextButton(onClick = { vm.report(report) }) { Text("${displayMoment(report.accepted_at)} · ${if (report.status == "complete") stringResource(R.string.complete_2) else stringResource(R.string.incomplete)}") }
                } }
                com.rentflow.scanner.ui.components.Pager(page.page, page.page.toLong() * 50 < page.total, !state.busy, vm::history)
            }
        }
    }
    if (review && draft != null) AlertDialog(onDismissRequest = { review = false }, title = { Text(stringResource(R.string.send_check_report)) }, text = {
        Column(Modifier.heightIn(max = 350.dp).verticalScroll(rememberScrollState())) {
            Text(stringResource(R.string.empty_quantities_count_as_not_counted, draft.snapshot.`case`.name))
            draft.labels.forEach { (id, name) -> Text(stringResource(R.string.planned_counted, name, draft.snapshot.items.find { it.equipment_id == id }?.quantity ?: 0, draft.quantities[id]?.takeIf { it.isNotBlank() } ?: stringResource(R.string.open_lower))) }
            Text(stringResource(R.string.report_cannot_changed_afterwards_stock_stays))
        }
    }, confirmButton = { TextButton(onClick = { review = false; vm.submit() }) { Text(stringResource(R.string.send_report)) } }, dismissButton = { TextButton(onClick = { review = false }) { Text(stringResource(R.string.back)) } })
    state.report?.let { FlightcaseReportDialog(it) { vm.report(null) } }
    state.archived?.let { prior -> AlertDialog(onDismissRequest = { vm.archived(null) }, title = { Text(stringResource(R.string.earlier_check)) }, text = {
        Column(Modifier.heightIn(max = 400.dp).verticalScroll(rememberScrollState())) {
            Text(prior.snapshot.`case`.name)
            prior.labels.forEach { (id, name) -> Text("${name} · ${prior.quantities[id]?.takeIf { it.isNotBlank() } ?: stringResource(R.string.open_lower)}") }
            prior.seen.forEach { Text("${it.observation.value} · ${it.message}") }; Text(prior.notes)
            Text(if (prior.receipt != null) stringResource(R.string.report_saved) else if (prior.resolution?.outcome == "cancelled") stringResource(R.string.check_cancelled) else stringResource(R.string.draft_no_report_yet))
        }
    }, confirmButton = { TextButton(onClick = { vm.archived(null) }) { Text(stringResource(R.string.close)) } },
        dismissButton = { if (prior.command == null) TextButton(onClick = { vm.resume(prior.id) }, enabled = !state.busy) { Text(stringResource(R.string.continue_draft)) } }) }
}

@Composable
private fun FlightcaseReportDialog(report: FlightcaseReport, close: () -> Unit) {
    AlertDialog(onDismissRequest = close, title = { Text(if (report.status == "complete") stringResource(R.string.contents_complete) else stringResource(R.string.contents_incomplete)) }, text = {
        Column(Modifier.heightIn(max = 420.dp).verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text("${report.snapshot.`case`.name} · ${displayMoment(report.accepted_at)}")
            report.lines.forEach { Text(stringResource(R.string.planned_counted_missing_additional, it.name, it.expected_quantity, it.actual_quantity ?: stringResource(R.string.open_lower), it.missing_quantity, it.extra_quantity)) }
            report.observations.filter { it.equipment_id == null }.forEach { Text(stringResource(R.string.unknown_2, it.value)) }
            Text(report.notes)
        }
    }, confirmButton = { TextButton(onClick = close) { Text(stringResource(R.string.close)) } })
}
