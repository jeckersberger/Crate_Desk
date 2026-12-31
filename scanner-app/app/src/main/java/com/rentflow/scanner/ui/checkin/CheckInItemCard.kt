package com.rentflow.scanner.ui.checkin

import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.rentflow.scanner.R
import com.rentflow.scanner.ui.components.PhotoRow
import com.rentflow.scanner.ui.components.calendarDay
import com.rentflow.scanner.ui.components.displayDay
import com.rentflow.scanner.domain.model.Project
import com.rentflow.scanner.ui.theme.Error
import com.rentflow.scanner.ui.theme.Success
import com.rentflow.scanner.ui.theme.Warning

@OptIn(ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class)
@Composable
internal fun CheckInItemCard(
    item: CheckInItem,
    enabled: Boolean,
    onConditionChange: (ItemCondition) -> Unit,
    onNotesChange: (String) -> Unit,
    onPhoto: () -> Unit,
    onRemovePhoto: (Int) -> Unit,
    onRemove: () -> Unit,
    details: @Composable ColumnScope.() -> Unit,
) {
    Card(modifier = Modifier.fillMaxWidth()) {
        Column(modifier = Modifier.padding(16.dp)) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Column(modifier = Modifier.weight(1f)) {
                    Text(item.equipment.title, style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.Bold)
                    Text(item.equipment.label, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
                IconButton(onClick = onRemove, enabled = enabled) {
                    Icon(Icons.Default.Close, contentDescription = stringResource(R.string.remove), tint = MaterialTheme.colorScheme.error)
                }
            }

            Spacer(Modifier.height(8.dp))

            // Condition chips
            Text(stringResource(R.string.checkin_condition), style = MaterialTheme.typography.bodyMedium)
            Spacer(Modifier.height(4.dp))
            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                FilterChip(
                    modifier = Modifier.heightIn(min = 48.dp),
                    enabled = enabled,
                    selected = item.condition == ItemCondition.OK,
                    onClick = { onConditionChange(ItemCondition.OK) },
                    label = { Text(stringResource(R.string.condition_ok)) },
                    leadingIcon = if (item.condition == ItemCondition.OK) {
                        { Icon(Icons.Default.Check, contentDescription = null, modifier = Modifier.size(18.dp)) }
                    } else null,
                    colors = FilterChipDefaults.filterChipColors(
                        selectedContainerColor = Success.copy(alpha = 0.2f),
                        selectedLabelColor = Success,
                        selectedLeadingIconColor = Success,
                    ),
                )
                FilterChip(
                    modifier = Modifier.heightIn(min = 48.dp),
                    enabled = enabled,
                    selected = item.condition == ItemCondition.DAMAGED,
                    onClick = { onConditionChange(ItemCondition.DAMAGED) },
                    label = { Text(stringResource(R.string.condition_damaged)) },
                    leadingIcon = if (item.condition == ItemCondition.DAMAGED) {
                        { Icon(Icons.Default.Warning, contentDescription = null, modifier = Modifier.size(18.dp)) }
                    } else null,
                    colors = FilterChipDefaults.filterChipColors(
                        selectedContainerColor = Warning.copy(alpha = 0.2f),
                        selectedLabelColor = Warning,
                        selectedLeadingIconColor = Warning,
                    ),
                )
                FilterChip(
                    modifier = Modifier.heightIn(min = 48.dp),
                    enabled = enabled,
                    selected = item.condition == ItemCondition.DEFECTIVE,
                    onClick = { onConditionChange(ItemCondition.DEFECTIVE) },
                    label = { Text(stringResource(R.string.condition_defective)) },
                    leadingIcon = if (item.condition == ItemCondition.DEFECTIVE) {
                        { Icon(Icons.Default.Error, contentDescription = null, modifier = Modifier.size(18.dp)) }
                    } else null,
                    colors = FilterChipDefaults.filterChipColors(
                        selectedContainerColor = Error.copy(alpha = 0.2f),
                        selectedLabelColor = Error,
                        selectedLeadingIconColor = Error,
                    ),
                )
            }

            Spacer(Modifier.height(8.dp))

            // Notes
            OutlinedTextField(
                enabled = enabled,
                value = item.notes,
                onValueChange = onNotesChange,
                label = { Text(stringResource(R.string.checkin_notes)) },
                modifier = Modifier.fillMaxWidth(),
                maxLines = 2,
            )

            // Photos — only show when condition is DAMAGED or DEFECTIVE
            if (item.condition == ItemCondition.DAMAGED || item.condition == ItemCondition.DEFECTIVE) {
                Spacer(Modifier.height(8.dp))

                PhotoRow(item.photos, enabled, onPhoto, onRemovePhoto)
            }
            Spacer(Modifier.height(8.dp))
            details()
        }
    }
}

@Composable
internal fun JobCard(project: Project, onClick: () -> Unit) {
    Card(onClick = onClick, modifier = Modifier.fillMaxWidth()) {
        Column(modifier = Modifier.padding(16.dp)) {
            Text(project.name, style = MaterialTheme.typography.bodyLarge, fontWeight = FontWeight.Bold)
            project.contact_name?.takeIf { it.isNotBlank() }?.let {
                Text(it, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            project.end_date?.let {
                val overdue = calendarDay(it)?.isBefore(java.time.LocalDate.now()) == true
                Text(
                    stringResource(if (overdue) R.string.checkin_return_overdue else R.string.checkin_return_date, displayDay(it)),
                    style = MaterialTheme.typography.bodySmall,
                    color = if (overdue) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
    }
}
