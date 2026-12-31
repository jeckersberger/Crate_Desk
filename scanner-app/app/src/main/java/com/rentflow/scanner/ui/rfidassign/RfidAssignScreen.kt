package com.rentflow.scanner.ui.rfidassign

import com.rentflow.scanner.ui.components.ScreenTitle
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import com.rentflow.scanner.R
import com.rentflow.scanner.data.repository.RfidSelection
import com.rentflow.scanner.ui.components.BackButton
import com.rentflow.scanner.ui.components.Pager
import com.rentflow.scanner.ui.components.mainButton

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun RfidAssignScreen(onBack: () -> Unit, epc: String? = null, viewModel: RfidAssignViewModel = hiltViewModel()) {
    val state by viewModel.uiState.collectAsState()
    var confirmation by remember { mutableStateOf<RfidConfirmation?>(null) }
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    DisposableEffect(viewModel, lifecycle) {
        viewModel.enter(epc)
        val observer = LifecycleEventObserver { _, event -> if (event == Lifecycle.Event.ON_STOP) viewModel.leave() else if (event == Lifecycle.Event.ON_START) viewModel.enter(epc) }
        lifecycle.addObserver(observer)
        onDispose { lifecycle.removeObserver(observer); viewModel.leave() }
    }
    confirmation?.let { frozen -> ConfirmAssignment(frozen, { confirmation = null }) { confirmation = null; viewModel.confirm(frozen) } }
    // Back leads from the chosen device to the list first.
    val back = { if (state.selection != null && !state.busy) viewModel.clearSelection() else { viewModel.stop(); onBack() } }
    BackHandler(enabled = state.selection != null, onBack = back)
    Scaffold(topBar = { TopAppBar(title = { ScreenTitle(stringResource(R.string.rfid_assign_title)) }, navigationIcon = { BackButton(back) }) }) { padding ->
        // Two positions: after an assignment the list is where it was before.
        val deviceList = rememberLazyListState()
        val tagList = rememberLazyListState()
        val selection = state.selection
        LaunchedEffect(selection) { if (selection != null) tagList.scrollToItem(0) }
        LaunchedEffect(state.message, state.error) { if (state.message != null || state.error != null) (if (state.selection == null) deviceList else tagList).scrollToItem(0) }
        LazyColumn(Modifier.fillMaxSize().padding(padding), state = if (selection == null) deviceList else tagList,
            contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            messages(state, viewModel)
            if (selection == null) devices(state, viewModel) else tags(state, selection, viewModel) { confirmation = viewModel.confirmation(it) }
        }
    }
}

@Composable
private fun ConfirmAssignment(frozen: RfidConfirmation, onDismiss: () -> Unit, onConfirm: () -> Unit) {
    AlertDialog(onDismissRequest = onDismiss, title = { Text(stringResource(R.string.confirm_assignment)) },
        text = { Text((if (frozen.epc == null) stringResource(R.string.remove_tag_from, frozen.selection.name)
            else stringResource(R.string.assign_tag_device, frozen.epc, frozen.selection.name)) +
            (frozen.selection.snapshot.rfid_tag?.let { stringResource(R.string.previous_tag_replaced, it).takeIf { frozen.epc != null } } ?: "") + stringResource(R.string.reason_3, frozen.reason)) },
        confirmButton = { TextButton(onClick = onConfirm) { Text(stringResource(R.string.confirm)) } },
        dismissButton = { TextButton(onClick = onDismiss) { Text(stringResource(R.string.cancel)) } })
}

private fun LazyListScope.messages(state: RfidAssignUiState, viewModel: RfidAssignViewModel) {
    state.error?.let { item { Text(it, color = MaterialTheme.colorScheme.error) } }
    state.message?.let { item { Text(it) } }
    if (state.busy) item { LinearProgressIndicator(Modifier.fillMaxWidth()) }
    state.pending?.let { pending -> item {
        Text(stringResource(R.string.assignment_not_confirmed_yet_check_it, pending.selection.name))
        TextButton(onClick = viewModel::retry, enabled = !state.busy && !pending.rejected) { Text(stringResource(R.string.check_again)) }
        if (pending.rejected) TextButton(onClick = viewModel::dismissRejected, enabled = !state.busy) { Text(stringResource(R.string.close_rejection_reload)) }
    } }
}

@OptIn(ExperimentalLayoutApi::class)
private fun LazyListScope.devices(state: RfidAssignUiState, viewModel: RfidAssignViewModel) {
    item {
        Text(stringResource(R.string.n_1_scan_barcode_device_or_choose))
        Spacer(Modifier.height(8.dp))
        Button(onClick = viewModel::barcode, enabled = !state.busy && state.pending == null, modifier = Modifier.mainButton()) { Text(stringResource(R.string.scan_barcode)) }
        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            FilterChip(!state.untaggedOnly, { viewModel.showUntagged(false) }, { Text(stringResource(R.string.rfid_all_devices)) }, enabled = !state.busy)
            FilterChip(state.untaggedOnly, { viewModel.showUntagged(true) }, { Text(stringResource(R.string.rfid_untagged_only)) }, enabled = !state.busy)
        }
        OutlinedTextField(state.query, viewModel::query, singleLine = true, label = { Text(stringResource(R.string.search_device)) }, modifier = Modifier.fillMaxWidth())
        TextButton(onClick = { viewModel.load() }, enabled = !state.busy) { Text(stringResource(R.string.search)) }
    }
    items(state.equipmentList, key = { it.id }) { eq ->
        OutlinedButton(onClick = { viewModel.select(eq) }, enabled = !state.busy && state.pending == null, modifier = Modifier.mainButton()) { Text("${eq.name} · ${eq.barcode}") }
    }
    if (state.equipmentList.isEmpty() && !state.busy && state.error == null && state.nextUntagged == null) item {
        Text(stringResource(if (state.untaggedOnly) R.string.rfid_untagged_none else R.string.rfid_no_device_found))
    }
    item {
        if (!state.untaggedOnly) Pager(state.page, state.equipmentList.size == 50, !state.busy, viewModel::load)
        else if (state.nextUntagged != null) OutlinedButton(onClick = viewModel::moreUntagged, enabled = !state.busy, modifier = Modifier.mainButton()) { Text(stringResource(R.string.rfid_untagged_more)) }
    }
}

private fun LazyListScope.tags(state: RfidAssignUiState, selected: RfidSelection, viewModel: RfidAssignViewModel, confirm: (Boolean) -> Unit) {
    item {
        Text(selected.name, style = MaterialTheme.typography.titleLarge)
        Text(selected.snapshot.rfid_tag?.let { stringResource(R.string.current_tag, it) } ?: stringResource(R.string.no_tag_assigned_yet))
        TextButton(onClick = viewModel::clearSelection, enabled = !state.busy) { Text(stringResource(R.string.choose_another_device)) }
        Button(onClick = { if (state.scanning) viewModel.stop() else viewModel.start() }, enabled = !state.busy && state.pending == null, modifier = Modifier.mainButton()) {
            Text(if (state.scanning) stringResource(R.string.stop_reading) else stringResource(R.string.read_tags))
        }
    }
    items(state.tags, key = { it.epc }) { tag ->
        OutlinedButton(onClick = { viewModel.selectTag(tag.epc) }, enabled = !state.busy && state.pending == null, modifier = Modifier.mainButton()) {
            Text("${if (state.selectedEpc == tag.epc) "✓ " else ""}${tag.epc}${if (tag.rssi != 0) stringResource(R.string.signal, tag.rssi) else ""}")
        }
    }
    item {
        OutlinedTextField(state.reason, viewModel::reason, label = { Text(stringResource(R.string.reason)) }, modifier = Modifier.fillMaxWidth())
        Spacer(Modifier.height(8.dp))
        Button(onClick = { confirm(false) }, enabled = !state.busy && state.pending == null && state.selectedEpc != null && state.reason.isNotBlank(), modifier = Modifier.mainButton()) { Text(stringResource(R.string.scan_assign_rfid)) }
        if (selected.snapshot.rfid_tag != null) TextButton(onClick = { confirm(true) }, enabled = !state.busy && state.pending == null && state.reason.isNotBlank()) { Text(stringResource(R.string.remove_current_tag)) }
    }
}
