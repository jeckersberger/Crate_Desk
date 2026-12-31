package com.rentflow.scanner.ui.casedispatch

import com.rentflow.scanner.ui.components.ButtonRow
import com.rentflow.scanner.ui.components.WorkScreen
import com.rentflow.scanner.ui.components.mainButton
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import com.rentflow.scanner.R
import com.rentflow.scanner.i18n.text
import com.rentflow.scanner.ui.components.CheckRow
import com.rentflow.scanner.ui.components.displayMoment
import androidx.compose.foundation.layout.*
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
import com.rentflow.scanner.data.api.*
import com.rentflow.scanner.data.repository.*

@Composable
fun CaseDispatchScreen(onBack: () -> Unit, vm: CaseDispatchViewModel = hiltViewModel()) {
    val s by vm.state.collectAsState(); val w = s.workspace
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    DisposableEffect(lifecycle) {
        vm.enter(); val observer = LifecycleEventObserver { _, e -> if (e == Lifecycle.Event.ON_STOP) vm.leave() else if (e == Lifecycle.Event.ON_START) vm.enter() }
        lifecycle.addObserver(observer); onDispose { lifecycle.removeObserver(observer); vm.leave() }
    }
    var query by remember { mutableStateOf("") }; var barcode by remember { mutableStateOf("") }
    var projectQuery by remember { mutableStateOf("") }; var identifier by remember { mutableStateOf("") }
    var choose by remember { mutableStateOf(false) }; var changeProject by remember(w?.id) { mutableStateOf(false) }; var review by remember { mutableStateOf<String?>(null) }; var report by remember { mutableStateOf<CaseDispatchReceipt?>(null) }
    val pending = w?.pending?.takeIf { it.receipt == null && it.resolution?.outcome != "cancelled" }
    val editable = !s.busy && pending == null && s.canWork
    WorkScreen(stringResource(R.string.flightcase_issue_return), onBack) {
        if (w == null) Text(stringResource(R.string.issue_or_return_flightcase_as_whole))
        if (s.busy) LinearProgressIndicator(Modifier.fillMaxWidth())
        s.error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
        w?.error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
        if (s.unsaved) Text(stringResource(R.string.saving_your_input))
        if (!s.canWork) Text(stringResource(R.string.read_only_changes_need_staff_account))
        if (w != null) TextButton(onClick = { choose = !choose }) { Text(if (choose) stringResource(R.string.close_selection) else stringResource(R.string.open_another_flightcase)) }
        if (w == null || choose) {
            Button(onClick = { vm.barcode(true); choose = false }, enabled = !s.busy, modifier = Modifier.mainButton()) { Text(stringResource(R.string.scan_flightcase)) }
            Row(verticalAlignment = androidx.compose.ui.Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                OutlinedTextField(barcode, { barcode = it }, singleLine = true, label = { Text(stringResource(R.string.flightcase_barcode)) }, modifier = Modifier.weight(1f))
                TextButton(onClick = { vm.openBarcode(barcode); choose = false }, enabled = !s.busy && barcode.isNotBlank()) { Text(stringResource(R.string.open)) }
            }
            s.local.filter { it.dispatch?.status !in listOf("returned", "cancelled") }.forEach { local -> OutlinedButton(onClick = { vm.local(local.id); choose = false }, enabled = !s.busy, modifier = Modifier.mainButton()) {
                Text(stringResource(R.string.continue_entry, local.snapshot.`case`.name, caseStatus(local.dispatch?.status)))
            } }
            OutlinedButton(onClick = { vm.dispatches() }, enabled = !s.busy, modifier = Modifier.mainButton()) { Text(stringResource(R.string.show_all_issues)) }
            s.dispatches?.let { page ->
                page.items.forEach { d -> TextButton(onClick = { vm.resume(d.id); choose = false }, enabled = !s.busy) { Text("${d.snapshot.`case`.name} · ${caseStatus(d.status)} · ${displayMoment(d.updated_at)}") } }
                if (page.items.isEmpty()) Text(stringResource(R.string.no_issues_yet))
                CasePages(page.page, page.total, !s.busy, vm::dispatches)
            }
            if (s.canCreate) {
                Text(stringResource(R.string.choose_without_barcode), style = MaterialTheme.typography.titleMedium)
                Row(verticalAlignment = androidx.compose.ui.Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    OutlinedTextField(query, { query = it }, singleLine = true, label = { Text(stringResource(R.string.flightcase_name)) }, modifier = Modifier.weight(1f))
                    TextButton(onClick = { vm.refresh(query = query) }, enabled = !s.busy) { Text(stringResource(R.string.search)) }
                }
                s.cases?.let { page ->
                    page.items.filter { it.is_active }.forEach { c -> TextButton(onClick = { vm.openBarcodeOrCase(c); choose = false }, enabled = !s.busy) { Text("${c.name} · ${c.barcode}") } }
                    CasePages(page.page, page.total, !s.busy) { vm.refresh(it, query) }
                }
            } else Text(stringResource(R.string.new_issues_created_by_warehouse_manager))
        }
        if (w != null) {
            HorizontalDivider(); Text(w.snapshot.`case`.name, style = MaterialTheme.typography.titleLarge)
            Text("${w.snapshot.`case`.barcode} · ${caseStatus(w.dispatch?.status)}")
            w.project?.let { Text(stringResource(R.string.equipment_project, it.name)) }
            if (pending != null) {
                Text(stringResource(R.string.request_saved_do_not_create_second))
                if (!pending.resolving) Button(onClick = vm::retry, enabled = !s.busy, modifier = Modifier.mainButton()) { Text(stringResource(R.string.send_same_request_again)) }
                OutlinedButton(onClick = vm::resolve, enabled = !s.busy, modifier = Modifier.mainButton()) { Text(if (pending.resolving) stringResource(R.string.continue_clarification) else stringResource(R.string.ask_server)) }
            }
            if (w.pending?.resolution?.outcome == "cancelled") Text(stringResource(R.string.request_cancelled_your_input_kept_so))
            if (w.dispatch == null) {
                if (w.project == null || changeProject) {
                    Text(stringResource(R.string.which_project), style = MaterialTheme.typography.titleMedium)
                    Row(verticalAlignment = androidx.compose.ui.Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        OutlinedTextField(projectQuery, { projectQuery = it }, singleLine = true, label = { Text(stringResource(R.string.search_project)) }, enabled = editable, modifier = Modifier.weight(1f))
                        TextButton(onClick = { vm.projects(projectQuery) }, enabled = editable) { Text(stringResource(R.string.search)) }
                    }
                    s.projects?.let { page ->
                        page.items.forEach { p -> OutlinedButton(onClick = { changeProject = false; vm.project(p) }, enabled = editable, modifier = Modifier.mainButton()) { Text(p.name) } }
                        CasePages(page.page, page.total, editable) { vm.projects(projectQuery, it) }
                    }
                } else {
                    TextButton(onClick = { changeProject = true }, enabled = editable) { Text(stringResource(R.string.choose_another_project)) }
                    w.snapshot.items.forEach { item -> CasePlanEditor(item, w, vm, editable) }
                }
                OutlinedTextField(w.notes, { value -> vm.edit { it.copy(notes = value) } }, label = { Text(stringResource(R.string.note)) }, enabled = editable, modifier = Modifier.fillMaxWidth())
                Button(onClick = { review = "create" }, enabled = editable && s.canCreate && w.project != null, modifier = Modifier.mainButton()) { Text(stringResource(R.string.prepare_issue)) }
            }
            w.dispatch?.let { d ->
                d.lines.forEach { line -> Text(stringResource(R.string.planned, w.snapshot.items.find { it.equipment_id == line.equipment_id }?.name ?: stringResource(R.string.item), line.quantity, if (d.status == "checked_out") stringResource(R.string.still_out, line.outstanding) else "")) }
                if (d.status == "draft") {
                    TextButton(onClick = vm::allocations, enabled = editable) { Text(stringResource(R.string.change_plan)) }
                    if (w.allocations.isNotEmpty()) w.snapshot.items.forEach { item -> CasePlanEditor(item, w, vm, editable) }
                    OutlinedTextField(w.notes, { value -> vm.edit { it.copy(notes = value) } }, label = { Text(stringResource(R.string.note)) }, enabled = editable, modifier = Modifier.fillMaxWidth())
                    if (w.allocations.isNotEmpty()) OutlinedButton(onClick = { review = "replace" }, enabled = editable, modifier = Modifier.mainButton()) { Text(stringResource(R.string.save_change)) }
                }
                if (d.status == "draft") Button(onClick = { review = "prepare" }, enabled = editable, modifier = Modifier.mainButton()) { Text(stringResource(R.string.prepare_issue)) }
                if (d.status == "prepared") {
                    Text(stringResource(R.string.count_contents), style = MaterialTheme.typography.titleMedium); Text(stringResource(R.string.rfid_only_recognises_item_not_quantity), style = MaterialTheme.typography.bodySmall)
                    Button(onClick = { if (s.capturing) vm.stop() else vm.start() }, enabled = editable, modifier = Modifier.mainButton()) { Text(if (s.capturing) stringResource(R.string.stop_rfid) else stringResource(R.string.read_rfid)) }
                    TextButton(onClick = { vm.barcode(false) }, enabled = editable) { Text(stringResource(R.string.scan_item_barcode)) }
                    OutlinedTextField(identifier, { identifier = it }, singleLine = true, label = { Text(stringResource(R.string.enter_item_barcode)) }, enabled = editable, modifier = Modifier.fillMaxWidth())
                    TextButton(onClick = { vm.scan(identifier, false) }, enabled = editable) { Text(stringResource(R.string.record_code)) }
                    w.snapshot.items.forEach { item -> CaseCountRow(item, w, vm, editable) }
                    w.observations.filter { row -> row.status != "known" || w.snapshot.items.none { it.equipment_id == row.observation.equipment_id } }.forEach { row ->
                        Text("${row.observation.value} · ${when(row.status) { "known" -> stringResource(R.string.does_not_belong_inside, row.message.ifBlank { stringResource(R.string.item) }); "unknown" -> stringResource(R.string.not_assigned); "ambiguous" -> stringResource(R.string.several_matches); else -> stringResource(R.string.not_looked_up_yet) }}", color = MaterialTheme.colorScheme.error)
                        ButtonRow {
                            TextButton(onClick = { vm.removeObservation(row.observation.key) }, enabled = editable) { Text(stringResource(R.string.remove)) }
                            if (row.status !in listOf("known", "unknown")) TextButton(onClick = { vm.identify(row.observation.key) }, enabled = editable) { Text(stringResource(R.string.look_up_online)) }
                        }
                    }
                    Button(onClick = { vm.action("check") }, enabled = editable && !caseCheckIsCurrent(w), modifier = Modifier.mainButton()) { Text(stringResource(R.string.check_contents)) }
                    d.check?.let { check ->
                        Text(if (check.eligible) stringResource(R.string.contents_checked_issue_possible) else stringResource(R.string.contents_checked_issue_blocked))
                        check.decisions.filter { it.severity != "none" }.forEach { decision ->
                            val name = w.snapshot.items.find { it.equipment_id == decision.equipment_id }?.name ?: stringResource(R.string.unknown_additional_code)
                            Text("$name · ${decisionText(decision)}", color = if (decision.severity == "blocker") MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onBackground)
                            if (decision.severity == "warning") CheckRow(stringResource(R.string.accept_difference), decision.code in w.acknowledgedWarnings, editable) { yes ->
                                vm.edit { it.copy(acknowledgedWarnings = if (yes) it.acknowledgedWarnings + decision.code else it.acknowledgedWarnings - decision.code) }
                            }
                        }
                        if (!caseCheckIsCurrent(w)) Text(stringResource(R.string.count_changed_check_again))
                        val stocked = d.lines.all { it.equipment_id in w.selections }
                        if (check.eligible && !stocked) OutlinedButton(onClick = vm::stock, enabled = editable, modifier = Modifier.mainButton()) { Text(stringResource(R.string.load_stock)) }
                        Button(onClick = { review = "checkout" }, enabled = editable && stocked && caseCheckIsCurrent(w) && check.eligible && w.acknowledgedWarnings == check.warning_ids.toSet(), modifier = Modifier.mainButton()) { Text(stringResource(R.string.issue_flightcase)) }
                    }
                }
                if (d.status == "checked_out") {
                    if (d.lines.any { it.outstanding > 0 && it.equipment_id !in w.selections }) OutlinedButton(onClick = vm::stock, enabled = editable, modifier = Modifier.mainButton()) { Text(stringResource(R.string.load_stock)) }
                    d.lines.filter { it.outstanding > 0 }.forEach { line -> CaseReturnEditor(line, w, vm, editable) }
                    CheckRow(if (d.container_returned) stringResource(R.string.flightcase_itself_already_back) else stringResource(R.string.flightcase_itself_back), w.containerReturned, editable && !d.container_returned) { value ->
                        vm.edit { it.copy(containerReturned = value) }
                    }
                    Button(onClick = { review = "return" }, enabled = editable, modifier = Modifier.mainButton()) { Text(stringResource(R.string.book_return)) }
                }
                if (d.status in listOf("draft", "prepared")) OutlinedButton(onClick = { review = "cancel" }, enabled = editable, modifier = Modifier.mainButton()) { Text(stringResource(R.string.cancel_issue)) }
                OutlinedButton(onClick = vm::reload, enabled = editable, modifier = Modifier.mainButton()) { Text(stringResource(R.string.reload_from_server)) }
                TextButton(onClick = { vm.history() }, enabled = !s.busy) { Text(stringResource(R.string.show_receipts)) }
            }
            w.groups.forEach { group -> CaseProtocolPanel(w, group, vm, !s.busy) }
            w.receipts.takeLast(5).reversed().forEach { receipt -> TextButton(onClick = { report = receipt }) { Text(stringResource(R.string.confirmed, actionText(receipt.action), displayMoment(receipt.accepted_at))) } }
            s.history?.let { page -> page.items.forEach { receipt -> TextButton(onClick = { report = receipt }) { Text("${actionText(receipt.action)} · ${displayMoment(receipt.accepted_at)}") } }; CasePages(page.page, page.total, !s.busy, vm::history) }
        }
    }
    report?.let { receipt -> CaseReceiptDialog(receipt) { report = null } }
    review?.let { action -> AlertDialog(onDismissRequest = { review = null }, title = { Text(actionText(action)) }, text = {
        Column(Modifier.heightIn(max = 420.dp).verticalScroll(rememberScrollState())) {
            Text(listOfNotNull(w?.snapshot?.`case`?.name, w?.project?.name).joinToString(" · "))
            val positions = if (action == "return") w?.returns?.count { (it.value.quantity.toLongOrNull() ?: 0) > 0 } ?: 0
                else w?.dispatch?.lines?.size ?: w?.lines?.count { it.value.quantity.isNotBlank() } ?: 0
            Text(pluralStringResource(R.plurals.items_count, positions, positions))
            if (action == "return") Text(when {
                w?.dispatch?.container_returned == true -> stringResource(R.string.flightcase_itself_already_back_2)
                w?.containerReturned == true -> stringResource(R.string.flightcase_itself_comes_back)
                else -> stringResource(R.string.flightcase_itself_stays_out)
            })
            if (action == "return") w?.returns?.filterValues { (it.quantity.toLongOrNull() ?: 0) > 0 }?.forEach { (id, input) -> Text("${w.snapshot.items.find { it.equipment_id == id }?.name}: ${input.quantity} · ${if (input.disposition == "damaged") stringResource(R.string.status_damaged) else stringResource(R.string.ok)} · ${locationName(w, id, input.destination)}") }
            else if (action in listOf("create", "replace")) w?.lines?.filterValues { it.quantity.isNotBlank() && it.quantity != "0" }?.forEach { (id, input) ->
                Text("${w.snapshot.items.find { it.equipment_id == id }?.name}: ${input.quantity} · ${if (input.sourceChosen) locationName(w, id, input.source) else stringResource(R.string.location_missing)}")
            }
            else (w?.dispatch?.lines?.map { it.plan() } ?: emptyList()).forEach { Text("${w?.snapshot?.items?.find { item -> item.equipment_id == it.equipment_id }?.name}: ${it.quantity} · ${locationName(w!!, it.equipment_id, it.from_location_id)}") }
            if (action == "checkout") w?.dispatch?.lines?.forEach { line ->
                w.selections[line.equipment_id]?.stock?.let { stock -> Text(stringResource(R.string.available, w.snapshot.items.single { it.equipment_id == line.equipment_id }.name, stock.quantity_available, stock.quantity_available - line.quantity)) }
            }
            if (action == "return") w?.returns?.filterValues { (it.quantity.toLongOrNull() ?: 0) > 0 }?.forEach { (id, input) ->
                val q = input.quantity.toLongOrNull() ?: 0
                w.selections[id]?.stock?.let { stock -> Text(stringResource(R.string.available_blocked, w.snapshot.items.single { it.equipment_id == id }.name, stock.quantity_available, stock.quantity_available + if (input.disposition == "serviceable") q else 0, stock.quantity_blocked, stock.quantity_blocked + if (input.disposition == "damaged") q else 0)) }
            }
            if (action == "cancel") Text(stringResource(R.string.nothing_issued))
        }
    }, confirmButton = { Button(onClick = { review = null; vm.action(action) }) { Text(stringResource(R.string.confirm)) } }, dismissButton = { TextButton(onClick = { review = null }) { Text(stringResource(R.string.back)) } }) }
}
@Composable internal fun CasePages(page: Int, total: Long, enabled: Boolean, load: (Int) -> Unit) =
    com.rentflow.scanner.ui.components.Pager(page, page * 50L < total, enabled, load)
internal fun caseStatus(s: String?) = when(s) { null -> text(R.string.not_prepared_yet); "draft" -> text(R.string.draft); "prepared" -> text(R.string.prepared); "checked_out" -> text(R.string.issued); "returned" -> text(R.string.returned); "cancelled" -> text(R.string.cancelled); else -> s }
internal fun actionText(s: String) = when(s) { "create" -> text(R.string.prepare_issue); "prepare" -> text(R.string.prepare_contents); "check" -> text(R.string.content_check); "checkout" -> text(R.string.issue_flightcase); "return" -> text(R.string.return_flightcase); "cancel" -> text(R.string.cancel_issue); else -> text(R.string.change_request) }
internal fun requirement(s: String) = when(s) { "mandatory" -> text(R.string.required); "recommended" -> text(R.string.recommended); else -> text(R.string.optional) }
internal fun decisionText(d: CaseDecision) = when { d.code.startsWith("uncounted:") -> text(R.string.quantity_missing); d.code.startsWith("binding:") -> text(R.string.counted_quantity_does_not_match_planned); d.code.startsWith("missing:") -> text(R.string.missing, d.missing_quantity, requirement(d.requirement_level)); else -> text(R.string.check_code) }
internal fun locationName(w: CaseWorkspace, id: String, location: String?) = if (location == null) text(R.string.no_location) else w.selections[id]?.locations?.find { it.id == location }?.code ?: text(R.string.location, location)
