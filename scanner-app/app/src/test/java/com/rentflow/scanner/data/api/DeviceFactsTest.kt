package com.rentflow.scanner.data.api

import com.rentflow.scanner.data.repository.*
import com.rentflow.scanner.domain.model.Project
import io.mockk.*
import kotlinx.coroutines.test.runTest
import okhttp3.ResponseBody.Companion.toResponseBody
import org.junit.Assert.*
import org.junit.Test
import retrofit2.Response
import java.io.IOException
import java.time.LocalDate
import java.util.UUID

class DeviceFactsTest {
    private val projects = mockk<ProjectApi>()
    private val checks = mockk<DeviceChecksApi>()
    private val repository = DeviceFactsRepository(projects, checks)
    private val id = UUID.randomUUID().toString()
    private fun <T> ok(value: T) = Response.success(ApiResponse(value, null))

    @Test fun showsWhoHasTheDeviceAndTheChecksByDate() = runTest {
        coEvery { projects.listEquipmentAllocations(id) } returns ok(listOf(
            ProjectAllocationDto(project_id = "p", outstanding = 2), ProjectAllocationDto(project_id = "p", outstanding = 1), ProjectAllocationDto(project_id = "done", outstanding = 0)))
        coEvery { projects.getProject("p") } returns ok(Project("p", "Stadtfest", "active", null, end_date = "2026-10-04T00:00:00Z"))
        // The newest check counts, also when an older one named an earlier date.
        coEvery { checks.electricalChecks(id) } returns ok(listOf(ElectricalCheckDto("2026-05-01", "2027-05-01", "failed"), ElectricalCheckDto("2025-05-01", "2026-05-01", "passed")))
        coEvery { checks.schedules(id, any(), any()) } returns ok(listOf(MaintenanceScheduleDto("Filter", "2026-11-01", true), MaintenanceScheduleDto("Alt", "2026-01-01", false), MaintenanceScheduleDto("Offen", null, true)))
        val facts = repository.load(id)
        assertEquals(listOf(DeviceProject("Stadtfest", 3, "2026-10-04T00:00:00Z")), facts.projects)
        assertEquals(listOf(LocalDate.of(2026, 11, 1), LocalDate.of(2027, 5, 1)), facts.checks!!.map { it.due })
        assertEquals("Filter", facts.checks!!.first().name); assertTrue(facts.lastCheckFailed)
        coVerify(exactly = 0) { projects.getProject("done") }
    }

    @Test fun aFailedPartIsUnknownAndNotEmpty() = runTest {
        coEvery { projects.listEquipmentAllocations(id) } throws IOException("offline")
        coEvery { checks.electricalChecks(id) } returns ok(emptyList())
        coEvery { checks.schedules(id, any(), any()) } returns ok(emptyList())
        assertEquals(DeviceFacts(null, emptyList()), repository.load(id))
        coEvery { projects.listEquipmentAllocations(id) } returns ok(emptyList())
        coEvery { checks.schedules(id, any(), any()) } returns Response.error(500, "".toResponseBody())
        assertEquals(DeviceFacts(emptyList(), null), repository.load(id))
    }

    @Test fun onlyActiveHoldsAndFilledFieldsAreShown() {
        val details = EquipmentDto(id, serial_number = " ", notes = " Griff locker ", holds = listOf(
            EquipmentHoldDto("Kabel defekt", 1, true), EquipmentHoldDto("alt", 1, false))).details()
        assertNull(details.serialNumber); assertEquals("Griff locker", details.notes); assertEquals(listOf("Kabel defekt"), details.holds)
    }
}
