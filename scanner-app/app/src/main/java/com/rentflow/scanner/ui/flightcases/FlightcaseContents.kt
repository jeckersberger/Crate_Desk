package com.rentflow.scanner.ui.flightcases

import com.rentflow.scanner.ui.components.numberFieldWidth
import com.rentflow.scanner.ui.components.ButtonRow
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.*
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import com.rentflow.scanner.R
import com.rentflow.scanner.data.repository.FlightcaseDraft
import com.rentflow.scanner.i18n.text

internal fun contentStatus(expected: Long, counted: Long?): String {
    val wanted = if (expected == 0L) text(R.string.does_not_belong_inside_2) else text(R.string.planned_3, expected)
    return when {
        counted == null -> text(R.string.not_counted_yet, wanted)
        counted < expected -> text(R.string.missing_2, wanted, expected - counted)
        counted > expected -> text(R.string.too_many, wanted, counted - expected)
        else -> text(R.string.complete, wanted)
    }
}

/** Jeder Artikel mit eigenem Mengenfeld; der zuletzt gescannte steht oben. */
@Composable
internal fun FlightcaseContents(draft: FlightcaseDraft, selected: String?, enabled: Boolean, quantity: (String, String) -> Unit, dismiss: (String) -> Unit) {
    val ids = draft.labels.keys.sortedByDescending { it == selected }
    LazyColumn(Modifier.heightIn(max = 360.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
        items(ids, key = { it }) { id ->
            val expected = draft.snapshot.items.find { it.equipment_id == id }?.quantity ?: 0L
            val counted = draft.quantities[id].orEmpty().toLongOrNull()
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                Column(Modifier.weight(1f)) {
                    Text(draft.labels[id].orEmpty(), fontWeight = if (id == selected) FontWeight.Bold else null)
                    Text(contentStatus(expected, counted), style = MaterialTheme.typography.bodySmall,
                        color = if (counted != null && counted != expected) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant)
                    if (draft.snapshot.items.none { it.equipment_id == id }) TextButton(onClick = { dismiss(id) }, enabled = enabled) { Text(stringResource(R.string.not_in_case)) }
                }
                OutlinedTextField(draft.quantities[id].orEmpty(), { quantity(id, com.rentflow.scanner.ui.components.digitsOnly(it)) }, singleLine = true, enabled = enabled, label = { Text(stringResource(R.string.counted)) },
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number), modifier = Modifier.width(numberFieldWidth()))
            }
        }
    }
}

/** Nur Scans, um die sich noch jemand kümmern muss. */
@Composable
internal fun FlightcaseScans(draft: FlightcaseDraft, enabled: Boolean, identify: (String) -> Unit, dismiss: (String) -> Unit) {
    val open = draft.seen.filter { it.status != "known" }
    if (open.isEmpty()) return
    LazyColumn(Modifier.heightIn(max = 220.dp)) {
        items(open, key = { it.observation.key }) { row ->
            Text("${row.observation.value} · ${row.observation.equipment_id?.let { draft.labels[it] } ?: stringResource(R.string.unknown)}")
            Text(row.message, color = MaterialTheme.colorScheme.error)
            ButtonRow {
                TextButton(onClick = { identify(row.observation.key) }, enabled = enabled) { Text(stringResource(R.string.look_up_online)) }
                TextButton(onClick = { dismiss(row.observation.key) }, enabled = enabled) { Text(stringResource(R.string.not_in_case)) }
            }
        }
    }
}
