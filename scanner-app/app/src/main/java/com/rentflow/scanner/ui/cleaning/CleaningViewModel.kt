package com.rentflow.scanner.ui.cleaning

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.rentflow.scanner.R
import com.rentflow.scanner.data.hardware.HardwareScanner
import com.rentflow.scanner.data.hardware.RfidRepeatFilter
import com.rentflow.scanner.data.hardware.ScanFeedback
import com.rentflow.scanner.data.preferences.SettingsDataStore
import com.rentflow.scanner.data.repository.CleaningJob
import com.rentflow.scanner.data.repository.ConditionRepository
import com.rentflow.scanner.data.repository.ScannerRepository
import com.rentflow.scanner.i18n.text
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import javax.inject.Inject

/** [found] is the scanned device, shown first. [amounts] only holds what was changed; otherwise everything open counts. */
data class CleaningUiState(val jobs: List<CleaningJob> = emptyList(), val loading: Boolean = true, val loadError: String? = null, val found: String? = null,
    val amounts: Map<String, Int> = emptyMap(), val busy: String? = null, val error: String? = null, val notice: String? = null) {
    val shown: List<CleaningJob> get() = jobs.sortedBy { if (it.equipmentId == found) 0 else 1 }
    fun amount(job: CleaningJob): Int = amounts[job.id]?.coerceIn(1, job.open) ?: job.open
}

@HiltViewModel
class CleaningViewModel @Inject constructor(private val repository: ConditionRepository, private val devices: ScannerRepository,
    private val hardware: HardwareScanner, private val settings: SettingsDataStore, private val feedback: ScanFeedback) : ViewModel() {
    private val mutable = MutableStateFlow(CleaningUiState())
    val state: StateFlow<CleaningUiState> = mutable
    private val repeats = RfidRepeatFilter()

    init {
        reload()
        viewModelScope.launch {
            hardware.initBarcodeScan()
            if (settings.scanMode.first() == SettingsDataStore.SCAN_MODE_RFID) hardware.prepareRfid()
        }
        viewModelScope.launch { hardware.barcodeScanEvents.collect { find(it.barcode, false) } }
        viewModelScope.launch { hardware.rfidReadEvents.collect { if (repeats.isNew(it.epc)) find(it.epc, true) } }
    }

    fun reload() {
        viewModelScope.launch {
            mutable.update { it.copy(loading = true, loadError = null) }
            try { val jobs = repository.cleaning(); mutable.update { it.copy(jobs = jobs, loading = false) } }
            catch (e: CancellationException) { throw e }
            catch (e: Exception) { mutable.update { it.copy(loading = false, loadError = e.message ?: text(R.string.request_failed)) } }
        }
    }

    private suspend fun find(code: String, rfid: Boolean) {
        mutable.update { it.copy(error = null, notice = null) }
        val listed = if (rfid) null else state.value.jobs.firstOrNull { it.barcode == code }
        if (listed != null) { feedback.onScanSuccess(); mutable.update { it.copy(found = listed.equipmentId) }; return }
        (if (rfid) devices.resolveRfid(code) else devices.resolveBarcode(code)).fold(
            onSuccess = { device ->
                val waiting = state.value.jobs.any { it.equipmentId == device.id }
                if (waiting) feedback.onScanSuccess() else feedback.onScanError()
                mutable.update { it.copy(found = device.id, notice = if (waiting) null else text(R.string.cleaning_not_waiting, device.title)) }
            },
            onFailure = { e -> feedback.onScanError(); mutable.update { it.copy(error = e.message) } },
        )
    }

    fun setAmount(job: CleaningJob, amount: Int) { if (state.value.busy == null) mutable.update { it.copy(amounts = it.amounts + (job.id to amount)) } }

    fun report(job: CleaningJob) {
        if (state.value.busy != null) return
        val amount = state.value.amount(job)
        mutable.update { it.copy(busy = job.id, error = null, notice = null) }
        viewModelScope.launch {
            try {
                val left = repository.reportCleaned(job, amount)
                mutable.update { s -> s.copy(jobs = s.jobs.mapNotNull { row -> if (row.id != job.id) row else left.takeIf { it.open > 0 } },
                    amounts = s.amounts - job.id, busy = null, notice = text(R.string.cleaning_reported, job.name)) }
            } catch (e: CancellationException) { throw e
            } catch (e: Exception) { mutable.update { it.copy(busy = null, error = e.message) } }
        }
    }

    override fun onCleared() { hardware.stopRfid(); hardware.closeRfid(); hardware.closeBarcodeScan(); super.onCleared() }
}
