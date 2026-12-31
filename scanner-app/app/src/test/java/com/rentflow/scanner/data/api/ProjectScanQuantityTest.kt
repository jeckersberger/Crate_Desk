package com.rentflow.scanner.data.api

import android.content.Context
import androidx.lifecycle.ViewModelStore
import com.rentflow.scanner.data.hardware.HardwareScanner
import com.rentflow.scanner.data.hardware.RfidReadEvent
import com.rentflow.scanner.data.hardware.ScanFeedback
import com.rentflow.scanner.data.preferences.SettingsDataStore
import com.rentflow.scanner.data.repository.*
import com.rentflow.scanner.data.preferences.QueueOwner
import com.google.gson.JsonArray
import com.rentflow.scanner.data.repository.ProjectRepository
import com.rentflow.scanner.data.repository.ScannerRepository
import com.rentflow.scanner.domain.model.*
import com.rentflow.scanner.ui.checkout.CheckOutViewModel
import com.rentflow.scanner.ui.checkin.CheckInViewModel
import io.mockk.*
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.emptyFlow
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.test.*
import org.junit.After
import org.junit.Assert.*
import org.junit.Before
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class ProjectScanQuantityTest {
    private val dispatcher = StandardTestDispatcher()
    private val projects = mockk<ProjectRepository>()
    private val scanner = mockk<ScannerRepository>()
    private val locations = mockk<LocationStockRepository>()
    private val owner = RfidOwner("http://fixture.invalid", QueueOwner("tenant", "user"))
    private val hardware = mockk<HardwareScanner>(relaxed = true)
    private val settings = mockk<SettingsDataStore>()
    private val tags = MutableSharedFlow<RfidReadEvent>()
    private val store = ViewModelStore()
    private val protocols = mockk<BookingProtocolRepository>(relaxed = true)
    private val photos = mockk<ReturnPhotoRepository>(relaxed = true)
    private val recovery = mockk<BookingRecovery>(relaxed = true)
    private val equipment = Equipment("eq", "BAR", "Light", "", EquipmentStatus.AVAILABLE, null, null, rfidTag = "TAG", imageUrl = null)
    private val project = Project(id = "project", name = "Job", status = "active", color = null)
    private val expected = ProjectEquipment(equipment, 10, 6, 1, 2, 3)

    @Before fun setup() {
        Dispatchers.setMain(dispatcher)
        every { photos.changes } returns kotlinx.coroutines.flow.MutableStateFlow(0L)
        coEvery { photos.photos() } returns emptyList()
        every { recovery.ownerChanges } returns flowOf(owner)
        coEvery { recovery.owner() } returns owner
        coEvery { recovery.restore(any()) } returns null
        coEvery { recovery.current(any(), any()) } returns true
        coEvery { locations.owner() } returns owner
        coEvery { locations.catalogOrKept() } returns emptyList()
        coEvery { locations.stocks(any()) } returns emptyMap()
        every { projects.projectsSavedAt() } returns null
        every { projects.returnsSavedAt() } returns null
        every { projects.equipmentSavedAt(any()) } returns null
        coEvery { locations.selectForIssue(any()) } answers { LocationSelection(owner,
            LocationStock("eq", 1, 10, 10, 0, 0, 0, 10, 0, emptyList(), true, false, "good", "available", JsonArray()), emptyList()) }

        every { settings.scanMode } returns flowOf(SettingsDataStore.SCAN_MODE_RFID)
        every { hardware.rfidReadEvents } returns tags
        every { hardware.barcodeScanEvents } returns emptyFlow()
        coEvery { projects.listActiveProjects() } returns Result.success(listOf(project))
        coEvery { projects.listReturningToday() } returns Result.success(listOf(project))
        coEvery { projects.findOutstandingProject("eq") } returns Result.success(project)
        coEvery { projects.listProjectEquipment("project") } returns Result.success(listOf(expected))
        coEvery { scanner.createSession(any(), "project") } returns Result.failure(Exception("offline"))
        coEvery { scanner.resolveRfid("TAG", any()) } returns Result.success(equipment)
    }

    @Test fun checkinDetectsOutstandingProjectFromScannedEquipment() = runTest(dispatcher) {
        val vm = CheckInViewModel(mockk<Context>(), scanner, projects, locations, hardware, settings,
            mockk<ScanFeedback>(relaxed = true), recovery, protocols, photos)
        store.put("auto-project", vm)
        runCurrent()

        tags.emit(RfidReadEvent("TAG", "", 70))
        runCurrent()

        assertEquals(project, vm.uiState.value.autoDetectedProject)
        coVerify(exactly = 1) { projects.findOutstandingProject("eq") }
        vm.confirmAutoDetectedProject()
        runCurrent()
        assertEquals(project, vm.uiState.value.selectedProject)
    }
    @After fun cleanup() { store.clear(); Dispatchers.resetMain() }

    @Test fun checkoutUsesEquipmentIdAndExplicitQuantityWithoutCountingRepeatedTags() = runTest(dispatcher) {
        val vm = CheckOutViewModel(mockk<Context>(), scanner, projects, locations, hardware, settings, mockk<ScanFeedback>(relaxed = true), recovery, protocols, photos)
        store.put("out", vm)
        runCurrent()
        vm.selectProject(project); runCurrent()
        assertEquals(setOf("eq"), vm.uiState.value.expectedEquipmentIds)
        assertEquals(4, vm.uiState.value.expectedCount)
        tags.emit(RfidReadEvent("TAG", "", 70)); runCurrent()
        tags.emit(RfidReadEvent("TAG", "", 71)); runCurrent()
        assertEquals(1, vm.uiState.value.scannedCount)
        vm.updateQuantity("eq", 3)
        assertEquals(3, vm.uiState.value.scannedCount)
        assertEquals(1, vm.uiState.value.missingCount)
        vm.updateQuantity("eq", 5); vm.updateQuantity("eq", 0)
        assertEquals(3, vm.uiState.value.scannedCount)
        coEvery { scanner.completeCheckout(any(), "project", any(), any(), any(), any()) } returns Result.success(BookingOutcome.QUEUED)
        vm.selectSource("eq", null)
        vm.completeCheckOutDirect(); runCurrent()
        coVerify { scanner.completeCheckout(any(), "project", listOf(equipment), mapOf("eq" to 3), mapOf("eq" to null), owner.server) }
        vm.updateQuantity("eq", 2); vm.removeItem(equipment)
        assertEquals(3, vm.uiState.value.scannedCount)
        vm.completeCheckOutDirect(); runCurrent()
        coVerify(exactly = 2) { scanner.completeCheckout(any(), "project", listOf(equipment), mapOf("eq" to 3), mapOf("eq" to null), owner.server) }
    }

    @Test fun checkoutNamesForeignTagOncePerPullAndNeverAsSuccess() = runTest(dispatcher) {
        coEvery { scanner.resolveRfid("OTHER", any()) } returns Result.success(equipment.copy(id = "other", name = "Pult", rfidTag = "OTHER"))
        val feedback = mockk<ScanFeedback>(relaxed = true)
        val vm = CheckOutViewModel(mockk<Context>(), scanner, projects, locations, hardware, settings, feedback, recovery, protocols, photos)
        store.put("out", vm); runCurrent(); vm.selectProject(project); runCurrent()
        repeat(5) { tags.emit(RfidReadEvent("OTHER", "", 60 + it)); runCurrent() }
        coVerify(exactly = 1) { scanner.resolveRfid("OTHER", any()) }
        verify(exactly = 1) { feedback.onScanError() }; verify(exactly = 0) { feedback.onScanSuccess() }
        assertTrue(vm.uiState.value.error!!.contains("Pult")); assertEquals(0, vm.uiState.value.scannedCount)
    }

    @Test fun checkoutAsksBeforePackingABlockedDevice() = runTest(dispatcher) {
        val blocked = equipment.copy(details = com.rentflow.scanner.domain.model.EquipmentDetails(null, null, listOf("Kabel defekt")))
        coEvery { scanner.resolveRfid("TAG", any()) } returns Result.success(blocked)
        val vm = CheckOutViewModel(mockk<Context>(), scanner, projects, locations, hardware, settings, mockk<ScanFeedback>(relaxed = true), recovery, protocols, photos)
        store.put("out", vm); runCurrent(); vm.selectProject(project); runCurrent()
        tags.emit(RfidReadEvent("TAG", "", 70)); runCurrent()
        assertEquals(blocked, vm.uiState.value.defectiveEquipment); assertEquals(0, vm.uiState.value.scannedCount)
        vm.confirmDefective(); runCurrent()
        assertEquals(1, vm.uiState.value.scannedCount)
    }

    @Test fun checkinUsesOutstandingSumAndFreezesChosenQuantityAcrossRetry() = runTest(dispatcher) {
        val vm = CheckInViewModel(mockk<Context>(), scanner, projects, locations, hardware, settings, mockk<ScanFeedback>(relaxed = true), recovery, protocols, photos)
        store.put("in", vm)
        runCurrent(); vm.selectProject(project); runCurrent()
        assertEquals(3, vm.uiState.value.expectedReturnCount)
        tags.emit(RfidReadEvent("TAG", "", 70)); runCurrent()
        tags.emit(RfidReadEvent("TAG", "", 71)); runCurrent()
        assertEquals(1, vm.uiState.value.scannedItems.size)
        vm.updateQuantity(0, 2); vm.updateQuantity(0, 4)
        assertEquals(2, vm.uiState.value.scannedItems.single().quantity)
        coEvery { scanner.completeCheckin(any(), "project", any(), any()) } returns Result.success(BookingOutcome.QUEUED)
        vm.completeWithSignature(null); runCurrent()
        coVerify { scanner.completeCheckin(any(), "project", match { it.single().quantity == 2 && it.single().equipment.id == "eq" }, owner.server) }
        vm.updateQuantity(0, 1); vm.removeItem(0)
        assertEquals(2, vm.uiState.value.scannedItems.single().quantity)
        vm.completeCheckIn(); runCurrent()
        assertFalse("Eine gespeicherte Unterschrift wird nicht erneut verlangt", vm.uiState.value.showSignature)
        coVerify(exactly = 2) { scanner.completeCheckin(any(), "project", any(), owner.server) }
    }

    @Test fun checkinBulkControlStartsAndStopsRfidReader() = runTest(dispatcher) {
        val vm = CheckInViewModel(mockk<Context>(), scanner, projects, locations, hardware, settings, mockk<ScanFeedback>(relaxed = true), recovery, protocols, photos)
        store.put("in-bulk", vm)
        runCurrent(); vm.selectProject(project); runCurrent()

        vm.toggleRfidBulk()
        assertTrue(vm.uiState.value.isRfidBulkActive)
        verify(exactly = 1) { hardware.startRfidBulkRead() }

        vm.toggleRfidBulk()
        assertFalse(vm.uiState.value.isRfidBulkActive)
        verify(exactly = 1) { hardware.stopRfid() }

        vm.toggleRfidBulk()
        vm.stopRfidBulk()
        assertFalse(vm.uiState.value.isRfidBulkActive)
        verify(exactly = 2) { hardware.stopRfid() }
    }

    @Test fun confirmedCheckinClearsScanErrorAndIgnoresFurtherRfidReads() = runTest(dispatcher) {
        coEvery { scanner.resolveRfid("UNKNOWN", any()) } returns Result.failure(Exception("Kennung ist nicht zugeordnet"))
        coEvery { scanner.completeCheckin(any(), any(), any(), any()) } returns Result.success(BookingOutcome.CONFIRMED)
        val vm = CheckInViewModel(mockk<Context>(), scanner, projects, locations, hardware, settings,
            mockk<ScanFeedback>(relaxed = true), recovery, protocols, photos)
        store.put("confirmed-scan-guard", vm)
        runCurrent(); vm.selectProject(project); runCurrent()

        tags.emit(RfidReadEvent("UNKNOWN", "", 60)); runCurrent()
        assertEquals("Kennung ist nicht zugeordnet", vm.uiState.value.error)
        tags.emit(RfidReadEvent("TAG", "", 70)); runCurrent()
        assertEquals(1, vm.uiState.value.scannedItems.size)
        assertNull(vm.uiState.value.error)
        tags.emit(RfidReadEvent("TAG", "", 71)); runCurrent()
        assertEquals(1, vm.uiState.value.scannedItems.size)
        assertNull(vm.uiState.value.error)

        vm.completeWithSignature(null); runCurrent()
        assertTrue(vm.uiState.value.bookingConfirmed)
        assertTrue(vm.uiState.value.showSummary)
        assertNull(vm.uiState.value.error)

        tags.emit(RfidReadEvent("UNKNOWN", "", 61)); runCurrent()
        assertNull(vm.uiState.value.error)
        coVerify(exactly = 1) { scanner.resolveRfid("UNKNOWN", any()) }
    }

    @Test fun checkinBulkIgnoresUnknownAndUnexpectedRfidTags() = runTest(dispatcher) {
        val unrelated = equipment.copy(id = "other", barcode = "OTHER", rfidTag = "OTHER-TAG")
        val unknown = kotlinx.coroutines.CompletableDeferred<Result<Equipment>>()
        coEvery { scanner.resolveRfid("UNKNOWN", any()) } coAnswers { unknown.await() }
        coEvery { scanner.resolveRfid("OTHER-TAG", any()) } returns Result.success(unrelated)
        val feedback = mockk<ScanFeedback>(relaxed = true)
        val vm = CheckInViewModel(mockk<Context>(), scanner, projects, locations, hardware, settings,
            feedback, recovery, protocols, photos)
        store.put("bulk-noise", vm)
        runCurrent(); vm.selectProject(project); runCurrent(); vm.toggleRfidBulk()

        tags.emit(RfidReadEvent("UNKNOWN", "", 80)); runCurrent(); vm.toggleRfidBulk()
        unknown.complete(Result.failure(Exception("Kennung ist nicht zugeordnet"))); runCurrent()
        assertFalse(vm.uiState.value.isRfidBulkActive)
        vm.toggleRfidBulk()
        tags.emit(RfidReadEvent("OTHER-TAG", "", 75)); runCurrent()
        assertNull(vm.uiState.value.error)
        assertTrue(vm.uiState.value.scannedItems.isEmpty())
        verify(exactly = 0) { feedback.onScanError() }

        tags.emit(RfidReadEvent("TAG", "", 70)); runCurrent()
        assertEquals(listOf("eq"), vm.uiState.value.scannedItems.map { it.equipment.id })
        assertNull(vm.uiState.value.error)
        verify(exactly = 1) { feedback.onScanSuccess() }
    }

    @Test fun failedProjectLoadBlocksScansAndSessionUntilExplicitRetry() = runTest(dispatcher) {
        coEvery { projects.listProjectEquipment("project") } returns Result.failure(Exception("Laden fehlgeschlagen"))
        val vm = CheckOutViewModel(mockk<Context>(), scanner, projects, locations, hardware, settings, mockk<ScanFeedback>(relaxed = true), recovery, protocols, photos)
        store.put("failure", vm)
        runCurrent(); vm.selectProject(project); runCurrent()
        tags.emit(RfidReadEvent("TAG", "", 70)); runCurrent()
        assertTrue(vm.uiState.value.equipmentLoadFailed)
        assertEquals("Laden fehlgeschlagen", vm.uiState.value.error)
        coVerify(exactly = 0) { scanner.createSession(any(), any()) }
        coVerify(exactly = 0) { scanner.resolveRfid(any(), any()) }
        coEvery { projects.listProjectEquipment("project") } returns Result.success(listOf(expected))
        vm.selectProject(project); runCurrent()
        assertFalse(vm.uiState.value.equipmentLoadFailed)
        assertNotNull(vm.uiState.value.sessionId)
    }

    @Test fun acknowledgedPartialReturnReloadFailureBlocksSummaryAndRetryNeverBooksTwice() = runTest(dispatcher) {
        val vm = CheckInViewModel(mockk<Context>(), scanner, projects, locations, hardware, settings, mockk<ScanFeedback>(relaxed = true), recovery, protocols, photos)
        store.put("confirmed", vm)
        runCurrent(); vm.selectProject(project); runCurrent()
        tags.emit(RfidReadEvent("TAG", "", 70)); runCurrent()
        vm.updateQuantity(0, 2)
        coEvery { scanner.completeCheckin(any(), "project", any(), any()) } returns Result.success(BookingOutcome.CONFIRMED)
        coEvery { projects.listProjectEquipment("project") } returns Result.failure(Exception("offline"))
        vm.completeWithSignature(null); runCurrent()
        assertTrue(vm.uiState.value.bookingConfirmed)
        assertFalse(vm.uiState.value.showSummary)
        assertTrue(vm.uiState.value.error!!.contains("Restmengen"))
        coEvery { projects.listProjectEquipment("project") } returns Result.success(listOf(expected.copy(returned = 3, outstanding = 1)))
        vm.completeWithSignature(null); runCurrent()
        assertEquals(1, vm.uiState.value.expectedReturnCount)
        assertTrue(vm.uiState.value.showSummary)
        coVerify(exactly = 1) { scanner.completeCheckin(any(), any(), any(), any()) }
    }
    @Test fun restoredConfirmedCheckoutKeepsSessionAndNeverCreatesOrBooksAgain() = runTest(dispatcher) {
        val state = com.rentflow.scanner.ui.checkout.CheckOutUiState(
            sessionId = "local-original", selectedProject = project, scannedItems = listOf(equipment),
            quantities = mapOf("eq" to 3), expectedItems = listOf(expected), bookingConfirmed = false)
        val workspace = BookingWorkspace(owner, "checkout", "local-original", com.google.gson.JsonObject(),
            frozenIds = listOf("original-event"), confirmed = true)
        coEvery { recovery.restore("checkout") } returns workspace
        every { recovery.decode(workspace, com.rentflow.scanner.ui.checkout.CheckOutUiState::class.java) } returns state
        val vm = CheckOutViewModel(mockk<Context>(), scanner, projects, locations, hardware, settings, mockk(relaxed = true), recovery, protocols, photos)
        store.put("restored", vm); runCurrent()
        assertTrue(vm.uiState.value.restored)
        assertEquals("local-original", vm.uiState.value.sessionId)
        assertEquals(3, vm.uiState.value.scannedCount)
        vm.selectProject(project.copy(id = "other")); vm.completeCheckOutDirect(); runCurrent()
        assertTrue(vm.uiState.value.showSummary)
        coVerify(exactly = 0) { scanner.createSession(any(), any()) }
        coVerify(exactly = 0) { scanner.completeCheckout(any(), any(), any(), any(), any(), any()) }
    }
    @Test fun lateCameraCallbackCannotAttachToReplacementSession() = runTest(dispatcher) {
        val vm = CheckInViewModel(mockk<Context>(), scanner, projects, locations, hardware, settings, mockk(relaxed = true), recovery, protocols, photos)
        store.put("camera", vm); runCurrent(); vm.selectProject(project); runCurrent()
        tags.emit(RfidReadEvent("TAG", "", 70)); runCurrent(); vm.requestPhoto(0)
        val original = vm.uiState.value.photoCapture!!
        vm.discardDraft(); runCurrent(); vm.selectProject(project); runCurrent()
        tags.emit(RfidReadEvent("TAG", "", 70)); runCurrent()
        assertNotEquals(original.session, vm.uiState.value.sessionId)
        vm.onPhotoTaken(original, mockk<android.net.Uri>())
        assertTrue(vm.uiState.value.scannedItems.single().photos.isEmpty())
    }
    @Test fun confirmedReturnWithPhotoFailureCanFinishAndRetryWithoutBookingAgain() = runTest(dispatcher) {
        val vm = CheckInViewModel(mockk<Context>(), scanner, projects, locations, hardware, settings, mockk(relaxed = true), recovery, protocols, photos)
        store.put("photo-failure", vm); runCurrent(); vm.selectProject(project); runCurrent()
        tags.emit(RfidReadEvent("TAG", "", 70)); runCurrent()
        coEvery { scanner.completeCheckin(any(), any(), any(), any()) } returns Result.success(BookingOutcome.CONFIRMED)
        coEvery { photos.uploadPending() } throws java.io.IOException("Foto bleibt ausstehend")
        vm.completeWithSignature(null); runCurrent()
        assertTrue(vm.uiState.value.bookingConfirmed); assertTrue(vm.uiState.value.showSummary)
        vm.retryPhotos(); runCurrent()
        coVerify(exactly = 1) { scanner.completeCheckin(any(), any(), any(), any()) }
        assertTrue(vm.uiState.value.error!!.contains("Foto"))
    }
    @Test fun latePhotoResponseAfterSummaryCannotResurrectCompletedWorkspace() = runTest(dispatcher) {
        val pending = kotlinx.coroutines.CompletableDeferred<List<ReturnPhotoUpload>>()
        coEvery { photos.uploadPending() } coAnswers { pending.await() }
        val vm = CheckInViewModel(mockk<Context>(), scanner, projects, locations, hardware, settings, mockk(relaxed = true), recovery, protocols, photos)
        store.put("photo-late", vm); runCurrent(); vm.selectProject(project); runCurrent()
        tags.emit(RfidReadEvent("TAG", "", 70)); runCurrent()
        coEvery { scanner.completeCheckin(any(), any(), any(), any()) } returns Result.success(BookingOutcome.CONFIRMED)
        vm.completeWithSignature(null); runCurrent()
        assertTrue(vm.uiState.value.showSummary)
        vm.dismissSummary(); runCurrent(); assertTrue(vm.uiState.value.completed)
        clearMocks(recovery, answers = false, recordedCalls = true)
        pending.complete(emptyList()); runCurrent()
        assertTrue(vm.uiState.value.completed)
        verify(exactly = 0) { recovery.save(any(), any(), any(), any()) }
    }
    @Test fun retainedCheckinClearsPrivatePhotoStateOnServerChange() = runTest(dispatcher) {
        val owners = kotlinx.coroutines.flow.MutableStateFlow<RfidOwner?>(owner)
        every { recovery.ownerChanges } returns owners
        coEvery { photos.photos() } returns listOf(ReturnPhotoUpload("photo", owner, "old", "eq", "file:///old.jpg", null, null))
        val vm = CheckInViewModel(mockk<Context>(), scanner, projects, locations, hardware, settings, mockk(relaxed = true), recovery, protocols, photos)
        store.put("photo-scope", vm); runCurrent()
        assertEquals(1, vm.uiState.value.photoUploads!!.size)
        owners.value = owner.copy(server = "https://other.invalid"); runCurrent()
        assertNull(vm.uiState.value.photoUploads)
        assertFalse(vm.uiState.value.recoveryReady)
    }
    @Test fun acceptedStockWithLostProtocolResponseRetriesOnlyProtocol() = runTest(dispatcher) {
        val vm = CheckOutViewModel(mockk<Context>(), scanner, projects, locations, hardware, settings, mockk(relaxed = true), recovery, protocols, photos)
        store.put("protocol", vm); runCurrent(); vm.selectProject(project); runCurrent()
        tags.emit(RfidReadEvent("TAG", "", 70)); runCurrent(); vm.selectSource("eq", null)
        coEvery { scanner.completeCheckout(any(), any(), any(), any(), any(), any()) } returns Result.success(BookingOutcome.CONFIRMED)
        coEvery { protocols.finalize(any(), any()) } throws java.io.IOException("response lost")
        vm.completeCheckOutDirect(); runCurrent()
        assertTrue(vm.uiState.value.bookingConfirmed); assertFalse(vm.uiState.value.showSummary)
        assertFalse(vm.uiState.value.protocolConfirmed)
        coEvery { protocols.finalize(any(), any()) } returns mockk(relaxed = true)
        vm.completeCheckOutDirect(); runCurrent()
        assertTrue(vm.uiState.value.showSummary); assertTrue(vm.uiState.value.protocolConfirmed)
        coVerify(exactly = 1) { scanner.completeCheckout(any(), any(), any(), any(), any(), any()) }
        coVerify(exactly = 0) { scanner.endSession(any()) }
        coVerify(exactly = 0) { scanner.uploadSignature(any(), any()) }
    }

    private val other = equipment.copy(id = "other", name = "Pult", rfidTag = "OTHER")
    private suspend fun TestScope.scanUnplanned(name: String): CheckOutViewModel {
        coEvery { scanner.resolveRfid("OTHER", any()) } returns Result.success(other)
        val vm = CheckOutViewModel(mockk<Context>(), scanner, projects, locations, hardware, settings, mockk(relaxed = true), recovery, protocols, photos)
        store.put(name, vm); runCurrent(); vm.selectProject(project); runCurrent()
        tags.emit(RfidReadEvent("OTHER", "", 60)); runCurrent()
        return vm
    }
    @Test fun unplannedDeviceIsOnlyAddedAfterConfirmationAndRepeatsTheSameRequest() = runTest(dispatcher) {
        val vm = scanUnplanned("additional")
        assertEquals("other", vm.uiState.value.additional?.equipment?.id)
        coVerify(exactly = 0) { projects.planAdditional(any(), any()) }
        val request = AddEquipmentRequest("operation", "other", 1)
        coEvery { projects.planAdditional("project", "other") } returns Result.success(request)
        coEvery { projects.addAdditional("project", request) } returns Result.failure(java.io.IOException("answer lost"))
        vm.confirmAdditional(); runCurrent()
        assertNotNull(vm.uiState.value.additional?.error); assertFalse(vm.uiState.value.additional!!.busy)
        coEvery { projects.addAdditional("project", request) } returns Result.success(Unit)
        coEvery { projects.listProjectEquipment("project") } returns Result.success(listOf(expected, ProjectEquipment(other, 1, 0, 0, 0, 0)))
        vm.confirmAdditional(); runCurrent()
        coVerify(exactly = 1) { projects.planAdditional(any(), any()) }
        coVerify(exactly = 2) { projects.addAdditional("project", request) }
        assertNull(vm.uiState.value.additional)
        assertEquals(listOf("other"), vm.uiState.value.scannedItems.map { it.id })
    }
    @Test fun accountWithoutProjectRightsTakesUnplannedDevicesOnlyFromUnassignedStock() = runTest(dispatcher) {
        val vm = scanUnplanned("unassigned")
        coEvery { projects.planAdditional("project", "other") } returns Result.success(AddEquipmentRequest("operation", "other", 1))
        coEvery { projects.addAdditional(any(), any()) } returns Result.failure(MayNotChangeProject())
        coEvery { locations.selectForIssue("other") } throws java.io.IOException("offline")
        vm.confirmAdditional(); runCurrent()
        assertTrue(vm.uiState.value.additional!!.error!!.contains("Büro")); assertTrue(vm.uiState.value.scannedItems.isEmpty())
        coEvery { locations.selectForIssue("other") } returns LocationSelection(owner,
            LocationStock("other", 1, 1, 1, 0, 0, 0, 1, 0, emptyList(), true, false, "good", "available", JsonArray()), emptyList())
        vm.confirmAdditional(); runCurrent()
        assertEquals(listOf("other"), vm.uiState.value.scannedItems.map { it.id })
        assertTrue("The only source is chosen", vm.uiState.value.sources.containsKey("other"))
    }
    @Test fun queuedBookingCanBeSetAsideForTheNextProject() = runTest(dispatcher) {
        val vm = CheckOutViewModel(mockk<Context>(), scanner, projects, locations, hardware, settings, mockk(relaxed = true), recovery, protocols, photos)
        store.put("park", vm); runCurrent(); vm.selectProject(project); runCurrent()
        tags.emit(RfidReadEvent("TAG", "", 70)); runCurrent()
        coEvery { scanner.completeCheckout(any(), any(), any(), any(), any(), any()) } returns Result.success(BookingOutcome.QUEUED)
        coEvery { recovery.parkable("checkout") } returns true
        every { scanner.sendQueued() } just Runs
        vm.completeCheckOutDirect(); runCurrent()
        assertTrue(vm.uiState.value.canPark)
        vm.parkBooking(); runCurrent()
        coVerify(exactly = 1) { recovery.park("checkout") }; verify(exactly = 1) { scanner.sendQueued() }
        assertNull(vm.uiState.value.selectedProject); assertNotNull(vm.uiState.value.notice)
        vm.selectProject(project); runCurrent()
        assertEquals(project, vm.uiState.value.selectedProject)
    }
}
