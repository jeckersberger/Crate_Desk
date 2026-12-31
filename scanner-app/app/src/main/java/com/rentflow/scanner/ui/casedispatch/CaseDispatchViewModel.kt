package com.rentflow.scanner.ui.casedispatch

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.rentflow.scanner.R
import com.rentflow.scanner.data.api.*
import com.rentflow.scanner.data.repository.*
import com.rentflow.scanner.data.hardware.*
import com.rentflow.scanner.data.preferences.TokenManager
import com.rentflow.scanner.domain.model.Project
import com.rentflow.scanner.i18n.text
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.*
import kotlinx.coroutines.flow.*
import javax.inject.Inject

data class CaseUiState(val workspace: CaseWorkspace? = null, val local: List<CaseWorkspace> = emptyList(),
    val cases: FlightcasePage<FlightcaseHeader>? = null, val dispatches: FlightcasePage<CaseDispatch>? = null,
    val projects: FlightcasePage<Project>? = null, val history: FlightcasePage<CaseDispatchReceipt>? = null,
    val query: String = "", val projectQuery: String = "", val busy: Boolean = false, val capturing: Boolean = false,
    val error: String? = null, val canCreate: Boolean = false, val canWork: Boolean = false, val unsaved: Boolean = false)

@HiltViewModel
class CaseDispatchViewModel @Inject constructor(private val repo: CaseDispatchRepository,
    private val hardware: HardwareScanner, private val trigger: ScannerTriggerOverride, private val tokens: TokenManager) : ViewModel() {
    private val mutable = MutableStateFlow(CaseUiState()); val state: StateFlow<CaseUiState> = mutable
    private var generation = 0L; private var visible = false; private var lease: AutoCloseable? = null
    private var saveJob: Job? = null; private var editVersion = 0L; private var caseBarcode = false; private var scanEpoch = 0L
    private val inFlight = mutableSetOf<String>()
    init {
        viewModelScope.launch(start = CoroutineStart.UNDISPATCHED) { hardware.rfidReadEvents.collect { if (visible && state.value.capturing) scan(it.epc, true) } }
        viewModelScope.launch(start = CoroutineStart.UNDISPATCHED) { hardware.barcodeScanEvents.collect {
            if (visible) { if (caseBarcode || state.value.workspace == null) { caseBarcode = false; openBarcode(it.barcode) } else scan(it.barcode, false) }
        } }
        viewModelScope.launch { repo.ownerChanges.collect {
            generation++; stop(); saveJob?.cancel(); editVersion++; inFlight.clear()
            val role = runCatching { com.google.gson.JsonParser.parseString(String(java.util.Base64.getUrlDecoder().decode(tokens.getAccessToken()!!.split('.')[1]))).asJsonObject["role"].asString }.getOrNull()
            mutable.value = CaseUiState(canCreate = role in listOf("admin", "manager"), canWork = role in listOf("admin", "manager", "user"))
            runCatching { repo.local() }.onSuccess { rows -> mutable.update { it.copy(local = rows) } }
            refresh()
        } }
    }
    fun enter() {
        visible = true
        if (lease == null) lease = trigger.acquire(byMode = true) { pressed ->
            // Ohne offene Ausgabe kann nur der Barcode des nächsten Flightcase gemeint sein.
            if (!pressed) { stop(); hardware.stopBarcodeScan() } else if (state.value.workspace?.dispatch?.status in listOf("returned", "cancelled") || state.value.workspace == null) barcode(true) else start()
        }
        hardware.initBarcodeScan(); hardware.prepareRfid()
    }
    fun leave() { visible = false; stop(); lease?.close(); lease = null; hardware.stopBarcodeScan(); hardware.closeBarcodeScan(); hardware.closeRfid() }
    fun start() {
        if (!visible || state.value.busy || state.value.capturing || !state.value.canWork || state.value.workspace?.dispatch?.status != "prepared" || frozen()) return
        try { mutable.update { it.copy(capturing = true) }; hardware.stopBarcodeScan(); hardware.startRfidBulkRead() }
        catch (e: Exception) { stop(); mutable.update { it.copy(error = e.message) } }
    }
    fun stop() { mutable.update { it.copy(capturing = false) }; hardware.stopRfid() }
    fun barcode(asCase: Boolean) { if (visible && !state.value.busy) { stop(); caseBarcode = asCase; hardware.startBarcodeScan() } }
    private fun frozen(): Boolean = state.value.workspace?.pending?.let { it.receipt == null && it.resolution?.outcome != "cancelled" } == true
    fun edit(update: (CaseWorkspace) -> CaseWorkspace) {
        val current = state.value.workspace ?: return
        if (state.value.busy || frozen()) return
        val value = update(current); val version = ++editVersion; val ownerGeneration = generation
        mutable.update { it.copy(workspace = value, unsaved = true) }
        val previous = saveJob
        saveJob = viewModelScope.launch {
            previous?.join()
            if (ownerGeneration != generation || version != editVersion) return@launch
            try { repo.inputs(value); if (ownerGeneration == generation && version == editVersion) mutable.update { it.copy(unsaved = false) } }
            catch (e: Exception) { if (ownerGeneration == generation) mutable.update { it.copy(error = e.message) } }
        }
    }
    private suspend fun flush() { saveJob?.join(); if (state.value.unsaved) { repo.inputs(requireNotNull(state.value.workspace)); mutable.update { it.copy(unsaved = false) } } }
    private fun publish(w: CaseWorkspace) { if (state.value.workspace?.id == w.id && state.value.workspace?.owner == w.owner) mutable.update { state ->
        val inputs = state.workspace!!
        state.copy(workspace = if (state.unsaved) w.copy(lines = inputs.lines, notes = inputs.notes, measured = inputs.measured,
            returns = inputs.returns, containerReturned = inputs.containerReturned, acknowledgedWarnings = inputs.acknowledgedWarnings) else w)
    } }
    private fun work(block: suspend () -> Unit) {
        if (state.value.busy) return
        val g = generation; mutable.update { it.copy(busy = true, error = null) }
        viewModelScope.launch(CoroutineName("case:$g")) {
            try { flush(); if (g != generation) return@launch; block() }
            catch (e: Exception) { if (g == generation) mutable.update { it.copy(error = if (e is java.io.IOException) text(R.string.server_not_reachable_flightcase_request_stays) else e.message) } }
            finally { if (g == generation) { runCatching { repo.local() }.onSuccess { rows -> mutable.update { it.copy(local = rows) } }; mutable.update { it.copy(busy = false) } } }
        }
    }
    private suspend fun show(update: (CaseUiState) -> CaseUiState) {
        if (currentCoroutineContext()[CoroutineName]?.name == "case:$generation") mutable.update(update)
    }
    fun refresh(page: Int = 1, query: String = state.value.query) = work {
        val o = repo.owner(); val result = repo.listCases(query, page)
        if (repo.owner() == o) show { it.copy(cases = result, query = query) }
    }
    fun dispatches(page: Int = 1) = work { val result = repo.listDispatches(page); show { it.copy(dispatches = result) } }
    private suspend fun begin(w: CaseWorkspace) {
        show { it.copy(workspace = w, history = null, projects = null) }
        val projects = repo.projects("", 1); show { it.copy(projects = projects, projectQuery = "") }
    }
    /** Lädt den Bestand für den nächsten Schritt; ohne Netz bleibt dafür die Schaltfläche. */
    private suspend fun stocks() {
        val w = state.value.workspace ?: return
        if (frozen() || !state.value.canWork || caseStockNeeds(w).isEmpty()) return
        try { publish(repo.loadStocks(w.id)) } catch (_: java.io.IOException) { }
    }
    fun open(id: String) = work { stop(); begin(repo.open(caseId = id)) }
    /** Aus der Namensliste: eine laufende Ausgabe geht vor, sonst beginnt eine neue. */
    fun openBarcodeOrCase(header: FlightcaseHeader) = if (header.barcode.isBlank()) open(header.id) else openBarcode(header.barcode)
    fun openBarcode(value: String) = work { stop()
        val found = repo.findByBarcode(value)
        val open = found.items.filter { it.status in listOf("draft", "prepared", "checked_out") }
        when {
            open.size == 1 -> { val w = repo.resume(open.single().id); show { it.copy(workspace = w, history = null) }; stocks() }
            open.isNotEmpty() -> show { it.copy(workspace = null, dispatches = found.copy(items = open, total = open.size.toLong())) }
            else -> { require(state.value.canCreate) { text(R.string.there_no_open_issue_flightcase_new) }; begin(repo.open(barcode = value)) }
        }
    }
    fun reload() = work { publish(repo.reload(requireNotNull(state.value.workspace).id)); stocks() }
    fun local(id: String) = work { stop(); val w = repo.read(id); show { it.copy(workspace = w, history = null) }; stocks() }
    fun resume(id: String) = work { stop(); val w = repo.resume(id); show { it.copy(workspace = w, history = null) }; stocks() }
    fun projects(query: String, page: Int = 1) = work { val result = repo.projects(query, page); show { it.copy(projects = result, projectQuery = query) } }
    fun project(p: Project) = work { publish(repo.project(requireNotNull(state.value.workspace).id, p)); stocks() }
    fun allocations() = work { publish(repo.allocationChoices(requireNotNull(state.value.workspace).id)); stocks() }
    fun stock() = work { publish(repo.loadStocks(requireNotNull(state.value.workspace).id)) }
    fun action(action: String) = work {
        stop(); val id = requireNotNull(state.value.workspace).id
        send(id, action); if (action == "create") send(id, "prepare")
        stocks()
    }
    private suspend fun send(id: String, action: String) {
        publish(repo.freeze(id, action)); try { publish(repo.submit(id)) } finally { publish(repo.read(id)) }
    }
    fun retry() = work { val id = requireNotNull(state.value.workspace).id; try { publish(repo.submit(id)) } finally { publish(repo.read(id)) }; stocks() }
    fun resolve() = work { val id = requireNotNull(state.value.workspace).id; try { publish(repo.resolve(id)) } finally { publish(repo.read(id)) }; stocks() }
    fun prepareProtocol(id: String, owner: RfidOwner, operation: String, bitmap: android.graphics.Bitmap?) {
        if (state.value.workspace?.id != id || state.value.workspace?.owner != owner) return
        val encoded = runCatching { bitmap?.let {
            val stream = java.io.ByteArrayOutputStream()
            check(it.compress(android.graphics.Bitmap.CompressFormat.PNG, 100, stream))
            require(stream.size() <= 512 * 1024) { text(R.string.signature_larger_than_512_kib) }
            java.util.Base64.getEncoder().encodeToString(stream.toByteArray())
        } }.getOrElse { error -> mutable.update { it.copy(error = error.message) }; return }
        work { publish(repo.prepareProtocol(id, operation, encoded)); try { publish(repo.protocol(id, operation)) } finally { publish(repo.read(id)) } }
    }
    fun protocol(operation: String) = work { publish(repo.protocol(requireNotNull(state.value.workspace).id, operation)) }
    fun history(page: Int = 1) = work { val result = repo.history(requireNotNull(state.value.workspace).id, page); show { it.copy(history = result) } }
    fun scan(raw: String, rfid: Boolean) {
        val w = state.value.workspace ?: return
        if (!visible || !state.value.canWork || state.value.busy || frozen() || w.dispatch?.status != "prepared") return
        if (!rfid && raw.trim() == w.snapshot.`case`.barcode) return // Das geöffnete Flightcase selbst ist kein Inhalt.
        val key = "${w.id}:$rfid:${raw.trim().uppercase()}"; if (!inFlight.add(key)) return
        val epoch = scanEpoch
        viewModelScope.launch {
            try { flush(); if (epoch != scanEpoch) return@launch
                val updated = repo.observe(w.id, raw, rfid); if (epoch != scanEpoch) return@launch
                publish(updated)
                // Was nicht zum Inhalt gehört, gleich nachschlagen; ohne Netz bleibt es zum späteren Nachschlagen stehen.
                val open = updated.observations.find { it.status == "pending" && it.observation.value.equals(raw.trim(), ignoreCase = true) } ?: return@launch
                try { val found = repo.identify(w.id, open.observation.key); if (epoch == scanEpoch) publish(found) } catch (_: java.io.IOException) { }
            }
            catch (e: Exception) { if (state.value.workspace?.id == w.id) mutable.update { it.copy(error = e.message) } }
            finally { inFlight.remove(key) }
        }
    }
    fun removeObservation(key: String) {
        if (state.value.busy || frozen() || !state.value.canWork) return
        scanEpoch++; stop()
        work { publish(repo.removeObservation(requireNotNull(state.value.workspace).id, key)) }
    }
    fun identify(key: String) = work { publish(repo.identify(requireNotNull(state.value.workspace).id, key)) }
    override fun onCleared() { leave(); super.onCleared() }
}
