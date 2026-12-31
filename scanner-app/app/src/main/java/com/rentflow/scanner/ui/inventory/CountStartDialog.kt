package com.rentflow.scanner.ui.inventory

import com.rentflow.scanner.ui.components.Pager
import com.rentflow.scanner.ui.components.ButtonRow
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.*
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import com.rentflow.scanner.R
import com.rentflow.scanner.ui.components.CheckRow

@Composable
fun CountStartDialog(state: InventoryUiState, vm: InventoryViewModel) {
    val selection = state.startSelection ?: return
    Dialog(onDismissRequest = { if (!state.isLoading) vm.closeStart() }, properties = DialogProperties(usePlatformDefaultWidth = false)) {
        Surface(Modifier.fillMaxWidth().fillMaxHeight(0.94f).padding(12.dp), shape = MaterialTheme.shapes.large,
            color = MaterialTheme.colorScheme.background, contentColor = MaterialTheme.colorScheme.onBackground) {
            Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(stringResource(R.string.set_count_scope), style = MaterialTheme.typography.headlineSmall)
                Column(Modifier.weight(1f).verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    OutlinedTextField(selection.notes, vm::startNotes, singleLine = true, label = { Text(stringResource(R.string.name_note)) }, enabled = !state.isLoading, modifier = Modifier.fillMaxWidth())
                    ButtonRow {
                        FilterChip(!selection.subset, { vm.subset(false) }, label = { Text(stringResource(R.string.all_items)) }, enabled = !state.isLoading)
                        FilterChip(selection.subset, { vm.subset(true) }, label = { Text(stringResource(R.string.partial_count)) }, enabled = !state.isLoading)
                    }
                    Text(stringResource(R.string.choose_items_locations_partial_count_or), style = MaterialTheme.typography.bodySmall)
                    Text(stringResource(R.string.limits_500_items_50_locations_5000), style = MaterialTheme.typography.bodySmall)
                    if (!selection.subset) Text(stringResource(R.string.expected_stock_all_items_recorded_at))
                    Text(stringResource(R.string.locations_50, selection.locations.size))
                    LazyColumn(Modifier.heightIn(max = 180.dp)) {
                        items(listOf<String?>(null) + selection.catalog.map { it.id }) { id ->
                            CheckRow(selection.catalog.find { it.id == id }?.code ?: id ?: stringResource(R.string.not_assigned), id in selection.locations,
                                !state.isLoading && (id in selection.locations || selection.locations.size < 50)) { vm.startLocation(id, it) }
                        }
                    }
                    if (selection.subset) {
                        Text(stringResource(R.string.selected_500_items_5000_lines, selection.selected.size, selection.selected.size * selection.locations.size))
                        LazyColumn(Modifier.heightIn(max = 150.dp)) {
                            items(selection.selected.values.toList(), key = { it.id }) { article ->
                                TextButton(onClick = { vm.toggleArticle(article) }, enabled = !state.isLoading) { Text(stringResource(R.string.remove_2, article.name.ifBlank { article.id }, article.barcode)) }
                            }
                        }
                        OutlinedTextField(selection.query, { vm.searchArticles(it) }, label = { Text(stringResource(R.string.search_items_name_or_barcode)) }, singleLine = true, enabled = !state.isLoading, modifier = Modifier.fillMaxWidth())
                        if (selection.loading) LinearProgressIndicator(Modifier.fillMaxWidth())
                        selection.error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
                        selection.result?.let { result ->
                            Text(pluralStringResource(R.plurals.results_on_page, result.total.toInt(), result.total.toInt(), result.page))
                            LazyColumn(Modifier.heightIn(max = 240.dp)) {
                                items(result.items, key = { it.id }) { article ->
                                    CheckRow("${article.name.ifBlank { article.id }} · ${article.barcode}", article.id in selection.selected,
                                        !state.isLoading && (article.id in selection.selected || selection.selected.size < 500)) { vm.toggleArticle(article) }
                                }
                            }
                            Pager(result.page, result.page.toLong() * 50 < result.total, !selection.loading && !state.isLoading) { vm.searchArticles(selection.query, it) }
                        }
                    }
                    selection.limitError?.let { Text(it, color = MaterialTheme.colorScheme.error) }
                    state.error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
                }
                ButtonRow {
                    TextButton(onClick = vm::closeStart, enabled = !state.isLoading) { Text(stringResource(R.string.back)) }
                    Button(onClick = vm::submitStart, enabled = !state.isLoading && selection.limitError == null) { Text(stringResource(R.string.start_count)) }
                }
            }
        }
    }
}
