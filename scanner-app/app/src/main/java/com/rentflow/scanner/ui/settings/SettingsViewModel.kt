package com.rentflow.scanner.ui.settings

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.rentflow.scanner.R
import com.rentflow.scanner.data.api.ServerAddress
import com.rentflow.scanner.data.api.ServerConnectionProbe
import com.rentflow.scanner.data.preferences.SettingsDataStore
import com.rentflow.scanner.data.repository.AuthRepository
import com.rentflow.scanner.data.service.AppUpdateService
import com.rentflow.scanner.data.service.DownloadState
import com.rentflow.scanner.data.service.UpdateCheck
import com.rentflow.scanner.data.service.UpdateInfo
import com.rentflow.scanner.i18n.text
import com.rentflow.scanner.ui.theme.Appearance
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import javax.inject.Inject

enum class ConnectionStatus { UNKNOWN, CHECKING, CONNECTED, FAILED }

data class SettingsUiState(
    val serverUrl: String = "",
    val appearance: Appearance = Appearance.SYSTEM,
    val scanMode: String = "barcode",
    val logoutTimeoutMinutes: Int = 60,
    val saved: Boolean = false,
    val isSaving: Boolean = false,
    val saveError: String? = null,
    val connectionStatus: ConnectionStatus = ConnectionStatus.UNKNOWN,
    val updateInfo: UpdateInfo? = null,
    val isCheckingUpdate: Boolean = false,
    val updateCheck: UpdateCheck? = null,
    val updateError: String? = null,
    val downloadState: DownloadState = DownloadState.IDLE,
)

@HiltViewModel
class SettingsViewModel @Inject constructor(
    private val settingsDataStore: SettingsDataStore,
    private val updateService: AppUpdateService,
    private val connectionProbe: ServerConnectionProbe,
    private val authRepository: AuthRepository,
) : ViewModel() {
    private val _uiState = MutableStateFlow(SettingsUiState())
    val uiState: StateFlow<SettingsUiState> = _uiState

    init {
        viewModelScope.launch {
            settingsDataStore.serverUrl.collect { url ->
                _uiState.update { it.copy(serverUrl = url) }
            }
        }
        viewModelScope.launch {
            settingsDataStore.appearance.collect { stored -> _uiState.update { it.copy(appearance = Appearance.of(stored)) } }
        }
        viewModelScope.launch {
            settingsDataStore.scanMode.collect { mode ->
                _uiState.update { it.copy(scanMode = mode) }
            }
        }
        viewModelScope.launch {
            settingsDataStore.logoutTimeoutMinutes.collect { minutes ->
                _uiState.update { it.copy(logoutTimeoutMinutes = minutes) }
            }
        }
        viewModelScope.launch {
            updateService.updateAvailable.collect { info ->
                _uiState.update { it.copy(updateInfo = info) }
            }
        }
        viewModelScope.launch {
            updateService.failure.collect { reason -> _uiState.update { it.copy(updateError = reason) } }
        }
        viewModelScope.launch {
            updateService.downloadState.collect { state ->
                _uiState.update { it.copy(downloadState = state) }
            }
        }
    }

    fun onServerUrlChange(url: String) {
        if (_uiState.value.isSaving) return
        _uiState.update { it.copy(serverUrl = url, saved = false, saveError = null, connectionStatus = ConnectionStatus.UNKNOWN) }
    }

    /** Like the language this counts at once, so that everybody sees what was chosen. */
    fun onAppearanceChange(appearance: Appearance) {
        viewModelScope.launch { settingsDataStore.setAppearance(appearance.name.lowercase()); appearance.apply() }
    }

    fun onScanModeChange(mode: String) {
        if (_uiState.value.isSaving) return
        _uiState.update { it.copy(scanMode = mode, saved = false) }
    }

    fun onLogoutTimeoutChange(minutes: Int) {
        if (_uiState.value.isSaving) return
        _uiState.update { it.copy(logoutTimeoutMinutes = minutes, saved = false) }
    }

    fun save() {
        if (_uiState.value.isSaving) return
        val requested = _uiState.value
        _uiState.update { it.copy(isSaving = true, saved = false, saveError = null) }
        viewModelScope.launch {
            // Signing out closes this screen; the remaining settings must still be written.
            withContext(NonCancellable) { try {
                val stored = settingsDataStore.serverUrl.first()
                val server = ServerAddress.update(stored, requested.serverUrl)
                // Another server must never receive the tokens of this login, so they go before the switch.
                if (server != stored.trim().trimEnd('/')) authRepository.logout()
                settingsDataStore.setServerUrl(server)
                settingsDataStore.setScanMode(requested.scanMode)
                settingsDataStore.setLogoutTimeout(requested.logoutTimeoutMinutes)
                _uiState.update { it.copy(serverUrl = server, scanMode = requested.scanMode,
                    logoutTimeoutMinutes = requested.logoutTimeoutMinutes, saved = true) }
            } catch (e: IllegalArgumentException) { _uiState.update { it.copy(saveError = e.message) }
            } catch (e: Exception) { _uiState.update { it.copy(saveError = text(R.string.settings_could_not_saved_completely, e.message)) } }
            finally { _uiState.update { it.copy(isSaving = false) } } }
        }
    }

    fun checkConnection() {
        val url = try { ServerAddress.normalize(_uiState.value.serverUrl) }
        catch (e: IllegalArgumentException) {
            _uiState.update { it.copy(connectionStatus = ConnectionStatus.FAILED, saveError = e.message) }
            return
        }
        viewModelScope.launch {
            _uiState.update { it.copy(connectionStatus = ConnectionStatus.CHECKING) }
            val result = withContext(Dispatchers.IO) {
                connectionProbe.check(url)
            }
            _uiState.update {
                it.copy(connectionStatus = if (result) ConnectionStatus.CONNECTED else ConnectionStatus.FAILED)
            }
        }
    }

    fun checkForUpdate() {
        viewModelScope.launch {
            _uiState.update { it.copy(isCheckingUpdate = true, updateCheck = null) }
            val result = updateService.checkForUpdate()
            _uiState.update { it.copy(isCheckingUpdate = false, updateCheck = result) }
        }
    }

    fun downloadUpdate() {
        val info = _uiState.value.updateInfo ?: return
        updateService.downloadAndInstall(info)
    }
}
