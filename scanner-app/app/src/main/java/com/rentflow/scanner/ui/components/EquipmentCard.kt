package com.rentflow.scanner.ui.components

import androidx.compose.foundation.layout.*
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Close
import androidx.compose.material3.*
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.rentflow.scanner.R
import com.rentflow.scanner.domain.model.Equipment

@Composable
fun EquipmentCard(
    equipment: Equipment,
    onClick: (() -> Unit)? = null,
    onRemove: (() -> Unit)? = null,
    modifier: Modifier = Modifier,
    details: @Composable ColumnScope.() -> Unit = {},
) {
    val content: @Composable ColumnScope.() -> Unit = {
        Column(modifier = Modifier.padding(16.dp)) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(equipment.title, style = MaterialTheme.typography.titleLarge, modifier = Modifier.weight(1f))
                if (onRemove != null) IconButton(onClick = onRemove) {
                    Icon(Icons.Default.Close, contentDescription = stringResource(R.string.remove), tint = MaterialTheme.colorScheme.error)
                }
            }
            StatusBadge(equipment.status)
            Spacer(Modifier.height(8.dp))
            Text(stringResource(R.string.equipment_barcode, equipment.label), style = MaterialTheme.typography.bodyMedium)
            equipment.loan?.until?.let {
                Text(stringResource(R.string.loaned_until, displayMoment(it)), style = MaterialTheme.typography.bodyMedium)
            }
            equipment.projectName?.let {
                Text(stringResource(R.string.equipment_project, it), style = MaterialTheme.typography.bodyMedium)
            }
            details()
        }
    }
    // A card without a target must not look like a switched-off button.
    if (onClick == null) Card(modifier.fillMaxWidth(), content = content) else Card(onClick, modifier.fillMaxWidth(), content = content)
}
