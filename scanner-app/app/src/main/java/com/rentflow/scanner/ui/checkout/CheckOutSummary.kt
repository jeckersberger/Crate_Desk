package com.rentflow.scanner.ui.checkout

import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.CheckCircle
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
import com.rentflow.scanner.domain.model.EquipmentStatus
import com.rentflow.scanner.ui.readings.DoneButton
import com.rentflow.scanner.ui.readings.ReadingsPanel
import com.rentflow.scanner.ui.theme.Success
import com.rentflow.scanner.ui.theme.Warning

@Composable
internal fun CheckOutSummary(state: CheckOutUiState, onDone: () -> Unit, retryPhotos: () -> Unit) {
    var unsaved by remember { mutableStateOf(false) }
    Column(Modifier.fillMaxSize()) {
        Column(Modifier.weight(1f).fillMaxWidth().verticalScroll(rememberScrollState()), horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Spacer(Modifier.height(24.dp))
            Icon(Icons.Default.CheckCircle, contentDescription = null, tint = Success, modifier = Modifier.size(64.dp))
            Text(stringResource(R.string.summary_checkout_done), style = MaterialTheme.typography.headlineSmall, fontWeight = FontWeight.Bold, textAlign = TextAlign.Center)
            state.selectedProject?.let {
                Text(it.name, style = MaterialTheme.typography.titleMedium, color = MaterialTheme.colorScheme.onSurfaceVariant, textAlign = TextAlign.Center)
            }
            Text(stringResource(R.string.summary_items_scanned, state.scannedCount), style = MaterialTheme.typography.bodyLarge)
            if (state.missingCount > 0) Text(stringResource(R.string.summary_items_missing, state.missingCount),
                style = MaterialTheme.typography.bodyLarge, color = Warning)
            Column(Modifier.fillMaxWidth()) { IssuePhotoPanel(state, retryPhotos) }
            state.selectedProject?.let { ReadingsPanel(ReadingScope.Issue(it.id)) { open -> unsaved = open } }
            val damaged = state.scannedItems.filter { it.status == EquipmentStatus.DAMAGED || it.status == EquipmentStatus.IN_MAINTENANCE }
            if (damaged.isNotEmpty()) {
                Text(stringResource(R.string.summary_damaged_items), style = MaterialTheme.typography.titleSmall, fontWeight = FontWeight.Bold,
                    color = Warning, modifier = Modifier.fillMaxWidth())
                damaged.forEach { item ->
                    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        Icon(Icons.Default.Warning, contentDescription = null, tint = Warning, modifier = Modifier.size(20.dp))
                        Text(item.title, style = MaterialTheme.typography.bodyMedium)
                    }
                }
            }
        }
        DoneButton(unsaved, onDone)
    }
}
