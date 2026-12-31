package com.rentflow.scanner.data.api

import android.content.Context
import com.google.gson.GsonBuilder
import com.google.gson.JsonObject
import com.rentflow.scanner.data.db.*
import com.rentflow.scanner.data.preferences.*
import com.rentflow.scanner.data.repository.*
import com.rentflow.scanner.worker.PendingScanSync
import com.rentflow.scanner.worker.SyncWorker
import io.mockk.*
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.test.runTest
import okhttp3.ResponseBody.Companion.toResponseBody
import org.junit.After
import org.junit.Assert.*
import org.junit.Test
import retrofit2.Response
import java.io.IOException

/** Permanently refused bookings stay visible, block nothing forever and never vanish on their own. */
class RefusedBookingTest {
    private val account = QueueOwner("tenant", "user")
    private val scope = RfidOwner("https://warehouse.invalid", account)
    private val tokens = mockk<TokenManager>().also { every { it.currentOwner() } returns account }
    private val settings = mockk<SettingsDataStore>().also { every { it.serverUrl } returns flowOf(scope.server) }
    private val gson = GsonBuilder().serializeNulls().create()
    private val saved = mutableMapOf<String, String>()
    private val journal = mockk<BookingWorkspaceJournal>().also {
        every { it.gson } returns gson
        every { it.read(any()) } answers { saved[firstArg<String>()]?.let { text -> gson.fromJson(text, BookingWorkspace::class.java) } }
        every { it.save(any()) } answers { firstArg<BookingWorkspace>().let { value -> saved[value.kind] = gson.toJson(value) }; Unit }
        every { it.archive(any()) } just Runs
        every { it.archives() } returns emptyList()
    }
    private val dao = BookingQueueTest.MemoryQueue()
    private val protocols = mockk<BookingProtocolJournal>().also { every { it.removeOpen(any()) } just Runs }
    private val recovery = BookingRecovery(journal, tokens, settings, dao, protocols)
    private val api = mockk<ScannerApi>()
    private val queue = BookingQueue(api, dao, tokens)
    private val scanner = ScannerRepository(api, dao, queue, tokens, mockk<Context>(), recovery)
    private val conflict = """{"data":null,"error":{"code":"INSUFFICIENT_STOCK","message":"Zu wenig Bestand"}}"""

    @After fun cleanup() = unmockkAll()

    private suspend fun staged(vararg equipment: String): List<BulkScanEvent> {
        recovery.save("checkout", "session", scope, JsonObject().apply { addProperty("sessionId", "session") })
        recovery.freeze("checkout", "session", equipment.toList())
        return recovery.canonical(recovery.let { journal.read("checkout")!!.frozenIds }.mapIndexed { i, id ->
            BulkScanEvent(event_id = id, device_id = "device", barcode = equipment[i], action = "checkout", timestamp = "2026-12-24T12:00:00Z",
                equipment_id = equipment[i], project_id = "project", quantity = 1, disposition = "") })
    }
    /** Behaves like an older backend: books in order, stops at the first refusal, recognises repeated IDs. */
    private fun server(refused: Set<String>, booked: MutableList<String> = mutableListOf()): MutableList<String> {
        coEvery { api.syncOffline(any(), any(), any()) } answers {
            val events = firstArg<BulkSyncRequest>().events
            var repeated = 0
            val stop = events.firstOrNull { event ->
                if (event.barcode in refused) true else { if (event.barcode in booked) repeated++ else booked += event.barcode; false }
            }
            if (stop != null) Response.error(409, conflict.toResponseBody())
            else Response.success(ApiResponse(BulkSyncResponse(events.size - repeated, repeated, events.size), null))
        }
        return booked
    }
    private suspend fun row(event: BulkScanEvent) = dao.getByEventId(event.event_id, account.tenantId, account.userId)!!

    @Test fun onlyTheBackendsOwnErrorCodeIsADecision() {
        assertTrue(refusalReason(409, conflict)!!.startsWith(SERVER_REJECTED))
        assertTrue(refusalReason(409, conflict)!!.contains("Zu wenig Bestand"))
        listOf(refusalReason(404, "404 page not found"), refusalReason(403, conflict), refusalReason(413, conflict))
            .forEach { assertTrue(it!!.contains("ungeklärt")); assertFalse(it.startsWith(SERVER_REJECTED)) }
        listOf(401, 408, 429, 500, 502, 503).forEach { assertNull(refusalReason(it, conflict)) }
    }

    @Test fun partlyBookedBatchIsSettledPerPositionWithoutBookingTwice() = runTest {
        val events = staged("a", "b", "c"); val booked = server(setOf("b"))
        val message = queue.submit(events).exceptionOrNull()!!.message!!
        assertTrue(message, message.contains("1 von 3 Positionen nicht gebucht"))
        assertEquals(listOf("a", "c"), booked)
        assertEquals(listOf(true, false, true), events.map { row(it).acknowledged })
        assertTrue(row(events[1]).rejectedByServer())
        assertEquals(1, dao.getUnacknowledged(account.tenantId, account.userId).size)
        assertTrue(recovery.releasable("checkout"))
        assertEquals(2, recovery.releaseRejected("checkout"))
        assertEquals(listOf("a", "c"), journal.read("checkout")!!.events!!.map { it.barcode })
        verify(exactly = 0) { protocols.removeOpen(any()) }
        assertNull("A new booking is possible again", recovery.restore("checkout"))
        assertTrue("The refused position stays visible", row(events[1]).rejectedByServer())
    }

    /** The current backend answers a mixed batch with one result per event. */
    private fun answering(vararg results: BulkEventResult) = coEvery { api.syncOffline(any(), any(), any()) } answers {
        val booked = results.count { it.status == "booked" }
        Response.success(ApiResponse(BulkSyncResponse(booked, 0, results.size, null, results.toList()), null))
    }

    @Test fun resultsPerPositionSettleTheBatchWithASingleRequest() = runTest {
        val events = staged("a", "b", "c", "d")
        answering(BulkEventResult(events[0].event_id, "booked"), BulkEventResult(events[1].event_id, "rejected", "INSUFFICIENT_STOCK", "Zu wenig Bestand"),
            BulkEventResult(events[2].event_id, "unclear"), BulkEventResult(events[3].event_id, "not_processed"))
        val message = queue.submit(events).exceptionOrNull()!!.message!!
        assertTrue(message, message.contains("1 von 4 Positionen nicht gebucht") && message.contains("Zu wenig Bestand"))
        coVerify(exactly = 1) { api.syncOffline(any(), any(), any()) }
        assertEquals(listOf(true, false, false, false), events.map { row(it).acknowledged })
        assertEquals(listOf(false, true, false, false), events.map { row(it).rejectedByServer() })
        assertFalse("Unclear positions keep the booking open", recovery.releasable("checkout"))
        assertEquals(events.drop(2).map { it.event_id }, dao.getPending(account.tenantId, account.userId).map { it.eventId })
    }

    @Test fun incompleteOrContradictoryResultsLeaveEverythingPending() = runTest {
        val events = staged("a", "b"); val ids = events.map { it.event_id }
        val receiptMissing = events.map { it.copy(server_url = scope.server) }
        val rejected = BulkEventResult(ids[1], "rejected", "X", "Nein")
        assertNull(BulkSyncResponse(1, 0, 2, null, listOf(rejected)).outcomes(events, account))
        assertNull(BulkSyncResponse(1, 0, 2, null, listOf(rejected, BulkEventResult(ids[0], "booked"))).outcomes(events, account))
        assertNull(BulkSyncResponse(1, 0, 2).outcomes(events, account))
        assertEquals(listOf(PositionOutcome.Open, PositionOutcome.Rejected("Nein")),
            BulkSyncResponse(1, 0, 2, null, listOf(BulkEventResult(ids[0], "booked"), rejected)).outcomes(receiptMissing, account))
        answering(BulkEventResult(ids[0], "neu"), BulkEventResult(ids[1], "rejected"))
        assertEquals(BookingOutcome.QUEUED, queue.submit(events).getOrThrow())
        assertEquals(2, dao.getPending(account.tenantId, account.userId).size)
    }

    @Test fun completelyRefusedBookingClosesWithoutProtocolAndMayThenBeRemoved() = runTest {
        val event = staged("a").single(); server(setOf("a"))
        assertTrue(queue.submit(listOf(event)).isFailure)
        assertTrue("Open bookings protect their rows", scanner.deletePendingScan(row(event).id).isFailure)
        assertEquals(0, recovery.releaseRejected("checkout"))
        assertTrue(journal.read("checkout")!!.withoutBooking)
        verify(exactly = 1) { protocols.removeOpen(any()) }
        assertTrue("A closed refusal must not be booked later by accident", scanner.retryPendingScan(row(event).id).isFailure)
        val id = row(event).id
        assertTrue(scanner.deletePendingScan(id).isSuccess); assertNull(dao.getById(id))
    }

    @Test fun uncertainResultCanNeitherBeReleasedNorDeleted() = runTest {
        val event = staged("a").single()
        coEvery { api.syncOffline(any(), any(), any()) } throws IOException("answer lost")
        assertEquals(BookingOutcome.QUEUED, queue.submit(listOf(event)).getOrThrow())
        assertFalse(recovery.releasable("checkout")); assertTrue(runCatching { recovery.releaseRejected("checkout") }.isFailure)
        assertTrue(scanner.deletePendingScan(row(event).id).isFailure); assertNotNull(dao.getById(row(event).id))
    }

    @Test fun refusedPositionOfOpenBookingMayBeRetriedAndThenSucceeds() = runTest {
        mockkObject(SyncWorker.Companion); every { SyncWorker.enqueue(any()) } just Runs
        val event = staged("a").single(); server(setOf("a")); queue.submit(listOf(event))
        assertTrue(scanner.retryPendingScan(row(event).id).isSuccess); assertNull(row(event).reviewReason)
        server(emptySet())
        assertFalse(PendingScanSync(api, dao, tokens).sync())
        assertTrue(row(event).acknowledged)
    }

    @Test fun backgroundSyncKeepsRefusalVisibleAndContinuesWithTheOthers() = runTest {
        val events = staged("a", "b"); dao.stageBookings(events, account); val booked = server(setOf("a"))
        assertFalse(PendingScanSync(api, dao, tokens).sync())
        assertTrue(row(events[0]).rejectedByServer()); assertTrue(row(events[1]).acknowledged); assertEquals(listOf("b"), booked)
    }

    @Test fun oldUnknownBarcodeBecomesVisibleInsteadOfRetryingForever() = runTest {
        val id = dao.insert(PendingScanEntity(barcode = "WEG", scanType = "in", projectId = null, notes = null, timestamp = 1,
            userId = account.userId, tenantId = account.tenantId, deviceId = "old"))
        coEvery { api.resolveBarcode("WEG", any(), any()) } returns Response.error(404, "{}".toResponseBody())
        assertFalse(PendingScanSync(api, dao, tokens).sync())
        assertTrue(dao.getById(id)!!.failed); assertNotNull(dao.getById(id)!!.reviewReason)
    }

    @Test fun oldCodeOfSeveralDevicesIsNeverBookedByGuessing() = runTest {
        val id = dao.insert(PendingScanEntity(barcode = "DOPPELT", scanType = "in", projectId = null, notes = null, timestamp = 1,
            userId = account.userId, tenantId = account.tenantId, deviceId = "old"))
        coEvery { api.resolveBarcode("DOPPELT", any(), any()) } returns Response.error(409, "{}".toResponseBody())
        assertFalse(PendingScanSync(api, dao, tokens).sync())
        assertTrue(dao.getById(id)!!.failed); assertTrue(dao.getById(id)!!.reviewReason!!.contains("mehreren Geräten"))
    }
}
