package com.rentflow.scanner.ui.readings

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import com.rentflow.scanner.R
import com.rentflow.scanner.data.repository.ReadingScope
import com.rentflow.scanner.ui.components.CheckRow
import com.rentflow.scanner.ui.components.mainButton
import com.rentflow.scanner.ui.theme.Success

/** Meters of the devices at hand; shows nothing where no device has one. */
@Composable
fun ReadingsPanel(scope: ReadingScope, modifier: Modifier = Modifier, onUnsaved: (Boolean) -> Unit = {}) {
    val viewModel = hiltViewModel<ReadingsViewModel>(key = scope.toString())
    LaunchedEffect(scope) { viewModel.open(scope) }
    val state by viewModel.state.collectAsState()
    val unsaved = state.rows.any { it.input.isNotBlank() }
    LaunchedEffect(unsaved) { onUnsaved(unsaved) }
    if (state.rows.isEmpty() && state.error == null) return
    Card(modifier.fillMaxWidth()) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Text(stringResource(R.string.readings_title), style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.Bold)
            state.error?.let {
                Text(it, color = MaterialTheme.colorScheme.error)
                TextButton(onClick = viewModel::reload) { Text(stringResource(R.string.retry)) }
            }
            state.rows.forEach { MeterRow(it, !state.busy, viewModel) }
            if (state.rows.isNotEmpty()) {
                if (scope !is ReadingScope.Device) Text(stringResource(R.string.readings_later), style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant)
                Button(onClick = viewModel::save, enabled = state.ready, modifier = Modifier.mainButton()) { Text(stringResource(R.string.readings_save)) }
            }
        }
    }
}

/** Leaves the summary; a typed reading that was not saved is not dropped without asking. */
@Composable
fun DoneButton(unsavedReadings: Boolean, onDone: () -> Unit) {
    var asking by remember { mutableStateOf(false) }
    if (unsavedReadings) OutlinedButton(onClick = { asking = true }, modifier = Modifier.mainButton()) { Text(stringResource(R.string.summary_done)) }
    else Button(onClick = onDone, modifier = Modifier.mainButton()) { Text(stringResource(R.string.summary_done)) }
    if (asking) AlertDialog(onDismissRequest = { asking = false }, title = { Text(stringResource(R.string.readings_unsaved)) },
        text = { Text(stringResource(R.string.readings_unsaved_text)) },
        dismissButton = { OutlinedButton(onClick = { asking = false; onDone() }) { Text(stringResource(R.string.readings_discard)) } },
        confirmButton = { Button(onClick = { asking = false }) { Text(stringResource(R.string.back)) } })
}

@Composable
private fun MeterRow(row: ReadingRow, enabled: Boolean, viewModel: ReadingsViewModel) {
    val meter = row.meter
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        if (meter.name.isNotBlank()) Text(meter.name, style = MaterialTheme.typography.titleSmall)
        OutlinedTextField(row.input, { viewModel.type(meter.key, it) }, Modifier.fillMaxWidth(), enabled = enabled, singleLine = true,
            label = { Text(stringResource(meter.kind.label)) }, isError = row.error != null,
            supportingText = { Text(row.error ?: meter.before?.let { stringResource(R.string.readings_before, meter.kind.display(it)) }.orEmpty()) },
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal))
        if (row.needsReason) CheckRow(stringResource(R.string.readings_lower_ok), row.lower, enabled) { viewModel.confirmLower(meter.key, it) }
        meter.stored?.let { Text(stringResource(R.string.readings_noted, meter.kind.display(it)), color = Success) }
    }
}
