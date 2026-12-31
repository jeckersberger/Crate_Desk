package com.rentflow.scanner.ui.queue

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.rentflow.scanner.R
import com.rentflow.scanner.data.db.PendingScanEntity
import com.rentflow.scanner.data.repository.ScannerRepository
import com.rentflow.scanner.i18n.quantityText
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.launch
import javax.inject.Inject

@HiltViewModel
class PendingQueueViewModel @Inject constructor(
    private val scannerRepository: ScannerRepository,
) : ViewModel() {

    val pendingScans: StateFlow<List<PendingScanEntity>> =
        scannerRepository.observePendingScans()
            .stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000, replayExpirationMillis = 0), emptyList())

    val unownedCount: StateFlow<Int> = scannerRepository.observeUnownedCount()
        .stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), 0)

    fun retryItem(id: Long) {
        viewModelScope.launch {
            _message.value = scannerRepository.retryPendingScan(id).exceptionOrNull()?.message
        }
    }

    private val _message = MutableStateFlow<String?>(null)
    /** Why an entry could not be repeated or removed. */
    val message: StateFlow<String?> = _message

    fun deleteItem(id: Long) {
        viewModelScope.launch {
            _message.value = scannerRepository.deletePendingScan(id).exceptionOrNull()?.message
        }
    }

    fun retryAll() {
        viewModelScope.launch {
            val refused = pendingScans.value.count { scannerRepository.retryPendingScan(it.id).isFailure }
            _message.value = if (refused == 0) null else quantityText(R.plurals.entries_cannot_be_retried, refused)
        }
    }
}
