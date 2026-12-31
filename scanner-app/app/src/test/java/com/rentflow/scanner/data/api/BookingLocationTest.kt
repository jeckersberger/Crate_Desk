package com.rentflow.scanner.data.api

import com.google.gson.Gson
import com.google.gson.GsonBuilder
import com.rentflow.scanner.data.db.*
import com.rentflow.scanner.data.preferences.*
import com.rentflow.scanner.data.repository.*
import com.rentflow.scanner.worker.PendingScanSync
import io.mockk.*
import kotlinx.coroutines.test.runTest
import org.junit.Assert.*
import org.junit.Test
import retrofit2.Response
import java.io.IOException
import java.util.UUID

class BookingLocationTest {
    private val owner = QueueOwner(UUID.randomUUID().toString(), UUID.randomUUID().toString())
    private val equipment = UUID.randomUUID().toString()
    private val location = UUID.randomUUID().toString()
    private val event = BulkScanEvent(UUID.randomUUID().toString(), "scanner", "BAR", "checkout", "2026-09-28T12:00:00Z",
        equipment, UUID.randomUUID().toString(), quantity = 2, location_id = location)
    private val api = mockk<ScannerApi>()
    private val dao = BookingQueueTest.MemoryQueue()
    private val tokens = mockk<TokenManager>().also { every { it.currentOwner() } returns owner }
    private val queue = BookingQueue(api, dao, tokens)
    private fun receipt(e: BulkScanEvent = event) = BookingReceipt(serverEventId(owner.tenantId, e.event_id), owner.tenantId, owner.userId,
        equipment, e.action, e.quantity, if (e.action == "checkin") null else e.location_id,
        if (e.action == "checkin") e.location_id else null, 7)
    @Test fun queueSerializesSelectorsAndRefusesChangedLocations() = runTest {
        coEvery { api.syncOffline(any(), any()) } throws IOException("offline")
        assertEquals(BookingOutcome.QUEUED, queue.submit(listOf(event)).getOrThrow())
        val saved = dao.getByEventId(event.event_id, owner.tenantId, owner.userId)!!.canonicalEvent()!!
        assertEquals(event, saved)
        for (changed in listOf(event.copy(location_id = UUID.randomUUID().toString()), event.copy(location_id = null, source_unassigned = true), event.copy(allocation_id = UUID.randomUUID().toString()))) {
            assertTrue(queue.submit(listOf(changed)).isFailure)
        }
        coVerify(exactly = 1) { api.syncOffline(any(), any()) }
    }
    @Test fun explicitSelectorsNeedMatchingPhysicalReceipt() = runTest {
        coEvery { api.syncOffline(any(), any()) } returns Response.success(ApiResponse(BulkSyncResponse(1,0,1),null))
        assertEquals(BookingOutcome.QUEUED, queue.submit(listOf(event)).getOrThrow())
        coEvery { api.syncOffline(any(), any()) } returns Response.success(ApiResponse(BulkSyncResponse(0,1,1,listOf(receipt())),null))
        assertEquals(BookingOutcome.CONFIRMED, queue.submit(listOf(event)).getOrThrow())
        assertTrue(dao.getByEventId(event.event_id,owner.tenantId,owner.userId)!!.acknowledged)
    }
    @Test fun workerRejectsWrongReceiptAndThenAcceptsOriginalReplay() = runTest {
        dao.insert(event.toPendingScan(owner))
        val worker = PendingScanSync(api, dao, tokens)
        coEvery { api.syncOffline(any(), any()) } returns Response.success(ApiResponse(BulkSyncResponse(1,0,1,listOf(receipt().copy(from_location_id = UUID.randomUUID().toString()))),null))
        assertTrue(worker.sync())
        assertFalse(dao.getByEventId(event.event_id,owner.tenantId,owner.userId)!!.acknowledged)
        coEvery { api.syncOffline(any(), any()) } returns Response.success(ApiResponse(BulkSyncResponse(0,1,1,listOf(receipt())),null))
        assertFalse(worker.sync())
        assertTrue(dao.getByEventId(event.event_id,owner.tenantId,owner.userId)!!.acknowledged)
    }
    @Test fun receiptBindsActorEquipmentOperationAndSource() {
        for (bad in listOf(receipt().copy(user_id = UUID.randomUUID().toString()), receipt().copy(equipment_id = UUID.randomUUID().toString()),
            receipt().copy(id = UUID.randomUUID().toString()), receipt().copy(stock_revision = 0), receipt().copy(quantity = 1))) {
            assertFalse(BulkSyncResponse(1,0,1,listOf(bad)).acknowledges(listOf(event),owner))
        }
        val unassigned = event.copy(location_id = null, source_unassigned = true)
        assertTrue(BulkSyncResponse(1,0,1,listOf(receipt(unassigned))).acknowledges(listOf(unassigned),owner))
        assertFalse(BulkSyncResponse(1,0,1,listOf(receipt())).acknowledges(listOf(unassigned),owner))
        val checkin = event.copy(action = "checkin", disposition = "damaged")
        assertTrue(BulkSyncResponse(1,0,1,listOf(receipt(checkin))).acknowledges(listOf(checkin),owner))
        val inferred = event.copy(location_id = null, server_url = "http://original.invalid")
        assertTrue(BulkSyncResponse(1,0,1,listOf(receipt())).acknowledges(listOf(inferred),owner))
    }
    @Test fun oldCanonicalJsonRemainsReadableAndSettleable() {
        val old = Gson().toJsonTree(event.copy(location_id = null)).asJsonObject.apply { remove("source_unassigned"); remove("allocation_id") }
        val restored = Gson().fromJson(old, BulkScanEvent::class.java)
        assertFalse(restored.source_unassigned)
        assertNull(restored.location_id)
        assertTrue(BulkSyncResponse(0,1,1).acknowledges(listOf(restored),owner))
    }
    @Test fun explicitNullPhysicalFieldsAreRequiredAndDecoded() {
        val gson = GsonBuilder().serializeNulls().create()
        val unassigned = receipt(event.copy(location_id = null, source_unassigned = true))
        val wire = gson.toJsonTree(unassigned).asJsonObject
        assertEquals(unassigned, gson.fromJson(wire, BookingReceipt::class.java))
        wire.remove("from_location_id")
        assertTrue(runCatching { gson.fromJson(wire, BookingReceipt::class.java) }.isFailure)
    }
    @Test fun impossibleSelectorCombinationsNeverStage() = runTest {
        assertTrue(queue.submit(listOf(event.copy(source_unassigned = true))).isFailure)
        assertTrue(queue.submit(listOf(event.copy(location_id = "not-an-id"))).isFailure)
        assertTrue(queue.submit(listOf(event.copy(action = "checkin", location_id = null, source_unassigned = true))).isFailure)
        assertTrue(dao.getPending(owner.tenantId,owner.userId).isEmpty())
        coVerify(exactly = 0) { api.syncOffline(any(),any()) }
    }
    @Test fun newServerBoundBookingsKeepOriginalServerAcrossWorkerReplay() = runTest {
        val bound = event.copy(server_url = "http://original.invalid")
        coEvery { api.syncOffline(any(), owner, RfidServer(bound.server_url!!)) } throws IOException("server changed")
        assertEquals(BookingOutcome.QUEUED, queue.submit(listOf(bound)).getOrThrow())
        val frozen = dao.getByEventId(event.event_id, owner.tenantId, owner.userId)!!.canonicalEvent()!!
        assertEquals(bound.server_url, frozen.server_url)
        assertTrue(queue.submit(listOf(bound.copy(server_url = "http://other.invalid"))).isFailure)
        assertTrue(PendingScanSync(api, dao, tokens).sync())
        coVerify(exactly = 2) { api.syncOffline(any(), owner, RfidServer(bound.server_url!!)) }
    }
    @Test fun newUnassignedCheckinNeedsPhysicalProofBeforeQueueOrWorkerAcknowledgement() = runTest {
        val unassigned = event.copy(action = "checkin", disposition = "serviceable", location_id = null,
            source_unassigned = false, server_url = "http://original.invalid")
        val server = RfidServer(unassigned.server_url!!)
        coEvery { api.syncOffline(any(), owner, server) } returns Response.success(ApiResponse(BulkSyncResponse(1,0,1),null))
        assertEquals(BookingOutcome.QUEUED, queue.submit(listOf(unassigned)).getOrThrow())
        assertFalse(dao.getByEventId(event.event_id, owner.tenantId, owner.userId)!!.acknowledged)
        val wrong = receipt(unassigned).copy(to_location_id = location)
        coEvery { api.syncOffline(any(), owner, server) } returns Response.success(ApiResponse(BulkSyncResponse(0,1,1,listOf(wrong)),null))
        val worker = PendingScanSync(api, dao, tokens)
        assertTrue(worker.sync())
        assertFalse(dao.getByEventId(event.event_id, owner.tenantId, owner.userId)!!.acknowledged)
        val missingRevision = receipt(unassigned).copy(stock_revision = 0)
        assertFalse(BulkSyncResponse(0,1,1,listOf(missingRevision)).acknowledges(listOf(unassigned),owner))
        coEvery { api.syncOffline(any(), owner, server) } returns Response.success(ApiResponse(BulkSyncResponse(0,1,1,listOf(receipt(unassigned))),null))
        assertFalse(worker.sync())
        assertTrue(dao.getByEventId(event.event_id, owner.tenantId, owner.userId)!!.acknowledged)
    }
}
