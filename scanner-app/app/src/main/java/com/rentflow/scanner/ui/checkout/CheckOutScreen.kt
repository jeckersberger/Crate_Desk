package com.rentflow.scanner.ui.checkout

import androidx.activity.compose.BackHandler
import com.rentflow.scanner.ui.components.ScreenTitle
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Sensors
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import com.rentflow.scanner.R
import com.rentflow.scanner.ui.components.BackButton
import com.rentflow.scanner.ui.components.BookingRecoveryPanel
import com.rentflow.scanner.ui.components.CachedNotice
import com.rentflow.scanner.ui.components.JobListState
import com.rentflow.scanner.ui.components.PhotoCamera
import com.rentflow.scanner.ui.components.mainButton
import com.rentflow.scanner.ui.theme.Warning

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun CheckOutScreen(
    onBack: () -> Unit,
    onCompleted: () -> Unit,
    viewModel: CheckOutViewModel = hiltViewModel(),
) {
    val state by viewModel.uiState.collectAsState()

    LaunchedEffect(state.completed) {
        if (state.completed) onCompleted()
    }
    CheckOutDialogs(state, viewModel)
    PhotoCamera(state.photoCapture, viewModel::onPhotoTaken)

    // Without anything scanned, back leads to the choice of projects; a started list stays saved as a draft.
    val back = {
        if (state.showSummary) viewModel.dismissSummary()
        else if (state.selectedProject != null && state.scannedItems.isEmpty() && !state.bookingStarted && !state.isLoading) viewModel.discardDraft()
        else onBack()
    }
    BackHandler(onBack = back)

    Scaffold(
        topBar = {
            TopAppBar(
                title = { ScreenTitle(stringResource(R.string.checkout_title)) },
                navigationIcon = { BackButton(back) },
                actions = {
                    if (state.selectedProject != null && !state.bookingStarted && !state.showSummary) IconButton(onClick = viewModel::toggleRfidBulk) {
                        Icon(Icons.Default.Sensors, contentDescription = stringResource(R.string.rfid_bulk),
                            tint = if (state.isRfidBulkActive) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                },
            )
        },
    ) { padding ->
        Box(Modifier.fillMaxSize().padding(padding).padding(16.dp)) {
            when {
                state.showSummary -> CheckOutSummary(state, viewModel::dismissSummary, viewModel::retryPhotos)
                state.selectedProject == null -> ProjectChoice(state, viewModel)
                else -> CheckOutScanning(state, viewModel) { SavedBooking(state, viewModel) }
            }
        }
    }
}

@Composable
private fun SavedBooking(state: CheckOutUiState, viewModel: CheckOutViewModel) = Column {
    BookingRecoveryPanel(state.sessionId, state.restored, state.bookingStarted,
        state.bookingConfirmed, state.isLoading, viewModel::discardDraft, viewModel::completeCheckOutDirect, protocolConfirmed = state.protocolConfirmed,
        release = if (state.canRelease && !state.bookingConfirmed) viewModel::releaseRejected else null,
        park = if (state.canPark && !state.bookingConfirmed) viewModel::parkBooking else null)
}

@Composable
private fun ProjectChoice(state: CheckOutUiState, viewModel: CheckOutViewModel) {
    val jobs = if (state.showAllJobs) state.allProjects else state.projects
    LazyColumn(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        item {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                if (!state.recoveryReady) state.error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
                SavedBooking(state, viewModel)
                state.notice?.let { Text(it, color = Warning) }
                Text(stringResource(R.string.checkout_select_project), style = MaterialTheme.typography.titleLarge)
                FilledTonalButton(onClick = viewModel::toggleShowAll, modifier = Modifier.mainButton()) {
                    Text(stringResource(if (state.showAllJobs) R.string.checkout_active_only else R.string.checkin_all_jobs))
                }
                CachedNotice(state.projectsSavedAt, viewModel::loadProjects)
                JobListState(jobs.isEmpty(), state.projectsLoading || state.isLoading, state.projectsError,
                    stringResource(if (state.showAllJobs) R.string.checkout_no_projects else R.string.checkout_no_active_projects),
                    viewModel::loadProjects)
            }
        }
        items(jobs, key = { it.project.id }) { item -> ProjectCard(item = item, onClick = { viewModel.selectProject(item.project) }) }
    }
}
