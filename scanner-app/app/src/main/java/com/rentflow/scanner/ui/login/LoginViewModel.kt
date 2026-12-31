package com.rentflow.scanner.ui.login

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.google.gson.JsonParser
import com.rentflow.scanner.R
import com.rentflow.scanner.data.api.ServerAddress
import com.rentflow.scanner.data.preferences.SettingsDataStore
import com.rentflow.scanner.data.repository.AuthRepository
import com.rentflow.scanner.data.service.SessionTimeoutManager
import com.rentflow.scanner.i18n.text
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import javax.inject.Inject

data class LoginUiState(
    val serverUrl: String = "",
    val tenantSlug: String = "",
    val email: String = "",
    val password: String = "",
    val isLoading: Boolean = false,
    val error: String? = null,
    val loginSuccess: Boolean = false,
    val showQrScanner: Boolean = false,
)

@HiltViewModel
class LoginViewModel @Inject constructor(
    private val authRepository: AuthRepository,
    private val sessionTimeoutManager: SessionTimeoutManager,
    private val settingsDataStore: SettingsDataStore,
) : ViewModel() {
    private val _uiState = MutableStateFlow(LoginUiState())
    val uiState: StateFlow<LoginUiState> = _uiState
    private var savedServerUrl = ""

    init {
        viewModelScope.launch {
            settingsDataStore.tenantSlug.collect { slug -> _uiState.update { it.copy(tenantSlug = slug) } }
        }
        viewModelScope.launch {
            settingsDataStore.serverUrl.collect { url ->
                savedServerUrl = url
                _uiState.update { it.copy(serverUrl = url) }
            }
        }
    }

    fun onServerUrlChange(url: String) {
        _uiState.update { it.copy(serverUrl = url, error = null) }
    }

    fun onEmailChange(email: String) {
        _uiState.update { it.copy(email = email, error = null) }
    }

    fun onTenantSlugChange(slug: String) {
        _uiState.update { it.copy(tenantSlug = slug, error = null) }
    }

    fun onPasswordChange(password: String) {
        _uiState.update { it.copy(password = password, error = null) }
    }

    fun onLoginClick() {
        val state = _uiState.value
        if (state.serverUrl.isBlank()) {
            _uiState.update { it.copy(error = text(R.string.server_address_required)) }
            return
        }
        if (state.tenantSlug.isBlank()) {
            _uiState.update { it.copy(error = text(R.string.company_id_required)) }
            return
        }
        if (state.email.isBlank() || state.password.isBlank()) {
            _uiState.update { it.copy(error = text(R.string.email_password_required)) }
            return
        }
        val server = address(state.serverUrl) ?: return
        viewModelScope.launch {
            // Save server URL before login
            settingsDataStore.setServerUrl(server)
            settingsDataStore.setTenantSlug(state.tenantSlug)
            _uiState.update { it.copy(isLoading = true, error = null) }
            val result = authRepository.login(state.email, state.password, state.tenantSlug)
            _uiState.update {
                if (result.isSuccess) {
                    sessionTimeoutManager.reset()
                    it.copy(isLoading = false, loginSuccess = true)
                } else {
                    it.copy(isLoading = false, error = result.exceptionOrNull()?.message ?: text(R.string.sign_in_failed))
                }
            }
        }
    }

    /** Checked address, or null after showing why it is not accepted. */
    private fun address(input: String): String? = try { ServerAddress.update(savedServerUrl, input) }
    catch (e: IllegalArgumentException) { _uiState.update { it.copy(isLoading = false, error = e.message) }; null }

    private fun useServer(input: String) {
        val server = address(input) ?: return
        _uiState.update { it.copy(serverUrl = server) }
        viewModelScope.launch { settingsDataStore.setServerUrl(server) }
    }

    fun openQrScanner() {
        _uiState.update { it.copy(showQrScanner = true, error = null) }
    }

    fun closeQrScanner() {
        _uiState.update { it.copy(showQrScanner = false) }
    }

    fun onQrCodeScanned(qrData: String) {
        _uiState.update { it.copy(showQrScanner = false) }

        // Try to parse as JSON: {"token":"...","server":"https://..."} or {"url":"...","token":"..."}
        try {
            val json = JsonParser.parseString(qrData).asJsonObject
            val url = json.get("server")?.takeUnless { it.isJsonNull }?.asString.orEmpty()
                .ifBlank { json.get("url")?.takeUnless { it.isJsonNull }?.asString.orEmpty() }
            val token = json.get("token")?.takeUnless { it.isJsonNull }?.asString.orEmpty()
            val tenantSlug = json.get("tenant_slug")?.takeUnless { it.isJsonNull }?.asString.orEmpty().trim()
            if (tenantSlug.isNotBlank()) {
                _uiState.update { it.copy(tenantSlug = tenantSlug) }
                viewModelScope.launch { settingsDataStore.setTenantSlug(tenantSlug) }
            }

            when {
                token.isNotBlank() -> performQrLogin(token, url)
                url.isNotBlank() -> useServer(url)
                else -> _uiState.update { it.copy(error = text(R.string.qr_code_contains_no_sign_in)) }
            }
            return
        } catch (_: Exception) {
            // Not JSON — try other formats
        }

        // Deep link: rentflow://qr-login/TOKEN
        if (qrData.startsWith("rentflow://qr-login/")) {
            val token = qrData.removePrefix("rentflow://qr-login/")
            if (token.isNotBlank()) {
                performQrLogin(token)
                return
            }
        }

        // If it looks like a URL, use as server URL
        if (qrData.startsWith("http")) {
            useServer(qrData)
            return
        }

        // Fallback: treat as plain login token
        performQrLogin(qrData)
    }

    private fun performQrLogin(token: String, serverUrl: String? = null) {
        val currentServerUrl = serverUrl?.takeIf { it.isNotBlank() } ?: _uiState.value.serverUrl
        if (currentServerUrl.isBlank()) {
            _uiState.update { it.copy(error = text(R.string.enter_server_address_first_2)) }
            return
        }
        // The login token must never travel to an address that fails the transport rule.
        val server = address(currentServerUrl) ?: return
        _uiState.update { it.copy(serverUrl = server, isLoading = true, error = null) }
        viewModelScope.launch {
            settingsDataStore.setServerUrl(server)
            val result = authRepository.qrLogin(token)
            _uiState.update {
                if (result.isSuccess) {
                    sessionTimeoutManager.reset()
                    it.copy(isLoading = false, loginSuccess = true)
                } else {
                    it.copy(isLoading = false, error = result.exceptionOrNull()?.message ?: text(R.string.qr_sign_in_failed))
                }
            }
        }
    }
}
