package com.rentflow.scanner.ui.rfidassign

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.rentflow.scanner.R
import com.rentflow.scanner.data.hardware.HardwareScanner
import com.rentflow.scanner.data.api.IdentifierNotFound
import com.rentflow.scanner.data.api.canonicalEpc
import com.rentflow.scanner.data.repository.*
import com.rentflow.scanner.domain.model.Equipment
import com.rentflow.scanner.i18n.text
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.*
import kotlinx.coroutines.flow.*
import javax.inject.Inject

data class TagCandidate(val epc: String, val count: Int, val rssi: Int)
data class RfidConfirmation(val selection: RfidSelection, val epc: String?, val reason: String)
data class RfidAssignUiState(
    val equipmentList: List<Equipment> = emptyList(), val selection: RfidSelection? = null,
    val tags: List<TagCandidate> = emptyList(), val selectedEpc: String? = null,
    val scanning: Boolean = false, val busy: Boolean = false, val error: String? = null,
    val message: String? = null, val query: String = "", val page: Int = 1,
    val reason: String = "", val pending: PendingRfid? = null,
    val untaggedOnly: Boolean = false, val nextUntagged: Int? = null,
)

@HiltViewModel
class RfidAssignViewModel @Inject constructor(
    private val repository: RfidRepository, private val hardware: HardwareScanner,
    private val trigger: com.rentflow.scanner.data.hardware.ScannerTriggerOverride,
) : ViewModel() {
    private val state = MutableStateFlow(RfidAssignUiState())
    val uiState: StateFlow<RfidAssignUiState> = state.asStateFlow()
    private var readJob: Job? = null
    private var barcodeJob: Job? = null
    private var lease: AutoCloseable? = null
    private var preset: String? = null
    init { refreshPending(); load() }
    private fun refreshPending() {
        try { state.update { it.copy(pending = repository.pending()) } }
        catch (_: Exception) { state.update { it.copy(error = text(R.string.saved_assignment_cannot_read_do_not)) } }
    }
    private fun launchAction(action: suspend () -> Unit) {
        if (state.value.busy) return
        state.update { it.copy(busy = true, error = null, message = null) }
        viewModelScope.launch {
            try { action() }
            catch (e: CancellationException) { throw e }
            catch (e: Exception) { state.update { it.copy(error = e.message ?: text(R.string.request_failed)) } }
            finally { refreshPending(); state.update { it.copy(busy = false) } }
        }
    }
    /** [epc] is a tag that was just read elsewhere and is offered for the chosen article. */
    fun enter(epc: String? = null) {
        if (lease != null) return
        preset = epc?.let { runCatching { canonicalEpc(it) }.getOrNull() }
        // First pull reads the article's barcode, the next one its tag.
        lease = trigger.acquire { pressed ->
            if (!pressed) { stop(); hardware.stopBarcodeScan() }
            else if (state.value.selection == null) hardware.startBarcodeScan() else start()
        }
        hardware.initBarcodeScan(); hardware.prepareRfid()
        barcodeJob = viewModelScope.launch { hardware.barcodeScanEvents.collect { selectBarcode(it.barcode) } }
    }
    fun leave() {
        stop(); lease?.close(); lease = null; barcodeJob?.cancel(); barcodeJob = null
        hardware.stopBarcodeScan(); hardware.closeBarcodeScan(); hardware.closeRfid()
    }
    fun barcode() { if (!state.value.busy) hardware.startBarcodeScan() }
    private fun selectBarcode(barcode: String) = launchAction {
        if (state.value.pending != null) return@launchAction
        val equipment = try { repository.resolve(barcode.trim(), "barcode") }
            catch (e: IdentifierNotFound) { error(text(R.string.no_device_with_barcode_found, barcode)) }
        choose(equipment)
    }
    private suspend fun choose(equipment: Equipment) {
        val selection = repository.select(equipment)
        state.update { it.copy(selection = selection, selectedEpc = preset, tags = listOfNotNull(preset?.let { epc -> TagCandidate(epc, 1, 0) }),
            reason = if (selection.snapshot.rfid_tag == null) text(R.string.first_assignment) else "") }
    }
    fun clearSelection() { stop(); state.update { it.copy(selection = null, selectedEpc = null, tags = emptyList()) } }
    fun query(value: String) { state.update { it.copy(query = value) } }
    fun reason(value: String) { state.update { it.copy(reason = value) } }
    fun load(page: Int = 1) = launchAction {
        if (state.value.untaggedOnly) loadUntagged(1)
        else {
            val items = repository.list(state.value.query, page)
            state.update { it.copy(equipmentList = items, page = page) }
        }
    }
    fun showUntagged(only: Boolean) {
        if (state.value.busy || state.value.untaggedOnly == only) return
        state.update { it.copy(untaggedOnly = only, equipmentList = emptyList(), nextUntagged = null, page = 1) }
        load()
    }
    fun moreUntagged() { state.value.nextUntagged?.let { next -> launchAction { loadUntagged(next) } } }
    private suspend fun loadUntagged(from: Int) {
        val found = repository.untagged(state.value.query, from)
        state.update { it.copy(equipmentList = (if (from == 1) found.items else it.equipmentList + found.items).distinctBy { eq -> eq.id }, nextUntagged = found.next) }
    }
    fun select(equipment: Equipment) {
        stop()
        launchAction {
            choose(equipment)
        }
    }
    fun selectTag(epc: String) {
        if (state.value.tags.any { it.epc == epc }) state.update { it.copy(selectedEpc = epc) }
    }
    fun start() {
        if (state.value.busy || state.value.pending != null || state.value.selection == null) return
        stop()
        state.update { it.copy(scanning = true) }
        readJob = viewModelScope.launch(start = CoroutineStart.UNDISPATCHED) {
            hardware.rfidReadEvents.collect { event ->
                val epc = runCatching { canonicalEpc(event.epc) }.getOrNull() ?: return@collect
                state.update { current ->
                    val old = current.tags.firstOrNull { it.epc == epc }
                    val tag = TagCandidate(epc, (old?.count ?: 0) + 1, event.rssi)
                    current.copy(tags = current.tags.filterNot { it.epc == epc } + tag)
                }
            }
        }
        hardware.startRfidBulkRead()
    }
    fun stop() {
        readJob?.cancel(); readJob = null
        hardware.stopRfid()
        // The tag in the hand answers strongest, so it goes to the top once reading has ended.
        state.update { it.copy(scanning = false, tags = it.tags.sortedByDescending { tag -> tag.rssi }) }
    }
    fun confirmation(unbind: Boolean = false): RfidConfirmation? {
        if (state.value.busy || state.value.pending != null) return null
        val selected = state.value.selection ?: return null
        val epc = if (unbind) null else state.value.selectedEpc ?: return null
        stop()
        return RfidConfirmation(selected, epc, state.value.reason)
    }
    fun confirm(confirmation: RfidConfirmation) {
        val (selected, epc, reason) = confirmation
        stop()
        launchAction {
            val result = repository.confirm(selected, epc, reason)
            preset = null
            val tagged = selected.snapshot.equipment_id.takeIf { epc != null && result.stillAssigned }
            state.update { it.copy(selection = null, selectedEpc = null, tags = emptyList(),
                // The list stays where it is, so the next device can follow at once.
                equipmentList = if (it.untaggedOnly) it.equipmentList.filterNot { eq -> eq.id == tagged } else it.equipmentList,
                message = if (result.stillAssigned) (if (epc == null) text(R.string.tag_removed_from, selected.name) else text(R.string.tag_now_belongs, epc, selected.name)) + text(R.string.scan_or_choose_next_device) else text(R.string.confirmed_but_assignment_changed_again_in)) }
        }
    }
    fun retry() { stop(); launchAction {
        val result = repository.retry()
        state.update { it.copy(selection = null, message = if (result.stillAssigned) text(R.string.confirmed_checked) else text(R.string.confirmed_but_current_assignment_different_by)) }
    } }
    fun dismissRejected() = launchAction {
        repository.dismissRejected()
        state.update { it.copy(selection = null, selectedEpc = null, message = text(R.string.rejected_assignment_closed_choose_device_again)) }
    }
    override fun onCleared() { leave(); super.onCleared() }
}
