package com.rentflow.scanner.ui.rfidassign

import androidx.lifecycle.ViewModelStore
import com.rentflow.scanner.data.api.RfidSnapshot
import com.rentflow.scanner.data.hardware.*
import com.rentflow.scanner.data.preferences.QueueOwner
import com.rentflow.scanner.data.repository.*
import com.rentflow.scanner.domain.model.*
import io.mockk.*
import kotlinx.coroutines.*
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.*
import org.junit.*
import org.junit.Assert.*

@OptIn(ExperimentalCoroutinesApi::class)
class RfidSelectionTest {
    private val dispatcher = StandardTestDispatcher()
    private val repository = mockk<RfidRepository>()
    private val hardware = mockk<HardwareScanner>(relaxed = true)
    private val tags = MutableSharedFlow<RfidReadEvent>()
    private val store = ViewModelStore()
    private val trigger = ScannerTriggerOverride(); private val barcodes = MutableSharedFlow<BarcodeScanEvent>()
    private val equipment = Equipment("eq", "", "Equipment", "", EquipmentStatus.AVAILABLE, null, null, rfidTag = null, imageUrl = null)
    private val selected = RfidSelection(RfidOwner("http://fixture.invalid", QueueOwner("tenant", "user")), RfidSnapshot("eq", 0, null), "Equipment")
    @Before fun setup() {
        Dispatchers.setMain(dispatcher)
        every { hardware.rfidReadEvents } returns tags; every { hardware.barcodeScanEvents } returns barcodes
        every { repository.pending() } returns null
        coEvery { repository.list(any(), any()) } returns listOf(equipment)
        coEvery { repository.select(equipment) } returns selected
    }
    @After fun cleanup() { store.clear(); Dispatchers.resetMain() }
    @Test fun nineTagsNeverWriteUntilExplicitSelectionAndConfirmationThenStop() = runTest(dispatcher) {
        val vm = RfidAssignViewModel(repository, hardware, trigger); store.put("pair", vm)
        runCurrent(); vm.select(equipment); runCurrent(); vm.start()
        repeat(9) { tags.emit(RfidReadEvent("AB0$it", "DIFFERENT-TID", -45)); runCurrent() }
        tags.emit(RfidReadEvent("AB00", "", -40)); runCurrent()
        assertEquals(9, vm.uiState.value.tags.size)
        assertEquals(2, vm.uiState.value.tags.first { it.epc == "AB00" }.count)
        assertNull(vm.uiState.value.selectedEpc)
        assertNull(vm.confirmation()); runCurrent()
        coVerify(exactly = 0) { repository.confirm(any(), any(), any()) }
        vm.selectTag("AB03"); vm.reason("Physical asset checked")
        val response = CompletableDeferred<RfidVerified>()
        coEvery { repository.confirm(selected, "AB03", "Physical asset checked") } coAnswers { response.await() }
        val frozen = vm.confirmation()!!
        vm.confirm(frozen); vm.confirm(frozen); runCurrent()
        coVerify(exactly = 1) { repository.confirm(selected, "AB03", "Physical asset checked") }
        assertEquals(0, tags.subscriptionCount.value)
        response.complete(RfidVerified(selected.snapshot.copy(rfid_revision = 1, rfid_tag = "AB03"), true)); runCurrent()
        assertNull(vm.uiState.value.selection); vm.select(equipment); runCurrent()
        vm.start(); assertEquals(1, tags.subscriptionCount.value)
        vm.stop(); runCurrent(); assertEquals(0, tags.subscriptionCount.value)
        vm.start(); store.clear(); runCurrent(); assertEquals(0, tags.subscriptionCount.value)
        verify { hardware.stopRfid(); hardware.closeRfid() }
        coVerify(exactly = 0) { hardware.readTid(any()) }
    }
    @Test fun confirmationKeepsDisplayedEquipmentEpcRevisionAndReason() = runTest(dispatcher) {
        val vm = RfidAssignViewModel(repository, hardware, trigger); store.put("frozen", vm)
        runCurrent(); vm.select(equipment); runCurrent(); vm.start()
        tags.emit(RfidReadEvent("AB12", "", -40)); runCurrent()
        vm.selectTag("AB12"); vm.reason("original reason")
        val frozen = vm.confirmation()!!
        val other = equipment.copy(id = "other", name = "Other")
        coEvery { repository.select(other) } returns selected.copy(snapshot = RfidSnapshot("other", 99, null), name = "Other")
        vm.select(other); runCurrent(); vm.start()
        tags.emit(RfidReadEvent("CD34", "", -30)); runCurrent()
        vm.selectTag("CD34"); vm.reason("changed reason")
        coEvery { repository.confirm(selected, "AB12", "original reason") } returns RfidVerified(selected.snapshot.copy(rfid_revision = 1, rfid_tag = "AB12"), true)
        vm.confirm(frozen); runCurrent()
        coVerify(exactly = 1) { repository.confirm(selected, "AB12", "original reason") }
        coVerify(exactly = 0) { repository.confirm(any(), "CD34", any()) }
    }
    @Test fun triggerScansTheArticleFirstAndThenItsTagAndOffersTheTagReadBefore() = runTest(dispatcher) {
        val coded = equipment.copy(barcode = "CD-1"); coEvery { repository.resolve("CD-1", "barcode") } returns coded
        coEvery { repository.select(coded) } returns selected
        val vm = RfidAssignViewModel(repository, hardware, trigger); store.put("trigger", vm); runCurrent(); vm.enter("ab12"); runCurrent()
        trigger.dispatch(true); verify(exactly = 1) { hardware.startBarcodeScan() }; verify(exactly = 0) { hardware.startRfidBulkRead() }
        trigger.dispatch(false); barcodes.emit(BarcodeScanEvent("CD-1", "")); runCurrent()
        assertEquals(selected, vm.uiState.value.selection); assertEquals("AB12", vm.uiState.value.selectedEpc); assertEquals("Erstzuordnung", vm.uiState.value.reason)
        trigger.dispatch(true); verify(exactly = 1) { hardware.startRfidBulkRead() }; runCurrent()
        tags.emit(RfidReadEvent("CD34", "", 90)); runCurrent(); trigger.dispatch(false)
        assertEquals("CD34", vm.uiState.value.tags.first().epc); vm.leave(); assertFalse(trigger.dispatch(true))
    }
    @Test fun untaggedListContinuesWithTheNextDeviceAfterEachConfirmedAssignment() = runTest(dispatcher) {
        val next = equipment.copy(id = "next", name = "Next"); val last = equipment.copy(id = "last", name = "Last")
        coEvery { repository.untagged("", 1) } returns UntaggedDevices(listOf(equipment, next), 4)
        coEvery { repository.untagged("", 4) } returns UntaggedDevices(listOf(last), null)
        val vm = RfidAssignViewModel(repository, hardware, trigger); store.put("untagged", vm); runCurrent()
        vm.showUntagged(true); runCurrent(); vm.moreUntagged(); runCurrent()
        assertEquals(listOf("eq", "next", "last"), vm.uiState.value.equipmentList.map { it.id }); assertNull(vm.uiState.value.nextUntagged)
        vm.select(equipment); runCurrent(); vm.start(); tags.emit(RfidReadEvent("AB12", "", -40)); runCurrent()
        // Reading one tag alone chooses and writes nothing.
        assertNull(vm.uiState.value.selectedEpc); coVerify(exactly = 0) { repository.confirm(any(), any(), any()) }
        vm.selectTag("AB12")
        coEvery { repository.confirm(selected, "AB12", any()) } returns RfidVerified(selected.snapshot.copy(rfid_revision = 1, rfid_tag = "AB12"), true)
        vm.confirm(vm.confirmation()!!); runCurrent()
        assertNull(vm.uiState.value.selection)
        assertEquals(listOf("next", "last"), vm.uiState.value.equipmentList.map { it.id })
        coVerify(exactly = 1) { repository.untagged("", 1) }
    }
}
