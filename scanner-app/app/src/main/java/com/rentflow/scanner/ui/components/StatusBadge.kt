package com.rentflow.scanner.ui.components

import androidx.compose.foundation.layout.padding
import androidx.compose.material3.*
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.rentflow.scanner.R
import com.rentflow.scanner.domain.model.EquipmentStatus
import com.rentflow.scanner.ui.theme.*

@Composable
fun StatusBadge(status: EquipmentStatus) {
    val (color, label) = when (status) {
        EquipmentStatus.AVAILABLE -> Success to stringResource(R.string.status_available)
        EquipmentStatus.CHECKED_OUT -> Warning to stringResource(R.string.status_checked_out)
        EquipmentStatus.IN_MAINTENANCE -> MaterialTheme.colorScheme.primary to stringResource(R.string.status_maintenance)
        EquipmentStatus.DAMAGED -> Error to stringResource(R.string.status_damaged)
        EquipmentStatus.RETIRED -> MaterialTheme.colorScheme.onSurfaceVariant to stringResource(R.string.status_retired)
        EquipmentStatus.IN_TRANSIT -> Warning to stringResource(R.string.in_transit)
        EquipmentStatus.UNKNOWN -> MaterialTheme.colorScheme.onSurfaceVariant to stringResource(R.string.unknown)
    }
    TintedBadge(label, color)
}

/** Coloured text on a light tint of the same colour. */
@Composable
fun TintedBadge(label: String, color: Color) {
    Badge(containerColor = color.copy(alpha = 0.14f), contentColor = color) {
        Text(label, style = MaterialTheme.typography.bodySmall, fontWeight = FontWeight.SemiBold, modifier = Modifier.padding(horizontal = 6.dp, vertical = 2.dp))
    }
}
