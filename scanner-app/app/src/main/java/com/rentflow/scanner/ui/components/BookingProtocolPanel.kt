package com.rentflow.scanner.ui.components

import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.foundation.layout.Column
import androidx.compose.ui.res.stringResource
import com.google.gson.JsonParser
import com.rentflow.scanner.R
import com.rentflow.scanner.data.repository.BookingProtocol

@Composable
fun BookingProtocolPanel(protocols: List<BookingProtocol>, busy: Boolean, retry: () -> Unit) {
    if (protocols.isEmpty()) return
    var showConfirmed by remember { mutableStateOf(false) }
    var pendingLimit by remember { mutableIntStateOf(20) }
    var selected by remember { mutableStateOf<BookingProtocol?>(null) }
    val pending = protocols.filter { it.receipt == null }
    Text(stringResource(R.string.handover_records_open, pending.size))
    pending.take(pendingLimit).forEach {
        Text("${if (it.kind == "checkout") stringResource(R.string.issue) else stringResource(R.string.return_2)} · ${it.projectName ?: stringResource(R.string.project_without_saved_name)}")
        Text(it.error ?: stringResource(R.string.check_booking_receipts_finish_record), color = MaterialTheme.colorScheme.error)
    }
    if (pending.size > pendingLimit) TextButton(onClick = { pendingLimit += 20 }) { Text(stringResource(R.string.show_more_open_records)) }
    if (pending.isNotEmpty()) TextButton(onClick = retry, enabled = !busy) {
        Text(if (busy) stringResource(R.string.checking_records) else stringResource(R.string.finish_handover_records))
    }
    val confirmed = protocols.filter { it.receipt != null }
    if (confirmed.isNotEmpty()) TextButton(onClick = { showConfirmed = !showConfirmed }) {
        Text(if (showConfirmed) stringResource(R.string.hide_confirmed_records) else stringResource(R.string.show_confirmed_records, confirmed.size))
    }
    if (showConfirmed) confirmed.takeLast(20).forEach { protocol ->
        TextButton(onClick = { selected = protocol }) { Text(stringResource(R.string.show, protocol.projectName ?: stringResource(R.string.create_project_section_project), if (protocol.kind == "checkout") stringResource(R.string.issue) else stringResource(R.string.return_2))) }
    }
    selected?.takeIf { choice -> protocols.any { it.key == choice.key } }?.let { protocol ->
        val receipt = JsonParser.parseString(protocol.receipt).asJsonObject
        val session = receipt.getAsJsonObject("session")
        AlertDialog(onDismissRequest = { selected = null }, title = { Text(stringResource(R.string.confirmed_handover_record)) },
            text = { Column {
                Text(protocol.projectName ?: stringResource(R.string.create_project_section_project))
                Text(stringResource(R.string.pcs, if (protocol.kind == "checkout") stringResource(R.string.issue) else stringResource(R.string.return_2), session["items_count"].asInt))
                Text(stringResource(R.string.confirmed_3, displayMoment(receipt["finalized_at"].asString)))
                Text(if (receipt["signature_sha256"].isJsonNull) stringResource(R.string.finished_without_signature) else stringResource(R.string.signature_confirmed_unchanged))
                Text(stringResource(R.string.bookings_checksum_were_verified_photos_kept))
            } }, confirmButton = { TextButton(onClick = { selected = null }) { Text(stringResource(R.string.close)) } })
    }
}
