package com.rentflow.scanner.data.api

import androidx.lifecycle.ViewModelStore
import com.google.gson.JsonArray
import com.rentflow.scanner.data.hardware.*
import com.rentflow.scanner.data.preferences.*
import com.rentflow.scanner.data.repository.*
import com.rentflow.scanner.ui.inventory.*
import io.mockk.*
import kotlinx.coroutines.*
import kotlinx.coroutines.flow.emptyFlow
import kotlinx.coroutines.test.*
import org.junit.*
import org.junit.Assert.*
import java.util.Base64
import java.util.UUID

@OptIn(ExperimentalCoroutinesApi::class)
class CountViewModelTest {
    private val dispatcher = StandardTestDispatcher()
    private val repository = mockk<StockCountRepository>()
    private val hardware = mockk<HardwareScanner>(relaxed = true)
    private val tokens = mockk<TokenManager>()
    private val feedback = mockk<ScanFeedback>(relaxed = true)
    private val store = ViewModelStore()
    private val eq = UUID.randomUUID().toString()
    private val tenant = UUID.randomUUID().toString()
    private val actor = UUID.randomUUID().toString()
    private val time = "2026-09-28T12:00:00Z"
    private val line = CountLine(eq, null, 1, 2, 0, null, null, null, null, "")
    private val stock = LocationStock(eq, 1, 2, 2, 0, 0, 0, 2, 0, emptyList(), true, false, "good", "available", JsonArray())
    private val detail = CountDetail(CountHeader(tenant, UUID.randomUUID().toString(), "in_progress", 1, listOf(null), "all", 1, 1, 0, actor, time, null, null, ""),
        listOf(CountEquipment(eq, "Blank barcode", "", time, stock)), listOf(line), null)
    private val workspace = CountWorkspace(RfidOwner("https://fixture.invalid", QueueOwner(tenant, actor)), detail, emptyList())
    private var saved = workspace
    @Before fun setup() {
        Dispatchers.setMain(dispatcher)
        every { hardware.barcodeScanEvents } returns emptyFlow()
        every { hardware.rfidReadEvents } returns emptyFlow()
        every { tokens.getAccessToken() } returns "x.${Base64.getUrlEncoder().withoutPadding().encodeToString("{\"role\":\"manager\"}".toByteArray())}.x"
        every { repository.ownerChanges } returns emptyFlow()
        coEvery { repository.restore() } answers { saved }
        coEvery { repository.pendingStart() } returns null
        coEvery { repository.list() } returns listOf(detail.check)
        coEvery { repository.updateCapture(any(), any()) } coAnswers { saved = secondArg<(CountWorkspace) -> CountWorkspace>()(saved); saved }

    }
    @After fun cleanup() { store.clear(); Dispatchers.resetMain() }
    private fun vm() = InventoryViewModel(repository, hardware, feedback, tokens).also { store.put("count", it) }
    @Test fun rfidWithoutExplicitPhaseNeverSelectsOrAddsPieces() = runTest(dispatcher) {
        val vm = vm(); runCurrent(); vm.scan("AABB", true); runCurrent()
        assertNull(vm.uiState.value.selectedKey)
        coVerify(exactly = 0) { repository.resolve(any(), any()); repository.measure(any(), any(), any(), any()) }
        store.clear(); verify { hardware.stopRfid(); hardware.closeRfid() }
    }
    @Test fun explicitZeroAndSurplusSaveAbsoluteValues() = runTest(dispatcher) {
        coEvery { repository.measure(line.key, 0, 9, "") } returns workspace
        val vm = vm(); runCurrent(); vm.select(line.key); vm.available("0"); vm.blocked("9")
        vm.save(); runCurrent()
        coVerify(exactly = 1) { repository.measure(line.key, 0, 9, "") }
    }
    @Test fun unknownAndNetworkFailuresStayDistinctWithoutPlaceholderRows() = runTest(dispatcher) {
        val vm = vm(); runCurrent()
        coEvery { repository.resolve("missing", false) } throws IdentifierNotFound()
        vm.scan("missing"); runCurrent(); assertTrue(vm.uiState.value.error!!.contains("nicht zugeordnet"))
        coEvery { repository.resolve("offline", false) } throws java.io.IOException("offline")
        vm.scan("offline"); runCurrent(); assertEquals("Server nicht erreichbar. Lokale Zählwerte bleiben gespeichert.", vm.uiState.value.error)
        assertEquals(1, vm.uiState.value.workspace!!.detail.lines.size); assertNull(vm.uiState.value.selectedKey)
    }
    @Test fun employeeCanMeasureButCannotApprove() = runTest(dispatcher) {
        every { tokens.getAccessToken() } returns "x.${Base64.getUrlEncoder().withoutPadding().encodeToString("{\"role\":\"user\"}".toByteArray())}.x"
        val vm = vm(); runCurrent()
        assertTrue(vm.uiState.value.canMeasure); assertFalse(vm.uiState.value.canManage)
        vm.manage("cancel", "reason"); runCurrent()
        coVerify(exactly = 0) { repository.management(any(), any(), any()) }
    }
    @Test fun alternatingCaptureNeverMovesEditorOrErasesPhysicalQuantityDraft() = runTest(dispatcher) {
        val other = UUID.randomUUID().toString()
        saved = workspace.copy(detail = detail.copy(equipment = listOf(detail.equipment.single().copy(rfid = RfidSnapshot(eq, 1, "AABB")),
            detail.equipment.single().copy(equipment_id = other, rfid = RfidSnapshot(other, 1, "CCDD")))),
            capture = CountCapture(locationChosen = true, stockClass = "available"))
        val vm = vm(); runCurrent(); vm.select(line.key); vm.available("9"); runCurrent()
        vm.startCapture(); runCurrent(); vm.scan("AABB", true); vm.scan("CCDD", true); runCurrent(); vm.scan("AABB", true); runCurrent()
        assertEquals(line.key, vm.uiState.value.selectedKey); assertEquals("9", vm.uiState.value.available)
        assertEquals(2, saved.captureState.observations.size); assertEquals("9", saved.captureState.drafts[line.key]!!.available)
        coVerify(exactly = 0) { repository.measure(any(), any(), any(), any()); repository.resolve(any(), any()) }
        vm.stopHardware(); vm.scan("EEFF", true); runCurrent(); assertEquals(2, saved.captureState.observations.size)
    }

    @Test fun offlineRestoreAndRetryKeepDraftAndPendingCommandWithGermanGuidance() = runTest(dispatcher) {
        val command = CountCommand(UUID.randomUUID().toString(), "measure", 1, eq, null, 6, 0)
        saved = workspace.copy(pending = listOf(PendingCountCommand(command, attempted = true)),
            capture = CountCapture(selectedKey = line.key, drafts = mapOf(line.key to CountDraft("6", "0", command.operation_id))))
        coEvery { repository.list() } throws java.net.ConnectException("Failed to connect to /127.0.0.1:18080")
        coEvery { repository.sync() } throws java.net.SocketTimeoutException("timeout")
        val vm = vm(); runCurrent()
        assertEquals("Server nicht erreichbar. Lokale Zählwerte bleiben gespeichert.", vm.uiState.value.error)
        assertEquals("6", vm.uiState.value.available); assertEquals("0", vm.uiState.value.blocked)
        assertEquals(command, vm.uiState.value.workspace!!.pending.single().command)
        vm.sync(); runCurrent()
        assertEquals("Server nicht erreichbar. Lokale Zählwerte bleiben gespeichert.", vm.uiState.value.error)
        assertEquals(saved, vm.uiState.value.workspace); assertFalse(vm.uiState.value.isLoading)
        coEvery { repository.sync() } throws IllegalArgumentException("Bestätigungsbeleg passt nicht zum Auftrag")
        vm.sync(); runCurrent()
        assertEquals("Bestätigungsbeleg passt nicht zum Auftrag", vm.uiState.value.error)
        assertEquals(command, vm.uiState.value.workspace!!.pending.single().command)
    }

    @Test fun subsetSelectionSurvivesPagesAndSearchButStaleResponsesAndOwnerSwitchCannotRestoreIt() = runTest(dispatcher) {
        val changes = kotlinx.coroutines.flow.MutableSharedFlow<Pair<String, QueueOwner?>>()
        every { repository.ownerChanges } returns changes
        coEvery { repository.selectionOwner() } returns workspace.owner
        coEvery { repository.catalog() } returns emptyList()
        val old = CompletableDeferred<CountArticlePage>()
        val first = EquipmentDto(eq, name = "Erster Artikel")
        val other = EquipmentDto(UUID.randomUUID().toString(), name = "Zweiter Artikel")
        coEvery { repository.searchArticles("", 1, workspace.owner) } returns CountArticlePage(workspace.owner, listOf(first), 1, 51)
        coEvery { repository.searchArticles("", 2, workspace.owner) } returns CountArticlePage(workspace.owner, listOf(other), 2, 51)
        coEvery { repository.searchArticles("alt", 1, workspace.owner) } coAnswers { old.await() }
        coEvery { repository.searchArticles("neu", 1, workspace.owner) } returns CountArticlePage(workspace.owner, listOf(other), 1, 1)
        val vm = vm(); runCurrent(); vm.beginStart(); runCurrent(); vm.subset(true); runCurrent()
        vm.toggleArticle(first); vm.searchArticles("", 2); runCurrent()
        assertEquals(first, vm.uiState.value.startSelection!!.selected[eq])
        vm.searchArticles("alt"); runCurrent(); vm.searchArticles("neu"); runCurrent()
        old.complete(CountArticlePage(workspace.owner, listOf(first), 1, 1)); runCurrent()
        assertEquals(listOf(other), vm.uiState.value.startSelection!!.result!!.items)
        vm.toggleArticle(first); assertTrue(vm.uiState.value.startSelection!!.selected.isEmpty())
        vm.toggleArticle(other)
        changes.emit("https://other.invalid" to QueueOwner(tenant, UUID.randomUUID().toString())); runCurrent()
        assertNull(vm.uiState.value.startSelection)
        vm.submitStart(); runCurrent()
        coVerify(exactly = 0) { repository.start(any(), any(), any(), any()) }
    }

}
