package com.rentflow.scanner.ui.checkout

import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.CheckCircle
import androidx.compose.material.icons.filled.Place
import androidx.compose.material.icons.filled.RadioButtonUnchecked
import androidx.compose.material3.*
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.rentflow.scanner.R
import com.rentflow.scanner.ui.theme.Success

/** Order and filter of the packing list. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
internal fun PackingListOptions(sort: PackingSort, onlyOpen: Boolean, onSort: (PackingSort) -> Unit, onOnlyOpen: (Boolean) -> Unit) {
    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        FilterChip(selected = onlyOpen, onClick = { onOnlyOpen(!onlyOpen) }, label = { Text(stringResource(R.string.packing_only_open)) },
            modifier = Modifier.heightIn(min = 48.dp))
        FilterChip(selected = sort == PackingSort.LOCATION, onClick = { onSort(PackingSort.LOCATION) },
            label = { Text(stringResource(R.string.packing_by_location)) }, modifier = Modifier.heightIn(min = 48.dp))
        FilterChip(selected = sort == PackingSort.NAME, onClick = { onSort(PackingSort.NAME) },
            label = { Text(stringResource(R.string.packing_by_name)) }, modifier = Modifier.heightIn(min = 48.dp))
    }
}

internal fun LazyListScope.packingList(groups: List<PackingGroup>, sort: PackingSort, planned: Boolean) {
    if (groups.isEmpty()) item {
        Text(stringResource(if (planned) R.string.packing_all_done else R.string.packing_empty), style = MaterialTheme.typography.bodyLarge)
    }
    groups.forEach { group ->
        if (sort == PackingSort.LOCATION) item(key = "shelf:${group.shelf}") { ShelfHeader(group.shelf) }
        items(group.rows, key = { "article:${it.equipment.id}" }) { row -> PackingRowView(row, showShelf = sort == PackingSort.NAME) }
    }
}

@Composable
private fun ShelfHeader(shelf: String?) {
    Row(Modifier.fillMaxWidth().padding(top = 8.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
        Icon(Icons.Default.Place, contentDescription = null, tint = MaterialTheme.colorScheme.primary)
        Text(shelf ?: stringResource(R.string.packing_no_location), style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.Bold)
    }
}

@Composable
private fun PackingRowView(row: PackingRow, showShelf: Boolean) {
    val done = row.open == 0
    val quiet = MaterialTheme.colorScheme.onSurfaceVariant
    Row(Modifier.fillMaxWidth().padding(vertical = 4.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        Icon(if (done) Icons.Default.CheckCircle else Icons.Default.RadioButtonUnchecked, contentDescription = null,
            tint = if (done) Success else quiet, modifier = Modifier.size(24.dp))
        Column(Modifier.weight(1f)) {
            Text(row.equipment.title, style = MaterialTheme.typography.bodyLarge, fontWeight = if (done) FontWeight.Normal else FontWeight.Bold,
                color = if (done) quiet else MaterialTheme.colorScheme.onSurface)
            if (!done) Text(stringResource(R.string.packing_open, row.open, row.planned), style = MaterialTheme.typography.bodyLarge)
            if (row.scanned > 0) Text(stringResource(R.string.packing_scanned, row.scanned), color = MaterialTheme.colorScheme.primary)
            if (row.issued > 0) Text(stringResource(R.string.packing_issued, row.issued), color = quiet)
            if (showShelf) Text(row.shelf?.let { stringResource(R.string.checkout_location, it) } ?: stringResource(R.string.packing_no_location), color = quiet)
            if (!done && row.otherShelves.isNotEmpty()) Text(stringResource(R.string.packing_other_shelves, row.otherShelves.joinToString(", ")),
                style = MaterialTheme.typography.bodySmall, color = quiet)
        }
    }
}
