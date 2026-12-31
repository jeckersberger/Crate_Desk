package com.rentflow.scanner.ui.components

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.DialogProperties
import com.rentflow.scanner.R
import com.rentflow.scanner.data.repository.DeviceQuestion

/** One large button per device; only an explicit answer or the back key counts. */
@Composable
fun DeviceChoiceDialog(question: DeviceQuestion) {
    AlertDialog(
        onDismissRequest = question::cancel,
        properties = DialogProperties(dismissOnClickOutside = false),
        title = { Text(stringResource(R.string.which_device)) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                Text(stringResource(R.string.which_device_hint), style = MaterialTheme.typography.bodyLarge)
                question.candidates.forEach { device ->
                    Button(onClick = { question.choose(device) }, shape = RoundedCornerShape(12.dp), modifier = Modifier.fillMaxWidth().heightIn(min = 72.dp)) {
                        Column(Modifier.fillMaxWidth()) {
                            Text(device.name, style = MaterialTheme.typography.titleMedium)
                            Text(device.origin, style = MaterialTheme.typography.bodyMedium)
                        }
                    }
                }
            }
        },
        confirmButton = { OutlinedButton(onClick = question::cancel, modifier = Modifier.mainButton()) { Text(stringResource(R.string.cancel)) } },
    )
}
