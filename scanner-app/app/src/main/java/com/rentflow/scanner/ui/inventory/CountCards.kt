package com.rentflow.scanner.ui.inventory

import androidx.compose.foundation.layout.*
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.CheckCircle
import androidx.compose.material.icons.filled.Edit
import androidx.compose.material.icons.filled.RadioButtonUnchecked
import androidx.compose.material3.*
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.rentflow.scanner.R
import com.rentflow.scanner.data.api.CountHeader
import com.rentflow.scanner.data.api.CountLine
import com.rentflow.scanner.ui.components.displayMoment
import com.rentflow.scanner.ui.theme.Success
import com.rentflow.scanner.ui.theme.Warning

/** One count in the list: when, what for and how far it is. */
@Composable
internal fun CountCard(count: CountHeader, enabled: Boolean, onOpen: () -> Unit) {
    Card(onClick = onOpen, enabled = enabled, modifier = Modifier.fillMaxWidth()) {
        Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(displayMoment(count.created_at), fontWeight = FontWeight.Bold)
            Text("${countStatusLabel(count.status)} · ${stringResource(R.string.count_progress, count.measured_line_count, count.line_count)}")
            if (count.notes.isNotBlank()) Text(count.notes, style = MaterialTheme.typography.bodySmall)
        }
    }
}

/** One article at one location; [entered] are typed quantities that are not saved yet. */
@Composable
internal fun CountLineCard(name: String, location: String, line: CountLine, entered: Pair<String, String>?, selected: Boolean, onSelect: () -> Unit) {
    val counted = line.measured_available != null
    Card(onClick = onSelect, modifier = Modifier.fillMaxWidth(),
        colors = if (selected) CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.secondaryContainer) else CardDefaults.cardColors()) {
        Row(Modifier.padding(12.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            Icon(when { entered != null -> Icons.Default.Edit; counted -> Icons.Default.CheckCircle; else -> Icons.Default.RadioButtonUnchecked },
                contentDescription = null, tint = when { entered != null -> Warning; counted -> Success; else -> MaterialTheme.colorScheme.onSurfaceVariant })
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Text(name, fontWeight = FontWeight.Bold)
                Text(location, style = MaterialTheme.typography.bodySmall)
                Text(if (counted) stringResource(R.string.count_result, line.measured_available.toString(), (line.measured_blocked ?: 0).toString())
                    else stringResource(R.string.count_not_yet))
                if (entered != null) Text(stringResource(R.string.count_entered, entered.first.ifBlank { "–" }, entered.second.ifBlank { "–" }), color = Warning)
            }
        }
    }
}
