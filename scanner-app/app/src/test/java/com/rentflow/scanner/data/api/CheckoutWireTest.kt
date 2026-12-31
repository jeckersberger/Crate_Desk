package com.rentflow.scanner.data.api

import android.content.Context
import android.provider.Settings
import com.google.gson.Gson
import com.rentflow.scanner.data.db.canonicalEvent
import com.rentflow.scanner.data.db.PendingScanDao
import com.rentflow.scanner.data.db.toPendingScan
import com.rentflow.scanner.data.preferences.QueueOwner
import com.rentflow.scanner.data.preferences.TokenManager
import com.rentflow.scanner.data.repository.BookingOutcome
import com.rentflow.scanner.data.repository.BookingQueue
import com.rentflow.scanner.data.repository.ScannerRepository
import com.rentflow.scanner.domain.model.Equipment
import com.rentflow.scanner.domain.model.EquipmentStatus
import io.mockk.*
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.async
import org.junit.After
import org.junit.Assert.*
import org.junit.Before
import org.junit.Test
import retrofit2.Response
import java.util.UUID

class CheckoutWireTest {
    private val api = mockk<ScannerApi>()
    private val dao = BookingQueueTest.MemoryQueue()
    private val token = mockk<TokenManager>()
    private val owner = QueueOwner("tenant", "user")
    private val context = mockk<Context>(relaxed = true)
    private val queue = BookingQueue(api, dao, token)
    private val recovery = mockk<com.rentflow.scanner.data.repository.BookingRecovery> {
        coEvery { canonical(any()) } answers { firstArg() }
    }
    private val repository = ScannerRepository(api, dao, queue, token, context, recovery)
    private val equipment = Equipment("eq-a", "", "RFID only", "", EquipmentStatus.AVAILABLE, null, null, rfidTag = "TAG", imageUrl = null)
    @Before fun setup() {
        every { token.currentOwner() } returns owner
        mockkStatic(Settings.Secure::class)
        every { Settings.Secure.getString(any(), any()) } returns "device"
    }
    @After fun cleanup() { unmockkStatic(Settings.Secure::class) }

    @Test fun realRepositoryAndQueueSendExplicitQuantityEmptyDispositionAndDistinctIdsForBlankBarcodes() = runTest {
        val captured = slot<BulkSyncRequest>()
        coEvery { api.syncOffline(capture(captured), owner) } answers {
            Response.success(ApiResponse(BulkSyncResponse(2, 0, 2), null))
        }
        val second = equipment.copy(id = "eq-b", rfidTag = "OTHER")
        val result = repository.completeCheckout("session", "project", listOf(equipment, second), mapOf("eq-a" to 3, "eq-b" to 2))
        assertEquals(BookingOutcome.CONFIRMED, result.getOrThrow())
        val events = captured.captured.events
        assertEquals(2, events.map { it.event_id }.toSet().size)
        val json = Gson().toJsonTree(captured.captured).asJsonObject.getAsJsonArray("events")
        assertEquals(3, json[0].asJsonObject.get("quantity").asInt)
        assertEquals("", json[0].asJsonObject.get("disposition").asString)
        assertEquals("", json[0].asJsonObject.get("barcode").asString)
        assertEquals("eq-a", json[0].asJsonObject.get("equipment_id").asString)
        assertEquals(BookingOutcome.CONFIRMED, repository.completeCheckout("session", "project", listOf(equipment, second), mapOf("eq-a" to 3, "eq-b" to 2)).getOrThrow())
        coVerify(exactly = 1) { api.syncOffline(any(), any()) }
        assertTrue(repository.completeCheckout("session", "project", listOf(equipment), mapOf("eq-a" to 1)).isFailure)
    }

    @Test fun oldAcknowledgedReceiptIsReusedWithoutNewCommandOrNetworkWrite() = runTest {
        val id = UUID.nameUUIDFromBytes("old:checkout:".toByteArray()).toString()
        val original = BulkScanEvent(id, "device", "", "checkout", "2026-09-19T10:00:00Z", "eq-a", "project", quantity = 1, disposition = "serviceable")
        dao.insert(original.toPendingScan(owner).copy(acknowledged = true))
        assertEquals(BookingOutcome.CONFIRMED, repository.completeCheckout("old", "project", listOf(equipment)).getOrThrow())
        assertEquals(original, dao.getByEventId(id, "tenant", "user")!!.canonicalEvent())
        coVerify(exactly = 0) { api.syncOffline(any(), any()) }
    }

    @Test fun oldUnconfirmedCheckoutIsMarkedForReviewWithoutMutatingSavedPayload() = runTest {
        val id = UUID.nameUUIDFromBytes("old:checkout:".toByteArray()).toString()
        val original = BulkScanEvent(id, "device", "", "checkout", "2026-09-19T10:00:00Z", "eq-a", "project", quantity = 1, disposition = "serviceable")
        dao.insert(original.toPendingScan(owner))
        assertTrue(repository.completeCheckout("old", "project", listOf(equipment)).isFailure)
        val saved = dao.getByEventId(id, "tenant", "user")!!
        assertTrue(saved.failed)
        assertEquals(original, saved.canonicalEvent())
        coVerify(exactly = 0) { api.syncOffline(any(), any()) }
    }

    @Test fun accountSwitchDuringLegacyLookupCannotAssignNewBookingToNextAccount() = runTest {
        var active = owner
        every { token.currentOwner() } answers { active }
        val entered = CompletableDeferred<Unit>()
        val release = CompletableDeferred<Unit>()
        val delayed = object : PendingScanDao by dao {
            override suspend fun getByEventId(eventId: String, tenantId: String, userId: String): com.rentflow.scanner.data.db.PendingScanEntity? {
                entered.complete(Unit)
                release.await()
                return dao.getByEventId(eventId, tenantId, userId)
            }
        }
        val repo = ScannerRepository(api, delayed, BookingQueue(api, delayed, token), token, context, recovery)
        val result = async { repo.completeCheckout("switch", "project", listOf(equipment, equipment.copy(id = "eq-b"))) }
        entered.await()
        active = QueueOwner("other-tenant", "other-user")
        release.complete(Unit)
        assertTrue(result.await().isFailure)
        assertTrue(dao.getPending(active.tenantId, active.userId).isEmpty())
        assertTrue(dao.getPending(owner.tenantId, owner.userId).isEmpty())
        coVerify(exactly = 0) { api.syncOffline(any(), any()) }
        assertTrue(queue.submit(emptyList(), owner).isFailure)
    }
}
