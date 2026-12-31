package com.rentflow.scanner.data.api

import com.rentflow.scanner.data.db.PendingScanDao
import com.rentflow.scanner.data.db.PendingScanEntity
import com.rentflow.scanner.data.db.observeForOwner
import com.rentflow.scanner.data.db.rejectedByServer
import com.rentflow.scanner.data.db.observeCountForOwner
import com.rentflow.scanner.data.repository.BookingOutcome
import com.rentflow.scanner.data.repository.BookingQueue
import com.rentflow.scanner.data.preferences.QueueOwner
import com.rentflow.scanner.data.preferences.TokenManager
import com.rentflow.scanner.worker.PendingScanSync
import io.mockk.every
import io.mockk.coEvery
import io.mockk.coVerify
import io.mockk.mockk
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.runTest
import okhttp3.ResponseBody.Companion.toResponseBody
import org.junit.Assert.*
import org.junit.Test
import retrofit2.Response
import java.io.IOException

@OptIn(ExperimentalCoroutinesApi::class)
class BookingQueueTest {
    private val api = mockk<ScannerApi>()
    private val dao = MemoryQueue()
    private val ownerA = QueueOwner("tenant-a", "user-a")
    private val ownerB = QueueOwner("tenant-b", "user-b")
    private var activeOwner: QueueOwner? = ownerA
    private val tokens = mockk<TokenManager>().also { every { it.currentOwner() } answers { activeOwner } }
    private val queue = BookingQueue(api, dao, tokens)
    private val sync = PendingScanSync(api, dao, tokens)
    private val event = BulkScanEvent(
        event_id = "cb2dd7bf-d526-4bb2-911c-cde6f676ab93", device_id = "scanner-1",
        barcode = "BAR-1", action = "checkin", timestamp = "2026-09-19T12:00:00.123456789Z",
        equipment_id = "equipment-1", project_id = "project-1", condition_rating = 5,
        condition_notes = "OK", quantity = 1, disposition = "serviceable",
    )

    @Test fun attemptedLostResponseAndPartialBulkFailureCannotBeDeleted() = runTest {
        coEvery { api.syncOffline(any(), any(), any()) } throws IOException("lost after commit")
        queue.submit(listOf(event))
        val saved = dao.getByEventId(event.event_id, ownerA.tenantId, ownerA.userId)!!
        assertTrue(saved.attempted)
        dao.deleteById(saved.id, ownerA.tenantId, ownerA.userId)
        assertNotNull(dao.getById(saved.id))
        val second = event.copy(event_id = "d39cce54-1ec7-4f51-a071-0dbce81f063e", equipment_id = "equipment-2")
        coEvery { api.syncOffline(any(), any(), any()) } returns Response.error(409, "later event failed".toResponseBody())
        queue.submit(listOf(event, second))
        for (e in listOf(event, second)) {
            val row = dao.getByEventId(e.event_id, ownerA.tenantId, ownerA.userId)!!
            assertTrue(row.attempted); dao.deleteById(row.id, ownerA.tenantId, ownerA.userId); assertNotNull(dao.getById(row.id))
        }
    }
    @Test
    fun lostResponseRetryUsesExactPersistedPayload() = runTest {
        val requests = mutableListOf<BulkSyncRequest>()
        coEvery { api.syncOffline(capture(requests), any()) } throws IOException("lost response")
        assertEquals(BookingOutcome.QUEUED, queue.submit(listOf(event)).getOrThrow())
        queue.submit(listOf(event.copy(timestamp = "2026-09-20T12:00:00Z"))).getOrThrow()
        assertEquals(2, requests.size)
        assertEquals(requests[0], requests[1])
        assertEquals(event, requests[1].events.single())
        assertEquals(1, dao.getPending(ownerA.tenantId, ownerA.userId).size)
    }

    @Test
    fun changesToPendingOperationAreRejectedWithoutNetwork() = runTest {
        coEvery { api.syncOffline(any(), any()) } throws IOException("offline")
        queue.submit(listOf(event)).getOrThrow()
        listOf(
            event.copy(quantity = 2), event.copy(disposition = "damaged"),
            event.copy(condition_rating = 2), event.copy(condition_notes = "changed"),
            event.copy(project_id = "other"), event.copy(equipment_id = "other"),
        ).forEach { changed -> assertTrue(queue.submit(listOf(changed)).isFailure) }
        coVerify(exactly = 1) { api.syncOffline(any(), any()) }
        assertEquals(1, dao.getPending(ownerA.tenantId, ownerA.userId).size)
    }

    @Test
    fun acknowledgedReceiptPreventsMutatedReplayAndExtraRequests() = runTest {
        coEvery { api.syncOffline(any(), any()) } returns Response.success(ApiResponse(BulkSyncResponse(1, 0, 1), null))
        assertEquals(BookingOutcome.CONFIRMED, queue.submit(listOf(event)).getOrThrow())
        assertEquals(BookingOutcome.CONFIRMED, queue.submit(listOf(event.copy(timestamp = "2026-09-20T12:00:00Z"))).getOrThrow())
        assertTrue(queue.submit(listOf(event.copy(disposition = "damaged"))).isFailure)
        assertTrue(dao.getPending(ownerA.tenantId, ownerA.userId).isEmpty())
        assertNotNull(dao.getByEventId(event.event_id, ownerA.tenantId, ownerA.userId))
        coVerify(exactly = 1) { api.syncOffline(any(), any()) }
    }

    @Test
    fun partialAcknowledgementLeavesOriginalRowPending() = runTest {
        coEvery { api.syncOffline(any(), any()) } returns Response.success(ApiResponse(BulkSyncResponse(0, 0, 1), null))
        assertEquals(BookingOutcome.QUEUED, queue.submit(listOf(event)).getOrThrow())
        assertEquals(1, dao.getPending(ownerA.tenantId, ownerA.userId).size)
        assertFalse(dao.getPending(ownerA.tenantId, ownerA.userId).single().acknowledged)
    }

    @Test
    fun rejectedOperationsRemainVisibleAndNeedExplicitRetry() = runTest {
        coEvery { api.syncOffline(any(), any()) } returns Response.error(409, "conflict".toResponseBody())
        assertTrue(queue.submit(listOf(event)).isFailure)
        assertTrue(requireNotNull(dao.getByEventId(event.event_id, ownerA.tenantId, ownerA.userId)).failed)
        assertTrue(queue.submit(listOf(event)).isFailure)
        coVerify(exactly = 1) { api.syncOffline(any(), any()) }
    }

    @Test
    fun checkinCanOmitProjectButCheckoutCannot() = runTest {
        coEvery { api.syncOffline(any(), any()) } throws IOException("offline")
        assertTrue(queue.submit(listOf(event.copy(action = "checkout", project_id = null))).isFailure)
        assertEquals(BookingOutcome.QUEUED, queue.submit(listOf(event.copy(project_id = null))).getOrThrow())
    }

    @Test
    fun legacyFreezeKeepsFirstResolvedEquipment() = runTest {
        val id = dao.insert(PendingScanEntity(barcode = "BAR-1", scanType = "in", projectId = null,
            notes = null, timestamp = 1, userId = ownerA.userId, tenantId = ownerA.tenantId, deviceId = "scanner-1"))
        val row = requireNotNull(dao.getById(id))
        val first = dao.freezeLegacy(row, event, ownerA)
        val second = dao.freezeLegacy(row, event.copy(equipment_id = "different"), ownerA)
        assertEquals(first.canonicalPayload, second.canonicalPayload)
        assertEquals("equipment-1", second.equipmentId)
    }

    @Test
    fun accountSwitchCannotReplayOrAcknowledgeAnotherOwnersCommand() = runTest {
        coEvery { api.syncOffline(any(), any()) } throws IOException("offline")
        assertEquals(BookingOutcome.QUEUED, queue.submit(listOf(event)).getOrThrow())
        activeOwner = ownerB
        assertFalse(sync.sync())
        assertTrue(queue.submit(listOf(event)).isFailure)
        assertNull(dao.getByEventId(event.event_id, ownerB.tenantId, ownerB.userId))
        coVerify(exactly = 1) { api.syncOffline(any(), any()) }
        activeOwner = ownerA
        coEvery { api.syncOffline(any(), ownerA) } returns Response.success(ApiResponse(BulkSyncResponse(0, 1, 1), null))
        assertFalse(sync.sync())
        assertTrue(requireNotNull(dao.getByEventId(event.event_id, ownerA.tenantId, ownerA.userId)).acknowledged)
        activeOwner = ownerB
        assertTrue(queue.submit(listOf(event)).isFailure)
        coVerify(exactly = 2) { api.syncOffline(any(), ownerA) }
    }

    @Test
    fun logoutSendsNothingAndMatchingOwnerResumes() = runTest {
        coEvery { api.syncOffline(any(), any()) } throws IOException("offline")
        queue.submit(listOf(event)).getOrThrow()
        activeOwner = null
        assertFalse(sync.sync())
        assertTrue(queue.submit(listOf(event)).isFailure)
        coVerify(exactly = 1) { api.syncOffline(any(), any()) }
        activeOwner = ownerA
        assertTrue(sync.sync())
        coVerify(exactly = 2) { api.syncOffline(any(), ownerA) }
    }

    @Test
    fun unownedLegacyRowsRequireManualReviewAndNeverResolveOrSend() = runTest {
        val id = dao.insert(PendingScanEntity(barcode = "OLD", scanType = "out", projectId = "project",
            notes = null, timestamp = 1, userId = "", deviceId = "scanner"))
        assertFalse(sync.sync())
        val row = requireNotNull(dao.getById(id))
        assertTrue(row.failed)
        assertNotNull(row.reviewReason)
        assertNull(row.tenantId)
        dao.resetRetry(id, ownerA.tenantId, ownerA.userId)
        assertTrue(requireNotNull(dao.getById(id)).failed)
        coVerify(exactly = 0) { api.syncOffline(any(), any()) }
        coVerify(exactly = 0) { api.resolveBarcode(any(), any()) }
    }

    @Test
    fun visibleRowsAndCountsRebindOnAccountSwitchAndLogout() = runTest {
        dao.stageBookings(listOf(event), ownerA)
        dao.stageBookings(listOf(event.copy(event_id = "other-id", barcode = "PRIVATE-B")), ownerB)
        dao.insert(PendingScanEntity(barcode = "LEGACY-PRIVATE", scanType = "in", projectId = null,
            notes = null, timestamp = 1, userId = "", deviceId = "old"))
        val owners = MutableStateFlow<QueueOwner?>(ownerA)
        val visible = mutableListOf<List<PendingScanEntity>>()
        val counts = mutableListOf<Int>()
        backgroundScope.launch { dao.observeForOwner(owners).collect { visible.add(it) } }
        backgroundScope.launch { dao.observeCountForOwner(owners).collect { counts.add(it) } }
        runCurrent()
        assertEquals(listOf(event.barcode), visible.last().map { it.barcode })
        assertEquals(1, counts.last())
        owners.value = ownerB
        runCurrent()
        assertEquals(listOf("PRIVATE-B"), visible.last().map { it.barcode })
        assertEquals(1, counts.last())
        assertEquals(1, dao.observeUnownedCount().first())
        assertFalse(visible.flatten().any { it.barcode == "LEGACY-PRIVATE" })
        owners.value = null
        runCurrent()
        assertTrue(visible.last().isEmpty())
        assertEquals(0, counts.last())
    }

    @Test
    fun deletingAndResettingRequireOwnerAndNeverTouchLegacyOrReceipts() = runTest {
        val owned = dao.stageBookings(listOf(event), ownerA).single()
        val legacyId = dao.insert(PendingScanEntity(barcode = "OLD", scanType = "in", projectId = null,
            notes = null, timestamp = 1, userId = "", deviceId = "old", failed = true))
        dao.markFailed(owned.id, "Vom Server abgelehnt (409): belegt")
        dao.deleteById(owned.id, ownerB.tenantId, ownerB.userId)
        dao.resetRetry(owned.id, ownerB.tenantId, ownerB.userId)
        assertTrue(requireNotNull(dao.getById(owned.id)).failed)
        dao.deleteById(legacyId, ownerA.tenantId, ownerA.userId)
        assertNotNull(dao.getById(legacyId))
        dao.resetRetry(owned.id, ownerA.tenantId, ownerA.userId)
        assertFalse(requireNotNull(dao.getById(owned.id)).failed)
        dao.acknowledge(listOf(event.event_id), ownerA.tenantId, ownerA.userId)
        dao.deleteById(owned.id, ownerA.tenantId, ownerA.userId)
        assertNotNull(dao.getById(owned.id))
        val removable = dao.stageBookings(listOf(event.copy(event_id = "delete-own")), ownerA).single()
        dao.deleteById(removable.id, ownerA.tenantId, ownerA.userId)
        assertNull(dao.getById(removable.id))
    }

    class MemoryQueue : PendingScanDao {
        private val rows = mutableMapOf<Long, PendingScanEntity>()
        override suspend fun insert(scan: PendingScanEntity): Long {
            if (scan.eventId != null && rows.values.any { it.eventId == scan.eventId }) return -1
            val id = (rows.keys.maxOrNull() ?: 0L) + 1
            rows[id] = scan.copy(id = id)
            return id
        }
        override suspend fun getByEventId(eventId: String, tenantId: String, userId: String) = rows.values.find { it.eventId == eventId && it.tenantId == tenantId && it.userId == userId }
        override suspend fun getById(id: Long) = rows[id]
        override suspend fun getPending(tenantId: String, userId: String) = rows.values.filter { !it.failed && !it.acknowledged && it.tenantId == tenantId && it.userId == userId }
        override suspend fun getUnacknowledged(tenantId: String, userId: String) = rows.values.filter { !it.acknowledged && it.tenantId == tenantId && it.userId == userId }
        override suspend fun getSince(tenantId: String, userId: String, savedAt: Long) = rows.values.filter { !it.failed && (!it.acknowledged || it.timestamp > savedAt) && it.tenantId == tenantId && it.userId == userId }.sortedBy { it.timestamp }
        override fun observeAll(tenantId: String, userId: String): Flow<List<PendingScanEntity>> = flowOf(rows.values.filter { !it.acknowledged && it.tenantId == tenantId && it.userId == userId })
        override fun observePendingCount(tenantId: String, userId: String) = flowOf(rows.values.count { !it.acknowledged && it.tenantId == tenantId && it.userId == userId })
        override fun observeUnownedCount() = flowOf(rows.values.count { !it.acknowledged && (it.tenantId.isNullOrBlank() || it.userId.isBlank()) })
        override suspend fun acknowledge(eventIds: List<String>, tenantId: String, userId: String) {
            rows.replaceAll { _, row -> if (row.eventId in eventIds && row.tenantId == tenantId && row.userId == userId) row.copy(acknowledged = true) else row }
        }
        override suspend fun storeCanonical(id: Long, eventId: String, equipmentId: String?, payload: String) {
            rows[id]?.let { if (it.canonicalPayload == null) rows[id] = it.copy(eventId = eventId, equipmentId = equipmentId, canonicalPayload = payload) }
        }
        override suspend fun incrementRetry(id: Long) { rows[id]?.let { rows[id] = it.copy(retryCount = it.retryCount + 1) } }
        override suspend fun markFailed(id: Long, reason: String) { rows[id]?.let { rows[id] = it.copy(failed = true, retryCount = it.retryCount + 1, reviewReason = reason) } }
        override suspend fun markAttempted(id: Long, tenantId: String, userId: String): Int {
            val row = rows[id] ?: return 0
            if (row.tenantId != tenantId || row.userId != userId) return 0
            rows[id] = row.copy(attempted = true); return 1
        }
        override suspend fun resetRetry(id: Long, tenantId: String, userId: String) { rows[id]?.let { if (!it.acknowledged && it.tenantId == tenantId && it.userId == userId) rows[id] = it.copy(failed = false, retryCount = 0, reviewReason = null) } }
        override suspend fun markUnownedForReview() { rows.replaceAll { _, row -> if (row.tenantId.isNullOrBlank() || row.userId.isBlank()) row.copy(failed = true, reviewReason = "Manual review required") else row } }
        override suspend fun deleteById(id: Long, tenantId: String, userId: String): Int {
            val row = rows[id] ?: return 0
            if (row.acknowledged || (row.attempted && !row.rejectedByServer()) || row.tenantId != tenantId || row.userId != userId) return 0
            rows.remove(id); return 1
        }
    }
}
