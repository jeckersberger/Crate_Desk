package com.rentflow.scanner.ui.inventory

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.rentflow.scanner.R
import com.rentflow.scanner.data.api.*
import com.rentflow.scanner.data.hardware.HardwareScanner
import com.rentflow.scanner.data.hardware.ScanFeedback
import com.rentflow.scanner.data.repository.*
import com.rentflow.scanner.data.preferences.TokenManager
import com.rentflow.scanner.i18n.text
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.flow.*
import kotlinx.coroutines.launch
import javax.inject.Inject

data class InventoryUiState(val counts: List<CountHeader> = emptyList(), val workspace: CountWorkspace? = null,
    val selectedKey: String? = null, val available: String = "", val blocked: String = "",
    val identifier: String? = null, val isLoading: Boolean = false, val error: String? = null,
    val canManage: Boolean = false, val canMeasure: Boolean = false,
    val discovered: String? = null, val pendingStart: Boolean = false, val rejectedStart: Boolean = false, val resolvingStart: Boolean = false, val startSelection: CountStartSelection? = null, val capturing: Boolean = false,
    val countsLoaded: Boolean = false)

@HiltViewModel
class InventoryViewModel @Inject constructor(private val repository: StockCountRepository,
    private val hardwareScanner: HardwareScanner, private val scanFeedback: ScanFeedback,
    private val tokens: TokenManager) : ViewModel() {
    private val _uiState = MutableStateFlow(InventoryUiState())
    val uiState: StateFlow<InventoryUiState> = _uiState
    private var searchGeneration = 0L
    private val inFlight = mutableSetOf<String>()
    private val resolved = mutableMapOf<String, String>()
    init {
        viewModelScope.launch { repository.ownerChanges.collect {
            searchGeneration++; stopCapture(); resolved.clear(); inFlight.clear()
            _uiState.value = InventoryUiState()
            permissions()
            runCatching { repository.restore() }.onSuccess { w -> _uiState.update { it.copy(workspace = w) }; w?.captureState?.selectedKey?.let(::select) }
                .onFailure { e -> _uiState.update { it.copy(error = inventoryError(e)) } }
        } }

        hardwareScanner.initBarcodeScan(); hardwareScanner.prepareRfid()
        viewModelScope.launch { hardwareScanner.barcodeScanEvents.collect { scan(it.barcode) } }
        viewModelScope.launch { hardwareScanner.rfidReadEvents.collect { scan(it.epc, true) } }
        viewModelScope.launch {
            permissions()
            runCatching { repository.pendingStart() }.onSuccess { pending -> _uiState.update { it.copy(pendingStart = pending != null, rejectedStart = pending?.rejected == true, resolvingStart = pending?.needsResolution == true) } }
            runCatching { repository.restore() }.onSuccess { w -> _uiState.update { it.copy(workspace = w) }; w?.captureState?.selectedKey?.let(::select) }
                .onFailure { e -> _uiState.update { it.copy(error = inventoryError(e)) } }
            refreshList()
        }
    }
    private fun permissions() {
        val role = runCatching {
            val payload = tokens.getAccessToken()!!.split('.')[1]
            com.google.gson.JsonParser.parseString(String(java.util.Base64.getUrlDecoder().decode(payload))).asJsonObject["role"].asString
        }.getOrNull()
        _uiState.update { it.copy(canManage = role in listOf("admin", "manager"), canMeasure = role in listOf("admin", "manager", "user")) }
    }
    fun beginStart() = work {
        val generation = ++searchGeneration
        val scope = repository.selectionOwner(); val locations = repository.catalog()
        check(repository.selectionOwner() == scope) { text(R.string.server_or_account_changed_choose_scope) }
        if (generation == searchGeneration) _uiState.update { it.copy(startSelection = CountStartSelection(scope, locations)) }
    }
    fun closeStart() { searchGeneration++; _uiState.update { it.copy(startSelection = null) } }
    fun subset(value: Boolean) { _uiState.update { it.copy(startSelection = it.startSelection?.copy(subset = value)) }; if (value) searchArticles("", 1) }
    fun startNotes(value: String) { _uiState.update { it.copy(startSelection = it.startSelection?.copy(notes = value)) } }
    fun startLocation(id: String?, checked: Boolean) { _uiState.update { state -> state.copy(startSelection = state.startSelection?.let {
        it.copy(locations = if (checked) it.locations + id else it.locations - id)
    }) } }
    fun toggleArticle(article: EquipmentDto) { runCatching { _uiState.update { it.copy(startSelection = it.startSelection?.toggle(article)) } }.onFailure { e ->
        _uiState.update { it.copy(startSelection = it.startSelection?.copy(error = e.message)) }
    } }
    fun searchArticles(query: String, page: Int = 1) {
        val selection = _uiState.value.startSelection ?: return; val generation = ++searchGeneration
        _uiState.update { it.copy(startSelection = it.startSelection?.copy(query = query, loading = true, error = null, result = null)) }
        viewModelScope.launch {
            try {
                val result = repository.searchArticles(query, page, selection.owner)
                if (generation == searchGeneration && _uiState.value.startSelection?.owner == selection.owner)
                    _uiState.update { it.copy(startSelection = it.startSelection?.copy(result = result, loading = false)) }
            } catch (e: Exception) { if (generation == searchGeneration) _uiState.update { it.copy(startSelection = it.startSelection?.copy(loading = false, error = inventoryError(e))) } }
        }
    }
    fun submitStart() = work {
        permissions(); check(_uiState.value.canManage)
        val selection = _uiState.value.startSelection ?: error(text(R.string.choose_scope_again))
        require(selection.limitError == null) { selection.limitError!! }
        try {
            val w = repository.start(selection.locations.toList(), selection.notes, if (selection.subset) selection.selected.keys.toList() else null, selection.owner)
            closeStart(); _uiState.update { it.copy(workspace = w, selectedKey = null, pendingStart = false) }
        } finally { repository.pendingStart()?.let { pending -> closeStart(); _uiState.update { it.copy(pendingStart = true, rejectedStart = pending.rejected, resolvingStart = pending.needsResolution) } } }
    }
    fun start(locations: List<String?>, notes: String) = work {
        permissions(); check(_uiState.value.canManage)
        try { val w = repository.start(locations, notes); _uiState.update { it.copy(workspace = w, selectedKey = null, pendingStart = false) } }
        finally { repository.pendingStart()?.let { pending -> _uiState.update { state -> state.copy(pendingStart = true, rejectedStart = pending.rejected, resolvingStart = pending.needsResolution) } } }
    }
    private suspend fun refreshPendingStart() {
        val pending = repository.pendingStart()
        _uiState.update { it.copy(pendingStart = pending != null, rejectedStart = pending?.rejected == true, resolvingStart = pending?.needsResolution == true) }
    }
    fun retryStart() = work { try { val w = repository.retryStart(); _uiState.update { it.copy(workspace = w, selectedKey = null) } } finally { refreshPendingStart() } }
    fun discardStart() = work { try { val w = repository.resolveStart(); _uiState.update { it.copy(workspace = w ?: it.workspace) } } finally { refreshPendingStart() } }
    fun manage(action: String, reason: String) = work {
        stopCapture(); resolved.clear()
        permissions(); check(_uiState.value.canManage)
        val state = _uiState.value
        val eq = when (action) {
            "include_equipment" -> state.discovered
            "recount_equipment" -> state.workspace?.detail?.lines?.find { it.key == state.selectedKey }?.equipment_id
            else -> null
        }
        val w = repository.management(action, eq, reason); _uiState.update { it.copy(workspace = w) }
        try { val current = repository.sync(); _uiState.update { it.copy(workspace = current, selectedKey = null, discovered = null) } }
        finally { repository.restore()?.let { current -> _uiState.update { it.copy(workspace = current) } } }
    }
    fun discardRejected() = work { stopCapture(); val w = repository.resolvePending(); _uiState.update { it.copy(workspace = w) }; if (w.pending.firstOrNull()?.receipt != null) syncAccepted() }
    private suspend fun syncAccepted() { try { val w = repository.sync(); _uiState.update { it.copy(workspace = w) } } finally { repository.restore()?.let { w -> _uiState.update { it.copy(workspace = w) } } }
    }
    fun refreshList() { viewModelScope.launch {
        runCatching { repository.list() }.onSuccess { counts -> _uiState.update { it.copy(counts = counts, countsLoaded = true) } }
            .onFailure { e -> _uiState.update { it.copy(error = inventoryError(e)) } }
    } }
    fun open(id: String) = work {
        stopCapture(); val w = repository.open(id); resolved.clear()
        _uiState.update { it.copy(workspace = w, selectedKey = null, available = "", blocked = "", identifier = null) }
    }
    fun select(key: String) {
        val w = _uiState.value.workspace ?: return
        val line = w.projectedLines().singleOrNull { it.key == key } ?: return
        val draft = w.captureState.drafts[key]
        _uiState.update { it.copy(selectedKey = key, available = draft?.available ?: line.measured_available?.toString() ?: "",
            blocked = draft?.blocked ?: line.measured_blocked?.toString() ?: "", identifier = null) }
    }
    fun available(value: String) { _uiState.update { it.copy(available = value) }; persistDraft() }
    fun blocked(value: String) { _uiState.update { it.copy(blocked = value) }; persistDraft() }
    private fun persistDraft() {
        val state = _uiState.value; val count = state.workspace?.detail?.check?.id ?: return; val key = state.selectedKey ?: return
        viewModelScope.launch { runCatching { repository.updateCapture(count) { it.withDraft(key, state.available, state.blocked) } }
            .onSuccess { w -> if (_uiState.value.workspace?.detail?.check?.id == count) _uiState.update { it.copy(workspace = w) } }
            .onFailure { e -> _uiState.update { it.copy(error = inventoryError(e)) } } }
    }
    fun captureLocation(id: String?) = captureChange { it.copy(locationChosen = true, locationId = id) }
    fun captureClass(value: String) = captureChange { it.copy(stockClass = value) }
    private fun captureChange(update: (CountCapture) -> CountCapture) = work {
        stopCapture(); val id = _uiState.value.workspace?.detail?.check?.id ?: return@work
        val w = repository.updateCapture(id) { it.copy(capture = update(it.captureState)) }; _uiState.update { it.copy(workspace = w) }
    }
    fun startCapture() = work {
        val w = repository.restore() ?: error(text(R.string.open_count))
        require(w.captureState.locationChosen && w.captureState.stockClass != null) { text(R.string.choose_location_stock_type) }
        require(_uiState.value.canMeasure) { text(R.string.read_only_2) }
        _uiState.update { it.copy(capturing = true) }
        hardwareScanner.startRfidBulkRead()
    }
    fun stopCapture() { _uiState.update { it.copy(capturing = false) }; hardwareScanner.stopRfid() }
    fun excludeObservation(key: String, reason: String) = work {
        stopCapture()
        require(reason.isNotBlank()) { text(R.string.reason_required_2) }
        val id = _uiState.value.workspace?.detail?.check?.id ?: return@work
        val w = repository.updateCapture(id) { current -> current.copy(capture = current.captureState.copy(observations = conflicts(current.captureState.observations.map {
            if (it.key == key) it.copy(status = "excluded", exclusionReason = reason.trim()) else it
        }))) }; _uiState.update { it.copy(workspace = w) }
    }
    fun inspectObservation(key: String) = work {
        val w = repository.restore() ?: error(text(R.string.open_count)); val row = w.captureState.observations.single { it.key == key }
        val eq = repository.resolve(row.epc, true)
        val updated = repository.updateCapture(w.detail.check.id) { current ->
            val frozen = current.detail.equipment.find { it.equipment_id == eq }?.rfid
            val known = frozen?.rfid_tag == row.epc
            current.copy(capture = current.captureState.copy(observations = conflicts(current.captureState.observations.map {
                if (it.key == key) it.copy(equipmentId = eq, status = if (known) "identified" else "unresolved", baseStatus = if (known) "identified" else "unresolved",
                    message = if (known) text(R.string.assignment_confirmed_count_pieces_by_hand) else text(R.string.found_online_add_item_or_recount)) else it
            })))
        }
        _uiState.update { it.copy(workspace = updated, discovered = eq.takeIf { updated.detail.equipment.none { e -> e.equipment_id == eq } }) }
    }
    fun chooseObservation(key: String) {
        val w = _uiState.value.workspace ?: return; val row = w.captureState.observations.find { it.key == key } ?: return
        if (row.status != "identified") return
        w.detail.lines.singleOrNull { it.equipment_id == row.equipmentId && it.location_id == row.locationId }?.let { select(it.key) }
    }
    fun save() = work {
        permissions(); check(_uiState.value.canMeasure)
        val state = _uiState.value
        val (available, blocked) = CountMeasurementDraft(state.available, state.blocked).measured()
        val w = repository.measure(state.selectedKey ?: error(text(R.string.choose_line)), available, blocked,
            state.identifier?.let { text(R.string.code, it) } ?: "")
        _uiState.update { it.copy(workspace = w) }
    }
    fun sync() = work {
        try { val w = repository.sync(); _uiState.update { it.copy(workspace = w) } }
        finally { repository.restore()?.let { w -> _uiState.update { it.copy(workspace = w) } } }
    }
    fun scan(raw: String, rfid: Boolean = false) {
        val state = _uiState.value; val w = state.workspace ?: return
        if (w.detail.check.status != "in_progress") return
        if (rfid && !state.capturing) return
        val id = raw.trim().let { if (rfid) it.uppercase() else it }
        if (id.isEmpty()) return
        val key = "${w.detail.check.id}:$rfid:$id"
        if (!inFlight.add(key)) return
        viewModelScope.launch {
            try {
                repository.restore() // Validate current account/server even for cached identifiers.
                if (rfid) {
                    val updated = repository.updateCapture(w.detail.check.id) { current ->
                        require(current.captureState.locationId == w.captureState.locationId && current.captureState.stockClass == w.captureState.stockClass && _uiState.value.capturing) { text(R.string.rfid_reading_has_ended_or_changed) }
                        current.observe(id)
                    }
                    if (_uiState.value.workspace?.owner == w.owner && _uiState.value.workspace?.detail?.check?.id == w.detail.check.id) _uiState.update { it.copy(workspace = updated) }
                    return@launch
                }
                val equipmentId = resolved[key] ?: repository.resolve(id, rfid).also { resolved[key] = it }
                if (_uiState.value.workspace?.owner != w.owner || _uiState.value.workspace?.detail?.check?.id != w.detail.check.id) return@launch
                val lines = _uiState.value.workspace!!.detail.lines.filter { it.equipment_id == equipmentId }
                if (lines.isEmpty()) {
                    _uiState.update { it.copy(discovered = equipmentId, error = text(R.string.item_not_part_count_add_it)) }
                    return@launch
                }
                val match = lines.find { it.key == _uiState.value.selectedKey } ?: lines.singleOrNull()
                if (_uiState.value.selectedKey == null && match != null) select(match.key)
                _uiState.update { it.copy(identifier = id, error = if (lines.size > 1) text(R.string.choose_location_item) else null) }
                scanFeedback.onScanSuccess()
            } catch (e: Exception) {
                scanFeedback.onScanError()
                _uiState.update { it.copy(error = if (e is IdentifierNotFound) text(R.string.code_not_assigned_check_assignment) else if (e is java.io.IOException) inventoryError(e) else text(R.string.code_could_not_checked, e.message)) }
            } finally { inFlight.remove(key) }
        }
    }
    private fun inventoryError(error: Throwable): String? =
        if (error is java.io.IOException) text(R.string.server_not_reachable_counts_stay_saved) else error.message

    private fun work(action: suspend () -> Unit) { if (_uiState.value.isLoading) return
        viewModelScope.launch {
            _uiState.update { it.copy(isLoading = true, error = null) }
            try { action() } catch (e: Exception) { _uiState.update { it.copy(error = inventoryError(e)) } }
            finally { _uiState.update { it.copy(isLoading = false) } }
        }
    }
    fun stopHardware() { stopCapture(); hardwareScanner.stopBarcodeScan(); hardwareScanner.stopRfid(); hardwareScanner.closeBarcodeScan(); hardwareScanner.closeRfid() }
    override fun onCleared() { stopHardware(); super.onCleared() }
}
