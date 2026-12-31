package com.rentflow.scanner.ui.cleaning

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.CleaningServices
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import com.rentflow.scanner.R
import com.rentflow.scanner.data.repository.CleaningJob
import com.rentflow.scanner.ui.components.JobListState
import com.rentflow.scanner.ui.components.Stepper
import com.rentflow.scanner.ui.components.WorkScreen
import com.rentflow.scanner.ui.components.displayMoment
import com.rentflow.scanner.ui.components.mainButton
import com.rentflow.scanner.ui.theme.Warning

/** Returned material that has to be cleaned before it goes out again. */
@Composable
fun CleaningScreen(onBack: () -> Unit, viewModel: CleaningViewModel = hiltViewModel()) {
    val state by viewModel.state.collectAsState()
    WorkScreen(stringResource(R.string.cleaning_title), onBack) {
        if (state.jobs.isNotEmpty()) Text(stringResource(R.string.cleaning_hint), color = MaterialTheme.colorScheme.onSurfaceVariant)
        state.error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
        state.notice?.let { Text(it, color = Warning) }
        JobListState(state.jobs.isEmpty(), state.loading && state.jobs.isEmpty(), state.loadError, stringResource(R.string.cleaning_empty), viewModel::reload)
        state.shown.forEach { job -> key(job.id) { CleaningCard(job, state, viewModel) } }
    }
}

@Composable
private fun CleaningCard(job: CleaningJob, state: CleaningUiState, viewModel: CleaningViewModel) {
    val enabled = state.busy == null
    Card(Modifier.fillMaxWidth(), border = if (job.equipmentId == state.found) BorderStroke(2.dp, MaterialTheme.colorScheme.primary) else null) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(job.name, style = MaterialTheme.typography.titleMedium)
            Text(stringResource(R.string.cleaning_open, job.open, job.unit.ifBlank { stringResource(R.string.unit_piece) }))
            job.returnedAt?.let { Text(stringResource(R.string.cleaning_since, displayMoment(it)), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant) }
            if (job.open > 1) Stepper(stringResource(R.string.cleaning_amount), state.amount(job), job.open, enabled) { viewModel.setAmount(job, it) }
            Button(onClick = { viewModel.report(job) }, enabled = enabled, modifier = Modifier.mainButton()) {
                Icon(Icons.Default.CleaningServices, contentDescription = null, modifier = Modifier.padding(end = 8.dp))
                Text(stringResource(R.string.cleaning_done))
            }
        }
    }
}
