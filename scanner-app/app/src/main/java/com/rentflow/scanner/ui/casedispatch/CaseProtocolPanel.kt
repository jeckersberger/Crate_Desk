package com.rentflow.scanner.ui.casedispatch

import com.rentflow.scanner.ui.components.mainButton
import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.rentflow.scanner.R
import com.rentflow.scanner.data.repository.*
import com.rentflow.scanner.i18n.text
import com.rentflow.scanner.ui.components.SignatureCanvas

@Composable internal fun CaseProtocolPanel(w: CaseWorkspace, group: CaseGroupProof, vm: CaseDispatchViewModel, enabled: Boolean) {
    var capture by remember(w.owner, w.id, group.sessionId) { mutableStateOf(false) }
    Text(pluralStringResource(R.plurals.bookings_confirmed, group.events.size, group.events.size, actionText(group.receipt.action)))
    when {
        group.protocol != null -> {
            Text(stringResource(R.string.handover_record_fully_confirmed))
            val encoded = group.protocol.getAsJsonObject("session").get("signature_data")?.takeUnless { it.isJsonNull }?.asString
            if (!encoded.isNullOrEmpty()) {
                val bitmap = remember(encoded) { val bytes = java.util.Base64.getDecoder().decode(encoded); android.graphics.BitmapFactory.decodeByteArray(bytes, 0, bytes.size) }
                if (bitmap != null) Image(bitmap.asImageBitmap(), text(R.string.confirmed_signature), Modifier.fillMaxWidth().heightIn(max = 200.dp))
            } else Text(stringResource(R.string.confirmed_without_signature))
        }
        group.finalizeRequest != null -> {
            Text(if (group.finalizeRequest.signature_data != null) text(R.string.signature_saved_not_finished_yet) else text(R.string.finished_without_signature_confirmation_still_open))
            Button(onClick = { vm.protocol(group.receipt.operation_id) }, enabled = enabled, modifier = Modifier.mainButton()) { Text(stringResource(R.string.send_same_handover_record_again)) }
        }
        else -> {
            Button(onClick = { capture = true }, enabled = enabled, modifier = Modifier.mainButton()) { Text(stringResource(R.string.sign_handover)) }
            OutlinedButton(onClick = { vm.prepareProtocol(w.id, w.owner, group.receipt.operation_id, null) }, enabled = enabled, modifier = Modifier.mainButton()) { Text(stringResource(R.string.finish_without_signature)) }
        }
    }
    if (capture && group.finalizeRequest == null && group.protocol == null) AlertDialog(onDismissRequest = { capture = false },
        title = { Text(stringResource(R.string.confirm_handover)) }, text = {
            SignatureCanvas(onSignatureComplete = { bitmap -> capture = false; vm.prepareProtocol(w.id, w.owner, group.receipt.operation_id, bitmap) })
        }, confirmButton = {}, dismissButton = { TextButton(onClick = { capture = false }) { Text(stringResource(R.string.back)) } })
}
