package com.rentflow.scanner.ui.components

import androidx.compose.foundation.layout.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.rentflow.scanner.R
import com.rentflow.scanner.data.api.StockLocation
import com.rentflow.scanner.i18n.text

data class LocationOption(val id: String?, val label: String)
fun locationLabel(id: String?, catalog: List<StockLocation>): String = if (id == null) text(R.string.not_assigned)
    else catalog.find { it.id == id }?.let { it.code + if (it.is_active) "" else text(R.string.inactive) } ?: text(R.string.unknown_location, id)

@Composable
fun LocationChoice(label: String, selected: String?, options: List<LocationOption>, enabled: Boolean = true,
    selectedKnown: Boolean = true, onSelect: (String?) -> Unit) {
    var expanded by remember { mutableStateOf(false) }
    val only = options.singleOrNull()?.takeIf { selectedKnown && it.id == selected }
    if (only != null) Column { // Nothing to choose, so no button either.
        Text(label, style = MaterialTheme.typography.labelMedium)
        Text(only.label, style = MaterialTheme.typography.bodyLarge)
        Spacer(Modifier.height(4.dp))
    } else Column {
        Text(label, style = MaterialTheme.typography.labelMedium)
        Box {
            OutlinedButton(onClick = { expanded = true }, enabled = enabled && options.isNotEmpty(), modifier = Modifier.mainButton()) {
                Text(if (selectedKnown) options.find { it.id == selected }?.label ?: stringResource(R.string.selection_no_longer_available) else stringResource(R.string.choose_location))
            }
            DropdownMenu(expanded = expanded, onDismissRequest = { expanded = false }) {
                options.forEach { option -> DropdownMenuItem(text = { Text(option.label) }, onClick = { expanded = false; onSelect(option.id) }) }
            }
        }
        Spacer(Modifier.height(4.dp))
    }
}
