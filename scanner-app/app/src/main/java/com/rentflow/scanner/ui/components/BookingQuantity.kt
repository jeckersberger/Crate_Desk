package com.rentflow.scanner.ui.components

import androidx.compose.foundation.layout.sizeIn
import androidx.compose.ui.unit.dp
import androidx.compose.ui.Modifier
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.res.stringResource
import com.rentflow.scanner.R

/** Shows nothing for a single device: there is no quantity to choose. */
@Composable
fun BookingQuantity(quantity: Int, maximum: Int, enabled: Boolean, onChange: (Int) -> Unit) {
    if (quantity == 1 && maximum == 1) return
    Column {
        QuantityButtons(quantity, maximum, enabled, onChange)
        Text(if (enabled) stringResource(R.string.check_quantity_by_hand_reading_tag)
            else stringResource(R.string.booking_started_quantity_item_can_no),
            style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

@Composable
private fun QuantityButtons(quantity: Int, maximum: Int, enabled: Boolean, onChange: (Int) -> Unit) {
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        OutlinedButton(onClick = { onChange(quantity - 1) }, enabled = enabled && quantity > 1, modifier = Modifier.sizeIn(minWidth = 64.dp, minHeight = 56.dp)) { Text("−") }
        Text(stringResource(R.string.quantity_2, quantity, maximum), Modifier.weight(1f, fill = false))
        OutlinedButton(onClick = { onChange(quantity + 1) }, enabled = enabled && quantity < maximum, modifier = Modifier.sizeIn(minWidth = 64.dp, minHeight = 56.dp)) { Text("+") }
    }
}

/** The same buttons with a caption instead of the rules for bookings. */
@Composable
fun Stepper(label: String, quantity: Int, maximum: Int, enabled: Boolean, onChange: (Int) -> Unit) {
    Column {
        Text(label)
        QuantityButtons(quantity, maximum, enabled, onChange)
    }
}
