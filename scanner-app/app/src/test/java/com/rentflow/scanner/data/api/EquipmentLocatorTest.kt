package com.rentflow.scanner.data.api

import androidx.lifecycle.SavedStateHandle
import androidx.lifecycle.ViewModelStore
import com.rentflow.scanner.data.hardware.*
import com.rentflow.scanner.data.repository.*
import com.rentflow.scanner.domain.model.*
import com.rentflow.scanner.ui.equipment.EquipmentDetailViewModel
import io.mockk.*
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.*
import org.junit.*
import org.junit.Assert.*

@OptIn(kotlinx.coroutines.ExperimentalCoroutinesApi::class)
class EquipmentLocatorTest {
    private val dispatcher = StandardTestDispatcher()
    private val store = ViewModelStore()
    private val hardware = mockk<HardwareScanner>(relaxed = true)
    private val repository = mockk<ScannerRepository>()
    private val stocks = mockk<LocationStockRepository>(relaxed = true)
    private val trigger = ScannerTriggerOverride()
    private val events = MutableSharedFlow<RfidReadEvent>(extraBufferCapacity = 8)
    @Before fun before() {
        Dispatchers.setMain(dispatcher)
        every { hardware.rfidReadEvents } returns events
        every { hardware.isRfidAvailable() } returns true
        coEvery { repository.historyById(any()) } returns Result.success(emptyList())
        coEvery { stocks.select(any()) } throws IllegalStateException("Stock not required for locator")
    }
    @After fun after() { store.clear(); Dispatchers.resetMain(); unmockkAll() }
    private fun vm(tag: String? = " AAbb "): EquipmentDetailViewModel {
        coEvery { repository.equipmentById(any()) } returns Result.success(
            Equipment("equipment", "barcode", "Article", "", EquipmentStatus.AVAILABLE, null, null, rfidTag = tag, imageUrl = null))
        return EquipmentDetailViewModel(SavedStateHandle(mapOf("equipmentId" to "equipment")), repository, stocks, mockk(relaxed = true), hardware, trigger)
            .also { store.put("locator", it) }
    }
    @Test fun foreignTagsNeverProduceSignalAndTargetExpiresWithoutForeignRefresh() = runTest(dispatcher) {
        val vm = vm(); runCurrent(); vm.enter(); runCurrent(); vm.startLocating()
        events.emit(RfidReadEvent("CCDD", rssi = 100)); runCurrent()
        assertNull(vm.uiState.value.rssiValue)
        events.emit(RfidReadEvent("aabb", rssi = 100)); runCurrent()
        assertEquals(100, vm.uiState.value.rssiValue)
        advanceTimeBy(1500); events.emit(RfidReadEvent("CCDD", rssi = 120)); runCurrent()
        advanceTimeBy(500); runCurrent(); assertNull(vm.uiState.value.rssiValue)
        assertTrue(vm.uiState.value.isLocating)
    }
    @Test fun collectorIsReadyForImmediateStartCallbackAndDuplicateStartIsIgnored() = runTest(dispatcher) {
        val vm = vm(); runCurrent(); vm.enter(); runCurrent()
        every { hardware.startRfidBulkRead() } answers { assertEquals(1, events.subscriptionCount.value); events.tryEmit(RfidReadEvent("AABB", rssi = 42)); Unit }
        vm.startLocating(); vm.startLocating(); trigger.dispatch(true); runCurrent()
        assertEquals(42, vm.uiState.value.rssiValue)
        verify(exactly = 1) { hardware.startRfidBulkRead() }
    }
    @Test fun stopBackgroundAndRestartClearOldSignalAndOldExpiryCannotClearNewHit() = runTest(dispatcher) {
        val vm = vm(); runCurrent(); vm.enter(); runCurrent(); trigger.dispatch(true)
        events.emit(RfidReadEvent("AABB", rssi = 90)); runCurrent(); advanceTimeBy(1000)
        trigger.dispatch(false); assertFalse(vm.uiState.value.isLocating); assertNull(vm.uiState.value.rssiValue)
        vm.startLocating(); events.emit(RfidReadEvent("AABB", rssi = 12)); runCurrent()
        advanceTimeBy(1000); runCurrent(); assertEquals(12, vm.uiState.value.rssiValue)
        vm.stopHardware(); assertFalse(trigger.dispatch(true)); events.emit(RfidReadEvent("AABB", rssi = 100)); runCurrent()
        assertNull(vm.uiState.value.rssiValue); assertFalse(vm.uiState.value.isLocating)
        vm.startLocating(); verify(exactly = 2) { hardware.startRfidBulkRead() }
        verify { hardware.closeRfid() }
    }
    @Test fun missingOrMalformedTargetNeverStartsHardware() = runTest(dispatcher) {
        for (tag in listOf(null, "", "ABC", "NOT-EPC")) {
            val vm = vm(tag); runCurrent(); vm.enter(); runCurrent(); vm.startLocating()
            assertFalse(vm.uiState.value.isLocating); assertNotNull(vm.uiState.value.locatorError)
            vm.stopHardware()
        }
        verify(exactly = 0) { hardware.startRfidBulkRead(); hardware.isRfidAvailable() }
    }
    @Test fun unavailableReaderAndThrownStartFailureAreVisibleAndLeaveNoCollector() = runTest(dispatcher) {
        val vm = vm(); runCurrent(); vm.enter(); runCurrent()
        every { hardware.isRfidAvailable() } returns false
        vm.startLocating(); assertFalse(vm.uiState.value.isLocating); assertNotNull(vm.uiState.value.locatorError)
        every { hardware.isRfidAvailable() } returns true
        every { hardware.startRfidBulkRead() } throws IllegalStateException("Reader failed")
        vm.startLocating(); runCurrent()
        assertEquals("Reader failed", vm.uiState.value.locatorError); assertFalse(vm.uiState.value.isLocating)
        assertEquals(0, events.subscriptionCount.value)
    }
    @Test fun returningFromAssignmentReloadsTargetAndOldTagNoLongerMatches() = runTest(dispatcher) {
        val vm = vm(); vm.enter(); runCurrent(); vm.startLocating()
        events.emit(RfidReadEvent("AABB", rssi = 9)); runCurrent()
        val changed = vm.uiState.value.equipment!!.copy(rfidTag = "CCDD")
        vm.stopHardware()
        coEvery { repository.equipmentById(any()) } returns Result.success(changed)
        vm.enter(); vm.startLocating(); assertFalse(vm.uiState.value.isLocating)
        runCurrent(); vm.startLocating()
        events.emit(RfidReadEvent("AABB", rssi = 100)); runCurrent(); assertNull(vm.uiState.value.rssiValue)
        events.emit(RfidReadEvent("CCDD", rssi = 4)); runCurrent(); assertEquals(4, vm.uiState.value.rssiValue)
    }
    @Test fun reloadFailureCannotUsePreviouslyLoadedTag() = runTest(dispatcher) {
        val vm = vm(); vm.enter(); runCurrent(); vm.stopHardware()
        coEvery { repository.equipmentById(any()) } returns Result.failure(java.io.IOException("offline"))
        vm.enter(); runCurrent(); vm.startLocating()
        assertFalse(vm.uiState.value.isLocating); assertNotNull(vm.uiState.value.locatorError)
        verify(exactly = 0) { hardware.startRfidBulkRead() }
    }
    @Test fun lateReloadAfterBackgroundCannotRestoreTargetOrStartReader() = runTest(dispatcher) {
        val vm = vm(); vm.enter(); runCurrent(); val equipment = vm.uiState.value.equipment!!
        vm.stopHardware()
        val gate = kotlinx.coroutines.CompletableDeferred<Unit>()
        coEvery { repository.equipmentById(any()) } coAnswers {
            kotlinx.coroutines.withContext(kotlinx.coroutines.NonCancellable) { gate.await() }
            Result.success(equipment.copy(rfidTag = "CCDD"))
        }
        vm.enter(); runCurrent(); vm.stopHardware(); gate.complete(Unit); runCurrent()
        vm.startLocating(); assertFalse(vm.uiState.value.isLocating)
        assertEquals(equipment.rfidTag, vm.uiState.value.equipment!!.rfidTag)
        verify(exactly = 0) { hardware.startRfidBulkRead() }
    }
}
