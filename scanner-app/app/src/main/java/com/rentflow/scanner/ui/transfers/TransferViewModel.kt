package com.rentflow.scanner.ui.transfers

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.rentflow.scanner.R
import com.rentflow.scanner.data.api.*
import com.rentflow.scanner.data.repository.*
import com.rentflow.scanner.data.hardware.*
import com.rentflow.scanner.data.preferences.TokenManager
import com.rentflow.scanner.i18n.text
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.flow.*
import kotlinx.coroutines.launch
import javax.inject.Inject

data class TransferUiState(val transfers: List<TransferHeader> = emptyList(), val workspace: TransferWorkspace? = null,
    val plans: List<TransferPlan> = emptyList(), val selected: EquipmentDto? = null, val selection: LocationSelection? = null,
    val selectedLine: String? = null, val creating: Boolean = false, val busy: Boolean = false, val error: String? = null,
    val canManage: Boolean = false, val canOperate: Boolean = false, val names: Map<String, String> = emptyMap(),
    val places: List<StockLocation> = emptyList(), val loaded: Boolean = false)
@HiltViewModel
class TransferViewModel @Inject constructor(private val repository: StockTransferRepository, private val tokens: TokenManager,
    private val hardware: HardwareScanner, private val feedback: ScanFeedback) : ViewModel() {
    private val mutable = MutableStateFlow(TransferUiState()); val state: StateFlow<TransferUiState> = mutable
    private val inFlight = mutableSetOf<String>()
    private val repeats = RfidRepeatFilter()
    init {
        hardware.initBarcodeScan(); hardware.prepareRfid()
        viewModelScope.launch { hardware.barcodeScanEvents.collect { scan(it.barcode) } }
        viewModelScope.launch { hardware.rfidReadEvents.collect { if (repeats.isNew(it.epc)) scan(it.epc, true) } }
        work {
            permissions(); val saved = repository.restore(); mutable.update { it.copy(workspace = saved) }
            val rows = repository.list(); mutable.update { it.copy(transfers = rows, loaded = true) }
        }
    }
    private fun permissions() {
        val role = runCatching { com.google.gson.JsonParser.parseString(String(java.util.Base64.getUrlDecoder().decode(tokens.getAccessToken()!!.split('.')[1]))).asJsonObject["role"].asString }.getOrNull()
        mutable.update { it.copy(canManage = role in listOf("admin", "manager"), canOperate = role in listOf("admin", "manager", "user")) }
    }
    fun list() = work { val rows = repository.list(); mutable.update { it.copy(transfers = rows, loaded = true) } }
    fun open(id: String) = work { val w = repository.open(id); mutable.update { it.copy(workspace = w, creating = false, selectedLine = onlyOpenLine(w)) } }
    fun begin() { if (state.value.workspace?.pending == true) return; mutable.update { it.copy(creating = true, selected = null, selection = null) } }
    /** Back to the list; a request still waiting for the server stays in view. */
    fun overview() { if (state.value.busy || state.value.workspace?.pending == true) return
        mutable.update { it.copy(workspace = null, creating = false, selectedLine = null, error = null) }; list() }
    private fun onlyOpenLine(w: TransferWorkspace?) = w?.detail?.lines?.filter { w.detail.transfer.status != "in_transit" || it.quantity_in_transit > 0 }?.singleOrNull()?.id
    fun barcode() { hardware.startBarcodeScan() }
    fun dropSelection() { mutable.update { it.copy(selected = null, selection = null, error = null) } }
    fun selectLine(id: String) { mutable.update { it.copy(selectedLine = id) } }
    fun scan(raw: String, rfid: Boolean = false) {
        if (state.value.busy) return
        val key = "$rfid:${raw.trim().uppercase()}"; if (!inFlight.add(key)) return
        viewModelScope.launch {
            try {
                val eq = repository.resolve(raw, rfid)
                if (state.value.creating) { val selection = repository.selection(eq.id); mutable.update { it.copy(selected = eq, selection = selection, error = null, names = it.names + (eq.id to eq.title)) } }
                else {
                    val matches = state.value.workspace?.detail?.lines.orEmpty().filter { it.equipment_id == eq.id }
                    require(matches.isNotEmpty()) { text(R.string.does_not_belong_transfer, eq.title) }
                    mutable.update { it.copy(selectedLine = matches.first().id, error = if (matches.size > 1) text(R.string.item_listed_several_times_here_tap) else null) }
                }
                feedback.onScanSuccess()
            } catch (e: Exception) { mutable.update { it.copy(error = e.message) }; feedback.onScanError() }
            finally { inFlight.remove(key) }
        }
    }
    fun add(from: String?, to: String?, kind: String, quantity: String) = work {
        permissions(); require(state.value.canManage)
        val selection = state.value.selection ?: error(text(R.string.scan_item_first))
        require(from != null && to != null && from != to) { text(R.string.choose_from_where_where_item_moved) }
        val q = quantity.toLongOrNull() ?: error(text(R.string.enter_quantity_2))
        require(q in 1..Int.MAX_VALUE.toLong() && selection.stock.quantity(from, kind) >= q) { text(R.string.there_not_that_many_at_location) }
        val item = TransferPlan(selection.stock.equipment_id, from, to, kind, q)
        mutable.update { it.copy(plans = it.plans + item, selected = null, selection = null, places = selection.locations) }
    }
    fun remove(index: Int) { mutable.update { it.copy(plans = it.plans.filterIndexed { i, _ -> i != index }) } }
    fun create() = work {
        permissions(); require(state.value.canManage)
        try { val w = repository.create(state.value.plans); mutable.update { it.copy(workspace = w, creating = false, plans = emptyList(), selectedLine = onlyOpenLine(w)) } }
        finally { restore() }
    }
    fun act(action: String, available: String, blocked: String, quantity: String, reason: String) = work {
        permissions(); require(if (action in listOf("cancel", "resolve_loss")) state.value.canManage else state.value.canOperate)
        val items = if (action in listOf("dispatch", "cancel")) emptyList() else {
            val id = state.value.selectedLine ?: error(text(R.string.choose_item_from_list_first))
            if (action == "resolve_loss") listOf(TransferItem(id, quantity = quantity.toLongOrNull() ?: error(text(R.string.quantity_missing))))
            else listOf(TransferItem(id, available.toLongOrNull() ?: error(text(R.string.enter_available_quantity_even_if_it)), blocked.toLongOrNull() ?: error(text(R.string.enter_blocked_quantity_even_if_it))))
        }
        try { val w = repository.command(action, items, reason); mutable.update { it.copy(workspace = w, selectedLine = onlyOpenLine(w)) } } finally { restore() }
    }
    fun retry() = work { try { val w = repository.retry(); mutable.update { it.copy(workspace = w, creating = false) } } finally { restore() } }
    fun dismissRejected() = work { val w = repository.dismissRejected(); mutable.update { it.copy(workspace = w) } }
    private suspend fun restore() { val saved = repository.restore(); mutable.update { it.copy(workspace = saved) } }
    private fun work(action: suspend () -> Unit) {
        if (state.value.busy) return
        mutable.update { it.copy(busy = true, error = null) }
        viewModelScope.launch { try { action() } catch (e: Exception) { mutable.update { it.copy(error = e.message) } } finally { mutable.update { it.copy(busy = false) } } }
    }
    fun stop() { hardware.stopRfid(); hardware.closeRfid(); hardware.stopBarcodeScan(); hardware.closeBarcodeScan() }
    override fun onCleared() { stop(); super.onCleared() }
}
