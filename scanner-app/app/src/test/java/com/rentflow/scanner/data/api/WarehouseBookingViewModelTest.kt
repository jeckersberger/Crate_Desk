package com.rentflow.scanner.data.api

import androidx.lifecycle.ViewModelStore
import com.google.gson.JsonArray
import com.rentflow.scanner.data.hardware.*
import com.rentflow.scanner.data.preferences.*
import com.rentflow.scanner.data.repository.*
import com.rentflow.scanner.ui.warehouse.WarehouseBookingViewModel
import io.mockk.*
import kotlinx.coroutines.*
import kotlinx.coroutines.flow.*
import kotlinx.coroutines.test.*
import org.junit.*
import org.junit.Assert.*
import java.util.UUID

@OptIn(ExperimentalCoroutinesApi::class)
class WarehouseBookingViewModelTest {
    private val dispatcher = StandardTestDispatcher()
    private val store = ViewModelStore()
    private val repo = mockk<WarehouseBookingRepository>()
    private val hardware = mockk<HardwareScanner>(relaxed = true)
    private val tokens = mockk<TokenManager>()
    private val trigger = ScannerTriggerOverride()
    private val tags = MutableSharedFlow<RfidReadEvent>()
    private val barcodes = MutableSharedFlow<BarcodeScanEvent>()
    private val owner = RfidOwner("https://fixture.invalid", QueueOwner(id(), id()))
    private val owners = MutableStateFlow(owner.server to owner.account)
    private val item = EquipmentDto(id(), "ARTICLE", "Scheinwerfer", rfid_tag = "AABB")
    private val location = StockLocation(id(), owner.account.tenantId, "A-01", null, true)
    private val stock = LocationStock(item.id, 1, 3, 3, 0, 0, 0, 3, 0, emptyList(), true, false, "good", "available", JsonArray())
    private val draft = WarehouseDraft(id(), owner, item, LocationSelection(owner, stock, listOf(location)), quantity = "7", reason = "Eingang")
    private fun id() = UUID.randomUUID().toString()
    @Before fun before() {
        Dispatchers.setMain(dispatcher)
        every { hardware.rfidReadEvents } returns tags; every { hardware.barcodeScanEvents } returns barcodes
        every { hardware.isRfidAvailable() } returns true
        every { repo.ownerChanges } returns owners
        coEvery { repo.owner() } answers { RfidOwner(owners.value.first, owners.value.second) }
        coEvery { repo.drafts() } answers { if (owners.value.first == owner.server) listOf(draft) else emptyList() }
        coEvery { repo.search(any(), any(), any()) } returns WarehouseArticles(emptyList(), 1, 0)
        every { tokens.getAccessToken() } returns "x.${java.util.Base64.getUrlEncoder().withoutPadding().encodeToString("{\"role\":\"user\"}".toByteArray())}.x"
    }
    @After fun after() { store.clear(); Dispatchers.resetMain(); unmockkAll() }
    private fun vm() = WarehouseBookingViewModel(repo, hardware, trigger, tokens).also { store.put("warehouse", it) }
    @Test fun repeatedAndMultipleTagsOnlyOfferCandidatesNeverSelectOrChangeQuantity() = runTest(dispatcher) {
        val other = item.copy(id = id(), name = "Kabel", rfid_tag = "CCDD")
        coEvery { repo.identify("AABB", true, owner) } returns WarehouseIdentity(item)
        coEvery { repo.identify("CCDD", true, owner) } returns WarehouseIdentity(other)
        val vm = vm(); runCurrent(); vm.enter(); trigger.dispatch(true)
        tags.emit(RfidReadEvent("aabb", rssi = 100)); runCurrent()
        tags.emit(RfidReadEvent("AABB", rssi = 80)); tags.emit(RfidReadEvent("CCDD", rssi = 90)); runCurrent()
        assertEquals(2, vm.state.value.candidates.size); assertNull(vm.state.value.selected)
        assertEquals("7", vm.state.value.drafts.single().quantity)
        coVerify(exactly = 1) { repo.identify("AABB", true, owner) }
        coVerify(exactly = 0) { repo.select(any(), any()); repo.freeze(any()); repo.submit(any()) }
        vm.leave(); assertFalse(trigger.dispatch(true)); assertFalse(vm.state.value.capturing)
        tags.emit(RfidReadEvent("EEFF", rssi = 100)); runCurrent()
        coVerify(exactly = 0) { repo.identify("EEFF", any(), any()) }
    }
    @Test fun scannedArticleBarcodeOpensItsDraftAndCloseReturnsToTheChoice() = runTest(dispatcher) {
        coEvery { repo.identify("ARTICLE", false, owner) } returns WarehouseIdentity(item)
        coEvery { repo.select(item, owner) } returns draft
        val vm = vm(); runCurrent(); vm.enter(); barcodes.emit(BarcodeScanEvent("ARTICLE", "")); runCurrent()
        assertEquals(draft.id, vm.state.value.selected!!.id)
        vm.close(); assertNull(vm.state.value.selected); assertEquals(1, vm.state.value.drafts.size)
        barcodes.emit(BarcodeScanEvent("ARTICLE", "")); runCurrent()
        assertEquals(draft.id, vm.state.value.selected!!.id); coVerify(exactly = 0) { repo.submit(any()) }
    }
    @Test fun offlineRecognisedBarcodeOnlyOffersTheArticle() = runTest(dispatcher) {
        coEvery { repo.identify("ARTICLE", false, owner) } returns WarehouseIdentity(item, cached = true)
        val vm = vm(); runCurrent(); vm.enter(); barcodes.emit(BarcodeScanEvent("ARTICLE", "")); runCurrent()
        assertNull(vm.state.value.selected); assertEquals(1, vm.state.value.candidates.size)
    }
    @Test fun damageSuggestsTheOnlyPlaceButNeverAReason() = runTest(dispatcher) {
        val fresh = draft.copy(reason = RECEIVE_REASON)
        coEvery { repo.drafts() } returns listOf(fresh)
        coEvery { repo.edit(any(), any(), any(), any(), any(), any(), any(), any()) } answers {
            fresh.copy(action = arg(1), location = arg(2), locationChosen = arg(3), condition = arg(5), reason = arg(6)) }
        val vm = vm(); runCurrent(); vm.open(draft.id); vm.action("block_stock"); runCurrent()
        val damage = vm.state.value.selected!!
        assertEquals("damaged", damage.condition); assertEquals("", damage.reason); assertTrue(damage.locationChosen); assertNull(damage.location)
        vm.action("receive_stock"); runCurrent()
        assertEquals("good", vm.state.value.selected!!.condition); assertEquals(RECEIVE_REASON, vm.state.value.selected!!.reason)
    }
    @Test fun locationBarcodeChangesOnlySelectedDraftLocation() = runTest(dispatcher) {
        coEvery { repo.edit(draft.id, draft.action, location.id, true, draft.quantity, draft.condition, draft.reason, draft.reference) } returns draft.copy(location = location.id, locationChosen = true)
        val vm = vm(); runCurrent(); vm.enter(); vm.open(draft.id)
        barcodes.emit(BarcodeScanEvent("loc:${location.id}", "QR")); runCurrent()
        assertEquals(location.id, vm.state.value.selected!!.location); assertEquals("7", vm.state.value.selected!!.quantity)
        coVerify(exactly = 0) { repo.identify(any(), any(), any()); repo.submit(any()) }
    }
    @Test fun offlineColdOpenKeepsSavedDraftAndNetworkErrorIsNotZeroStock() = runTest(dispatcher) {
        coEvery { repo.search(any(), any(), any()) } throws java.io.IOException("offline")
        val vm = vm(); runCurrent(); vm.open(draft.id)
        assertEquals(3L, vm.state.value.selected!!.selection.stock.quantity_available)
        assertEquals("7", vm.state.value.selected!!.quantity)
        assertTrue(vm.state.value.error == null) // Opening local work clears only the search error.
        coVerify(exactly = 0) { repo.select(any(), any()); repo.submit(any()) }
    }
    @Test fun ownerChangeClearsPrivateRowsAndRejectsLateSearchAndScannerResponses() = runTest(dispatcher) {
        val gate = CompletableDeferred<Unit>()
        coEvery { repo.identify("AABB", true, owner) } coAnswers { gate.await(); WarehouseIdentity(item) }
        coEvery { repo.search("old", 1, owner) } coAnswers { gate.await(); WarehouseArticles(listOf(item), 1, 1) }
        val vm = vm(); runCurrent(); vm.enter(); vm.start(); vm.search("old"); tags.emit(RfidReadEvent("AABB", rssi = 1)); runCurrent()
        owners.value = "https://other.invalid" to owner.account; runCurrent(); gate.complete(Unit); runCurrent()
        assertTrue(vm.state.value.drafts.isEmpty()); assertTrue(vm.state.value.candidates.isEmpty())
        assertTrue(vm.state.value.articles!!.items.isEmpty()); assertFalse(vm.state.value.capturing)
    }
    @Test fun unknownIdentifierAndNetworkFailureRemainDistinctAndNeverCreateDrafts() = runTest(dispatcher) {
        coEvery { repo.identify("UNKNOWN", false, owner) } throws IdentifierNotFound()
        coEvery { repo.identify("OFFLINE", false, owner) } throws java.io.IOException("offline")
        val vm = vm(); runCurrent(); vm.enter(); vm.scan("UNKNOWN"); vm.scan("OFFLINE"); runCurrent()
        assertEquals("Kennung ist nicht zugeordnet", vm.state.value.scanErrors["false:UNKNOWN"])
        assertTrue(vm.state.value.scanErrors["false:OFFLINE"]!!.contains("Server nicht erreichbar"))
        assertNull(vm.state.value.selected); assertTrue(vm.state.value.candidates.isEmpty())
    }
    @Test fun fastMultiFieldTypingIsImmediateOldSaveCannotRevertAndFreezeWaitsForLastVisibleValues() = runTest(dispatcher) {
        var durable = draft
        val firstSave = CompletableDeferred<Unit>(); val lastSave = CompletableDeferred<Unit>(); var saves = 0
        coEvery { repo.drafts() } answers { listOf(durable) }
        coEvery { repo.edit(any(), any(), any(), any(), any(), any(), any(), any()) } coAnswers {
            val requested = durable.copy(action = arg(1), location = arg(2), locationChosen = arg(3),
                quantity = arg(4), condition = arg(5), reason = arg(6), reference = arg(7))
            saves++; if (saves == 1) firstSave.await() else lastSave.await()
            durable = requested; requested
        }
        val vm = vm(); runCurrent(); vm.open(draft.id)
        vm.reference("T"); assertEquals("T", vm.state.value.selected!!.reference); runCurrent()
        for (letter in "EST-UI-2314") {
            vm.reference(vm.state.value.selected!!.reference + letter)
        }
        vm.reason("")
        for (letter in "Testlieferung_per_USB") vm.reason(vm.state.value.selected!!.reason + letter)
        vm.quantity("2"); vm.location(null)
        assertEquals("TEST-UI-2314", vm.state.value.selected!!.reference)
        assertEquals("Testlieferung_per_USB", vm.state.value.selected!!.reason)
        firstSave.complete(Unit); runCurrent()
        assertEquals("TEST-UI-2314", vm.state.value.selected!!.reference)
        assertEquals("Testlieferung_per_USB", vm.state.value.selected!!.reason)
        coEvery { repo.freeze(draft.id) } coAnswers {
            assertEquals("TEST-UI-2314", durable.reference); assertEquals("Testlieferung_per_USB", durable.reason)
            assertEquals("2", durable.quantity); assertTrue(durable.locationChosen)
            durable = durable.copy(command = WarehouseCommand(id(), durable.action, 1, null, 2, durable.condition, durable.reason, durable.reference))
            durable
        }
        coEvery { repo.submit(draft.id) } throws java.io.IOException("offline")
        vm.submit(); runCurrent(); coVerify(exactly = 0) { repo.freeze(any()); repo.submit(any()) }
        lastSave.complete(Unit); runCurrent()
        coVerify(exactly = 1) { repo.freeze(draft.id); repo.submit(draft.id) }
        assertEquals("TEST-UI-2314", vm.state.value.selected!!.command!!.reference)
        assertTrue(vm.state.value.unsavedDrafts.isEmpty())
    }
    @Test fun failedInputSaveKeepsVisibleTextAndPreventsFreezeUntilDurablySaved() = runTest(dispatcher) {
        coEvery { repo.edit(any(), any(), any(), any(), any(), any(), any(), any()) } throws IllegalStateException("Speicher voll")
        val vm = vm(); runCurrent(); vm.open(draft.id); vm.reason("Vollständiger neuer Grund"); runCurrent()
        assertEquals("Vollständiger neuer Grund", vm.state.value.selected!!.reason)
        assertTrue(draft.id in vm.state.value.unsavedDrafts)
        vm.submit(); runCurrent()
        coVerify(exactly = 0) { repo.freeze(any()); repo.submit(any()) }
        assertEquals("Vollständiger neuer Grund", vm.state.value.selected!!.reason)
        coEvery { repo.edit(any(), any(), any(), any(), any(), any(), any(), any()) } returns draft.copy(reason = "Vollständiger neuer Grund")
        vm.saveInputs(); runCurrent(); assertTrue(vm.state.value.unsavedDrafts.isEmpty())
    }
}
