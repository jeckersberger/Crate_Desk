package com.rentflow.scanner.data.api

import androidx.lifecycle.ViewModelStore
import com.rentflow.scanner.data.hardware.*
import com.rentflow.scanner.data.preferences.SettingsDataStore
import com.rentflow.scanner.data.repository.ScannerRepository
import com.rentflow.scanner.data.service.AppUpdateService
import com.rentflow.scanner.ui.scan.ScanViewModel
import com.rentflow.scanner.ui.settings.SettingsViewModel
import io.mockk.*
import kotlinx.coroutines.*
import kotlinx.coroutines.flow.*
import kotlinx.coroutines.test.*
import org.junit.*
import org.junit.Assert.*

@OptIn(ExperimentalCoroutinesApi::class)
class ScannerControlsTest {
    private val dispatcher = StandardTestDispatcher()
    private val store = ViewModelStore()
    @Before fun setup() { Dispatchers.setMain(dispatcher) }
    @After fun cleanup() { store.clear(); unmockkAll(); Dispatchers.resetMain() }

    @Test fun physicalTriggerAndVisibleButtonShareRfidStateAndStopOnLeave() = runTest(dispatcher) {
        val hardware = mockk<HardwareScanner>(relaxed = true)
        val settings = mockk<SettingsDataStore>()
        val tags = MutableSharedFlow<RfidReadEvent>()
        every { hardware.rfidReadEvents } returns tags; every { hardware.barcodeScanEvents } returns emptyFlow()
        every { settings.scanMode } returns flowOf(SettingsDataStore.SCAN_MODE_RFID)
        val trigger = ScannerTriggerOverride()
        val vm = ScanViewModel(mockk<ScannerRepository>(), hardware, settings, mockk<ScanFeedback>(relaxed = true), trigger)
        store.put("scan", vm); runCurrent(); vm.enter()
        vm.toggleRfidScan(); assertTrue(vm.uiState.value.isScanning)
        vm.toggleRfidScan(); assertFalse(vm.uiState.value.isScanning)
        trigger.dispatch(true); trigger.dispatch(true); assertTrue(vm.uiState.value.isScanning)
        tags.emit(RfidReadEvent("AABB", rssi = 100)); tags.emit(RfidReadEvent("AABB", rssi = 80)); runCurrent()
        assertEquals(1, vm.uiState.value.rfidTags.size); assertEquals(80, vm.uiState.value.rfidTags.single().rssi)
        trigger.dispatch(false); assertFalse(vm.uiState.value.isScanning)
        verify(exactly = 2) { hardware.startRfidBulkRead() }
        vm.leave(); assertFalse(trigger.dispatch(true)); assertFalse(vm.uiState.value.isScanning)
        vm.toggleRfidScan(); verify(exactly = 2) { hardware.startRfidBulkRead() }
    }
    @Test fun flightcaseCaptureSelectsScannedArticleKeepsQuantitiesAndStopsAfterLeaving() = runTest(dispatcher) {
        val hardware = mockk<HardwareScanner>(relaxed = true)
        val tags = MutableSharedFlow<RfidReadEvent>()
        every { hardware.rfidReadEvents } returns tags; every { hardware.barcodeScanEvents } returns emptyFlow()
        val repo = mockk<com.rentflow.scanner.data.repository.FlightcaseRepository>()
        val owner = com.rentflow.scanner.data.repository.RfidOwner("https://fixture.invalid", com.rentflow.scanner.data.preferences.QueueOwner("tenant", "actor"))
        val snapshot = FlightcaseSnapshot(FlightcaseHeader("case", "tenant", "Case", "CASE", "", true, 1, "", ""), emptyList(), "", "")
        val draft = com.rentflow.scanner.data.repository.FlightcaseDraft("draft", owner, snapshot, quantities = mapOf("first" to "7"), labels = mapOf("first" to "Erster", "second" to "Zweiter"))
        every { repo.ownerChanges } returns flowOf(owner.server to owner.account)
        coEvery { repo.restore() } returns draft
        coEvery { repo.list(any(), any()) } returns com.rentflow.scanner.data.repository.FlightcasePage(emptyList(), 1, 0)
        val seen = com.rentflow.scanner.data.repository.FlightcaseSeen(FlightcaseObservation("rfid", "AABB", "first"), "identified")
        coEvery { repo.observe("draft", any(), true) } returns draft.copy(seen = listOf(seen))
        val tokens = mockk<com.rentflow.scanner.data.preferences.TokenManager>()
        val role = java.util.Base64.getUrlEncoder().withoutPadding().encodeToString("{\"role\":\"user\"}".toByteArray())
        every { tokens.getAccessToken() } returns "header.$role.signature"
        val trigger = ScannerTriggerOverride()
        val vm = com.rentflow.scanner.ui.flightcases.FlightcaseViewModel(repo, hardware, trigger, tokens)
        store.put("case", vm); runCurrent(); vm.enter(); assertNull(vm.state.value.selected)
        vm.scan("CASE"); runCurrent(); coVerify(exactly = 0) { repo.observe("draft", "CASE", any()) }
        trigger.dispatch(true); assertTrue(vm.state.value.capturing)
        tags.emit(RfidReadEvent("AABB", rssi = 100)); runCurrent()
        tags.emit(RfidReadEvent("CCDD", rssi = 100)); runCurrent()
        assertEquals("first", vm.state.value.selected); assertEquals("7", vm.state.value.draft!!.quantities["first"])
        vm.leave(); tags.emit(RfidReadEvent("EEFF", rssi = 100)); runCurrent()
        assertFalse(vm.state.value.capturing); assertFalse(trigger.dispatch(true))
        coVerify(exactly = 2) { repo.observe("draft", any(), true) }
        verify { hardware.stopRfid(); hardware.closeRfid() }
    }
    @Test fun flightcaseLooksUpUnknownScansAtOnceAndKeepsThemOffline() = runTest(dispatcher) {
        val hardware = mockk<HardwareScanner>(relaxed = true)
        every { hardware.rfidReadEvents } returns emptyFlow(); every { hardware.barcodeScanEvents } returns emptyFlow()
        val repo = mockk<com.rentflow.scanner.data.repository.FlightcaseRepository>()
        val owner = com.rentflow.scanner.data.repository.RfidOwner("https://fixture.invalid", com.rentflow.scanner.data.preferences.QueueOwner("tenant", "actor"))
        val draft = com.rentflow.scanner.data.repository.FlightcaseDraft("draft", owner, FlightcaseSnapshot(FlightcaseHeader("case", "tenant", "Case", "CASE", "", true, 1, "", ""), emptyList(), "", ""))
        fun seen(value: String, id: String?, status: String) = com.rentflow.scanner.data.repository.FlightcaseSeen(FlightcaseObservation("barcode", value, id), status)
        val open = draft.copy(seen = listOf(seen("EXTRA", null, "pending"))); val found = draft.copy(seen = listOf(seen("EXTRA", "extra", "known")))
        every { repo.ownerChanges } returns flowOf(owner.server to owner.account)
        coEvery { repo.restore() } returns draft
        coEvery { repo.list(any(), any()) } returns com.rentflow.scanner.data.repository.FlightcasePage(emptyList(), 1, 0)
        coEvery { repo.observe("draft", "EXTRA", false) } returns open
        coEvery { repo.resolveObservation("draft", open.seen.single().observation.key) } throws java.io.IOException() andThen found
        val tokens = mockk<com.rentflow.scanner.data.preferences.TokenManager>()
        every { tokens.getAccessToken() } returns "header.${java.util.Base64.getUrlEncoder().withoutPadding().encodeToString("{\"role\":\"user\"}".toByteArray())}.signature"
        val vm = com.rentflow.scanner.ui.flightcases.FlightcaseViewModel(repo, hardware, ScannerTriggerOverride(), tokens)
        store.put("lookup", vm); runCurrent(); vm.enter()
        vm.scan("EXTRA"); runCurrent()
        assertEquals("pending", vm.state.value.draft!!.seen.single().status); assertNull(vm.state.value.error)
        vm.scan("EXTRA"); runCurrent()
        assertEquals("extra", vm.state.value.selected)
        val done = vm.state.value.draft!!.copy(id = "done", resolution = mockk { every { outcome } returns "cancelled" })
        coEvery { repo.open(id = any()) } returns done; coEvery { repo.open(barcode = "NEXT") } returns done.copy(id = "next", resolution = null)
        vm.open("x"); runCurrent(); vm.scan("AABB", true); runCurrent(); assertEquals("done", vm.state.value.draft!!.id)
        vm.scan("NEXT"); runCurrent(); assertEquals("next", vm.state.value.draft!!.id)
    }
    @Test fun settingsSaveUsesCapturedValuesDespiteCollectorsEmittingOldValuesDuringWrite() = runTest(dispatcher) {
        val settings = mockk<SettingsDataStore>()
        val update = mockk<AppUpdateService>()
        val urls = MutableStateFlow("https://old.invalid")
        val modes = MutableStateFlow("barcode")
        val timeouts = MutableStateFlow(60)
        every { settings.serverUrl } returns urls; every { settings.scanMode } returns modes
        every { settings.logoutTimeoutMinutes } returns timeouts; every { settings.appearance } returns MutableStateFlow<String?>(null)
        every { update.updateAvailable } returns MutableStateFlow(null); every { update.failure } returns MutableStateFlow(null); every { update.downloadState } returns MutableStateFlow(com.rentflow.scanner.data.service.DownloadState.IDLE)
        val auth = mockk<com.rentflow.scanner.data.repository.AuthRepository>()
        every { auth.logout() } just Runs
        val gate = CompletableDeferred<Unit>()
        coEvery { settings.setServerUrl(any()) } coAnswers { gate.await() }
        coEvery { settings.setScanMode(any()) } just Runs
        coEvery { settings.setLogoutTimeout(any()) } just Runs
        val vm = SettingsViewModel(settings, update, mockk<ServerConnectionProbe>(), auth)
        store.put("settings", vm); runCurrent()
        vm.onServerUrlChange("https://new.invalid"); vm.onScanModeChange("rfid"); vm.onLogoutTimeoutChange(30)
        vm.save(); runCurrent(); assertTrue(vm.uiState.value.isSaving)
        modes.value = "other"; timeouts.value = 120; runCurrent()
        gate.complete(Unit); runCurrent()
        coVerifyOrder { auth.logout(); settings.setServerUrl("https://new.invalid") } // The old login never reaches the new server.
        coVerify { settings.setServerUrl("https://new.invalid"); settings.setScanMode("rfid"); settings.setLogoutTimeout(30) }
        assertEquals("rfid", vm.uiState.value.scanMode); assertEquals(30, vm.uiState.value.logoutTimeoutMinutes)
        assertTrue(vm.uiState.value.saved); assertFalse(vm.uiState.value.isSaving)
    }
}


