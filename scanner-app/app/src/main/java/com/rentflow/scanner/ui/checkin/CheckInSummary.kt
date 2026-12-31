package com.rentflow.scanner.ui.checkin

import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.CheckCircle
import androidx.compose.material.icons.filled.Error
import androidx.compose.material.icons.filled.Warning
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.rentflow.scanner.R
import com.rentflow.scanner.data.repository.ReadingScope
import com.rentflow.scanner.ui.readings.DoneButton
import com.rentflow.scanner.ui.readings.ReadingsPanel
import com.rentflow.scanner.ui.theme.Error
import com.rentflow.scanner.ui.theme.Success
import com.rentflow.scanner.ui.theme.Warning

@Composable
internal fun CheckInSummary(state: CheckInUiState, onDone: () -> Unit, status: @Composable () -> Unit) {
    fun count(condition: ItemCondition) = state.scannedItems.filter { it.condition == condition }.sumOf { it.quantity }
    var unsaved by remember { mutableStateOf(false) }
    Column(Modifier.fillMaxSize()) {
        Column(Modifier.weight(1f).fillMaxWidth().verticalScroll(rememberScrollState()), horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(8.dp)) {
            status()
            Icon(Icons.Default.CheckCircle, contentDescription = null, tint = Success, modifier = Modifier.size(64.dp))
            Text(stringResource(R.string.summary_checkin_done), style = MaterialTheme.typography.headlineSmall, fontWeight = FontWeight.Bold, textAlign = TextAlign.Center)
            state.selectedProject?.let {
                Text(it.name, style = MaterialTheme.typography.titleMedium, color = MaterialTheme.colorScheme.onSurfaceVariant, textAlign = TextAlign.Center)
            }
            Text(stringResource(R.string.still_open, state.expectedReturnCount), style = MaterialTheme.typography.bodyLarge)
            Text(stringResource(R.string.summary_items_ok, count(ItemCondition.OK)), style = MaterialTheme.typography.bodyLarge, color = Success)
            count(ItemCondition.DAMAGED).takeIf { it > 0 }?.let {
                Text(stringResource(R.string.summary_items_damaged, it), style = MaterialTheme.typography.bodyLarge, color = Warning)
            }
            count(ItemCondition.DEFECTIVE).takeIf { it > 0 }?.let {
                Text(stringResource(R.string.summary_items_defective, it), style = MaterialTheme.typography.bodyLarge, color = Error)
            }
            state.selectedProject?.let { ReadingsPanel(ReadingScope.Return(it.id)) { open -> unsaved = open } }
            ProblemItems(state.scannedItems.filter { it.condition != ItemCondition.OK })
        }
        DoneButton(unsaved, onDone)
    }
}

@Composable
private fun ProblemItems(items: List<CheckInItem>) {
    if (items.isEmpty()) return
    Text(stringResource(R.string.summary_damaged_items), style = MaterialTheme.typography.titleSmall, fontWeight = FontWeight.Bold,
        color = Warning, modifier = Modifier.fillMaxWidth())
    items.forEach { item ->
        val defective = item.condition == ItemCondition.DEFECTIVE
        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Icon(if (defective) Icons.Default.Error else Icons.Default.Warning, contentDescription = null,
                tint = if (defective) Error else Warning, modifier = Modifier.size(20.dp))
            Column {
                Text(item.equipment.title, style = MaterialTheme.typography.bodyMedium)
                if (item.notes.isNotBlank()) Text(item.notes, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
    }
    Text(stringResource(R.string.blocked_reported_workshop), style = MaterialTheme.typography.bodyMedium, modifier = Modifier.fillMaxWidth())
}
