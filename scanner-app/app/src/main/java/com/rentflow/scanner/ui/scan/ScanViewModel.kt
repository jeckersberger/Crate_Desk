package com.rentflow.scanner.ui.scan

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.rentflow.scanner.data.hardware.HardwareScanner
import com.rentflow.scanner.data.hardware.RfidReadEvent
import com.rentflow.scanner.data.hardware.ScanFeedback
import com.rentflow.scanner.data.preferences.SettingsDataStore
import com.rentflow.scanner.data.repository.ScannerRepository
import com.rentflow.scanner.domain.model.Equipment
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import javax.inject.Inject

data class ScanUiState(
    val equipment: Equipment? = null,
    val isLoading: Boolean = false,
    val error: String? = null,
    val lastBarcode: String? = null,
    val rfidTags: List<RfidReadEvent> = emptyList(),
    val isScanning: Boolean = false,
    val scanMode: String = SettingsDataStore.SCAN_MODE_BARCODE,
    val pendingRfidTag: String? = null,
)

@HiltViewModel
class ScanViewModel @Inject constructor(
    private val scannerRepository: ScannerRepository,
    private val hardwareScanner: HardwareScanner,
    private val settingsDataStore: SettingsDataStore,
    private val scanFeedback: ScanFeedback,
    private val trigger: com.rentflow.scanner.data.hardware.ScannerTriggerOverride,
) : ViewModel() {
    private val _uiState = MutableStateFlow(ScanUiState())
    val uiState: StateFlow<ScanUiState> = _uiState

    private var visible = false
    private var lease: AutoCloseable? = null

    init {
        // Load scan mode and initialize correct hardware
        viewModelScope.launch {
            val mode = settingsDataStore.scanMode.first()
            _uiState.update { it.copy(scanMode = mode) }
            activateMode(mode)
        }

        // React to mode changes and switch hardware
        viewModelScope.launch {
            settingsDataStore.scanMode.collect { mode ->
                val oldMode = _uiState.value.scanMode
                _uiState.update { it.copy(scanMode = mode) }
                if (mode != oldMode) {
                    activateMode(mode)
                }
            }
        }

        // Listen for barcode scan events (hardware trigger)
        viewModelScope.launch {
            hardwareScanner.barcodeScanEvents.collect { event ->
                if (visible && _uiState.value.scanMode == SettingsDataStore.SCAN_MODE_BARCODE) {
                    onBarcodeScanned(event.barcode)
                }
            }
        }

        // Listen for RFID read events (hardware trigger)
        viewModelScope.launch {
            hardwareScanner.rfidReadEvents.collect { event ->
                if (visible && _uiState.value.scanMode == SettingsDataStore.SCAN_MODE_RFID) {
                    scanFeedback.onRfidTagFound()
                    _uiState.update { state ->
                        val existing = state.rfidTags.indexOfFirst { it.epc == event.epc }
                        val updated = if (existing >= 0) {
                            state.rfidTags.toMutableList().also { it[existing] = event }
                        } else {
                            state.rfidTags + event
                        }
                        state.copy(rfidTags = updated)
                    }
                }
            }
        }
    }

    private fun activateMode(mode: String) {
        if (!visible) return
        if (mode == SettingsDataStore.SCAN_MODE_BARCODE) {
            // Close RFID, init barcode — ScanManager in HOST mode, trigger keys pass through
            hardwareScanner.stopRfid()
            hardwareScanner.initBarcodeScan()
            _uiState.update { it.copy(isScanning = false) }
        } else {
            // RFID mode — init ScanManager in HOST mode (no laser unless startDecode called)
            // This keeps the trigger key events flowing while preventing barcode laser
            hardwareScanner.stopBarcodeScan()
            hardwareScanner.initBarcodeScan() // Opens in HOST mode — trigger sends key events only
            hardwareScanner.prepareRfid()
            _uiState.update { it.copy(isScanning = false) }
        }
    }

    /** Same setting as on the settings page, reachable without leaving the scan. */
    fun changeMode(mode: String) { viewModelScope.launch { settingsDataStore.setScanMode(mode) } }

    fun onRfidTagTapped(identifier: String) {
        // Try to resolve this RFID tag (TID or EPC) as equipment
        viewModelScope.launch {
            _uiState.update { it.copy(isLoading = true, error = null, lastBarcode = identifier) }
            scannerRepository.resolveRfid(identifier).fold(
                onSuccess = { equipment ->
                    scanFeedback.onScanSuccess()
                    _uiState.update { it.copy(isLoading = false, equipment = equipment, pendingRfidTag = null) }
                },
                onFailure = { error ->
                    // Tag not linked to equipment yet — show as unlinked with assign option
                    _uiState.update { it.copy(isLoading = false, error = error.message, pendingRfidTag = if (error is com.rentflow.scanner.data.api.IdentifierNotFound) identifier else null) }
                },
            )
        }
    }

    fun stopForAssignment() {
        hardwareScanner.stopRfid()
        _uiState.update { it.copy(isScanning = false) }
    }

    fun onBarcodeScanned(barcode: String) {
        viewModelScope.launch {
            _uiState.update { it.copy(isLoading = true, error = null, lastBarcode = barcode) }
            scannerRepository.resolveBarcode(barcode).fold(
                onSuccess = { equipment ->
                    scanFeedback.onScanSuccess()
                    _uiState.update { it.copy(isLoading = false, equipment = equipment) }
                },
                onFailure = { e ->
                    scanFeedback.onScanError()
                    _uiState.update { it.copy(isLoading = false, error = e.message) }
                },
            )
        }
    }

    fun enter() {
        visible = true; activateMode(_uiState.value.scanMode)
        if (lease == null) lease = trigger.acquire { pressed ->
            if (_uiState.value.scanMode == SettingsDataStore.SCAN_MODE_RFID) {
                if (pressed && !_uiState.value.isScanning) toggleRfidScan()
                else if (!pressed) stopForAssignment()
            } else if (pressed) hardwareScanner.startBarcodeScan() else hardwareScanner.stopBarcodeScan()
        }
    }
    fun leave() {
        visible = false; lease?.close(); lease = null; stopForAssignment()
        hardwareScanner.stopBarcodeScan(); hardwareScanner.closeBarcodeScan(); hardwareScanner.closeRfid()
    }
    fun toggleRfidScan() {
        if (!visible || _uiState.value.scanMode != SettingsDataStore.SCAN_MODE_RFID) return
        if (_uiState.value.isScanning) {
            hardwareScanner.stopRfid()
            _uiState.update { it.copy(isScanning = false) }
        } else {
            hardwareScanner.startRfidBulkRead()
            _uiState.update { it.copy(isScanning = true) }
        }
    }

    fun clearResult() {
        _uiState.update { it.copy(equipment = null, error = null, lastBarcode = null, rfidTags = emptyList()) }
    }

    override fun onCleared() { leave(); super.onCleared() }
}
