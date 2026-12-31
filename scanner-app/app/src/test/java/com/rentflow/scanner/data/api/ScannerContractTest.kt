package com.rentflow.scanner.data.api

import com.google.gson.Gson
import com.google.gson.reflect.TypeToken
import com.rentflow.scanner.data.db.PendingScanEntity
import com.rentflow.scanner.data.db.toPendingScan
import com.rentflow.scanner.data.repository.toEquipment
import com.rentflow.scanner.domain.model.EquipmentStatus
import com.rentflow.scanner.worker.toBulkEvent
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class ScannerContractTest {
    private val gson = Gson()

    @Test
    fun bulkRequestUsesServerEnvelopeAndStableEventId() {
        val pending = PendingScanEntity(
            id = 17, barcode = "BAR-17", scanType = "out", projectId = "project-id",
            notes = null, timestamp = 1_700_000_000_000, userId = "", deviceId = "device-1",
            eventId = "cb2dd7bf-d526-4bb2-911c-cde6f676ab93", equipmentId = "equipment-id",
        )
        val event = pending.toBulkEvent()
        val request = gson.toJsonTree(BulkSyncRequest(listOf(event))).asJsonObject
        val first = request.getAsJsonArray("events")[0].asJsonObject

        assertEquals("checkout", first.get("action").asString)
        assertEquals(pending.eventId, first.get("event_id").asString)
        assertEquals("equipment-id", first.get("equipment_id").asString)
        assertEquals("project-id", first.get("project_id").asString)
        assertEquals("2023-11-14T22:13:20Z", first.get("timestamp").asString)
        assertEquals(1, first.get("quantity").asInt)
        assertEquals("serviceable", first.get("disposition").asString)
        assertFalse(request.has("scans"))
    }

    @Test
    fun legacyQueueRowsGetDeterministicIds() {
        val pending = PendingScanEntity(
            id = 42, barcode = "BAR-42", scanType = "in", projectId = null,
            notes = "damaged", timestamp = 1_700_000_000_000, userId = "", deviceId = "device-1",
        )
        assertEquals(pending.toBulkEvent().event_id, pending.toBulkEvent().event_id)
        assertEquals("checkin", pending.toBulkEvent().action)
        assertTrue(pending.toBulkEvent().event_id.isNotBlank())
    }

    @Test
    fun resolveResponseMapsNestedEquipment() {
        val json = """{"data":{"found":true,"equipment":{"id":"cb2dd7bf-d526-4bb2-911c-cde6f676ab93","barcode":"BAR-1","name":"Case","status":"damaged","rfid_tag":"RFID-1"}},"error":null}"""
        val type = object : TypeToken<ApiResponse<ResolvedEquipment>>() {}.type
        val data = gson.fromJson<ApiResponse<ResolvedEquipment>>(json, type).data!!

        assertTrue(data.found)
        assertEquals("BAR-1", data.equipment!!.toEquipment().barcode)
        assertEquals(EquipmentStatus.DAMAGED, data.equipment.toEquipment().status)
    }

    @Test
    fun partialBulkResponseDoesNotAcknowledgeEvents() {
        assertFalse(BulkSyncResponse(inserted = 1, skipped = 0, total = 2).acknowledges(2))
        assertTrue(BulkSyncResponse(inserted = 1, skipped = 1, total = 2).acknowledges(2))
        assertFalse(null.acknowledges(1))
        assertFalse(BulkSyncResponse(inserted = -1, skipped = 3, total = 2).acknowledges(2))
        assertFalse(BulkSyncResponse(inserted = 2, skipped = 1, total = 2).acknowledges(2))
        assertFalse(BulkSyncResponse(inserted = Int.MAX_VALUE, skipped = Int.MAX_VALUE, total = -2).acknowledges(-2))
    }

    @Test
    fun canonicalQueuePayloadPreservesNanosecondsQuantityAndDisposition() {
        val event = BulkScanEvent(
            event_id = "cb2dd7bf-d526-4bb2-911c-cde6f676ab93", device_id = "device-1",
            barcode = "BAR-17", action = "checkin", timestamp = "2026-09-19T12:00:00.123456789Z",
            equipment_id = "equipment-1", condition_rating = 2, condition_notes = "broken",
            quantity = 3, disposition = "damaged",
        )
        val pending = event.toPendingScan()
        assertEquals(event, pending.toBulkEvent())
        // A different barcode resolution must never replace a previously sent ID.
        assertEquals(event, pending.toBulkEvent("different-equipment"))
        val serialized = gson.toJsonTree(pending.toBulkEvent()).asJsonObject
        assertEquals(3, serialized.get("quantity").asInt)
        assertEquals("damaged", serialized.get("disposition").asString)
        assertFalse(serialized.has("project_id"))
    }
}
