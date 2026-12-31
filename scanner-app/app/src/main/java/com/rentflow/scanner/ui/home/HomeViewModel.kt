package com.rentflow.scanner.ui.home

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.rentflow.scanner.R
import com.rentflow.scanner.data.repository.AuthRepository
import com.rentflow.scanner.data.repository.ScannerRepository
import com.rentflow.scanner.data.repository.ReturnPhotoRepository
import com.rentflow.scanner.data.repository.ReturnPhotoUpload
import com.rentflow.scanner.data.repository.BookingProtocol
import com.rentflow.scanner.data.repository.BookingProtocolRepository
import com.rentflow.scanner.data.repository.BookingRecovery
import com.rentflow.scanner.data.service.AppUpdateService
import com.rentflow.scanner.data.service.DownloadState
import com.rentflow.scanner.data.service.UpdateInfo
import com.rentflow.scanner.i18n.text
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.flow.*
import kotlinx.coroutines.launch
import javax.inject.Inject

data class HomeUiState(
    val userName: String = "",
    val pendingScanCount: Int = 0,
    val updateInfo: UpdateInfo? = null,
    val updateState: DownloadState = DownloadState.IDLE,
    val updateError: String? = null,
    val resumableBookings: Set<String> = emptySet(),
    val recoveryError: String? = null,
    val archivedPhotos: Int = 0,
    val photoUploads: List<ReturnPhotoUpload> = emptyList(),
    val photoBusy: Boolean = false,
    val protocols: List<BookingProtocol> = emptyList(),
    val protocolBusy: Boolean = false,
    val savedCount: String? = null,
)

@HiltViewModel
class HomeViewModel @Inject constructor(
    private val authRepository: AuthRepository,
    private val scannerRepository: ScannerRepository,
    private val updateService: AppUpdateService,
    private val recovery: BookingRecovery,
    private val photos: ReturnPhotoRepository,
    private val protocols: BookingProtocolRepository,
    private val counts: com.rentflow.scanner.data.repository.StockCountRepository,
) : ViewModel() {
    private val _uiState = MutableStateFlow(HomeUiState())
    val uiState: StateFlow<HomeUiState> = _uiState

    fun retryPhotos() { if (_uiState.value.photoBusy) return; viewModelScope.launch {
        _uiState.update { it.copy(photoBusy = true) }
        try { val result = photos.uploadPending(); _uiState.update { it.copy(photoUploads = result, photoBusy = false) } }
        catch (e: Exception) { _uiState.update { it.copy(recoveryError = e.message, photoBusy = false, photoUploads = emptyList()) } }
    } }
    fun retryProtocols() { if (_uiState.value.protocolBusy) return; viewModelScope.launch {
        _uiState.update { it.copy(protocolBusy = true) }
        try { val result = protocols.retryPending(); _uiState.update { it.copy(protocols = result, protocolBusy = false) } }
        catch (e: Exception) { _uiState.update { it.copy(recoveryError = e.message, protocols = emptyList(), protocolBusy = false) } }
    } }
    init {
        viewModelScope.launch { combine(counts.changes, recovery.ownerChanges) { _, _ -> Unit }.collect {
            _uiState.update { it.copy(savedCount = null) }
            runCatching { counts.restore() }.onSuccess { w -> _uiState.update { it.copy(savedCount = w?.takeIf { row -> row.detail.check.status == "in_progress" }?.let { row -> text(R.string.confirmed_open, row.detail.check.measured_line_count, row.detail.check.line_count, row.pending.size) }) } }
                .onFailure { e -> _uiState.update { it.copy(recoveryError = e.message) } }
        } }

        viewModelScope.launch { combine(recovery.changes, protocols.changes, recovery.ownerChanges) { _, _, _ -> Unit }.collect {
            runCatching { protocols.protocols() }.onSuccess { rows -> _uiState.update { it.copy(protocols = rows) } }
                .onFailure { e -> _uiState.update { it.copy(protocols = emptyList(), recoveryError = e.message) } }
        } }

        viewModelScope.launch { recovery.ownerChanges.collect {
            _uiState.update { state -> state.copy(photoUploads = emptyList(), photoBusy = false, resumableBookings = emptySet(), protocols = emptyList(), protocolBusy = false) }
        } }
        viewModelScope.launch { combine(recovery.changes, photos.changes, recovery.ownerChanges) { _, _, _ -> Unit }.collect {
            runCatching { photos.photos() }.onSuccess { rows -> _uiState.update { it.copy(photoUploads = rows) } }
                .onFailure { error -> _uiState.update { it.copy(recoveryError = error.message, photoUploads = emptyList()) } }
        } }

        viewModelScope.launch {
            recovery.changes.collect {
                val kinds = mutableSetOf<String>(); var error: String? = null
                for (kind in listOf("checkout", "checkin")) {
                    try { if (recovery.restore(kind) != null) kinds += kind }
                    catch (e: Exception) { kinds += kind; error = e.message }
                }
                val photos = runCatching { recovery.archivedPhotoCount() }.getOrDefault(0)
                _uiState.update { it.copy(resumableBookings = kinds, recoveryError = error, archivedPhotos = photos) }
            }
        }
        viewModelScope.launch {
            authRepository.getCurrentUser().onSuccess { user ->
                _uiState.update { it.copy(userName = user.displayName) }
            }
        }
        viewModelScope.launch {
            scannerRepository.observePendingCount().collect { count ->
                _uiState.update { it.copy(pendingScanCount = count) }
            }
        }
        // Check for updates on start
        viewModelScope.launch {
            updateService.checkForUpdate()
        }
        viewModelScope.launch {
            updateService.updateAvailable.collect { info ->
                _uiState.update { it.copy(updateInfo = info) }
            }
        }
        viewModelScope.launch {
            updateService.downloadState.collect { value -> _uiState.update { it.copy(updateState = value) } }
        }
        viewModelScope.launch {
            updateService.failure.collect { reason -> _uiState.update { it.copy(updateError = reason) } }
        }
    }

    fun logout() {
        authRepository.logout()
    }

    fun downloadUpdate() {
        val info = _uiState.value.updateInfo ?: return
        updateService.downloadAndInstall(info)
    }
}
