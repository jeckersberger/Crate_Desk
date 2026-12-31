package com.rentflow.scanner.data.api

import androidx.lifecycle.ViewModelStore
import com.rentflow.scanner.data.hardware.*
import com.rentflow.scanner.data.preferences.*
import com.rentflow.scanner.data.repository.*
import com.rentflow.scanner.ui.casedispatch.CaseDispatchViewModel
import io.mockk.*
import kotlinx.coroutines.*
import kotlinx.coroutines.flow.*
import kotlinx.coroutines.test.*
import org.junit.*
import org.junit.Assert.*
import java.util.UUID

@OptIn(ExperimentalCoroutinesApi::class)
class CaseDispatchViewModelTest {
    private val dispatcher = StandardTestDispatcher(); private val store = ViewModelStore()
    private val repo = mockk<CaseDispatchRepository>(); private val hardware = mockk<HardwareScanner>(relaxed = true)
    private val tokens = mockk<TokenManager>(); private val trigger = ScannerTriggerOverride()
    private val tags = MutableSharedFlow<RfidReadEvent>(); private val barcodes = MutableSharedFlow<BarcodeScanEvent>()
    private fun id() = UUID.randomUUID().toString()
    private val owner = RfidOwner("https://fixture.invalid", QueueOwner(id(), id()))
    private val owners = MutableStateFlow(owner.server to owner.account)
    private val eq = id(); private val caseId = id()
    private val header = FlightcaseHeader(caseId, owner.account.tenantId, "Case", "CASE", "", true, 1, "2026-09-28T12:00:00Z", "2026-09-28T12:00:00Z")
    private val snapshot = FlightcaseSnapshot(header, listOf(FlightcaseItem(eq, "Lampe", "BAR", RfidSnapshot(eq, 1, "AABB"), 1)), "", "")
    private val policy = CasePolicy(caseId, owner.account.tenantId, 0, "Standard", listOf(CasePolicyItem(eq, "mandatory")))
    private val dispatch = CaseDispatch(id(), owner.account.tenantId, caseId, id(), owner.account.userId, 2, "prepared", false, header.created_at, header.updated_at, "", snapshot, policy,
        listOf(CaseDispatchLine(eq, id(), 1, null, 0, 0, 0, 0)), null)
    private var durable = CaseWorkspace(id(), owner, snapshot, policy, dispatch = dispatch)
    @Before fun before() {
        Dispatchers.setMain(dispatcher)
        every { hardware.rfidReadEvents } returns tags; every { hardware.barcodeScanEvents } returns barcodes
        every { repo.ownerChanges } returns owners
        coEvery { repo.owner() } answers { RfidOwner(owners.value.first, owners.value.second) }
        coEvery { repo.local() } answers { if (owners.value.first == owner.server) listOf(durable) else emptyList() }
        coEvery { repo.read(durable.id) } answers { durable }
        coEvery { repo.listCases(any(), any()) } returns FlightcasePage(emptyList(), 1, 0)
        every { tokens.getAccessToken() } returns "x.${java.util.Base64.getUrlEncoder().withoutPadding().encodeToString("{\"role\":\"manager\"}".toByteArray())}.x"
    }
    @After fun after() { store.clear(); Dispatchers.resetMain(); unmockkAll() }
    private fun vm() = CaseDispatchViewModel(repo, hardware, trigger, tokens).also { store.put("case", it) }
    @Test fun rapidInputRemainsVisibleAndSubmitWaitsForDurableFullDraft() = runTest(dispatcher) {
        val gate = CompletableDeferred<Unit>(); var calls = 0
        coEvery { repo.inputs(any()) } coAnswers { val saved = firstArg<CaseWorkspace>(); calls++; if (calls == 1) gate.await(); durable = saved; saved }
        coEvery { repo.freeze(any(), "check") } coAnswers { assertEquals("TEST-UI-2314", durable.notes); assertEquals("12", durable.measured[eq]); durable }
        coEvery { repo.submit(any()) } throws java.io.IOException("offline")
        val vm = vm(); runCurrent(); vm.local(durable.id); runCurrent()
        vm.edit { it.copy(notes = "T") }; runCurrent()
        for (char in "EST-UI-2314") vm.edit { it.copy(notes = it.notes + char) }
        vm.edit { it.copy(measured = mapOf(eq to "12")) }
        assertEquals("TEST-UI-2314", vm.state.value.workspace!!.notes)
        vm.action("check"); runCurrent(); coVerify(exactly = 0) { repo.freeze(any(), any()) }
        gate.complete(Unit); runCurrent()
        coVerify(exactly = 1) { repo.freeze(durable.id, "check") }
        assertEquals("TEST-UI-2314", vm.state.value.workspace!!.notes)
    }
    @Test fun failedPersistencePreventsAnyWireCommand() = runTest(dispatcher) {
        coEvery { repo.inputs(any()) } throws IllegalStateException("Speicher voll")
        val vm = vm(); runCurrent(); vm.local(durable.id); runCurrent(); vm.edit { it.copy(notes = "Neuer Text") }; runCurrent()
        vm.action("check"); runCurrent()
        assertEquals("Neuer Text", vm.state.value.workspace!!.notes); assertTrue(vm.state.value.unsaved)
        coVerify(exactly = 0) { repo.freeze(any(), any()); repo.submit(any()) }
    }
    @Test fun collectorReadyBeforeReaderAndLeaveStopsScopedHardware() = runTest(dispatcher) {
        coEvery { repo.observe(any(), any(), true) } answers { durable }
        val vm = vm(); runCurrent(); vm.local(durable.id); runCurrent(); vm.enter()
        trigger.dispatch(true); trigger.dispatch(true); runCurrent()
        verify(exactly = 1) { hardware.startRfidBulkRead() }
        tags.emit(RfidReadEvent("AABB", rssi = 100)); runCurrent()
        coVerify(exactly = 1) { repo.observe(durable.id, "AABB", true) }
        assertTrue(vm.state.value.workspace!!.measured.isEmpty())
        vm.leave(); assertFalse(trigger.dispatch(true)); assertFalse(vm.state.value.capturing)
        tags.emit(RfidReadEvent("CCDD", rssi = 100)); runCurrent()
        coVerify(exactly = 0) { repo.observe(any(), "CCDD", any()) }
    }
    @Test fun removalStopsReaderAndLateReadCannotRestoreDeletedObservation() = runTest(dispatcher) {
        val observed = FlightcaseSeen(FlightcaseObservation("rfid", "AABB", eq, 1), "known")
        durable = durable.copy(measured = mapOf(eq to "2"), observations = listOf(observed))
        val gate = CompletableDeferred<Unit>(); val prior = durable
        coEvery { repo.observe(any(), any(), true) } coAnswers { gate.await(); prior }
        coEvery { repo.removeObservation(durable.id, observed.observation.key) } answers { durable.copy(observations = emptyList()).also { durable = it } }
        val vm = vm(); runCurrent(); vm.local(durable.id); runCurrent(); vm.enter(); vm.start()
        tags.emit(RfidReadEvent("AABB", rssi = 100)); runCurrent()
        vm.removeObservation(observed.observation.key); runCurrent(); assertFalse(vm.state.value.capturing)
        gate.complete(Unit); runCurrent()
        assertTrue(vm.state.value.workspace!!.observations.isEmpty()); assertEquals("2", vm.state.value.workspace!!.measured[eq])
        coVerify(exactly = 1) { repo.removeObservation(durable.id, observed.observation.key) }
    }
    @Test fun accountSwitchDropsLateProjectSearchAndCachedWorkspace() = runTest(dispatcher) {
        val gate = CompletableDeferred<Unit>()
        coEvery { repo.projects("old", 1) } coAnswers { gate.await(); FlightcasePage(emptyList(), 1, 99) }
        val vm = vm(); runCurrent(); vm.local(durable.id); runCurrent(); vm.projects("old"); runCurrent()
        owners.value = "https://other.invalid" to owner.account; runCurrent(); gate.complete(Unit); runCurrent()
        assertNull(vm.state.value.workspace); assertNull(vm.state.value.projects); assertTrue(vm.state.value.local.isEmpty())
    }
    @Test fun scanningOpensTheRunningDispatchAndLoadsItsStock() = runTest(dispatcher) {
        val out = dispatch.copy(status = "checked_out", lines = listOf(dispatch.lines.single().copy(outstanding = 1)))
        durable = durable.copy(dispatch = out); val old = out.copy(id = id(), status = "returned")
        coEvery { repo.findByBarcode("CASE") } returns FlightcasePage(listOf(out, old), 1, 2)
        coEvery { repo.resume(out.id) } returns durable
        val stocked = durable.copy(returns = mapOf(eq to CaseReturnInput(destinationChosen = true)))
        coEvery { repo.loadStocks(durable.id) } returns stocked
        val vm = vm(); runCurrent(); vm.openBarcode("CASE"); runCurrent()
        assertNull(vm.state.value.error); assertEquals(stocked, vm.state.value.workspace)
    }
    @Test fun scanningStartsANewDispatchWhenOnlyFinishedOnesExist() = runTest(dispatcher) {
        coEvery { repo.findByBarcode("CASE") } returns FlightcasePage(listOf(dispatch.copy(status = "returned")), 1, 1)
        val fresh = durable.copy(id = id(), dispatch = null); coEvery { repo.open(null, "CASE") } returns fresh
        coEvery { repo.projects("", 1) } returns FlightcasePage(emptyList(), 1, 0)
        val vm = vm(); runCurrent(); vm.openBarcode("CASE"); runCurrent()
        assertEquals(fresh, vm.state.value.workspace); assertNotNull(vm.state.value.projects)
    }
    @Test fun createContinuesWithPreparation() = runTest(dispatcher) {
        coEvery { repo.freeze(durable.id, any()) } answers { durable }; coEvery { repo.submit(durable.id) } answers { durable }
        val vm = vm(); runCurrent(); vm.local(durable.id); runCurrent(); vm.action("create"); runCurrent()
        coVerifyOrder { repo.freeze(durable.id, "create"); repo.submit(durable.id); repo.freeze(durable.id, "prepare"); repo.submit(durable.id) }
    }
    @Test fun defaultsFillOnlyWhatIsUnambiguous() {
        val place = id(); val row = ProjectAllocationDto(id = id(), project_id = id(), equipment_id = eq, quantity = 4, checked_out = 1)
        fun stock(free: Long, there: Long) = mapOf(eq to LocationSelection(owner, mockk { every { locations } returns listOf(mockk { every { location_id } returns place })
            every { quantity(null, "available") } returns free; every { quantity(place, "available") } returns there }, emptyList()))
        val w = durable.copy(dispatch = null, allocations = listOf(row), snapshot = snapshot.copy(items = listOf(snapshot.items.single().copy(quantity = 5))))
        assertEquals(CaseLineInput("3", row.id, place, true), caseDefaults(w.copy(selections = stock(2, 9))).lines[eq])
        assertEquals(CaseLineInput("3", row.id, null, false), caseDefaults(w.copy(selections = stock(9, 9))).lines[eq])
        assertTrue(caseDefaults(w.copy(allocations = listOf(row, row.copy(id = id())), selections = stock(2, 9))).lines.isEmpty())
        val own = mapOf(eq to CaseLineInput("1")); assertEquals(own, caseDefaults(w.copy(lines = own, selections = stock(2, 9))).lines)
    }
}
