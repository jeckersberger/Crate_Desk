package com.rentflow.scanner.ui.equipment

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.rentflow.scanner.R
import com.rentflow.scanner.data.repository.LocationSelection
import com.rentflow.scanner.ui.components.displayDay
import com.rentflow.scanner.ui.components.locationLabel
import java.time.LocalDate

/** Where it is, who has it, when it has to be checked, what to look out for. */
@Composable
internal fun DeviceFactsCard(state: EquipmentDetailUiState, today: LocalDate = LocalDate.now()) {
    Card(Modifier.fillMaxWidth(), colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceContainerHighest)) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            val details = state.equipment?.details
            details?.holds?.forEach { reason ->
                Text(if (reason.isEmpty()) stringResource(R.string.blocked) else stringResource(R.string.device_blocked, reason), color = MaterialTheme.colorScheme.error)
            }
            state.stockSelection?.let { selection -> Fact(stringResource(R.string.device_location)) { StockLines(selection) } }
            val facts = state.facts
            if (facts != null) {
                Fact(stringResource(R.string.device_project)) {
                    if (facts.projects == null) Text(stringResource(R.string.device_part_failed))
                    else if (facts.projects.isEmpty()) Text(stringResource(R.string.device_no_project))
                    facts.projects?.forEach {
                        Text(if (it.until == null) stringResource(R.string.device_project_line, it.name, it.quantity)
                            else stringResource(R.string.device_project_line_until, it.name, it.quantity, displayDay(it.until)))
                    }
                }
                Fact(stringResource(R.string.device_next_check)) {
                    if (facts.lastCheckFailed) Text(stringResource(R.string.device_last_check_failed), color = MaterialTheme.colorScheme.error)
                    if (facts.checks == null) Text(stringResource(R.string.device_part_failed))
                    else if (facts.checks.isEmpty()) Text(stringResource(R.string.device_no_check))
                    facts.checks?.forEach {
                        val overdue = it.due < today
                        Text(stringResource(if (overdue) R.string.device_check_overdue else R.string.device_check_due, it.name, displayDay(it.due.toString())),
                            color = if (overdue) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                }
            }
            details?.notes?.let { Fact(stringResource(R.string.device_notes)) { Text(it) } }
            details?.serialNumber?.let { Fact(stringResource(R.string.device_serial)) { Text(it) } }
        }
    }
}

@Composable
private fun Fact(title: String, content: @Composable () -> Unit) {
    Column {
        Text(title, style = MaterialTheme.typography.titleSmall)
        content()
    }
}

/** A single device is in one place; for quantity articles every shelf is listed with its numbers. */
@Composable
private fun StockLines(selection: LocationSelection) {
    val stock = selection.stock
    if (stock.quantity_total == 1L) {
        val shelf = stock.locations.firstOrNull { it.quantity_available + it.quantity_blocked > 0 }
        Text(when {
            shelf != null -> locationLabel(shelf.location_id, selection.locations)
            stock.quantity_outstanding > 0 -> stringResource(R.string.status_checked_out)
            stock.quantity_in_transit > 0 -> stringResource(R.string.in_transit)
            else -> stringResource(R.string.packing_no_location)
        }, style = MaterialTheme.typography.titleLarge)
        return
    }
    stock.locations.forEach { Text(stringResource(R.string.available_blocked_2, locationLabel(it.location_id, selection.locations), it.quantity_available, it.quantity_blocked)) }
    if (stock.unassigned_available + stock.unassigned_blocked > 0)
        Text(stringResource(R.string.not_assigned_available_blocked, stock.unassigned_available, stock.unassigned_blocked))
    if (stock.quantity_in_transit + stock.quantity_outstanding > 0)
        Text(stringResource(R.string.in_transit_issued, stock.quantity_in_transit, stock.quantity_outstanding))
    Text(stringResource(R.string.device_stock_total, stock.quantity_total, stock.quantity_available))
}
