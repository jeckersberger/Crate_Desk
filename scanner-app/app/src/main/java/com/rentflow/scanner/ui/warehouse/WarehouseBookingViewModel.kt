package com.rentflow.scanner.ui.warehouse

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.rentflow.scanner.R
import com.rentflow.scanner.data.api.*
import com.rentflow.scanner.data.hardware.*
import com.rentflow.scanner.data.preferences.TokenManager
import com.rentflow.scanner.data.repository.*
import com.rentflow.scanner.i18n.text
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.*
import kotlinx.coroutines.launch
import javax.inject.Inject

data class WarehouseUiState(val owner: RfidOwner? = null, val drafts: List<WarehouseDraft> = emptyList(), val selectedId: String? = null,
    val articles: WarehouseArticles? = null, val query: String = "", val candidates: List<EquipmentDto> = emptyList(), val cachedCandidates: Set<String> = emptySet(),
    val scanErrors: Map<String, String> = emptyMap(), val busy: Boolean = false, val capturing: Boolean = false,
    val canBook: Boolean = false, val error: String? = null, val history: WarehouseHistory? = null, val report: WarehouseReceipt? = null,
    val unsavedDrafts: Set<String> = emptySet()) {
    val selected get() = drafts.find { it.id == selectedId }
}

@HiltViewModel
class WarehouseBookingViewModel @Inject constructor(private val repository: WarehouseBookingRepository,
    private val hardware: HardwareScanner, private val trigger: ScannerTriggerOverride, private val tokens: TokenManager) : ViewModel() {
    private val mutable = MutableStateFlow(WarehouseUiState()); val state: StateFlow<WarehouseUiState> = mutable
    private var generation = 0L
    private var searchGeneration = 0L
    private var visible = false
    private var lease: AutoCloseable? = null
    private val observed = mutableSetOf<String>()
    private val inputJobs = mutableMapOf<String, Job>()
    private val inputVersions = mutableMapOf<String, Long>()
    init {
        viewModelScope.launch(start = CoroutineStart.UNDISPATCHED) { hardware.rfidReadEvents.collect { if (state.value.capturing) scan(it.epc, true) } }
        viewModelScope.launch(start = CoroutineStart.UNDISPATCHED) { hardware.barcodeScanEvents.collect { if (visible) scan(it.barcode) } }
        viewModelScope.launch { repository.ownerChanges.collect {
            generation++; searchGeneration++; stop(); observed.clear(); mutable.value = WarehouseUiState()
            val ticket = generation
            try {
                val owner = repository.owner(); val drafts = repository.drafts()
                if (ticket == generation) {
                    val role = runCatching { com.google.gson.JsonParser.parseString(String(java.util.Base64.getUrlDecoder().decode(tokens.getAccessToken()!!.split('.')[1]))).asJsonObject["role"].asString }.getOrNull()
                    mutable.value = WarehouseUiState(owner = owner, drafts = drafts, canBook = role in listOf("admin", "manager", "user"))
                    search()
                }
            } catch (e: Exception) { if (ticket == generation) mutable.update { it.copy(error = bookingError(e)) } }
        } }
    }
    fun enter() {
        visible = true
        if (lease == null) lease = trigger.acquire(byMode = true) { pressed -> if (pressed) start() else stop() }
        hardware.initBarcodeScan(); hardware.prepareRfid()
    }
    fun leave() { visible = false; stop(); lease?.close(); lease = null; hardware.stopBarcodeScan(); hardware.closeBarcodeScan(); hardware.closeRfid() }
    fun start() {
        if (!visible || state.value.busy || state.value.capturing) return
        try { check(hardware.isRfidAvailable()) { text(R.string.rfid_reader_not_available) }; mutable.update { it.copy(capturing = true) }; hardware.startRfidBulkRead() }
        catch (e: Exception) { stop(); mutable.update { it.copy(error = bookingError(e)) } }
    }
    fun stop() { mutable.update { it.copy(capturing = false) }; runCatching { hardware.stopRfid() } }
    fun barcode() { if (visible) { stop(); hardware.startBarcodeScan() } }
    fun search(query: String = state.value.query, page: Int = 1) {
        val owner = state.value.owner ?: return; val ticket = ++searchGeneration; val scope = generation
        mutable.update { it.copy(query = query) }
        viewModelScope.launch {
            try { val result = repository.search(query, page, owner); if (scope == generation && ticket == searchGeneration) mutable.update { it.copy(articles = result, error = null) } }
            catch (e: Exception) { if (scope == generation && ticket == searchGeneration) mutable.update { it.copy(error = bookingError(e)) } }
        }
    }
    fun scan(raw: String, rfid: Boolean = false) {
        if (!visible) return
        val owner = state.value.owner ?: return
        if (!rfid && raw.trim().startsWith("loc:")) {
            val location = raw.trim().removePrefix("loc:")
            if (runCatching { requireUuid(location) }.isFailure) { mutable.update { it.copy(error = text(R.string.invalid_location_code)) }; return }
            if (state.value.selected == null) { mutable.update { it.copy(error = text(R.string.open_item_first_then_scan_location)) }; return }
            location(location); return
        }
        val value = if (rfid) runCatching { canonicalEpc(raw) }.getOrElse { mutable.update { s -> s.copy(error = text(R.string.invalid_rfid_tag)) }; return } else raw.trim()
        val key = "$rfid:$value"; if (!observed.add(key)) return
        val ticket = generation
        viewModelScope.launch {
            try {
                val result = repository.identify(value, rfid, owner); val item = result.equipment
                if (ticket == generation) mutable.update { it.copy(candidates = (it.candidates.filterNot { row -> row.id == item.id } + item),
                    cachedCandidates = if (result.cached) it.cachedCandidates + item.id else it.cachedCandidates - item.id, scanErrors = it.scanErrors - key) }
                // A barcode names exactly one article; RFID may read several, there the user chooses.
                if (ticket == generation && visible && !rfid && !result.cached) { observed.remove(key); select(item) }
            } catch (e: Exception) {
                if (ticket == generation) mutable.update { it.copy(scanErrors = it.scanErrors + (key to if (e is IdentifierNotFound) text(R.string.code_not_assigned) else bookingError(e))) }
            }
        }
    }
    /** Back to the article choice; the draft stays saved. */
    fun close() { if (state.value.busy) return; stop(); observed.clear(); mutable.update { it.copy(selectedId = null, history = null, error = null, candidates = emptyList(), scanErrors = emptyMap()) } }
    fun retryIdentifiers() { observed.clear(); mutable.update { it.copy(scanErrors = emptyMap()) } }
    fun select(item: EquipmentDto) = work { ticket ->
        stop(); val owner = state.value.owner ?: error(text(R.string.sign_in))
        val draft = repository.select(item, owner); publish(draft, ticket); if (ticket == generation) mutable.update { it.copy(selectedId = draft.id, history = null) }
    }
    fun open(id: String) { stop(); if (state.value.drafts.any { it.id == id }) mutable.update { it.copy(selectedId = id, history = null, error = null) } }
    private fun publish(draft: WarehouseDraft, ticket: Long) {
        if (ticket == generation && draft.owner == state.value.owner) mutable.update { it.copy(drafts = it.drafts.filterNot { row -> row.id == draft.id } + draft) }
    }
    private fun edit(action: String? = null, location: String? = null, changeLocation: Boolean = false, quantity: String? = null,
        condition: String? = null, reason: String? = null, reference: String? = null) {
        val draft = state.value.selected ?: return; if (!state.value.canBook || state.value.busy || draft.command != null) return
        val ticket = generation
        val nextAction = action ?: draft.action
        val next = draft.copy(action = nextAction, location = if (changeLocation) location else draft.location,
            locationChosen = draft.locationChosen || changeLocation, quantity = quantity ?: draft.quantity,
            condition = condition ?: if (nextAction == "block_stock" && draft.condition !in listOf("damaged", "decommissioned")) "damaged"
                else if (action == "receive_stock" && draft.action != action) "good" else draft.condition,
            reason = reason ?: if (action != null && draft.reason in listOf("", RECEIVE_REASON)) (if (nextAction == "receive_stock") RECEIVE_REASON else "") else draft.reason, reference = reference ?: draft.reference, error = null)
            .let { if (action == "block_stock" && !it.locationChosen) onlyPlaceWithStock(it) else it }
        // Compose must see the whole new text before onValueChange returns.
        publish(next, ticket)
        mutable.update { it.copy(unsavedDrafts = it.unsavedDrafts + next.id) }
        val version = (inputVersions[next.id] ?: 0) + 1; inputVersions[next.id] = version
        val previous = inputJobs[next.id]
        inputJobs[next.id] = viewModelScope.launch {
            previous?.join()
            if (ticket != generation || inputVersions[next.id] != version) return@launch
            try {
                val saved = persistInputs(next)
                if (ticket == generation && inputVersions[next.id] == version) {
                    publish(saved, ticket); mutable.update { it.copy(unsavedDrafts = it.unsavedDrafts - next.id) }
                }
            } catch (e: Exception) { if (ticket == generation && inputVersions[next.id] == version) mutable.update { it.copy(error = bookingError(e)) } }
        }
    }
    private fun onlyPlaceWithStock(draft: WarehouseDraft): WarehouseDraft {
        val place = (listOf<String?>(null) + draft.selection.locations.map { it.id }).filter { draft.selection.stock.quantity(it, "available") > 0 }
        return if (place.size == 1) draft.copy(location = place.single(), locationChosen = true) else draft
    }
    private suspend fun persistInputs(draft: WarehouseDraft): WarehouseDraft = repository.edit(draft.id, draft.action,
        draft.location, draft.locationChosen, draft.quantity, draft.condition, draft.reason, draft.reference)
    private suspend fun flushInputs(ticket: Long) {
        inputJobs.values.toList().forEach { it.join() }
        check(ticket == generation) { text(R.string.account_changed_2) }
        for (draft in state.value.drafts.filter { it.id in state.value.unsavedDrafts }) {
            val saved = persistInputs(draft)
            check(ticket == generation) { text(R.string.account_changed_2) }
            publish(saved, ticket); mutable.update { it.copy(unsavedDrafts = it.unsavedDrafts - draft.id) }
        }
    }
    fun saveInputs() = work { }
    fun action(value: String) = edit(action = value)
    fun location(value: String?) = edit(location = value, changeLocation = true)
    fun quantity(value: String) = edit(quantity = value)
    fun condition(value: String) = edit(condition = value)
    fun reason(value: String) = edit(reason = value)
    fun reference(value: String) = edit(reference = value)
    fun submit() = work { ticket ->
        stop(); check(state.value.canBook); val draft = state.value.selected ?: error(text(R.string.choose_item))
        publish(repository.freeze(draft.id), ticket)
        try { publish(repository.submit(draft.id), ticket) } finally { refreshDrafts(ticket) }
    }
    fun resolve() = work { ticket ->
        stop(); check(state.value.canBook); val draft = state.value.selected ?: error(text(R.string.choose_item))
        try { publish(repository.resolve(draft.id), ticket) } finally { refreshDrafts(ticket) }
    }
    fun fresh() = work { ticket ->
        val id = state.value.selectedId ?: error(text(R.string.choose_item)); val draft = repository.fresh(id)
        publish(draft, ticket); if (ticket == generation) mutable.update { it.copy(selectedId = draft.id, history = null) }
    }
    fun refresh() = work { ticket -> stop(); publish(repository.refresh(state.value.selectedId ?: error(text(R.string.choose_item))), ticket) }
    private suspend fun refreshDrafts(ticket: Long) { val rows = repository.drafts(); if (ticket == generation) mutable.update { it.copy(drafts = rows) } }
    fun history(page: Int = 1) = work { ticket ->
        val draft = state.value.selected ?: error(text(R.string.choose_item))
        val result = repository.history(draft.equipment.id, page, draft.owner)
        if (ticket == generation && state.value.selectedId == draft.id) mutable.update { it.copy(history = result) }
    }
    fun report(value: WarehouseReceipt?) { mutable.update { it.copy(report = value) } }
    private fun work(action: suspend (Long) -> Unit) {
        if (state.value.busy) return; val ticket = generation
        mutable.update { it.copy(busy = true, error = null) }
        viewModelScope.launch {
            try { flushInputs(ticket); action(ticket) } catch (e: Exception) { if (ticket == generation) mutable.update { it.copy(error = bookingError(e)) } }
            finally { if (ticket == generation) mutable.update { it.copy(busy = false) } }
        }
    }
    override fun onCleared() { leave(); super.onCleared() }
}
