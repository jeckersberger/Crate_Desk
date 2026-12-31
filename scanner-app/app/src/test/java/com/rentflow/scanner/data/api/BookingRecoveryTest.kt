package com.rentflow.scanner.data.api

import com.google.gson.GsonBuilder
import com.google.gson.JsonObject
import com.rentflow.scanner.data.db.*
import com.rentflow.scanner.data.preferences.*
import com.rentflow.scanner.data.repository.*
import io.mockk.*
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.async
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.test.runTest
import org.junit.Assert.*
import org.junit.Test
import java.io.IOException

class BookingRecoveryTest {
    private val account = QueueOwner("tenant", "user")
    private var active: QueueOwner? = account
    private val server = MutableStateFlow("https://warehouse.invalid")
    private val scope = RfidOwner(server.value, account)
    private val tokens = mockk<TokenManager>().also { every { it.currentOwner() } answers { active } }
    private val settings = mockk<SettingsDataStore>().also { every { it.serverUrl } returns server }
    private val gson = GsonBuilder().serializeNulls().create()
    private val saved = mutableMapOf<String, String>()
    private val archives = mutableListOf<BookingWorkspace>()
    private val journal = mockk<BookingWorkspaceJournal>().also {
        every { it.gson } returns gson
        every { it.read(any()) } answers { saved[firstArg<String>()]?.let { text -> gson.fromJson(text, BookingWorkspace::class.java) } }
        every { it.save(any()) } answers { firstArg<BookingWorkspace>().let { value -> saved[value.kind] = gson.toJson(value) }; Unit }
        every { it.clear(any()) } answers { saved.remove(firstArg<String>()); Unit }
        every { it.archive(any()) } answers { val value = firstArg<BookingWorkspace>(); archives.removeAll { old -> old.sessionId == value.sessionId }; archives += value; Unit }
        every { it.archives() } answers { archives }
    }
    private val dao = BookingQueueTest.MemoryQueue()
    private val protocols = mockk<BookingProtocolJournal>().also { every { it.confirmed(any(), any(), any()) } returns true }
    private fun recovery(queries: PendingScanDao = dao) = BookingRecovery(journal, tokens, settings, queries, protocols)
    private fun draft() = JsonObject().apply {
        addProperty("sessionId", "session"); addProperty("selectedProject", "project")
        add("quantities", JsonObject().apply { addProperty("eq", 3) })
    }
    private suspend fun freeze(ids: List<String> = listOf("eq")): List<BulkScanEvent> {
        recovery().save("checkout", "session", scope, draft())
        recovery().freeze("checkout", "session", ids)
        return journal.read("checkout")!!.frozenIds.mapIndexed { i, id -> BulkScanEvent(
            event_id = id, device_id = "device", barcode = "", action = "checkout", timestamp = "2026-09-28T12:00:00Z",
            equipment_id = ids[i], project_id = "project", quantity = 3, disposition = "") }
    }
    @Test fun draftSurvivesRestartWithExactScopeAndQuantities() = runTest {
        recovery().save("checkout", "session", scope, draft())
        assertEquals(draft(), recovery().restore("checkout")!!.state)
        server.value = "https://other.invalid"
        assertTrue(runCatching { recovery().restore("checkout") }.isFailure)
        server.value = scope.server; active = QueueOwner("tenant", "other")
        assertTrue(runCatching { recovery().restore("checkout") }.isFailure)
        assertEquals("session", journal.read("checkout")!!.sessionId)
    }
    @Test fun crashAfterFreezeBeforeRoomInsertionCompletesOriginalSet() = runTest {
        val events = freeze(listOf("eq", "eq2"))
        assertEquals(0, dao.getPending(account.tenantId, account.userId).size)
        val resumed = recovery().restore("checkout")!!
        assertEquals(events.map { it.event_id }, resumed.frozenIds)
        val canonical = recovery().canonical(events)
        dao.stageBookings(listOf(canonical.first()), account) // Crash between individual inserts.
        dao.stageBookings(recovery().canonical(events.map { it.copy(timestamp = "2026-09-29T12:00:00Z") }), account)
        assertEquals(2, dao.getPending(account.tenantId, account.userId).size)
        assertEquals(events, journal.read("checkout")!!.events)
    }
    @Test fun partialAcknowledgementAndLostResponseNeverRebooksConfirmedSubset() = runTest {
        val events = recovery().canonical(freeze(listOf("eq", "eq2")))
        dao.stageBookings(events, account)
        dao.acknowledge(listOf(events.first().event_id), account.tenantId, account.userId)
        val api = mockk<ScannerApi>()
        val requests = mutableListOf<BulkSyncRequest>()
        coEvery { api.syncOffline(capture(requests), any(), any()) } throws IOException("committed, response lost")
        val queue = BookingQueue(api, dao, tokens)
        queue.submit(recovery().canonical(events))
        recovery().freeze("checkout", "session", listOf("eq", "eq2"))
        queue.submit(recovery().canonical(events.map { it.copy(timestamp = "2026-09-29T12:00:00Z") }))
        assertEquals(listOf(events.last()), requests.first().events)
        assertEquals(requests.first(), requests.last())
        assertFalse(recovery().restore("checkout")!!.confirmed)
    }
    @Test fun acknowledgementBeforeWorkspaceUpdateIsRecoveredAndArchived() = runTest {
        val events = recovery().canonical(freeze())
        dao.stageBookings(events, account)
        dao.acknowledge(events.map { it.event_id }, account.tenantId, account.userId)
        assertTrue(recovery().restore("checkout")!!.confirmed)
        every { protocols.confirmed(any(), any(), any()) } returns false
        assertTrue(runCatching { recovery().finish("checkout") }.isFailure)
        assertTrue(archives.isEmpty())
        every { protocols.confirmed(any(), any(), any()) } returns true
        recovery().finish("checkout")
        assertNull(recovery().restore("checkout"))
        assertEquals(1, archives.size)
        assertTrue(runCatching { recovery().save("checkout", "session", scope, draft()) }.isFailure)
        recovery().save("checkout", "new-session", scope, draft().apply { addProperty("sessionId", "new-session") })
        assertEquals("new-session", recovery().restore("checkout")!!.sessionId)
    }
    @Test fun frozenEditsAndDiscardAreRejected() = runTest {
        val events = recovery().canonical(freeze())
        assertTrue(runCatching { recovery().save("checkout", "session", scope, draft().apply { addProperty("selectedProject", "changed") }) }.isFailure)
        assertTrue(runCatching { recovery().discard("checkout") }.isFailure)
        assertTrue(runCatching { recovery().canonical(events.map { it.copy(quantity = 4) }) }.isFailure)
        assertEquals(events, journal.read("checkout")!!.events)
    }
    @Test fun acknowledgementRefreshPreservesConcurrentLatestProgress() = runTest {
        val events = recovery().canonical(freeze())
        val started = CompletableDeferred<Unit>(); val resume = CompletableDeferred<Unit>()
        val queries = mockk<PendingScanDao>()
        coEvery { queries.getByEventId(any(), any(), any()) } coAnswers {
            started.complete(Unit); resume.await(); events.single().toPendingScan(account).copy(acknowledged = true)
        }
        val job = async { recovery(queries).restore("checkout") }
        started.await()
        recovery().save("checkout", "session", scope, draft().apply { addProperty("error", "latest progress") })
        resume.complete(Unit)
        assertEquals("latest progress", job.await()!!.state["error"].asString)
        assertTrue(journal.read("checkout")!!.confirmed)
    }
    @Test fun orphanUnacknowledgedBookingBlocksFreshDraft() = runTest {
        val event = freeze().single()
        dao.stageBookings(listOf(event), account); saved.clear()
        assertTrue(runCatching { recovery().restore("checkout") }.isFailure)
    }
    @Test fun lostSignatureResponseRetriesSamePersistedPayloadAfterRestart() = runTest {
        freeze()
        journal.save(journal.read("checkout")!!.copy(signature = "immutable-signature"))
        val repository = mockk<ScannerRepository>()
        coEvery { repository.uploadSignature("session", "immutable-signature") } returns Result.failure(IOException("lost"))
        assertTrue(runCatching { recovery().sendSignature("checkout", "session", repository) }.isFailure)
        assertFalse(journal.read("checkout")!!.signatureConfirmed)
        coEvery { repository.uploadSignature("session", "immutable-signature") } returns Result.success(Unit)
        recovery().sendSignature("checkout", "session", repository)
        recovery().sendSignature("checkout", "session", repository)
        coVerify(exactly = 2) { repository.uploadSignature("session", "immutable-signature") }
        assertTrue(journal.read("checkout")!!.signatureConfirmed)
    }
    @Test fun lateSignatureResponseAfterAccountSwitchCannotConfirmWorkspace() = runTest {
        freeze()
        journal.save(journal.read("checkout")!!.copy(signature = "immutable-signature"))
        val repository = mockk<ScannerRepository>()
        coEvery { repository.uploadSignature(any(), any()) } coAnswers {
            active = QueueOwner("tenant", "other"); Result.success(Unit)
        }
        assertTrue(runCatching { recovery().sendSignature("checkout", "session", repository) }.isFailure)
        assertFalse(journal.read("checkout")!!.signatureConfirmed)
        assertFalse(recovery().current("checkout", "session"))
    }

    private suspend fun parkOffline(): List<BulkScanEvent> {
        val events = recovery().canonical(freeze(listOf("eq", "eq2")))
        assertFalse("Nothing may be set aside before it is in the queue", recovery().parkable("checkout"))
        dao.stageBookings(events, account)
        assertTrue(recovery().parkable("checkout"))
        recovery().park("checkout")
        return events
    }
    @Test fun parkedBookingStaysQueuedAndTheNextBookingCanStart() = runTest {
        val events = parkOffline()
        assertNull(recovery().restore("checkout"))
        recovery().save("checkout", "next", scope, draft().apply { addProperty("sessionId", "next") })
        assertEquals("next", recovery().restore("checkout")!!.sessionId)
        assertEquals(2, dao.getPending(account.tenantId, account.userId).size)
        assertTrue("Parked positions are not removable", recovery().holds(events.first().event_id))
        recovery().settleParked()
        assertFalse("Undecided bookings stay parked", archives.single().finished)
    }
    @Test fun parkedBookingClosesOnceTheServerHasDecided() = runTest {
        val events = parkOffline()
        dao.acknowledge(listOf(events.first().event_id), account.tenantId, account.userId)
        val row = dao.getByEventId(events.last().event_id, account.tenantId, account.userId)!!
        dao.markAttempted(row.id, account.tenantId, account.userId); dao.markFailed(row.id, "$SERVER_REJECTED (409): belegt")
        recovery().settleParked()
        val closed = archives.single()
        assertTrue(closed.finished && closed.released && !closed.confirmed)
        assertEquals(listOf(events.first().event_id), closed.frozenIds)
        assertFalse(recovery().holds(events.last().event_id))
        verify(exactly = 0) { protocols.removeOpen(any()) }
    }
    @Test fun refusedBookingIsClosedByTheUserAndNotSetAside() = runTest {
        val events = recovery().canonical(freeze()); dao.stageBookings(events, account)
        val row = dao.getPending(account.tenantId, account.userId).single()
        dao.markAttempted(row.id, account.tenantId, account.userId); dao.markFailed(row.id, "$SERVER_REJECTED (409): belegt")
        assertFalse(recovery().parkable("checkout"))
        assertTrue(runCatching { recovery().park("checkout") }.isFailure)
        assertNotNull(journal.read("checkout"))
    }
}
