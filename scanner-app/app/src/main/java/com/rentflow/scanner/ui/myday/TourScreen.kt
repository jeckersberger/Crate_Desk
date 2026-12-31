package com.rentflow.scanner.ui.myday

import android.content.ActivityNotFoundException
import android.content.Intent
import android.net.Uri
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Navigation
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import com.rentflow.scanner.R
import com.rentflow.scanner.data.repository.Tour
import com.rentflow.scanner.ui.components.JobListState
import com.rentflow.scanner.ui.components.SignatureCanvas
import com.rentflow.scanner.ui.components.WorkScreen
import com.rentflow.scanner.ui.components.displayMoment
import com.rentflow.scanner.ui.components.mainButton
import com.rentflow.scanner.ui.theme.Success

/** One tour from loading to the return, always with only the next step on offer. */
@Composable
fun TourScreen(onBack: () -> Unit, viewModel: TourViewModel = hiltViewModel()) {
    val state by viewModel.state.collectAsState()
    if (state.signing) AlertDialog(
        onDismissRequest = viewModel::cancelSignature,
        title = { Text(stringResource(R.string.signature_title)) },
        text = { SignatureCanvas(onSignatureComplete = viewModel::deliver) },
        confirmButton = {},
        dismissButton = { OutlinedButton(onClick = viewModel::cancelSignature) { Text(stringResource(R.string.cancel)) } },
    )
    WorkScreen(stringResource(R.string.tour_title), onBack) {
        val tour = state.tour
        if (tour == null) { JobListState(false, state.busy, state.error, "", viewModel::reload); return@WorkScreen }
        TourBadges(tour)
        Address(R.string.tour_from, tour.from, tour.departure?.let { stringResource(R.string.tour_departure, displayMoment(it)) })
        Address(R.string.tour_to, tour.to, tour.arrival?.let { stringResource(R.string.tour_arrival, displayMoment(it)) })
        if (tour.notes.isNotBlank()) Text(tour.notes)
        LoadCard(state)
        if (tour.signed) Text(stringResource(R.string.tour_signed), color = Success)
        state.error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
        if (state.busy) LinearProgressIndicator(Modifier.fillMaxWidth())
        NextStep(tour, state, viewModel)
    }
}

@Composable
private fun Address(label: Int, address: String, time: String?) {
    if (address.isBlank() && time == null) return
    val context = LocalContext.current
    var failed by remember { mutableStateOf(false) }
    Card(Modifier.fillMaxWidth()) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            Text(stringResource(label), style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.onSurfaceVariant)
            if (address.isNotBlank()) Text(address, style = MaterialTheme.typography.titleMedium)
            time?.let { Text(it) }
            if (address.isNotBlank()) OutlinedButton(onClick = {
                failed = try { context.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse("geo:0,0?q=" + Uri.encode(address)))); false } catch (_: ActivityNotFoundException) { true }
            }, modifier = Modifier.mainButton()) {
                Icon(Icons.Default.Navigation, contentDescription = null, modifier = Modifier.padding(end = 8.dp))
                Text(stringResource(R.string.tour_navigate))
            }
            if (failed) Text(stringResource(R.string.tour_no_map), color = MaterialTheme.colorScheme.error)
        }
    }
}

@Composable
private fun LoadCard(state: TourUiState) {
    val load = state.load ?: return
    Card(Modifier.fillMaxWidth()) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            Text(stringResource(R.string.tour_load), style = MaterialTheme.typography.titleMedium)
            if (load.isEmpty()) Text(stringResource(R.string.tour_no_load), color = MaterialTheme.colorScheme.onSurfaceVariant)
            load.forEach { item ->
                Text(stringResource(R.string.tour_load_row, item.quantity, item.name))
                if (item.notes.isNotBlank()) Text(item.notes, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
    }
}

@Composable
private fun NextStep(tour: Tour, state: TourUiState, viewModel: TourViewModel) {
    val enabled = !state.busy
    @Composable fun main(label: Int, action: () -> Unit) = Button(onClick = action, enabled = enabled, modifier = Modifier.mainButton()) { Text(stringResource(label)) }
    when (tour.status) {
        "planned" -> main(R.string.tour_start_loading, viewModel::startLoading)
        "loading" -> {
            Mileage(R.string.tour_km_start, state.kmStart, enabled, viewModel::typeKmStart)
            main(R.string.tour_depart, viewModel::depart)
        }
        "in_transit" -> {
            OutlinedTextField(state.recipient, viewModel::typeRecipient, Modifier.fillMaxWidth(), enabled = enabled, singleLine = true, label = { Text(stringResource(R.string.tour_recipient)) })
            main(R.string.tour_sign, viewModel::askSignature)
            OutlinedButton(onClick = viewModel::deliverUnsigned, enabled = enabled, modifier = Modifier.mainButton()) { Text(stringResource(R.string.tour_deliver_unsigned)) }
        }
        "delivered" -> {
            if (tour.kmStart == null) Mileage(R.string.tour_km_start, state.kmStart, enabled, viewModel::typeKmStart)
            Mileage(R.string.tour_km_end, state.kmEnd, enabled, viewModel::typeKmEnd)
            main(R.string.tour_finish, viewModel::finish)
        }
        "completed" -> Text(stringResource(R.string.tour_finished), color = Success)
    }
}

@Composable
private fun Mileage(label: Int, value: String, enabled: Boolean, onChange: (String) -> Unit) {
    OutlinedTextField(value, onChange, Modifier.fillMaxWidth(), enabled = enabled, singleLine = true, label = { Text(stringResource(label)) },
        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number))
}
