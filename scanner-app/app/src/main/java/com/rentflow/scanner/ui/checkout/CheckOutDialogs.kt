package com.rentflow.scanner.ui.checkout

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.AddCircle
import androidx.compose.material.icons.filled.Warning
import androidx.compose.material3.*
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.rentflow.scanner.R
import com.rentflow.scanner.ui.components.SignatureCanvas
import com.rentflow.scanner.ui.theme.Warning

@Composable
internal fun CheckOutDialogs(state: CheckOutUiState, viewModel: CheckOutViewModel) {
    if (state.showSignature) AlertDialog(
        onDismissRequest = viewModel::dismissSignature,
        title = { Text(stringResource(R.string.signature_title)) },
        text = { SignatureCanvas(onSignatureComplete = { bitmap -> viewModel.completeWithSignature(bitmap) }) },
        confirmButton = {},
        dismissButton = { OutlinedButton(onClick = viewModel::dismissSignature) { Text(stringResource(R.string.cancel)) } },
    )
    state.defectiveEquipment?.let { equipment ->
        AlertDialog(
            onDismissRequest = viewModel::dismissDefective,
            icon = { Icon(Icons.Default.Warning, contentDescription = null, tint = Warning, modifier = Modifier.size(32.dp)) },
            title = { Text(stringResource(R.string.defective_warning_title), color = Warning) },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text(stringResource(R.string.defective_warning_text, equipment.title))
                    equipment.details?.holds.orEmpty().filter { it.isNotBlank() }.forEach { Text(it, fontWeight = FontWeight.SemiBold) }
                }
            },
            confirmButton = {
                Button(onClick = viewModel::confirmDefective, colors = ButtonDefaults.buttonColors(containerColor = Warning)) {
                    Text(stringResource(R.string.defective_pack_anyway))
                }
            },
            dismissButton = { OutlinedButton(onClick = viewModel::dismissDefective) { Text(stringResource(R.string.cancel)) } },
        )
    }
    state.additional?.let { device ->
        AlertDialog(
            // Only an explicit answer counts; a tap beside the dialog must not decide anything.
            onDismissRequest = {},
            icon = { Icon(Icons.Default.AddCircle, contentDescription = null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(32.dp)) },
            title = { Text(stringResource(R.string.additional_title)) },
            text = {
                Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text(stringResource(R.string.additional_text, device.equipment.title))
                    device.error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
                    if (device.busy) LinearProgressIndicator(Modifier.fillMaxWidth())
                }
            },
            confirmButton = {
                Button(onClick = viewModel::confirmAdditional, enabled = !device.busy) {
                    Text(stringResource(if (device.error == null) R.string.additional_take else R.string.retry))
                }
            },
            dismissButton = { OutlinedButton(onClick = viewModel::dismissAdditional, enabled = !device.busy) { Text(stringResource(R.string.cancel)) } },
        )
    }
}
