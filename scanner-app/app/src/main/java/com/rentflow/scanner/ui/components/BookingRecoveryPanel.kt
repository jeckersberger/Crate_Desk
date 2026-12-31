package com.rentflow.scanner.ui.components

import androidx.compose.foundation.layout.*
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.CheckCircle
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.rentflow.scanner.R
import com.rentflow.scanner.i18n.quantityText
import com.rentflow.scanner.i18n.text
import com.rentflow.scanner.ui.theme.Success

internal fun releaseNotice(booked: Int): String =
    if (booked == 0) text(R.string.rejected_booking_closed_nothing_booked_items)
    else quantityText(R.plurals.rejected_closed_rest_booked, booked)

@Composable
fun BookingRecoveryPanel(session: String?, restored: Boolean, frozen: Boolean, confirmed: Boolean, busy: Boolean,
    discard: () -> Unit, retry: () -> Unit, photos: Boolean = false, protocolConfirmed: Boolean = false,
    release: (() -> Unit)? = null, park: (() -> Unit)? = null) {
    var confirmRelease by remember { mutableStateOf(false) }
    var confirmDiscard by remember { mutableStateOf(false) }
    if (session == null) return
    if (park != null) {
        StoredOffline(busy, park, retry)
        return
    }
    Text(when { confirmed -> stringResource(R.string.booking_confirmed_continue_saved_handover); frozen -> stringResource(R.string.saved_booking_check_result_do_not); restored -> stringResource(R.string.saved_draft_restored); else -> stringResource(R.string.draft_saved_on_device) })
    if (protocolConfirmed) Text(stringResource(R.string.handover_record_confirmed_saved_on_device))
    if (photos) Text(stringResource(R.string.photos_only_saved_on_device_they), color = MaterialTheme.colorScheme.error)
    if (frozen || confirmed) TextButton(onClick = retry, enabled = !busy) { Text(stringResource(R.string.check_original_booking_handover)) }
    else TextButton(onClick = { confirmDiscard = true }, enabled = !busy) { Text(stringResource(R.string.discard_draft)) }
    if (release != null) TextButton(onClick = { confirmRelease = true }, enabled = !busy) { Text(stringResource(R.string.close_rejected_booking)) }
    if (confirmRelease && release != null) AlertDialog(onDismissRequest = { confirmRelease = false }, title = { Text(stringResource(R.string.close_rejected_booking_2)) },
        text = { Text(stringResource(R.string.server_has_finally_rejected_some_items)) },
        confirmButton = { TextButton(onClick = { release(); confirmRelease = false }) { Text(stringResource(R.string.close)) } },
        dismissButton = { TextButton(onClick = { confirmRelease = false }) { Text(stringResource(R.string.back)) } })
    if (confirmDiscard) AlertDialog(onDismissRequest = { confirmDiscard = false }, title = { Text(stringResource(R.string.discard_draft_2)) },
        text = { Text(stringResource(R.string.selection_quantities_that_not_booked_yet)) },
        confirmButton = { TextButton(onClick = { discard(); confirmDiscard = false }) { Text(stringResource(R.string.discard_draft)) } },
        dismissButton = { TextButton(onClick = { confirmDiscard = false }) { Text(stringResource(R.string.back)) } })
}

/** The booking is safe in the queue: nothing to check, the next project can start. */
@Composable
private fun StoredOffline(busy: Boolean, park: () -> Unit, retry: () -> Unit) {
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Icon(Icons.Default.CheckCircle, contentDescription = null, tint = Success)
            Text(stringResource(R.string.stored_offline), style = MaterialTheme.typography.titleLarge)
        }
        Text(stringResource(R.string.park_hint))
        Button(onClick = park, enabled = !busy, modifier = Modifier.mainButton()) { Text(stringResource(R.string.park_booking)) }
        OutlinedButton(onClick = retry, enabled = !busy, modifier = Modifier.mainButton()) { Text(stringResource(R.string.send_now)) }
    }
}
