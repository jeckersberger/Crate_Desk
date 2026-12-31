package com.rentflow.scanner.ui.checkout

import com.rentflow.scanner.ui.components.largeText
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import com.rentflow.scanner.R
import com.rentflow.scanner.ui.components.displayDay
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.rentflow.scanner.ui.theme.Error
import com.rentflow.scanner.ui.theme.Warning

@Composable
internal fun ProjectCard(
    item: ProjectWithUrgency,
    onClick: () -> Unit,
) {
    val isOverdue = item.urgency == ProjectUrgency.OVERDUE
    val bgColor = if (isOverdue) Error.copy(alpha = 0.15f) else Color.Transparent
    val borderColor = when (item.urgency) {
        ProjectUrgency.OVERDUE -> Error
        ProjectUrgency.TODAY -> Warning
        ProjectUrgency.UPCOMING -> MaterialTheme.colorScheme.primary
        ProjectUrgency.NORMAL -> MaterialTheme.colorScheme.outline
    }

    Card(
        onClick = onClick,
        modifier = Modifier.fillMaxWidth(),
        border = CardDefaults.outlinedCardBorder().copy(brush = androidx.compose.ui.graphics.SolidColor(borderColor)),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .then(if (isOverdue) Modifier.background(bgColor) else Modifier)
                .padding(16.dp),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Column(modifier = Modifier.weight(1f)) {
                Text(item.project.name, style = MaterialTheme.typography.bodyLarge, fontWeight = FontWeight.Bold)
                item.project.contact_name?.takeIf { it.isNotBlank() }?.let {
                    Text(it, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
                Text(
                    item.project.start_date?.let { stringResource(R.string.checkout_start_date, displayDay(it)) }
                        ?: stringResource(R.string.checkout_no_start_date),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                if (largeText()) item.daysUntilStart?.let { UrgencyBadge(item.urgency, it) }
            }
            if (!largeText()) item.daysUntilStart?.let { UrgencyBadge(item.urgency, it) }
        }
    }
}

@Composable
private fun UrgencyBadge(urgency: ProjectUrgency, days: Long) {
    val daysLeft = pluralStringResource(R.plurals.checkout_days_left, days.toInt(), days.toInt())
    val (text, color) = when (urgency) {
        ProjectUrgency.OVERDUE -> stringResource(R.string.checkout_overdue) to Error
        ProjectUrgency.TODAY -> stringResource(R.string.checkout_starts_today) to Warning
        ProjectUrgency.UPCOMING -> daysLeft to MaterialTheme.colorScheme.primary
        ProjectUrgency.NORMAL -> daysLeft to MaterialTheme.colorScheme.onSurfaceVariant
    }

    Row(
        verticalAlignment = Alignment.CenterVertically,
        modifier = Modifier
            .clip(RoundedCornerShape(8.dp))
            .background(color.copy(alpha = 0.15f))
            .padding(horizontal = 10.dp, vertical = 6.dp),
    ) {
        if (urgency == ProjectUrgency.OVERDUE) {
            Icon(
                Icons.Default.Warning,
                contentDescription = null,
                tint = color,
                modifier = Modifier.size(16.dp).padding(end = 4.dp),
            )
        }
        Text(text, color = color, style = MaterialTheme.typography.labelMedium, fontWeight = FontWeight.Bold)
    }
}
