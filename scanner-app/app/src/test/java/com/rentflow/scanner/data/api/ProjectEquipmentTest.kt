package com.rentflow.scanner.data.api

import com.google.gson.Gson
import com.google.gson.reflect.TypeToken
import com.rentflow.scanner.data.repository.ProjectRepository
import com.rentflow.scanner.domain.model.Project
import io.mockk.coEvery
import io.mockk.coVerify
import io.mockk.mockk
import kotlinx.coroutines.test.runTest
import okhttp3.ResponseBody.Companion.toResponseBody
import org.junit.Assert.*
import org.junit.Test
import retrofit2.Response
import java.time.LocalDate

class ProjectEquipmentTest {
    private val api = mockk<ProjectApi>()
    private val repository = ProjectRepository(api)
    private fun row(id: String, quantity: Int, issued: Int, returned: Int, damaged: Int, outstanding: Int) =
        ProjectAllocationDto(id, "project", "equipment", quantity, issued, returned, damaged, outstanding)
    private fun project(id: String, status: String = "active", endDate: String? = null) =
        Project(id, "Projekt $id", status, null, end_date = endDate)

    @Test fun projectCatalogLoadsEveryPageAndActiveListUsesBookableLifecycleStates() = runTest {
        val firstPage = (1..100).map { project("p$it", if (it % 4 == 0) "inquiry" else "active") }
        val last = project("p101", "confirmed")
        coEvery { api.listProjects(null, null, 1, 100) } returns Response.success(
            ApiResponse(firstPage, null, meta = PageMeta(1, 100, 101)),
        )
        coEvery { api.listProjects(null, null, 2, 100) } returns Response.success(
            ApiResponse(listOf(last), null, meta = PageMeta(2, 100, 101)),
        )

        val all = repository.listProjects().getOrThrow()
        assertEquals(101, all.size)
        assertEquals("p101", all.last().id)
        val active = repository.listActiveProjects().getOrThrow()
        assertEquals(76, active.size)
        assertTrue(active.all { it.status in setOf("confirmed", "in_preparation", "active") })
        coVerify(exactly = 2) { api.listProjects(null, null, 2, 100) }
    }

    @Test fun returnListsUseOutstandingAllocationsAndActualReturnDate() = runTest {
        val today = LocalDate.now()
        val due = project("due", endDate = "${today}T18:00:00Z")
        val later = project("later", endDate = today.plusDays(1).toString())
        val alreadyReturned = project("done", endDate = today.toString())
        val overdue = project("overdue", endDate = today.minusDays(3).toString())
        val projects = listOf(due, later, alreadyReturned, overdue)
        coEvery { api.listProjects(null, null, 1, 100) } returns Response.success(
            ApiResponse(projects, null, meta = PageMeta(1, 100, 4)),
        )
        coEvery { api.listProjectEquipment("due") } returns Response.success(
            ApiResponse(listOf(row("due-row", 1, 1, 0, 0, 1).copy(project_id = "due")), null),
        )
        coEvery { api.listProjectEquipment("overdue") } returns Response.success(
            ApiResponse(listOf(row("overdue-row", 1, 1, 0, 0, 1).copy(project_id = "overdue")), null),
        )
        coEvery { api.listProjectEquipment("later") } returns Response.success(
            ApiResponse(listOf(row("later-row", 1, 1, 0, 0, 1).copy(project_id = "later")), null),
        )
        coEvery { api.listProjectEquipment("done") } returns Response.success(
            ApiResponse(listOf(row("done-row", 1, 1, 1, 0, 0).copy(project_id = "done")), null),
        )

        assertEquals(listOf("overdue", "due", "later"), repository.listCheckedOut().getOrThrow().map { it.id })
        assertEquals(listOf("overdue", "due"), repository.listReturningToday().getOrThrow().map { it.id })
    }

    @Test fun incompleteProjectPageAndUnavailableAllocationFailInsteadOfHidingJobs() = runTest {
        coEvery { api.listProjects(null, null, 1, 100) } returns Response.success(
            ApiResponse(listOf(project("p1")), null, meta = PageMeta(1, 100, 2)),
        )
        coEvery { api.listProjects(null, null, 2, 100) } returns Response.success(
            ApiResponse(emptyList(), null, meta = PageMeta(2, 100, 2)),
        )
        assertTrue(repository.listProjects().isFailure)

        coEvery { api.listProjects(null, null, 1, 100) } returns Response.success(
            ApiResponse(listOf(project("p1")), null, meta = PageMeta(1, 100, 1)),
        )
        coEvery { api.listProjectEquipment("p1") } returns Response.error(503, "unavailable".toResponseBody())
        assertTrue(repository.listCheckedOut().isFailure)
    }

    @Test fun outstandingEquipmentAllocationResolvesItsProject() = runTest {
        val allocation = row("allocation", 2, 2, 0, 0, 2)
            .copy(project_id = "project-a", equipment_id = "equipment-a")
        val expected = project("project-a")
        coEvery { api.listEquipmentAllocations("equipment-a") } returns Response.success(
            ApiResponse(listOf(allocation), null),
        )
        coEvery { api.getProject("project-a") } returns Response.success(ApiResponse(expected, null))

        assertEquals(expected, repository.findOutstandingProject("equipment-a").getOrThrow())
        coVerify(exactly = 1) { api.getProject("project-a") }
    }

    @Test fun projectAutoDetectionRejectsAmbiguityAndReturnsNullAfterReturn() = runTest {
        val returned = row("returned", 1, 1, 1, 0, 0)
            .copy(project_id = "project-a", equipment_id = "equipment-a")
        coEvery { api.listEquipmentAllocations("equipment-a") } returns Response.success(
            ApiResponse(listOf(returned), null),
        )
        assertNull(repository.findOutstandingProject("equipment-a").getOrThrow())
        coVerify(exactly = 0) { api.getProject(any()) }

        val first = row("first", 1, 1, 0, 0, 1).copy(project_id = "project-a", equipment_id = "equipment-a")
        val second = row("second", 1, 1, 0, 0, 1).copy(project_id = "project-b", equipment_id = "equipment-a")
        coEvery { api.listEquipmentAllocations("equipment-a") } returns Response.success(
            ApiResponse(listOf(first, second), null),
        )
        assertTrue(repository.findOutstandingProject("equipment-a").isFailure)
        coVerify(exactly = 0) { api.getProject(any()) }
    }

    @Test fun allocationJsonUsesEquipmentIdAndHydratesOnceAcrossSources() = runTest {
        val json = """{"data":[
            {"id":"allocation-a","project_id":"project","equipment_id":"equipment","quantity":5,"checked_out":3,"returned":1,"returned_damaged":1,"outstanding":1,"source_kind":"manual","status":"partial_return"},
            {"id":"allocation-b","project_id":"project","equipment_id":"equipment","quantity":4,"checked_out":2,"returned":0,"returned_damaged":0,"outstanding":2,"source_kind":"reservation","status":"checked_out"}
        ]}"""
        val type = object : TypeToken<ApiResponse<List<ProjectAllocationDto>>>() {}.type
        val response = Gson().fromJson<ApiResponse<List<ProjectAllocationDto>>>(json, type)
        coEvery { api.listProjectEquipment("project") } returns Response.success(response)
        coEvery { api.getEquipment("equipment") } returns Response.success(ApiResponse(EquipmentDto("equipment", "BAR-1", "Scheinwerfer"), null))
        val item = repository.listProjectEquipment("project").getOrThrow().single()
        assertEquals("equipment", item.equipment.id)
        assertEquals("Scheinwerfer", item.equipment.name)
        assertEquals("BAR-1", item.equipment.barcode)
        assertEquals(9, item.quantity)
        assertEquals(4, item.unissued)
        assertEquals(3, item.outstanding)
        coVerify(exactly = 1) { api.getEquipment("equipment") }
    }

    @Test fun failedDetailsDoNotTurnIntoAnEmptyPermissiveEquipmentList() = runTest {
        coEvery { api.listProjectEquipment("project") } returns Response.success(ApiResponse(listOf(row("a", 5, 3, 1, 0, 2)), null))
        coEvery { api.getEquipment("equipment") } returns Response.error(503, "unavailable".toResponseBody())
        assertTrue(repository.listProjectEquipment("project").isFailure)
        coEvery { api.getEquipment("equipment") } returns Response.success(ApiResponse(EquipmentDto("equipment", "BAR", "Name"), null))
        assertEquals(2, repository.listProjectEquipment("project").getOrThrow().single().outstanding)
    }

    @Test fun invalidCountersWrongProjectMissingEquipmentAndDuplicateRowsAreRejected() = runTest {
        val valid = row("a", 5, 3, 1, 1, 1)
        for (rows in listOf(listOf(valid.copy(outstanding = 3)), listOf(valid.copy(project_id = "other")),
            listOf(valid.copy(equipment_id = null)), listOf(valid.copy(checked_out = null)), listOf(valid, valid))) {
            coEvery { api.listProjectEquipment("project") } returns Response.success(ApiResponse(rows, null))
            assertTrue(repository.listProjectEquipment("project").isFailure)
        }
        coVerify(exactly = 0) { api.getEquipment(any()) }
    }

    @Test fun wrongEquipmentDetailIdentityIsRejected() = runTest {
        coEvery { api.listProjectEquipment("project") } returns Response.success(ApiResponse(listOf(row("a", 1, 0, 0, 0, 0)), null))
        coEvery { api.getEquipment("equipment") } returns Response.success(ApiResponse(EquipmentDto("allocation-a", "BAR", "Wrong"), null))
        assertTrue(repository.listProjectEquipment("project").isFailure)
    }

    @Test fun cancelledReservationAllocationDoesNotOfferItsUnissuedQuantity() = runTest {
        coEvery { api.listProjectEquipment("project") } returns Response.success(ApiResponse(listOf(row("released", 5, 2, 2, 0, 0).copy(status = "released")), null))
        assertTrue(repository.listProjectEquipment("project").getOrThrow().isEmpty())
        coVerify(exactly = 0) { api.getEquipment(any()) }
    }

    @Test fun rfidOnlyEquipmentWithOmittedBarcodeStillHydrates() = runTest {
        coEvery { api.listProjectEquipment("project") } returns Response.success(ApiResponse(listOf(row("a", 1, 0, 0, 0, 0)), null))
        val details = Gson().fromJson("""{"id":"equipment","name":"RFID only","rfid_tag":"TAG"}""", EquipmentDto::class.java)
        coEvery { api.getEquipment("equipment") } returns Response.success(ApiResponse(details, null))
        val item = repository.listProjectEquipment("project").getOrThrow().single()
        assertEquals("", item.equipment.barcode)
        assertEquals("TAG", item.equipment.rfidTag)
    }
}
