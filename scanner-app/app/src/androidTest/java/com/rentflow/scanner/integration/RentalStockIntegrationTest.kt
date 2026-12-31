package com.rentflow.scanner.integration

import android.os.Bundle
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.rentflow.scanner.data.api.ApiResponse
import com.rentflow.scanner.data.api.BulkScanEvent
import com.rentflow.scanner.data.api.BulkSyncRequest
import com.rentflow.scanner.data.api.ProjectAllocationDto
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeTrue
import org.junit.Test
import org.junit.runner.RunWith
import retrofit2.Response

/**
 * Explicit opt-in against a disposable fixture only. Run the first method,
 * prepare quantity two through the web/API harness, then run the second method.
 * RFID-only equipment is resolved through the shipping scanner API before bulk
 * submission by its returned equipment ID. This test does not read hardware.
 */
@RunWith(AndroidJUnit4::class)
class RentalStockIntegrationTest {
    @Test
    fun rejectsUnpreparedCheckout() = isolated("unprepared") { fixture ->
        assertProjection(fixture, packed = 0, checkedOut = 0, returned = 0, damaged = 0)
        val event = event(fixture, "blocked-checkout", "checkout", 2)
        repeat(2) {
            val response = fixture.scanner.syncOffline(BulkSyncRequest(listOf(event)))
            assertEquals("Unprepared RFID checkout must fail with conflict", 409, response.code())
            response.errorBody()?.close()
            assertProjection(fixture, packed = 0, checkedOut = 0, returned = 0, damaged = 0)
        }
        report("unprepared_checkout_rejected")
    }

    @Test
    fun completesPreparedCheckoutAndReturns() = isolated("movement") { fixture ->
        assertProjection(fixture, packed = 2, checkedOut = 0, returned = 0, damaged = 0)
        moveAndReplay(fixture, event(fixture, "checkout", "checkout", 2), 2, 0, 0)
        moveAndReplay(fixture, event(fixture, "serviceable-return", "checkin", 1, "serviceable"), 2, 1, 0)
        moveAndReplay(fixture, event(fixture, "damaged-return", "checkin", 1, "damaged"), 2, 1, 1)
        // Reject a changed payload under an already accepted event ID.
        val changed = event(fixture, "checkout", "checkout", 2).copy(quantity = 1)
        val conflict = fixture.scanner.syncOffline(BulkSyncRequest(listOf(changed)))
        assertEquals("Changed replay payload must be rejected", 409, conflict.code())
        conflict.errorBody()?.close()
        assertProjection(fixture, packed = 2, checkedOut = 2, returned = 1, damaged = 1)
        report("checkout_and_mixed_returns_verified")
    }

    private suspend fun moveAndReplay(
        fixture: RentalIntegrationFixture,
        event: BulkScanEvent,
        checkedOut: Int,
        returned: Int,
        damaged: Int,
    ) {
        val payload = BulkSyncRequest(listOf(event))
        repeat(2) { attempt ->
            val ack = data(fixture.scanner.syncOffline(payload), "bulk acknowledgement")
            assertEquals("Bulk count", 1, ack.total)
            assertEquals("New event count", if (attempt == 0) 1 else 0, ack.inserted)
            assertEquals("Replay count", if (attempt == 0) 0 else 1, ack.skipped)
            assertProjection(fixture, packed = 2, checkedOut = checkedOut, returned = returned, damaged = damaged)
        }
    }

    private suspend fun event(f: RentalIntegrationFixture, step: String, action: String, quantity: Int, disposition: String = ""): BulkScanEvent {
        val resolved = data(f.scanner.resolveBarcode(f.rfid), "RFID resolution")
        assertTrue("RFID identifier was not resolved", resolved.found)
        val equipment = resolved.equipment ?: throw AssertionError("RFID resolution missing equipment")
        assertTrue("RFID resolved a different equipment item", equipment.id == f.equipmentId)
        assertTrue("RFID fixture must have no barcode", equipment.barcode.orEmpty().isEmpty())
        assertTrue("Resolved RFID does not match the fixture", equipment.rfid_tag == f.rfid)
        // ScannerRepository passes the resolved Equipment.id and its actual barcode;
        // SyncWorker preserves that canonical payload without resolving it again.
        return BulkScanEvent(
            event_id = f.eventId(step),
            device_id = f.deviceId,
            barcode = equipment.barcode.orEmpty(),
            action = action,
            timestamp = f.timestamp,
            equipment_id = equipment.id,
            project_id = f.projectId,
            quantity = quantity,
            disposition = disposition,
        )
    }

    private suspend fun assertProjection(f: RentalIntegrationFixture, packed: Int, checkedOut: Int, returned: Int, damaged: Int) {
        // This is the actual Android project-equipment API and DTO used by the app.
        val allocations = data(f.project.listProjectEquipment(f.projectId), "project allocations")
        val matching = allocations.filter { it.id == f.allocationId }
        assertEquals("Expected one authoritative allocation", 1, matching.size)
        assertAllocation(f, matching.single(), checkedOut, returned, damaged)
        assertEquals("Fixture must not hide duplicate equipment commitments", 1, allocations.count { it.equipment_id == f.equipmentId })

        val lines = data(f.inventory.packing(f.projectId, f.packlistId), "packing projection")
        val line = lines.singleOrNull { it.id == f.packingItemId }
        assertNotNull("Expected packing binding", line)
        line!!
        assertTrue("Packing identity mismatch", line.project_id == f.projectId && line.packlist_id == f.packlistId && line.equipment_id == f.equipmentId && line.allocation_id == f.allocationId)
        assertEquals("Packing remains active", "active", line.status)
        assertEquals("Prepared quantity", packed, line.quantity_packed)
        assertNotNull("Missing bound allocation projection", line.allocation)
        assertAllocation(f, line.allocation!!, checkedOut, returned, damaged)

        val stock = data(f.inventory.stock(f.equipmentId), "equipment stock")
        assertTrue("Stock identity mismatch", stock.id == f.equipmentId)
        assertEquals("Total must not change", f.quantityTotal, stock.quantity_total)
        assertEquals("Serviceable on-hand", f.quantityTotal - checkedOut + returned, stock.quantity_available)
        assertEquals("Damaged returns are blocked", damaged, stock.quantity_blocked)
    }

    private fun assertAllocation(f: RentalIntegrationFixture, allocation: ProjectAllocationDto, checkedOut: Int, returned: Int, damaged: Int) {
        assertTrue("Allocation identity mismatch", allocation.id == f.allocationId && allocation.project_id == f.projectId && allocation.equipment_id == f.equipmentId)
        assertEquals("Allocated quantity", 2, allocation.quantity)
        assertEquals("Lifetime checkout", checkedOut, allocation.checked_out)
        assertEquals("Serviceable returns", returned, allocation.returned)
        assertEquals("Damaged returns", damaged, allocation.returned_damaged)
        assertEquals("Outstanding", checkedOut - returned - damaged, allocation.outstanding)
    }

    private fun <T : Any> data(response: Response<ApiResponse<T>>, label: String): T {
        if (!response.isSuccessful) {
            response.errorBody()?.close()
            throw AssertionError("$label HTTP ${response.code()}")
        }
        return response.body()?.data ?: throw AssertionError("$label missing data")
    }

    private fun isolated(phase: String, test: suspend (RentalIntegrationFixture) -> Unit) {
        assumeTrue("Disposable rental fixture must be explicitly enabled", InstrumentationRegistry.getArguments().getString("rentalIntegration") == "true")
        // Retrofit/conversion exceptions may include URLs and identifiers. Never emit them.
        try {
            RentalIntegrationFixture().use { fixture -> runBlocking { test(fixture) } }
        } catch (error: AssertionError) {
            throw error // Assertions above contain only fixed labels and numeric counters.
        } catch (error: Exception) {
            throw AssertionError("Rental integration $phase failed (${error.javaClass.simpleName}); inspect isolated server diagnostics")
        }
    }

    private fun report(stage: String) {
        InstrumentationRegistry.getInstrumentation().sendStatus(0, Bundle().apply {
            putString("rental_integration_stage", stage)
        })
    }
}
