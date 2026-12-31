package com.rentflow.scanner.ui.equipment

import androidx.lifecycle.SavedStateHandle
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.rentflow.scanner.R
import com.rentflow.scanner.data.hardware.HardwareScanner
import com.rentflow.scanner.data.hardware.ScannerTriggerOverride
import com.rentflow.scanner.data.api.canonicalEpc
import com.rentflow.scanner.data.repository.DeviceFacts
import com.rentflow.scanner.data.repository.DeviceFactsRepository
import com.rentflow.scanner.data.repository.ScannerRepository
import com.rentflow.scanner.data.repository.LocationStockRepository
import com.rentflow.scanner.data.repository.LocationSelection
import com.rentflow.scanner.data.repository.PendingLocationMove
import com.rentflow.scanner.domain.model.Equipment
import com.rentflow.scanner.domain.model.ScanResult
import com.rentflow.scanner.i18n.text
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.Job
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import javax.inject.Inject

data class EquipmentDetailUiState(
    val equipment: Equipment? = null,
    val isLoading: Boolean = true,
    val error: String? = null,
    /** Null until the first answer. */
    val facts: DeviceFacts? = null,
    val locationSaved: String? = null,
    val stockSelection: LocationSelection? = null,
    val pendingMove: PendingLocationMove? = null,
    val stockLoading: Boolean = false,
    val stockError: String? = null,
    val showOverwriteDialog: Boolean = false,
    val existingTagEpc: String? = null,
    val history: List<ScanResult> = emptyList(),
    val historyLoading: Boolean = true,
    val historyError: String? = null,
    val isLocating: Boolean = false,
    val rssiValue: Int? = null,
    val locatorError: String? = null,
)

@HiltViewModel
class EquipmentDetailViewModel @Inject constructor(
    savedStateHandle: SavedStateHandle,
    private val scannerRepository: ScannerRepository,
    private val locationStocks: LocationStockRepository,
    private val deviceFacts: DeviceFactsRepository,
    private val hardwareScanner: HardwareScanner,
    private val trigger: ScannerTriggerOverride,
) : ViewModel() {
    private val equipmentId: String = savedStateHandle["equipmentId"] ?: ""
    private val _uiState = MutableStateFlow(EquipmentDetailUiState())
    val uiState: StateFlow<EquipmentDetailUiState> = _uiState

    private var locatingJob: Job? = null
    private var expiryJob: Job? = null
    private var visible = false
    private var lease: AutoCloseable? = null
    private var locatorGeneration = 0L
    private var loadGeneration = 0L
    private var equipmentLoad: Job? = null
    private var targetReady = false

    init {
        loadHistory()
    }

    private fun loadEquipment() {
        val generation = ++loadGeneration
        equipmentLoad?.cancel(); targetReady = false
        _uiState.update { it.copy(isLoading = true, error = null, locatorError = null) }
        equipmentLoad = viewModelScope.launch {
            val result = scannerRepository.equipmentById(equipmentId)
            if (!visible || generation != loadGeneration) return@launch
            result.fold(
                onSuccess = { eq -> targetReady = eq.id == equipmentId
                    _uiState.update { it.copy(isLoading = false, equipment = eq,
                        locatorError = if (targetReady) null else text(R.string.item_assignment_could_not_confirmed)) }
                    loadStock()
                    val facts = deviceFacts.load(eq.id)
                    if (generation == loadGeneration) _uiState.update { it.copy(facts = facts) } },
                onFailure = { e -> _uiState.update { it.copy(isLoading = false, error = e.message,
                    locatorError = text(R.string.rfid_assignment_could_not_updated_open)) } },
            )
        }
    }

    fun reload() { loadEquipment(); loadHistory() }

    fun loadStock() {
        val id = _uiState.value.equipment?.id ?: return
        viewModelScope.launch {
            _uiState.update { it.copy(stockLoading = true, stockError = null) }
            try {
                _uiState.update { it.copy(pendingMove = locationStocks.pending()) }
                val selection = locationStocks.select(id)
                _uiState.update { it.copy(stockSelection = selection, pendingMove = locationStocks.pending()) }
            } catch (e: Exception) {
                _uiState.update { it.copy(stockSelection = null, stockError = e.message) }
            } finally { _uiState.update { it.copy(stockLoading = false) } }
        }
    }

    fun moveStock(from: String?, to: String?, kind: String, quantity: Long, reason: String) {
        val selection = _uiState.value.stockSelection ?: return
        moveOperation { locationStocks.confirm(selection, from, to, kind, quantity, reason) }
    }
    fun retryMove() = moveOperation { locationStocks.retry() }
    fun dismissRejectedMove() {
        viewModelScope.launch {
            try { locationStocks.dismissRejected(); _uiState.update { it.copy(pendingMove = null) }; loadStock() }
            catch (e: Exception) { _uiState.update { it.copy(stockError = e.message) } }
        }
    }
    private fun moveOperation(operation: suspend () -> com.rentflow.scanner.data.repository.VerifiedMove) {
        if (_uiState.value.stockLoading) return
        _uiState.update { it.copy(stockLoading = true, stockError = null, locationSaved = null) }
        viewModelScope.launch {
            try {
                val result = operation()
                _uiState.update { it.copy(locationSaved = text(R.string.move_confirmed_pcs, result.receipt.quantity), pendingMove = null) }
                loadStock()
            } catch (e: Exception) {
                _uiState.update { it.copy(stockError = e.message ?: text(R.string.move_unclear_check_saved_move_again), pendingMove = locationStocks.pending()) }
            } finally { _uiState.update { it.copy(stockLoading = false) } }
        }
    }

    fun loadHistory() {
        viewModelScope.launch {
            _uiState.update { it.copy(historyLoading = true, historyError = null) }
            scannerRepository.historyById(equipmentId).fold(
                onSuccess = { history -> _uiState.update { it.copy(history = history, historyLoading = false) } },
                onFailure = { _uiState.update { it.copy(historyLoading = false, historyError = text(R.string.history_could_not_loaded)) } },
            )
        }
    }

    fun enter() {
        stopLocating()
        visible = true
        loadEquipment()
        if (lease == null) lease = trigger.acquire { pressed -> if (pressed) startLocating() else stopLocating() }
    }

    fun startLocating() {
        if (!visible || _uiState.value.isLocating) return
        if (!targetReady || _uiState.value.isLoading) {
            _uiState.update { it.copy(locatorError = it.locatorError ?: text(R.string.loading_current_rfid_assignment_wait)) }
            return
        }
        val target = runCatching { canonicalEpc(_uiState.value.equipment?.tag.orEmpty()) }.getOrNull()
        if (target == null) {
            _uiState.update { it.copy(locatorError = text(R.string.no_valid_rfid_tag_assigned_check), rssiValue = null) }
            return
        }
        val generation = ++locatorGeneration
        try {
            check(hardwareScanner.isRfidAvailable()) { text(R.string.rfid_reader_not_available_check_connection) }
            _uiState.update { it.copy(isLocating = true, rssiValue = null, locatorError = null) }
            locatingJob = viewModelScope.launch(start = CoroutineStart.UNDISPATCHED) {
                try {
                    hardwareScanner.rfidReadEvents.collect { event ->
                        if (generation == locatorGeneration && visible && _uiState.value.isLocating &&
                            runCatching { canonicalEpc(event.epc) }.getOrNull() == target) {
                            _uiState.update { it.copy(rssiValue = event.rssi) }
                            expiryJob?.cancel()
                            expiryJob = viewModelScope.launch {
                                delay(2000)
                                if (generation == locatorGeneration) _uiState.update { it.copy(rssiValue = null) }
                            }
                        }
                    }
                } catch (e: CancellationException) { throw e }
                catch (e: Exception) { locatorFailure(e) }
            }
            if (_uiState.value.isLocating) hardwareScanner.startRfidBulkRead()
        } catch (e: Exception) { locatorFailure(e) }
    }

    private fun locatorFailure(error: Exception) {
        stopLocating()
        _uiState.update { it.copy(locatorError = error.message ?: text(R.string.rfid_reader_could_not_started)) }
    }

    fun stopLocating() {
        locatorGeneration++
        locatingJob?.cancel(); locatingJob = null
        expiryJob?.cancel(); expiryJob = null
        _uiState.update { it.copy(isLocating = false, rssiValue = null) }
        runCatching { hardwareScanner.stopRfid() }.onFailure { error ->
            _uiState.update { it.copy(locatorError = error.message ?: text(R.string.rfid_reader_could_not_stopped)) }
        }
    }

    fun stopHardware() {
        visible = false; targetReady = false; loadGeneration++; equipmentLoad?.cancel(); equipmentLoad = null
        lease?.close(); lease = null; stopLocating()
        runCatching { hardwareScanner.closeRfid() }.onFailure { error ->
            _uiState.update { it.copy(locatorError = error.message ?: text(R.string.rfid_reader_could_not_closed)) }
        }
    }
    override fun onCleared() { stopHardware(); super.onCleared() }
}
