package com.rentflow.scanner.ui.casedispatch

import com.rentflow.scanner.ui.components.numberFieldWidth
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.*
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import com.rentflow.scanner.R
import com.rentflow.scanner.data.api.*
import com.rentflow.scanner.data.repository.*
import com.rentflow.scanner.i18n.text
import com.rentflow.scanner.ui.flightcases.contentStatus

@Composable private fun QuantityRow(title: String, detail: String, wrong: Boolean, value: String, label: String, enabled: Boolean, change: (String) -> Unit) {
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        Column(Modifier.weight(1f)) {
            Text(title, style = MaterialTheme.typography.titleMedium)
            Text(detail, style = MaterialTheme.typography.bodySmall, color = if (wrong) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant)
        }
        OutlinedTextField(value, { change(com.rentflow.scanner.ui.components.digitsOnly(it)) }, singleLine = true, enabled = enabled, label = { Text(label) }, modifier = Modifier.width(numberFieldWidth()),
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number))
    }
}
@OptIn(ExperimentalLayoutApi::class)
@Composable private fun PlaceChoice(places: List<Pair<String?, String>>, chosen: Boolean, value: String?, enabled: Boolean, choose: (String?) -> Unit) {
    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        places.forEach { (id, name) -> FilterChip(chosen && value == id, { choose(id) }, { Text(name) }, enabled = enabled) }
    }
}
private fun level(w: CaseWorkspace, id: String) = requirement(w.policy.items.single { it.equipment_id == id }.requirement_level)

@Composable internal fun CasePlanEditor(item: FlightcaseItem, w: CaseWorkspace, vm: CaseDispatchViewModel, enabled: Boolean) {
    val rows = openAllocations(w, item.equipment_id)
    if (rows.isEmpty()) { Text(stringResource(R.string.not_planned_project_or_already_issued, item.name), color = MaterialTheme.colorScheme.error); return }
    val input = w.lines[item.equipment_id] ?: CaseLineInput()
    fun update(value: CaseLineInput) = vm.edit { it.copy(lines = it.lines + (item.equipment_id to value)) }
    QuantityRow(item.name, text(R.string.planned_2, item.quantity, level(w, item.equipment_id)), false, input.quantity, text(R.string.quantity), enabled) { update(input.copy(quantity = it)) }
    if (rows.size > 1) rows.forEach { row -> FilterChip(input.allocation == row.id, { update(input.copy(allocation = row.id)) }, { Text(stringResource(R.string.project_line_planned_issued, row.quantity ?: 0, row.checked_out ?: 0)) }, enabled = enabled) }
    val selection = w.selections[item.equipment_id]
    if (selection == null) TextButton(onClick = vm::stock, enabled = enabled) { Text(stringResource(R.string.load_stock)) }
    else {
        Text(stringResource(R.string.from_which_location), style = MaterialTheme.typography.bodySmall)
        val places = listOf<Pair<String?, String>>(null to text(R.string.no_location_2, selection.stock.unassigned_available)) +
            selection.locations.map { it.id to "${it.code} · ${selection.stock.quantity(it.id, "available")}" }
        PlaceChoice(places.filter { (id, _) -> selection.stock.quantity(id, "available") > 0 || input.sourceChosen && input.source == id }, input.sourceChosen, input.source, enabled) { update(input.copy(source = it, sourceChosen = true)) }
    }
}
@Composable internal fun CaseCountRow(item: FlightcaseItem, w: CaseWorkspace, vm: CaseDispatchViewModel, enabled: Boolean) {
    val value = w.measured[item.equipment_id].orEmpty(); val counted = value.toLongOrNull()
    QuantityRow(item.name, "${contentStatus(item.quantity, counted)} · ${level(w, item.equipment_id)}", counted != null && counted != item.quantity, value, text(R.string.counted), enabled) { text ->
        vm.edit { it.copy(measured = it.measured + (item.equipment_id to text)) }
    }
}
@OptIn(ExperimentalLayoutApi::class)
@Composable internal fun CaseReturnEditor(line: CaseDispatchLine, w: CaseWorkspace, vm: CaseDispatchViewModel, enabled: Boolean) {
    val input = w.returns[line.equipment_id] ?: CaseReturnInput()
    fun update(value: CaseReturnInput) = vm.edit { it.copy(returns = it.returns + (line.equipment_id to value)) }
    QuantityRow(w.snapshot.items.single { it.equipment_id == line.equipment_id }.name, stringResource(R.string.still_out_2, line.outstanding), false, input.quantity, stringResource(R.string.back), enabled) { update(input.copy(quantity = it)) }
    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        FilterChip(input.disposition == "serviceable", { update(input.copy(disposition = "serviceable")) }, { Text(stringResource(R.string.ok)) }, enabled = enabled)
        FilterChip(input.disposition == "damaged", { update(input.copy(disposition = "damaged")) }, { Text(stringResource(R.string.status_damaged)) }, enabled = enabled)
    }
    if (input.disposition == "damaged" && line.outstanding > 1) Text(stringResource(R.string.if_only_some_damaged_book_those), style = MaterialTheme.typography.bodySmall)
    w.selections[line.equipment_id]?.let { selection ->
        Text(stringResource(R.string.where), style = MaterialTheme.typography.bodySmall)
        PlaceChoice(listOf<Pair<String?, String>>(null to stringResource(R.string.no_location)) + selection.locations.filter { it.is_active }.map { it.id to it.code }, input.destinationChosen, input.destination, enabled) { update(input.copy(destination = it, destinationChosen = true)) }
    }
}
