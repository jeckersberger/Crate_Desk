package com.rentflow.scanner.ui.login

import androidx.lifecycle.ViewModelStore
import com.rentflow.scanner.data.preferences.SettingsDataStore
import com.rentflow.scanner.data.repository.AuthRepository
import com.rentflow.scanner.data.service.SessionTimeoutManager
import io.mockk.*
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.test.*
import org.junit.After
import org.junit.Assert.*
import org.junit.Before
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class LoginQrTest {
    private val dispatcher = StandardTestDispatcher()
    private val settings = mockk<SettingsDataStore>(relaxed = true)
    private val auth = mockk<AuthRepository>()
    private val timeout = mockk<SessionTimeoutManager>(relaxed = true)
    private val store = ViewModelStore()

    @Before fun setup() {
        Dispatchers.setMain(dispatcher)
        every { settings.serverUrl } returns flowOf("https://saved.invalid")
        every { settings.tenantSlug } returns flowOf("saved-company")
        coEvery { auth.qrLogin("fixture-token") } returns Result.success(Unit)
    }
    @After fun cleanup() { store.clear(); Dispatchers.resetMain() }

    private fun model(): LoginViewModel = LoginViewModel(auth, timeout, settings).also { store.put("login", it) }

    @Test fun tokenOnlyJsonUsesPersistedServer() = runTest(dispatcher) {
        val vm = model(); runCurrent()
        vm.onQrCodeScanned("""{"token":"fixture-token"}"""); runCurrent()
        coVerify(exactly = 1) { settings.setServerUrl("https://saved.invalid") }
        coVerify(exactly = 1) { auth.qrLogin("fixture-token") }
        assertTrue(vm.uiState.value.loginSuccess)
    }

    @Test fun emptyJsonServerAlsoUsesPersistedServer() = runTest(dispatcher) {
        val vm = model(); runCurrent()
        vm.onQrCodeScanned("""{"server":"","token":"fixture-token"}"""); runCurrent()
        coVerify(exactly = 1) { settings.setServerUrl("https://saved.invalid") }
        assertTrue(vm.uiState.value.loginSuccess)
    }

    @Test fun explicitServerOverridesSavedServer() = runTest(dispatcher) {
        val vm = model(); runCurrent()
        vm.onQrCodeScanned("""{"url":"https://new.invalid","token":"fixture-token"}"""); runCurrent()
        coVerify(exactly = 1) { settings.setServerUrl("https://new.invalid") }
        assertTrue(vm.uiState.value.loginSuccess)
    }

    @Test fun urlOnlyQrChangesAddressWithoutLoggingIn() = runTest(dispatcher) {
        val vm = model(); runCurrent()
        vm.onQrCodeScanned("""{"server":"https://new.invalid"}"""); runCurrent()
        coVerify(exactly = 1) { settings.setServerUrl("https://new.invalid") }
        coVerify(exactly = 0) { auth.qrLogin(any()) }
        assertFalse(vm.uiState.value.loginSuccess)
    }

    @Test fun tokenWithoutAnyServerFailsWithoutNetworkRequest() = runTest(dispatcher) {
        every { settings.serverUrl } returns flowOf("")
        val vm = model(); runCurrent()
        vm.onQrCodeScanned("""{"token":"fixture-token"}"""); runCurrent()
        coVerify(exactly = 0) { auth.qrLogin(any()) }
        coVerify(exactly = 0) { settings.setServerUrl(any()) }
        assertNotNull(vm.uiState.value.error)
    }

    @Test fun normalLoginPersistsAndSendsVisibleCompany() = runTest(dispatcher) {
        coEvery { auth.login("person@example.invalid", "password", "new-company") } returns Result.success(Unit)
        val vm = model(); runCurrent()
        assertEquals("saved-company", vm.uiState.value.tenantSlug)
        vm.onTenantSlugChange("new-company")
        vm.onEmailChange("person@example.invalid"); vm.onPasswordChange("password")
        vm.onLoginClick(); runCurrent()
        coVerify { settings.setTenantSlug("new-company") }
        coVerify { auth.login("person@example.invalid", "password", "new-company") }
        assertTrue(vm.uiState.value.loginSuccess)
    }

    @Test fun qrCanUpdateCompanyWithoutHardcodedTenant() = runTest(dispatcher) {
        val vm = model(); runCurrent()
        vm.onQrCodeScanned("""{"token":"fixture-token","tenant_slug":"qr-company"}"""); runCurrent()
        coVerify { settings.setTenantSlug("qr-company") }
        assertEquals("qr-company", vm.uiState.value.tenantSlug)
        assertTrue(vm.uiState.value.loginSuccess)
    }
}
