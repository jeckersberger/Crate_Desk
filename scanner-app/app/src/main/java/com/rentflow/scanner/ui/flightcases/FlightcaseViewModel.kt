package com.rentflow.scanner.ui.flightcases

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.rentflow.scanner.R
import com.rentflow.scanner.data.api.*
import com.rentflow.scanner.data.hardware.*
import com.rentflow.scanner.data.preferences.TokenManager
import com.rentflow.scanner.data.repository.*
import com.rentflow.scanner.i18n.text
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.flow.*
import kotlinx.coroutines.launch
import javax.inject.Inject

data class FlightcaseUiState(val draft: FlightcaseDraft? = null, val list: FlightcasePage<FlightcaseHeader>? = null,
    val query: String = "", val busy: Boolean = false, val capturing: Boolean = false, val error: String? = null,
    val selected: String? = null, val canCheck: Boolean = false, val history: FlightcasePage<FlightcaseReport>? = null,
    val report: FlightcaseReport? = null, val archives: List<FlightcaseDraft> = emptyList(), val archived: FlightcaseDraft? = null)

@HiltViewModel
class FlightcaseViewModel @Inject constructor(private val repository: FlightcaseRepository, private val hardware: HardwareScanner,
    private val trigger: ScannerTriggerOverride, private val tokens: TokenManager) : ViewModel() {
    private val mutable = MutableStateFlow(FlightcaseUiState()); val state: StateFlow<FlightcaseUiState> = mutable
    private var generation = 0L
    private var lease: AutoCloseable? = null
    private var visible = false
    private var caseBarcodeRead = false
    private val inFlight = mutableSetOf<String>()
    private val dismissed = mutableSetOf<String>()
    init {
        viewModelScope.launch { hardware.rfidReadEvents.collect { if (state.value.capturing) scan(it.epc, true) } }
        viewModelScope.launch { hardware.barcodeScanEvents.collect { if (visible) { if (caseBarcodeRead) { caseBarcodeRead = false; caseBarcode(it.barcode) } else scan(it.barcode, false) } } }
        viewModelScope.launch { repository.ownerChanges.collect {
            generation++; stopCapture(); inFlight.clear(); mutable.value = FlightcaseUiState()
            permissions(); restore(); refresh()
        } }
    }
    private fun permissions() {
        val role = runCatching { com.google.gson.JsonParser.parseString(String(java.util.Base64.getUrlDecoder().decode(tokens.getAccessToken()!!.split('.')[1]))).asJsonObject["role"].asString }.getOrNull()
        mutable.update { it.copy(canCheck = role in listOf("admin", "manager", "user")) }
    }
    fun enter() {
        visible = true
        if (lease == null) lease = trigger.acquire(byMode = true) { pressed ->
            // Ohne offene Prüfung kann nur der Barcode des nächsten Flightcase gemeint sein.
            if (!pressed) { stopCapture(); hardware.stopBarcodeScan() } else if (state.value.draft?.takeIf { it.receipt == null } == null) barcode(true) else startCapture()
        }
        hardware.initBarcodeScan(); hardware.prepareRfid()
    }
    fun leave() {
        visible = false; caseBarcodeRead = false; stopCapture(); lease?.close(); lease = null
        hardware.stopBarcodeScan(); hardware.closeBarcodeScan(); hardware.closeRfid()
    }
    fun startCapture() {
        if (!visible || state.value.capturing || state.value.busy || !state.value.canCheck || state.value.draft?.command != null || state.value.draft == null) return
        mutable.update { it.copy(capturing = true) }; hardware.stopBarcodeScan(); hardware.startRfidBulkRead()
    }
    fun stopCapture() { mutable.update { it.copy(capturing = false) }; hardware.stopRfid() }
    fun barcode(caseSelection: Boolean = false) { if (visible && !state.value.busy) { caseBarcodeRead = caseSelection; stopCapture(); hardware.startBarcodeScan() } }
    private suspend fun restore() {
        runCatching { repository.restore() }.onSuccess { draft -> mutable.update { it.copy(draft = draft) } }
            .onFailure { e -> mutable.update { it.copy(draft = null, error = error(e)) } }
    }
    fun refresh(query: String = state.value.query, page: Int = 1) {
        val expected = ++generation; mutable.update { it.copy(query = query, busy = true) }
        viewModelScope.launch {
            try { val result = repository.list(query, page); if (expected == generation) mutable.update { it.copy(list = result, error = null) } }
            catch (e: Exception) { if (expected == generation) mutable.update { it.copy(error = error(e)) } }
            finally { if (expected == generation) mutable.update { it.copy(busy = false) } }
        }
    }
    fun open(id: String) = work { stopCapture(); val draft = repository.open(id = id); mutable.update { it.copy(draft = draft, selected = null, report = null, history = null) } }
    fun caseBarcode(value: String) = work { stopCapture(); val draft = repository.open(barcode = value); mutable.update { it.copy(draft = draft, selected = null, report = null, history = null) } }
    fun quantity(id: String, value: String) {
        val draft = state.value.draft ?: return
        viewModelScope.launch {
            try { val updated = repository.quantity(draft.id, id, value); publish(updated) }
            catch (e: Exception) { mutable.update { it.copy(error = error(e)) } }
        }
    }
    fun notes(value: String) {
        val draft = state.value.draft ?: return
        viewModelScope.launch { try { publish(repository.notes(draft.id, value)) } catch (e: Exception) { mutable.update { it.copy(error = error(e)) } } }
    }
    private fun publish(draft: FlightcaseDraft) {
        if (state.value.draft?.id == draft.id && state.value.draft?.owner == draft.owner) mutable.update { it.copy(draft = draft) }
    }
    fun scan(value: String, rfid: Boolean = false) {
        val draft = state.value.draft
        // Nach einem fertigen Bericht kann nur das nächste Flightcase gemeint sein.
        if (draft == null || draft.receipt != null || draft.resolution?.outcome == "cancelled") { if (!rfid && visible) caseBarcode(value); return }
        if (draft.command != null || !state.value.canCheck || !visible) return
        if (!rfid && value.trim() == draft.snapshot.`case`.barcode) return // Das geöffnete Flightcase selbst ist kein Inhalt.
        // Entfernte Nachbar-Tags funken weiter; ein bewusst gescannter Barcode zählt dagegen wieder.
        if (rfid && "${draft.id}:${value.trim().uppercase()}" in dismissed) return
        val key = "${draft.id}:$rfid:${value.trim()}"; if (!inFlight.add(key)) return
        viewModelScope.launch {
            try {
                var updated = repository.observe(draft.id, value, rfid); publish(updated)
                // Was nicht auf der Packliste steht, gleich nachschlagen; ohne Netz bleibt es zum späteren Nachschlagen stehen.
                updated.seen.find { it.status == "pending" && it.observation.value.equals(value.trim(), ignoreCase = true) }?.let { open ->
                    try { updated = repository.resolveObservation(draft.id, open.observation.key); publish(updated) } catch (_: java.io.IOException) { }
                }
                // Der gescannte Artikel rückt nach oben, damit seine Menge gleich eingetragen werden kann.
                val found = updated.seen.find { it.observation.value.equals(value.trim(), ignoreCase = true) }?.observation?.equipment_id
                if (found != null && state.value.draft?.id == updated.id) mutable.update { it.copy(selected = found, error = null) }
            }
            catch (e: Exception) { mutable.update { it.copy(error = error(e)) } }
            finally { inFlight.remove(key) }
        }
    }
    fun dismissArticle(equipment: String) = dismiss { it.observation.equipment_id == equipment }
    fun dismissScan(key: String) = dismiss { it.observation.key == key }
    private fun dismiss(match: (FlightcaseSeen) -> Boolean) = work {
        val draft = state.value.draft ?: error(text(R.string.open_flightcase)); val rows = draft.seen.filter(match)
        publish(repository.dismiss(draft.id, rows.map { it.observation.key }.toSet()))
        rows.forEach { dismissed += "${draft.id}:${it.observation.value.uppercase()}" }
    }
    fun identify(key: String) = work {
        val draft = state.value.draft ?: error(text(R.string.open_flightcase))
        publish(repository.resolveObservation(draft.id, key))
    }
    fun submit() = work {
        stopCapture(); permissions(); require(state.value.canCheck)
        val draft = state.value.draft ?: error(text(R.string.open_flightcase))
        try {
            if (draft.command == null) publish(repository.freeze(draft.id))
            val result = repository.submit(draft.id); publish(result); mutable.update { it.copy(report = result.receipt) }
        } finally { restore() }
    }
    fun resolvePending() = work {
        stopCapture(); val draft = state.value.draft ?: error(text(R.string.open_check))
        try { publish(repository.resolvePending(draft.id)) } finally { restore() }
    }
    fun fresh() { state.value.draft?.snapshot?.`case`?.id?.let(::open) }
    fun archives() = work { val rows = repository.archives(); mutable.update { it.copy(archives = rows) } }
    fun resume(id: String) = work { stopCapture(); val draft = repository.resume(id); mutable.update { it.copy(draft = draft, selected = null, archived = null, report = null, history = null) } }
    fun archived(value: FlightcaseDraft?) { mutable.update { it.copy(archived = value) } }
    fun history(page: Int = 1) = work {
        val draft = state.value.draft ?: error(text(R.string.open_flightcase))
        val result = repository.history(draft.snapshot.`case`.id, page)
        if (state.value.draft?.id == draft.id) mutable.update { it.copy(history = result) }
    }
    fun report(value: FlightcaseReport?) { mutable.update { it.copy(report = value) } }
    private fun error(e: Throwable) = if (e is java.io.IOException) text(R.string.server_not_reachable_check_stays_saved_on) else e.message
    private fun work(action: suspend () -> Unit) {
        if (state.value.busy) return
        val expected = generation; mutable.update { it.copy(busy = true, error = null) }
        viewModelScope.launch {
            try { action() } catch (e: Exception) { if (expected == generation) mutable.update { it.copy(error = error(e)) } }
            finally { if (expected == generation) mutable.update { it.copy(busy = false) } }
        }
    }
    override fun onCleared() { leave(); super.onCleared() }
}
